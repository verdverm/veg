# Code review 2: TUI tree after `c7aedfa`

Detailed read of the current `pkg/agent/cmd/tui/` code (`root.go`, `chat.go`, `list.go`, `stream.go`, `history.go`, `messages.go`, `components/messages/*`, `components/dialogs/registry.go`, `cmd/chat.go`). Verified against build, vet, gofmt (all clean) and `go test ./pkg/agent/cmd/tui/...` (pass). This review goes beyond the previous findings check in `status.md`: it audits the new async paths line by line and flags both correctness regressions and pre-existing debt.

---

## A. Defects introduced or left by `c7aedfa`

### A1 (high) — `Model.CreateSession()` runs `SessionCreate` twice, synchronously, before the program starts

`root.go:835`:

```go
func (m *Model) CreateSession() error {
    if err := m.createSession(); err != nil {
        m.msg = "session create failed: " + err.Error()
        return err
    }
    return m.createSession()
}
```

The first call creates a session **and** leaves it loaded via `setSession`; the second call wipes it with `clearSession` and creates another. Effects on the live caller (`pkg/agent/cmd/chat.go:53`, the `veg agent chat` entry point):

- Two Dagger environments created per launch; the first is orphaned server-side (nothing ever deletes it).
- Both calls block before `p.Run()`, so terminal startup latency doubles — this is precisely the blocking-in-constructor pattern C3 banned inside `Update`, surviving at the composition root.
- The error branch returns after the *first* failure only, but `m.err` may have been set twice.

Fix: collapse to one call, or better, make `chat.go` use an async path (e.g. `tea.Cmd` returned alongside `Init`) so the environ creation doesn't gate startup at all. At minimum, delete the duplicated second call.

### A2 (high) — `$preset` drops two of three state writes

`chat.go` preset case:

```go
stateCmd = m.root.setState("agent", m.root.currAgent)
stateCmd = m.root.setState("model", m.root.currModel)
stateCmd = m.root.setState("envName", m.root.currEnvName)
```

Sequential assignment: only the last command survives into `tea.Batch(tiCmd, vpCmd, stateCmd)` at the end of `Update`. Before the refactor each `setState` ran inline, so all three persisted. Now applying a preset persists `envName` only; the session's persisted `agent` and `model` keep their old values and will be restored as `currAgent`/`currModel` on the next reload — silently overriding what the user just applied. Collect into a slice and batch (`stateCmds = append(...)`), mirroring how `sessionUpdatesMsg` builds its `cmds`.

### A3 (medium) — deleting the current session leaves it loaded

Old sync `delSession` ended with `m.clearSession()`. The replacement (`sessionDeletedMsg` handler) only sets `m.msg` and refreshes the list:

```go
case sessionDeletedMsg:
    if msg.err != nil { m.err = msg.err } else { m.msg = "session deleted" }
    return m, m.requestSessionList()
```

When the deleted sid is `m.currSid`, the transcript, subscription (`promptSub`), queue revision, and stats all keep pointing at a session that no longer exists — until some unrelated navigation happens to clear it. Stream events are also still gated by `msg.sid != m.currSid`, so a zombie subscription can push render work for a dead session. Fix: in the success branch, `if msg.sid == m.currSid { m.clearSession() }` before refreshing the list (and consider navigating back to `list` when the deleted session was open in chat).

Also note `requestSessionDelete` has no pending flag (unlike `requestSessionCreate`): pressing `D` twice quickly fires two deletes; the second returns an error that overwrites `m.err`.

### A4 (low) — dead code after the async migration

Nothing references any more:

- `(*Model).delSession` (sync path, now superseded by `requestSessionDelete`).
- `(*Model).createSession` (used only by the buggy `CreateSession` in A1).
- `(*chatModel).updateProcessing` — the C2 fix removed its two callers but left the body.
- `initialSessionsModel`'s comment-referenced behavior is fine, but the removal of `updateSessions` there means a `--view list`-style startup shows an empty table until `Init`'s `requestSessionList` lands; acceptable, but there's no loading indicator, so first paint is momentarily blank.

Delete the three dead methods; they invite callers back onto the blocking paths.

### A5 (low) — `Init` early-return duplicates the batch

