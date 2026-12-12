# Branch review: `1f908e3..2701584`

13 commits, 75 files, +3405/−3112. Two work streams land on this branch:

1. **Tool-limit rework** in `pkg/agent/tools/limits/` (fead046 → 363a1e5 → ecd2bf8 → d1b256d)
2. **TUI decomposition** in `pkg/agent/cmd/tui/` (be5a696, 368039b, 7d5025e, ae8b5ce, f97b6f2, 2701584, plus three `(human)` commits)

Reviewed by reading every changed file in the branch, tracing callers outside the changed packages, and running the affected test packages.

---

## Verdict

The TUI refactor is solid work and ready to merge once the small defects below are cleaned up. The limits rework is not: it removes enforcement that is still advertised in config, still called from production code, and still asserted by tests that now fail. Merge order matters — the limits stream needs a decision before anything ships.

---

## Part 1: Tool limits (`pkg/agent/tools/limits/`)

### F1 (blocker) — `MaxTurnOutputBytes` semantics inverted, enforcement gutted

Before the branch, `RecordOutput(invocationID, size)` accumulated bytes into a per-invocation turn counter (`turnState.outputBytes`) and withheld once the *cumulative* turn budget was spent. `363a1e5` replaced this with:

```go
// RecordOutput checks output against the configured output budget without
// retaining per-invocation state.
func RecordOutput(_ string, size int) error {
    max := Get().MaxTurnOutputBytes
    if allowed(size, max) { return nil }
    return &LimitError{Kind: "maxTurnOutputBytes", Value: size, Limit: max}
}
```

This checks each result *individually*. A thousand 9KB results against a 100KB turn budget now pass untouched; only a single result over the whole budget trips. The context-blowout protection the guard existed to provide is gone, while `config.ToolLimits.MaxTurnOutputBytes` (default set in `pkg/agent/config/types.go:82`) still reads as a per-turn budget. `GuardToolResult` in `pkg/agent/agents/cue.go:373` and `RecordOutput` in `pkg/agent/agents/context.go:80` are the live call sites and inherit the weakened behavior.

Either restore accumulation (the old code was ~40 lines and worked), or rename/redefine the config field to `maxResultBytes` and delete the turn-budget docs. Status quo is the worst option.

### F2 (blocker) — `NoteFullRead` is a no-op, callers and config still act like it isn't

`363a1e5` replaced the whole-file-read counter with:

```go
// NoteFullRead is retained for compatibility; whole-file reads have no separate limit.
func NoteFullRead(string, string) error { return nil }
```

But:
- `pkg/agent/tools/filesys/filesys.go:221` still gates whole-file reads on it (`countFullReads && StartLine == 0 && EndLine == 0`). The surrounding comment even explains why the limit exists ("the pattern that turns a glob into a context blowout") — the rationale stands, the enforcement doesn't.
- `config.ToolLimits.MaxReadsPerTurn` (default 10, `types.go:84,97`) is still merged by `MergeToolLimits` and still documented as "bounds full-file reads per invocation." Users configuring it get silent non-compliance.

Delete the stub + call site + config field together, or restore the counter. There is no middle ground where a no-op is "retained for compatibility."

### F3 (blocker) — two failing tests at HEAD

```
$ go test ./pkg/agent/tools/limits/
--- FAIL: TestConfigureOverride
      error missing configured guidance: limit exceeded (maxOutputBytes): ...
--- FAIL: TestPerInvocationCounters
      second read past maxReadsPerTurn: want error
```

These are direct evidence for F1/F2: the tests encode the removed semantics and were left red. Whatever direction F1/F2 resolve, the tests must be reconciled in the same change — they are currently the only executable spec of the intended behavior.

### F4 (high) — configured `Guidance` silently dropped

`fead046` routed messages through `notice()`, which honored `Get().Guidance` with a `defaultGuidance` fallback. `d1b256d` deleted `defaultGuidance` entirely (leaving it commented out with a `TODO, we really want more specific feedback per tool call type`) and stopped appending any guidance, so:

