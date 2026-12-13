# Review 3: verification of `968131e` and remaining defects

Scope: current tree (`ee833d3`) after `968131e fix(tui): address chat refactor review findings`
(identical diff to `c7aedfa`). Verified against `docs/temp/review.md`,
`docs/temp/review-fusion.md`, `docs/temp/review-2-lilq.md`, and
`docs/temp/status.md`. The limits package (`pkg/agent/tools/limits/`) is untouched
by this branch; `docs/tmp/tool-limit-review.md` covers a separate change.

Verification performed:

```
go build ./...                     clean
go vet ./pkg/agent/cmd/tui/...     clean
go test ./pkg/agent/cmd/tui/...    pass (incl. the 5 new regression tests)
```

---

## A. Findings status after the fix pass

| ID | Finding (one line) | Status |
| --- | --- | --- |
| T1 | render cache missed `Deps.CurrEnv`, stale lines after env change | **Fixed** — signature now hashes `CurrEnv`; pinned by `TestCurrEnvInvalidatesTranscriptCache` |
| T2 | `fs_write` payload gated on thought verbosity instead of tool verbosity | **Fixed** — now `ToolVerbosity`; matrix test covers compact/preview/full |
| T3 | bare `.(string)` assertions panic on corrupt persisted state | **Fixed** — comma-ok everywhere; corrupt-state test added |
| T4 | unknown view name modulo-wrapped to the info page | **Fixed** — early return; test pins route, index, and message |
| T5 | dead `dashKeymap`, inert `a/m/e/o` bindings, placeholder dialogs | **Partial** — keymap/binding debris removed; placeholder specs still registered (see B8) |
| T6 | `SetContext` comment claimed non-rebuilding | **Fixed** — comment reworded |
| T7 | `ForKey` help special-case; `modelsDialog*` chrome names borrowed generically | **Untouched** (see B8) |
| T8 | full part-tree rebuild on every event-set change | **Untouched** |
| C1 | glamour renderer constructed per text part per frame | **Fixed with caveats** — memoized by width; see B6 |
| C2 | spinner ticks forced full-transcript re-render | **Behaviorally fixed** — tick no longer drives re-render; introduces frozen clocks (see B5) |
| C3 | blocking service calls on the update thread | **Mostly** — create/delete/state/list/load/send are async cmds; fallout below (B1–B4) |
| A1 (pass-2) | `CreateSession()` double-called `SessionCreate` synchronously | **Partially** — live path is now async, but the buggy method still exists and still double-calls (see B4) |
| A2 (pass-2) | preset reassigned `stateCmd` three times, keeping only the last | **Not fixed, and worse** — now dropped entirely (see B1) |
| A3 (pass-2) | deleting the current session left it loaded | **Not fixed** (see B2) |
| A5 (pass-2) | duplicated `return tea.Batch(cmds...)` in `Init` | **Not fixed** (see B3) |

The async migration shape itself is good and worth preserving: revision-tagged
messages, pending-flag coalescing on loads, nil-AR guards that make headless
tests possible, and `renderMessagesTo` pinning the viewport through every
content swap.

---

## B. Defects remaining or introduced

### B1 (high) — no `$`-command state write reaches the database anymore

The async conversion routed `setState` through commands correctly at the
function level, but two bugs in `chat.go` then discard the commands before
they can run.

**Bug 1 — sequential reassignment drops all but the last preset write.**
The `$preset` case still does:

```pseudo
// chat.go, $preset case
stateCmd = setState("agent",   currAgent)   // cmd discarded on next line
stateCmd = setState("model",   currModel)   // cmd discarded on next line
stateCmd = setState("envName", currEnvName) // only survivor into tea.Batch
```

This is A2 from review-2 verbatim. The single-command `$agent/$model/$env`
cases were converted to one assignment each (correct), but the multi-write
preset path kept the reassignment pattern. This is the bug that prompted the
fusion review's "collect into a slice and batch" guidance.

**Bug 2 — the early return discards even the surviving command.**
The whole `$` loop ends with:

```pseudo
// end of the $command loop body, chat.go ~line 570
msg = "success!"
textarea.Reset()
return m, nil        // <-- stateCmd never reaches tea.Batch(tiCmd, vpCmd, stateCmd)
```

