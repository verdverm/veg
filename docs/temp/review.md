# Branch review: chat TUI refactor (`1f908e3..2701584`)

Scope: the TUI decomposition in `pkg/agent/cmd/tui/`. Reviewed by reading the changed TUI files, tracing callers outside those packages, and running the affected test packages.

---

## Verdict

The TUI refactor is solid work and ready to merge once the defects below are cleaned up.

---

## TUI refactor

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
| batched-marker fix (368039b) | verified: request-i/result-i pairing preserved in `tool_layout.go`, test migrated |
| enter-to-open (be5a696) | verified: `load` binding `c/enter`, handled in both focused/unfocused branches of `list.go` |

## Compliance with `docs/refs/charm`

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

1. Fix **T2** (wrong verbosity knob), **T3** (panic-prone assertions), **T4** (unknown-view teleport) — all small.
2. Add **T1**'s `CurrEnv` to the render signature (one line) before anything else lands on `Deps`.
3. Delete the dead `dashKeymap` and the inert `a/m/e/o` chat bindings (T5).
4. Clean up the `(human)` commit messages.

Charm-compliance additions:

5. **C1/C2** — cache the glamour renderer per (style, width) and stop re-rendering stable message content on spinner ticks; together these are the difference between the intended cache design and a per-tick full-history re-render.
6. **C3** — move `SessionCreate`/`SessionDel`/`SessionStatePut`/`updateSessions` behind `tea.Cmd`s.
7. **C4** — build the help dialog from `key.Binding` groups instead of prose, which also closes the discoverability holes behind T2/T5.

C5–C8 are architecture debt worth ticketing, not merge blockers.