- `config.ToolLimits.Guidance` is dead config — merged, documented, read by nothing.
- All five limit messages lost their actionable closing advice ("read line ranges instead of whole files", etc.) in favor of ad-hoc inline suffixes on two of the kinds only. `maxBatchRequests`, `maxToolCalls`, and the default branch carry no advice at all.
- The TODO is a reasonable goal (per-tool-type feedback), but it should land as structured `LimitError` data the tools can format against — not as deletion plus a comment.

### F5 (medium) — data race on package-global `limits`

`363a1e5` deleted the `sync.Mutex` guarding `limits`; `ecd2bf8` restored retention but not the mutex:

```go
var limits = config.DefaultToolLimits()

func Configure(l config.ToolLimits) { limits = config.MergeToolLimits(...) }
func Get() config.ToolLimits        { return limits }
```

`pkg/agent/agents/cue.go:172` calls `limits.Configure(...)` on every agent build. Any concurrent agent build (or a `Configure` racing in-flight `Check*`/`Get()` calls from running sessions) is an unsynchronized read/write on the same variable. Beyond the race, one global means agent A's limits apply to agent B's session. If the goal was less state, resolve limits per-agent and thread them through the guards; at minimum restore the mutex.

### F6 (medium) — `GuardToolResult` now withholds on measurement failure

Pre-refactor, an error marshaling the result for size-measurement let the result pass through. The refactor flipped this:

```go
size, err := resultSize(result)
if err != nil {
    return withheld(fmt.Errorf("measure tool result: %w", err))
}
```

Withholding real tool output because a size probe failed is a new failure mode — a tool's output disappearing for an encoding reason nobody can act on. Marshal of `map[string]any` rarely fails, but the safe default here is pass-through with a log, not silent replacement.

### F7 (low) — commit churn inside the stream

`fead046` centralized messages keeping the mutex → `363a1e5` deleted the counters and the mutex and deprecated `Configure` into a no-op (a functional regression introduced deliberately?) → `ecd2bf8` reverted the deprecation 12 minutes later. Three commits describing an arc where the package briefly stopped honoring configuration at all. Squash this stream before merge so the history doesn't contain a window where `Configure` was a no-op.

### What's genuinely better here

- `LimitError` with structured `Kind/ToolName/Value/Limit/Dropped` is a real improvement over `fmt.Errorf("%s", notice(...))` stringly-typed plumbing, and it's the right substrate for the per-tool feedback TODO.
- `LimitToolCalls` building a copied response (`limited := *resp; content := *resp.Content`) without mutating the input is cleaner than before and covered by a non-mutation test.
- Dropping the turn-state map + LRU-style pruning heuristic removes a chunk of subtle code — provided F1 is resolved honestly (restore accumulation or kill the knob).

---

## Part 2: TUI refactor

### Structure

The end state is a clean Charm-style tree:

- `cmd/tui/root.go` — 21-line composition root re-exporting `InitialModel`.
- `views/` — App `Model` + list/chat/info pages, stream projection, costs, gitinfo.
- `components/dialogs/` — `Spec` registry, `Manager`, four dialogs + placeholders.
- `components/messages/` — transcript renderer, 29 files.
- `components/alerts/`, `utils/` — overlays and domain-free helpers.

Build and vet are clean; the moved test suite (`zzz_*`) passes (`go test ./pkg/agent/cmd/tui/views/` ok). Commit `368039b` fixed a real rendering bug (batched markers piling onto the first line) with a test that survived two subsequent package moves intact — that test is now an integration anchor for the rewritten layout in `tool_layout.go`, which generalizes the request-i/result-i pairing correctly.

### T1 (high) — transcript render cache can serve stale lines

`AgentMessage.render` / `UserMessage.render` skip re-rendering when `signature`, `width`, and `processing` all match. The signature (`session.go messageSignature`) hashes: user flag, `ToolVerbosity`, `ThoughtVerbosity`, `Width`, `Processing`, per-event key/index/parts-count/partial/textLen, and summaries.

Missing from the hash but read during render:

- `Deps.CurrEnv` — used by `MessageEnv` as the fallback when no `currEnv` state delta exists. An env change with no new events changes rendered text but not the signature.
- Anything added to `Deps`/`InfoStyles` in the future. There is no test asserting invalidation per knob, so the next field added here silently freezes output.