Before the refactor, `setState` ran inline at the call site and persisted
during the loop. After the refactor it returns a `tea.Cmd`, but this `return
m, nil` exits before the outer `return m, tea.Batch(tiCmd, vpCmd, stateCmd)`
at the bottom of `Update` — so `$agent foo`, `$model glm`, `$env dev`,
`$title x`, and `$preset p` all mutate in-memory state that is *never*
persisted.

Note `$title` escapes only partially: its case has its own `return m, nil`
*before* the "success!" epilogue (chat.go:560), dropping its stateCmd the same
way.

**User-visible consequence.** In-memory `currAgent`/`currModel`/etc. are set
correctly until something reloads the session — which happens automatically
after every send (`sendResultMsg` → `requestSessionLoad`) and on every
terminal event. On reload, `setSession` resets all six fields and restores
them from session state, whose stored values were never updated. So a `$model
x` followed by any message silently reverts the model mid-session. The
session-reload restore path reads:

```pseudo
// root.go setSession — state is the single source of truth
reset currSessTitle, currAgent, currModel, currEnvName, currEnv, currDir
if state["agent"] is string   { currAgent = it }   // restores the OLD value
if state["model"] is string   { currModel = it }   // because nothing persisted
...
```

**Fix.** Collect commands in the loop, return them from the `$` case:

```pseudo
var stateCmds []tea.Cmd
...
stateCmds = append(stateCmds, root.setState("agent", currAgent))  // preset x3
...
// epilogue
msg = "success!"
textarea.Reset()
return m, tea.Batch(stateCmds...)   // replaces `return m, nil`
```

and give `$title`'s early return the same treatment.

### B2 (medium) — deleting the currently-open session leaves a zombie transcript

`sessionDeletedMsg` handling, unchanged from the commit that introduced it:

```pseudo
case sessionDeletedMsg:
    if err != nil { err = msg.err } else { msg = "session deleted" }
    return m, requestSessionList()      // list refreshes; session state untouched
```

When the deleted sid is `m.currSid`, nothing clears `m.session`, the
transcript, the queue state, or `promptSub`. Three concrete effects:

1. The chat page keeps rendering a deleted session indefinitely.
2. The subscription goroutine for that sid keeps running; since
   `msg.sid == m.currSid` matches, streamed events keep driving
   `recordStreamEvent` and `renderMessagesTo` for a session that no longer
   exists server-side.
3. Deleting a *non-current* session works fine — the asymmetry is easy to
   miss in manual testing.

Secondary: `requestSessionDelete` has no pending flag (unlike
`requestSessionCreate`). Double-tapping `D` fires two deletes; the second
returns not-found and overwrites `m.err`.

**Fix.**

```pseudo
case sessionDeletedMsg:
    if err != nil { err = ... }
    else {
        if msg.sid == currSid { clearSession() }   // closes sub, resets state
        // optionally navigate back to "list" when the open chat was deleted
    }
    return m, requestSessionList()
```

### B3 (medium) — duplicated `Init` return survived review

Review-2 A5 called this out exactly; the code is byte-identical:

```pseudo
// root.go Init
if initialSid != "" {
    ...
    cmds = append(cmds, loadCmd)
    return tea.Batch(cmds...)   // identical to the fallthrough below
}
return tea.Batch(cmds...)
```

Harmless today, but it makes the two branches look semantically different
when they aren't. Delete the inner return.

### B4 (medium) — the double-create bug was moved, not removed

`CreateSession()` in root.go still reads:

```pseudo
func CreateSession() error {
    if err := createSession(); err != nil { msg = ...; return err }
    return createSession()    // second synchronous SessionCreate
}
```

The live entry point (`pkg/agent/cmd/chat.go:53`) still calls it when no
`--sid` is given. Every `veg agent chat` without `--sid` therefore runs the
original A1 bug: two Dagger environments created per launch, the first
orphaned server-side, both blocking before `p.Run()` doubles startup latency.
The commit appended `return m.createSession()` to what status.md read as a
deletion instruction — the duplicate call went in, not out.