```go
if m.initialSid != "" {
    ...
    cmds = append(cmds, loadCmd)
    return tea.Batch(cmds...)
}
return tea.Batch(cmds...)
```

Harmless but pointless duplication; drop the inner return and fall through.

### A6 (low) — `requestSessionCreate` has no cooldown/error UX parity

The create-failure path sets both `m.err` and `m.msg` and returns `nil` cmd, so focus stays wherever it was. Minor: `m.chat.textarea.Focus()` runs *before* the create completes, which is good, but a failure leaves the empty chat page with no prompt-target message beyond the status line. Also `sessionCreatePending` is never reset if the process is killed mid-create — irrelevant in practice, noted for completeness.

---

## B. Correctness risks in existing machinery (pre-`c7aedfa`, surfaced by this pass)

### B1 (medium) — `markdownRenderer` cache is keyed by width only and grows without bound

`text.go`:

```go
var markdownRenderers sync.Map
func markdownRenderer(width int) (*glamour.TermRenderer, error) { ... }
```

- Style path is hardcoded `"dark"`, so background-color changes (`BackgroundColorMsg` → `applyTheme`) don't affect markdown styling — arguably intentional, but it means the C7 theme work will eventually need cache invalidation by style, not just width.
- Every distinct width ever seen keeps an entry forever (resize churn on a dynamic terminal → unbounded, albeit small, growth). No eviction, no cap.
- `sync.Map` is fine for the access pattern, but the doc-approved shape is "cache one per (style, width) pair and invalidate on resize": as written, resize doesn't invalidate anything, it just adds keys.

Suggest a small fixed-size map guarded by a mutex, keyed by struct{width int}, cleared in the `WindowSizeMsg` handler.

### B2 (medium) — turn/event scans repeat across stats, costs, and summaries

`refreshSessionStats` computes `completedTurns(m, events)`; then every `renderMessages` call recomputes `completedTurns` again via `messageSummaries`, and `computeSessionCosts(events)` walks events yet again. Each stream batch pays at least three full scans plus a per-message O(n²)-ish turn-count loop in `AgentMessageInfo` (`for i := 0; i <= index ...` per message → quadratic in message count when summed). This is the fusion item "compute completed-turn ranges once per stats refresh and share them" — still open. For long sessions this dominates the transcript cost more than the glamour caching does.

### B3 (medium) — `updateRows` prints to stdout mid-frame

`list.go updateRows` sort default: `fmt.Printf("WARN: unknown sort field %q ignored", s)`. Writing raw bytes into the alt-screen during `Update` corrupts the rendered frame. Should go through `m.root.err`/alerts. (Pre-existing, but the review pass surfaced it.)

### B4 (low) — sort comparator violates strict weak ordering

The `sort.Slice` less function scans `m.sorts` and returns from the *first* key that compares equal, rather than continuing to the next key on tie; e.g. `title,id` sorts by title alone and silently ignores id ties. Also `-create` uses `Before` where `-update` uses `Before` — consistent, fine — but `create` descending is `After` while the non-prefixed forms are ascending `<` for strings, i.e. `title` asc vs `create` desc conventions differ per field type, easy to misuse. Fix: loop keys, `return` only on strict compare, else continue, `return false` at the end (which the `default: continue` already gestures at).

### B5 (low) — double-click copy depends on fragile row arithmetic

`UserPromptTextAt` re-implements `Session.View`'s gap rules (`+1` between messages, `+1` extra after user prompts). Already flagged in the first review ("two places must stay in sync"); unchanged. A contract test pinning the offsets, or having `View` return row→message spans, would close this.

### B6 (low) — cursor offset math hand-derived

`root.View` adjusts the textarea cursor by `headerH + l.GetY() + 1 // +1 for the input's top border`. The magic `+1` breaks if the input layer gains a different border. Charm-compliance notes said avoid hand-derived offsets; worth a TODO or a helper on the layer.

### B7 (low) — `subscribeSession` goroutine leaks `promptStatuses` and races `pending` bookkeeping with flush

The batching goroutine is well-formed (ticker flush, revision gating downstream), but:

- `promptStatuses` map grows per prompt-id for the subscription's life (first review's observation, unchanged).
- On `promptSub.Close()`, the goroutine returns only via `<-sub.Done()`; fine, but the batch in flight is dropped silently — terminal-event reconciliation is separately requested, so OK, just worth a comment.
- `NewPromptSubscription` goroutines: no context cancellation tie to the model lifetime other than explicit `Close()`; `clearSession` closes it, good.

### B8 (low) — `tea.Sequence(cmd, mainCmd, tickCmd)` with nil members

Several Update exits wrap possibly-nil cmds in `tea.Sequence` (bubbletea tolerates nils, but readability suffers). Fine; note only.

---

## C. Architecture debt confirmed still present

- **C4 (stringly-typed help)**: `HelpText() string` prose remains in all three pages; `fullHelpText` concatenation unchanged; `key.Binding.FullHelp()` groups are dead weight relative to the prose. The dialogs themselves proved the registry approach works — help could be one more `Spec` fed from bindings.
- **C5 (pages reach back into shell)**: still pervasive. `list.go` directly mutates `m.root.currSid`, `m.root.clearSession()` before navigation, and calls `m.root.chat.refresh()` — a cross-page reach-back (list reaching into chat's internals!). `info.go` does the same `clearSession`+`updateCurrName` dance. Emitted messages (load/back/nav) consumed by root remain the fix.
- **C6 (god-switch)**: `Model.Update` now has ~20 cases including five new async ones; adding `sessionCreated/Deleted/List/Saved/stateSaved` inline grew it rather than factoring a handler table. Not blocking, but the direction is wrong.
- **C7 (global theme mutation)**: `applyConfigTheme()` runs in `InitialModel`; `applyTheme(isDark)` mutates package-level styles from `BackgroundColorMsg`. Any future parallel tests or multiple models share this state.
- **C8 (no route registry)**: `pageNames` slice + modulo arithmetic remains; T4's early return fixed the teleport, not the design.
- **T7**: `dialogs.ForKey` still special-cases `spec.ID == "help"` inside the loop (see `registry.go:115`); `agents.go`/`envs.go` still borrow `modelsDialog*Width` constants for generic chrome.
- **T5 leftovers**: `dialogs.Settings`/`dialogs.History` placeholders remain registered in `registry.go` even though no view lists them — dead specs that can silently reappear via any `DialogSpecs()` change. Remove until real.

---

## D. What's genuinely good (keep)

- Async migration shape is right: typed msgs (`sessionCreatedMsg` etc.), revision-tagged load/queue results, pending-flag coalescing for loads (`sessionLoadAgain`), list construction free of I/O, and `subscribeSession`'s nil-AR guard making headless tests possible.
- The render-cache fix set is coherent: signature hash includes `CurrEnv`, processing-independent caching verified by `TestProcessingKeepsSettledMessageCached`, spinner no longer drives re-render, and glamour construction is memoized. One behavioral nit: removing the `!ctx.Processing` guard means *elapsed time* and cost text baked at render time freeze between renders; during an active stream nothing forces periodic redraws anymore, so durations under an in-flight message stop updating until the next event batch. That's likely intended (events arrive constantly mid-stream), but the elapsed timer in `AgentMessageInfo` (`time.Since(evt.Timestamp)`) is now sampled only at render time — confirm the status-line clock covers perceived liveness, otherwise add a low-frequency forced refresh while `sessionProcessing()`.
- Regression tests in `zzz_review_regressions_test.go` cover exactly the five merge-blocking fixes; corrupt-state, verbosity matrix, and cache-invalidation are all pinned.
- Layer/hit-testing plumbing, dialog modal capture, and focus suspend/restore follow the charm refs correctly.

---

## E. Recommended order of work

1. **A1, A2, A3** — one small patch: dedupe `CreateSession`, batch preset `stateCmd`s, clear session on current-session delete. All are few-line fixes with real user-visible consequences (double environ creation, lost preset state, zombie session).
2. **A4/A5** — delete dead sync methods in the same patch.
3. **B1/B2** — renderer cache eviction + shared turn-range computation; measure with a long transcript before/after.
4. **B3/B4** — sort-field warning through alerts; fix comparator to cascade keys.
5. Ticket C4–C8, T5 (remove placeholder specs), T7 as architecture follow-ups.
6. Run `go test ./pkg/agent/cmd/tui/...` and `veg env sync veg-cli-local` before merge.