At minimum add `CurrEnv`; better, build the signature from the same struct wholesale or add a cache-invalidation test that toggles each `Deps` field and asserts output changes.

### T2 (high) — `fs_write` previews content under the wrong verbosity

`tool_fs_write.go:14`:

```go
if t.ctx.Deps.ThoughtVerbosity == ThoughtVerbosityLine || content == "" {
    return body
}
if t.ctx.Deps.ThoughtVerbosity == ThoughtVerbosityPreview {
```

`fs_write`'s call payload visibility is gated on **thought** verbosity (`ctrl+shift+T`, documented as "thinking and file content") while `fs_read`'s response and everything else is gated on **tool** verbosity (`ctrl+o`, "tool output"). Pressing `ctrl+o` alone never reveals write payloads; pressing `ctrl+T` reveals them. Pick one knob — `ToolVerbosity` for arguments-by-size like a tool entry, or document the deliberate split somewhere users will find it.

### T3 (medium) — unchecked type assertions in `setSession`

`views/root.go setSession` restores persisted state with bare assertions:

```go
if v, ok := state["title"]; ok {
    m.currSessTitle = v.(string)
}
```

Five times (`title`, `agent`, `model`, `envName`, `currEnv`), while `origEnv`/`srcUri` immediately below use the safe `, ok` form. State is arbitrary `any` read from the database and externally settable; one non-string value for any of these keys panics the UI goroutine. Convert all five to the comma-ok form to match the neighboring code.

### T4 (medium) — `updateCurrName` with an unknown view teleports to `info`

```go
if i == -1 {
    m.msg = "unknown view: " + view
}
m.updateCurr(i)          // i == -1
// updateCurr: i = (i + lv) % lv  → (-1+3)%3 == 2 → "info"
```

An unknown view name sets an error message and then *switches to the info page* via modulo wraparound. Return early on `i == -1` instead.

### T5 (medium) — dead code left behind by the split

- `views/keymaps.go` keeps the entire `dashKeymap` type/bindings (including `key.WithKeys("doesnotexist")` nav hack) after `dash.go` was deleted in `7d5025e`. Delete it.
- `chatKeymap.agent/model/environ/open` bind `a`/`m`/`e`/`o` but `chatModel.Update` never matches them — the dialogs run on `ctrl+a`/`ctrl+m`/etc. Either wire them or drop them; as-is `FullHelp` advertises bindings that do nothing.
- `dialogs.Settings` and `dialogs.History` are `NewMessageDialog("hello from settings")` placeholders. Fine if tracked as work-in-progress; they ship visibly.

### T6 (low) — `ToolPart.SetContext` lies about itself

"SetContext updates presentation state without replacing the call/response" — but it calls `NewTool(...)` and rebuilds the whole component; the call/response survive only because they're passed back in. Same for `AgentMessage.rebuildParts` allocating fresh `Part`s on every event-set change. Allocation is cheap at terminal scale, but fix the comment or make the update incremental.

### T7 (low) — `ForKey` help special-case and naming leaks

`dialogs.ForKey` embeds the `?`/`ctrl+/` matching inside the `spec.ID == "help"` loop iteration rather than expressing it as bindings. And `agents.go`/`envs.go` borrow `modelsDialogMinWidth`, `modelsDialogMaxWidth`, `modelsDialogTotalChrome`, etc. for generic dialog chrome — rename to `dialog*` before a third dialog joins.

### T8 (low) — component tree loses identity across streams

`rebuildParts` runs whenever an event is appended or mutated, and streaming mutates an event on every delta batch — so each streamed delta rebuilds the affected message's part list and re-renders every part in it (glamour markdown render included). Works, tests pass, but the cost scales with message size × stream rate. Worth watching if long turns show jank.

### Smaller observations