**Fix.** Route `chat.go` through the async path instead — e.g. return the
`requestSessionCreate()` cmd alongside `Init()`'s batch (or have `chat.go`
`Send` it immediately after `NewProgram`) — and delete both `CreateSession`
and the sync `createSession`. Until then this remains a live high-cost defect,
because pre-run creation cannot be deferred without also handling the
first-frame render of an empty chat.

### B5 (medium) — elapsed timers and spinner freeze between event batches

C2 was "fixed" by making `TickMsg` a no-op:

```pseudo
case TickMsg:
    // Only the status clock changes on frame ticks; settled transcript
    // content remains cached.
    // (no code — previously scheduled another tick via updateProcessing)
```

Nothing redraws on tick anymore, so everything sampled at render time freezes
between SSE batches:

- Per-message durations: `AgentMessageInfo` adds `time.Since(evt.Timestamp)`
  for in-flight messages, evaluated only when the message re-renders. During a
  long tool call with quiet deltas, the displayed duration stops counting.
- Status-line counter in `renderChatStatus`: same mechanism
  (`work += time.Since(last.Timestamp)`).
- The spinner glyph itself never animates mid-stream — it is baked into
  transcript text, and the volatile-overlay split that would let it animate
  independently was never done.

A stream with sparse deltas (one big tool call) will look dead for the whole
invocation. Directionally the right trade vs. the old per-tick full re-render,
but it needs one of:

```pseudo
// option 1: low-frequency forced refresh while processing
on TickMsg: every Nth tick (or every ~1s) ->
    if sessionProcessing() { chat.renderMessagesTo() }

// option 2 (the doc-blessed shape): render the marker/status as a separate
// overlay layer so ticks never touch settled content
```

Without one of these, document the freeze as accepted behavior — silence that
looks hung during a 60s tool call is a support ticket.

### B6 (low) — markdown renderer cache: unbounded, style-blind, global

```pseudo
// text.go
var markdownRenderers sync.Map           // keyed by width only
func markdownRenderer(width int) (*glamour.TermRenderer, error) {
    style := hardcoded "dark"
    // LoadOrStore(width, NewTermRenderer(style, wordWrap=width))
}
```

Three gaps:

1. **Style-blind.** Light terminals get dark-styled markdown while everything
   else (`applyTheme`) adapts. The cache key must include the style once C7
   (model-owned styles) lands.
2. **No eviction.** Every distinct width ever seen persists forever;
   resize churn on a dynamic terminal grows the map monotonically.
3. **Global mutable state** shared across Model instances — blocks parallel
   tests, same class of problem as C7.

The doc-approved shape (glamour ref, rule 1) is a per-(style,width) cache
invalidated on theme/resize; this is a step toward it, not the destination.

### B7 (low) — sort-field warning prints into the alt-screen; comparator is order-violating

`list.go updateRows`:

```pseudo
sort.Slice(data, func(i, j) bool {
    for _, s := range sorts {
        switch lower(s) {
        case "title": return lhs.title < rhs.title   // returns on FIRST key,
        ...                                           // ties ignored
        default:
            fmt.Printf("WARN: unknown sort field %q ignored", s)
            continue   // raw bytes written into the alt-screen mid-frame
        }
    }
    return false
})
```

- `fmt.Printf` during `Update` corrupts the rendered frame; route through
  `m.root.err` or alerts instead.
- Multi-key sorts (`"> title,id"`) compare by the first key and ignore
  everything after it on ties — strict-weak-order violation; unstable sort
  output follows.
- Direction conventions differ per field type (`create` = `After` descending;
  `title` = `<` ascending), which is a foot-gun for anyone composing keys.

All three are review-2 B3/B4 items, still unfixed.

### B8 (low) — placeholder dialogs and naming debt remain registered

- `dialogs.Settings` / `dialogs.History` are still package-level vars with
  `"hello from settings"` / `"hello from history"` bodies. They're excluded
  from `chatModel.DialogSpecs()` but survive in the registry, so any future
  `DialogSpecs()` edit silently re-exposes a placeholder. Remove until real.
- `dialogs.ForKey` still special-cases `spec.ID == "help"` inside the loop
  instead of expressing `ctrl+/` as a binding (T7).