- `messages.UserPromptTextAt`'s row arithmetic duplicates `Session.View`'s gap rules (`+1` gap, `+1` extra after user). Two places must stay in sync; a shared helper or a test pinning the contract would prevent drift. The copy-on-double-click path depends on it.
- `subscribeSession`'s `promptStatuses` map grows per-prompt-id for the life of the subscription; bounded in practice, unbounded in principle.
- `alerts.go` is moved but otherwise unchanged; the `Expire()` test seam survives. Fine.
- Commit hygiene: three commits are `(human)` with messages "human edits", "capture unconfirmed amount of bot work", "visually separate tests from real code". `views/root.go` still carries `// TODO: THIS IS EVIDENT OF BOT SLOP` above `createSession` — reword before merge.
- Test rename to `zzz_*_test.go` sorts them last in-package; works, unusual, don't build more on the convention.

---

## Correctness verification performed

| Check | Result |
| --- | --- |
| `go build ./...` | clean |
| `go vet ./pkg/agent/...` | clean |
| `go test ./pkg/agent/cmd/tui/views/` | **pass** |
| `go test ./pkg/agent/tools/limits/` | **FAIL** — `TestConfigureOverride`, `TestPerInvocationCounters` (see F1–F3) |
| batched-marker fix (368039b) | verified: request-i/result-i pairing preserved in `tool_layout.go`, test migrated |
| enter-to-open (be5a696) | verified: `load` binding `c/enter`, handled in both focused/unfocused branches of `list.go` |
| limits → filesys call sites | `filesys.go:221` calls the no-op stub (F2); `agents/cue.go:172,358,373,384` and `agents/context.go:80` unchanged |

## Part 3: Compliance with `docs/refs/charm`

Checked against `tui-architecture.md`, `bubbletea.md`, `lipgloss.md`, `components.md`, `messages-and-keys.md`, `glamour-and-rendering.md`, and `tui-test-validation.md`.

### Compliant (verified)

- Pointer routing follows the canonical pattern exactly: `OnMouse` + `comp.Hit` → `utils.LayerHitMsg{ID, Mouse, RelX, RelY}`, semantic layer IDs (`"chat.input"`, …), new compositor per frame, layers stacked by `lipgloss.Height` via `StackLayers` — no hardcoded rows anywhere. Cursor surfaced through `View.Cursor` with documented parent-relative offset math.
- Async wiring matches bubbletea.md "external goroutines": `subscribeSession` batches with ticker flush, tags results with revisions, goroutines only `p.Send`; nothing blocking touches the loop directly in those paths.
- Dialog subsystem matches architecture §4 almost verbatim: `Spec{ID, Binding, New}` registry, `Dialog` interface (`Update`/`View`/`SetSize`), `Manager` owning open/close/consume-all/focus-suspend — no per-page key special-casing.
- Capability interfaces discovered by type assertion (`utils.LayerProvider`, `MouseHandler`, `dialogs.Provider`, `helpProvider`) rather than one fat interface, per architecture §3.
- Focus/pointer separation (architecture §6): keys route by focus, pointer by geometry, both unified on layer IDs.

### C1 (high) — glamour renderer constructed per render

`components/messages/text.go TextPart.View` calls `glamour.NewTermRenderer(...)` on **every View invocation**, per text part, per frame. `glamour-and-rendering.md` ("Using it safely inside a TUI", rule 1) explicitly calls this out: "Renderer construction is not free. Creating a TermRenderer per frame is wasteful; cache one per (style, width) pair and invalidate on resize." With the part cache from T1/T6 mostly bypassed during processing (C2), every 300ms tick re-constructs renderers for every visible text part.

### C2 (high) — spinner ticks force full-transcript re-render

`tui-architecture.md` §7: "Re-rendering full history … per update is quadratic-feeling and spinner ticks make it worse" and §9 ❌ "One-shot full-history re-render on every tick"; glamour doc rule 3: "Spinners/status/activity lines should not force re-rendering of stable message content."

The render cache in `session.go` guards re-render with `!ctx.Processing`: during any active prompt, `spinner.TickMsg` → `chat.updateProcessing()` re-renders the entire transcript — every event's every part — three-plus times a second. That's precisely the pattern the references forbid. The fix direction the docs point to: keep the volatile spinner/marker out of the stable rendered block (render markers as a separate overlay line or layer), so ticks only redraw the volatile slice.

### C3 (high) — blocking service calls on the update thread