- `agents.go`/`envs.go` still borrow `modelsDialogMinWidth` & friends for
  generic dialog chrome (T7).

---

## C. Architecture debt, unchanged

Confirmed still present at HEAD; none are merge blockers, all are worth
tracking:

- **C4 — stringly-typed help.** All three pages expose `HelpText() string`
  prose; `fullHelpText` concatenates it with a hand-written general section.
  `key.Binding.FullHelp()` groups exist on every keymap and feed nothing. The
  dialogs already proved the registry approach works — help could be one more
  spec fed from bindings, which is what would have caught T2/T5 structurally
  rather than by hand.
- **C5 — pages reach back into the shell.** Lifecycle is now message-driven,
  but navigation is not: `list.go` writes `m.root.currSid`, calls
  `m.root.clearSession()`, `m.root.updateCurrName("info"|"chat")`, and reaches
  into `m.root.chat.refresh()`; `info.go` and `chat.go` do the same dance.
  Navigation/lifecycle should be emitted msgs consumed by root.
- **C6 — root `Update` god-switch.** Now ~20 cases including the five async
  ones; grew rather than factored toward a handler table.
- **C7 — global theme mutation.** `applyConfigTheme`/`applyTheme` mutate
  package-level styles; parallel-safe tests and multiple Models stay blocked.
- **C8 — no route registry.** `pageNames` slice plus modulo arithmetic; the
  T4 early-return mitigates the worst symptom, not the design.
- **T8 — part-tree rebuild.** `rebuildParts` still allocates fresh parts on
  every event-set change; streaming mutates events constantly, so cost scales
  with message size × stream rate.
- Small carry-overs from review-2: `UserPromptTextAt` duplicates
  `Session.View`'s row-gap arithmetic (two places must stay in sync); the
  hand-derived cursor `+1` for the input border; `promptStatuses` map growth
  per prompt-id for the subscription's life.
- **Repeated scans, half-done.** `refreshSessionStats` computes
  `completedTurns` once and stores counts, but `messageSummaries` (render
  path) and `computeSessionCosts` each recompute `completedTurns(events)` on
  every refresh — the fusion item "share turn ranges across work and cost
  calcs" is not done. And costs are computed *during rendering*: 
  `renderChatStatus` calls `computeSessionCosts(m.root.chatEvents())` whenever
  the resolved model changes, directly contradicting the `costs.go` comment
  that costs are "computed with the session stats … never during rendering."

---

## D. What's genuinely good (keep)

- T1–T4 landed with targeted regression tests, exactly as the prior reviews
  demanded; the regressions file is small and pins each fix.
- The async migration is coherent end-to-end: typed msgs
  (`sessionCreatedMsg`/`Deleted`/`List`/`Loaded`/`stateSavedMsg`), revision
  gating on load and queue results, pending-flag coalescing, a well-formed
  batching goroutine in `subscribeSession`, and nil-AR guards that make
  headless construction possible.
- Cache semantics are now honest: signature-driven invalidation,
  processing-independent settled caching, memoized glamour construction.
- Verbosity policy is consistent for `fs_write` — both the call payload and
  the response flow through the same knob — and the help text was updated to
  match.

---

## E. Suggested order of work

1. **B1** — collect `$`-command state writes into a batch and return them from
   the `$` case (incl. `$title`'s early return). One small patch; this is the
   only user-data-corrupting defect left.
2. **B2** — clear the current session on self-delete; add a delete-pending
   flag. Small.
3. **B4 + dead code** — delete `CreateSession`/sync `createSession`/`delSession`/
   `updateProcessing`; move startup creation behind a `tea.Cmd` returned
   alongside `Init`. Then B3 (duplicate `Init` return) is a one-line cleanup
   in the same pass.
4. **B5** — pick explicitly: low-frequency forced refresh while processing, a
   volatile overlay layer, or documented acceptance of frozen clocks.
5. **B6/B7/B8** — style-aware renderer cache with eviction; alert-routed sort
   warnings and a cascading comparator; remove placeholder dialog specs.
6. Ticket C4–C8/T7/T8 as architecture follow-ups.
7. Re-run `go test ./pkg/agent/cmd/tui/...` and `veg env sync veg-cli-local`
   before merge.