`tui-architecture.md` §7/§9: "All I/O is `tea.Cmd` … Nothing blocking in Init/Update/View" / ❌ "Blocking service calls on the update thread". Yet:

- `views/root.go createSession` calls `common.SessionCreate` (Dagger environ creation!) synchronously — reached from `chat.go`'s `$chat` handler and the root `n` binding.
- `delSession` → `common.SessionDel` synchronously in `Update`.
- `setState` → `common.SessionStatePut` synchronously per `$agent/$model/$env`.
- `updateCurr("list")` → `m.list.updateSessions()` synchronously.

The code even acknowledges the hazard for one path ("SessionChat blocks … never call it on the UI thread") while leaving these others inline. Every one belongs behind a cmd.

### C4 (medium) — stringly-typed help

`tui-architecture.md` §4 wants help aggregated from `key.Binding` groups ("aggregate ShortHelp/FullHelp groups from root + page + focused component … rather than prose strings"); §9 ❌ "Stringly-typed help instead of key.Binding groups". Pages expose `HelpText() string` hand-written prose, and the keymaps' `FullHelp()` groups are never folded into the help dialog — which is why T5's inert `a/m/e/o` bindings could advertise nothing and T2-style knob mismatches went unnoticed. A `bubbles/help` model fed the existing `ShortHelp`/`FullHelp` data would replace both the prose and the `fullHelpText` concatenation.

### C5 (medium) — pages reach back into shell state

`tui-architecture.md` §3: "Navigation is a message. Pages must never mutate shell state directly (`m.root.setPage(...)` reach-backs are a code smell)."

`chat.go` and `list.go` do exactly the smell: `m.root.updateCurrName("info")`, `m.root.clearSession()`, `m.root.createSession()`, `m.root.chat.refresh()`, and direct writes to `m.root.err/.msg/.currSid/.currAgent/...`. Navigation and session lifecycle should be emitted messages the shell consumes.

### C6 (medium) — root `Update` is a ~200-line god-switch

`tui-architecture.md` §9 ❌ "Root Update as a 200-line god-switch for everything". `Model.Update` switches over ~15 message types inline including dialog/key/nav concerns. The references suggest factoring message handlers (e.g. per-concern methods or a contributed-handler table) so the shell shrinks toward composition.

### C7 (low) — global mutable theme state

`applyConfigTheme`/`applyTheme` mutate package-level styles; `lipgloss.md`'s light/dark guidance builds styles per-model, and `tui-test-validation.md` §6.3 explicitly warns tests must not run in parallel against this state. Works today, blocks the L0/L1 test layers the validation doc prescribes.

### C8 (low) — no page/route registry

Architecture §3 wants `pages map[string]Page` + `navigateMsg`; the shell keeps a three-entry `pageNames` slice with switch dispatch and index arithmetic (the source of T4). Acceptable at three pages, but T4 is what happens when name-based routing lacks a registry boundary.

---

## Required before merge

1. **Resolve F1–F4 as one coherent change** in `pkg/agent/tools/limits` + `pkg/agent/config`: pick real semantics for `MaxTurnOutputBytes`/`MaxReadsPerTurn`/`Guidance`, restore or remove each, reconcile `limits_test.go` to green, and fix the race (F5).
2. Fix **T2** (wrong verbosity knob), **T3** (panic-prone assertions), **T4** (unknown-view teleport) — all small.
3. Add **T1**'s `CurrEnv` to the render signature (one line) before anything else lands on `Deps`.
4. Delete the dead `dashKeymap` and the inert `a/m/e/o` chat bindings (T5).
5. Squash the limits churn (F7) and the `(human)` commits.

Charm-compliance additions:

6. **C1/C2** — cache the glamour renderer per (style, width) and stop re-rendering stable message content on spinner ticks; together these are the difference between the intended cache design and a per-tick full-history re-render.
7. **C3** — move `SessionCreate`/`SessionDel`/`SessionStatePut`/`updateSessions` behind `tea.Cmd`s.
8. **C4** — build the help dialog from `key.Binding` groups instead of prose, which also closes the discoverability holes behind T2/T5.

C5–C8 are architecture debt worth ticketing, not merge blockers.
