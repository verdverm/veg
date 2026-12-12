# Review: chat TUI refactor (1f908e3..HEAD)

Reviewed commits `fead046`..`de35457` (~3.9k insertions / 2.5k deletions across 63 files). The work splits the old monolithic `pkg/agent/cmd/tui` package into `views/` (shell + pages), `components/{alerts,dialogs,messages}` (rendering components), and `utils/`, then converts tool-call rendering into per-tool Bubble Tea components.

Overall: the direction is good — component-per-tool with an explicit message protocol (`CallMsg`/`ResponseMsg`/`ProgressMsg`/`InterruptMsg`) is a real improvement over the big switch in the old `msgs.go`, and the shell/views split makes ownership clearer. However the branch as it stands **does not build green**: tests fail on this checkout, and several of those failures point at real regressions.

---

## Critical

### C1. Test suite fails on HEAD ("passes fmt, lint, test" does not hold here)

```
go test ./pkg/agent/tools/limits/  -> FAIL TestPerInvocationCounters
go test ./pkg/agent/cmd/tui/...    -> FAIL TestFormatToolMessageBatchedStatusPlacement,
                                       FAIL TestToolCallBatchedRequests
```

On `de35457` these fail. Worth resolving before anything else — H2 and C2/C3 below are the root causes.

### C2. `limits`: per-turn output budget silently disabled

`RecordOutput(_ string, size int)` (limits.go:93) dropped the per-invocation accumulation entirely: it now checks only the size of *one* result against `MaxTurnOutputBytes`. Previously the turn counter accumulated every tool result within an invocation, so the budget actually bounded total context growth per turn. Now a sequence of results each under the budget can accumulate to many multiples of it without any check firing — exactly the "context blowout" pattern the guard exists for. Same for `NoteFullRead`: `MaxReadsPerTurn` is now dead config (see C3).

The old mutex-protected state was arguably over-engineered (global map keyed by invocation across concurrent sessions), but this fix removes behavior rather than fixing the global-state problem. A properly scoped per-invocation counter (or state carried on the invocation/context) is the right target.

### C3. `limits`: removed behavior that callers and tests still rely on

- `TestPerInvocationCounters` expects `NoteFullRead` to enforce `MaxReadsPerTurn`; the stubbed function always returns nil. `config.ToolLimits.MaxReadsPerTurn` (default 10) and `pkg/agent/tools/filesys/filesys.go:221` still call `limits.NoteFullRead` expecting enforcement.
- `TestConfigureOverride` expects configured `Guidance` text in error output; `LimitError.Error()` ignores `Get().Guidance` and the commented-out `defaultGuidance` means there is no default either. Either guidance is deliberately gone (then delete the field from config and the tests) or it regressed silently.
- `GuardToolResult` also changed semantics for measurement failure: previously a marshal error passed the result through (`return nil`); now it withholds the result — stricter behavior that may drop good results on transient errors. Intentional? Unmarked.

Together these suggest `limits.go` was simplified without re-checking its contract.

### C4. `limits.Configure` still runs per agent build, mutating global state

`pkg/agent/agents/cue.go:172` calls `limits.Configure(...)` during agent construction, but the new doc comment says "resolves the active limits once during program startup" and the mutex around `limits` was removed. Building two agents with different limits concurrently is a data race on the package-level `limits` var, and building a second agent mutates limits under a running first agent. The comment and the code disagree; pick one.

---

## High

### H1. Interrupt is component-global, not per-entry

Old code applied the interrupted marker only to entries without a settled result (settled entries kept their own status when painting batched markers). Every new component's `marker(e)` checks `c.interrupted` **first**, so once an interrupt lands, even entries with clean settled results render as `!`. A batch where entries 0–2 succeeded and only entry 3 was interrupted now shows all four as interrupted. Fix: `settled` should win over `interrupted` for entries that settled.

### H2. Batched `exec` loses its script bodies

`execComponent.Update`'s `CallMsg` case only stores `entries[0].callBody` when args have a top-level `script`; for batched requests it never reads each request's `script` — `absorbRequests` just grows empty entries. A batched `exec` therefore renders bare `┃exec` lines with no commands. Every other fs component iterates its `requests` and sets per-entry `callBody`. This is exactly why `TestToolCallBatchedRequests` and the batched-status placement test fail: the script is dropped, leaving spinner-only lines (`"⣾  ┃exec"` twice). Fix: populate `callBody` from each request like the other components do.

Related fragility: `ToolObjects(args["requests"])` JSON-marshals arbitrary `any` values (typed struct slices in tests survive the round-trip, but any non-marshalable arg value silently disables batch handling everywhere).

### H3. `StandaloneToolResponse` ignores its `style` parameter and duplicates the compact path

Compact mode returns `FormatToolEntry(style, response.Name, "", "")` directly, bypassing the component — output matches pre-refactor, but the two entry points (`ToolEntry`, `StandaloneToolResponse`) now have different verbosity plumbing: one runs everything through the component, the other hand-rolls the compact case. Pre-refactor standalone applied `PreviewToolOutput` in preview mode; whether the component path replicates that depends on each tool's `Render`, so verify or it silently regresses. Both functions take `style lipgloss.Style` and discard it (`_ = style`) while components hardcode `funcStyle`. Route both entry points through the component and drop or honor the parameter.

### H4. Placeholder dialogs shipped as "working"

`dialogs.Settings` and `dialogs.History` open a box literally rendering `"hello from settings"` / `"hello from history"`. These were placeholders in the old tree too, but the refactor promotes them into a registry with key bindings (ctrl+p, ctrl+t) and help text presenting them as features. Mark them clearly (a visible "not implemented" line, a TODO ID, or exclusion from `DialogSpecs`).

### H5. Esc in chat destroys the session

`chatModel.Update`'s `keymap.back` (esc, input unfocused) does `m.root.clearSession(); m.root.updateCurrName("list")`. Pre-existing behavior carried through the move, but it is destructive-without-confirm on a common keystroke, and the help text says only "esc back / blur input". Not introduced here, but the refactor was a chance to flag it.

---

## Medium

### M1. `userPromptTextAt` separator accounting drifts from `renderMessages`

`renderMessages` inserts separators only *between* components (`i < len(components)-1`), but `userPromptTextAt` adds `+2`/`+1` after *every* component including the last, so rows past the final component scan past its true end. The invariant (`c.lines` length == rendered span, separator rules) is implicit and duplicated between the two functions; computing spans once in `renderMessages` would remove the drift risk. (Pre-existing, untouched by the move.)

### M2. Massive duplication in `components/messages/tool_fs_*.go`

All ten tool components repeat, near-verbatim:
- the identical `Update` skeleton (`CallMsg` → absorbRequests + per-request loop or single; `ResponseMsg` → resultsOf split or single; `ProgressMsg`; `InterruptMsg`),
- the identical `marker(e)` method (~10 copies),
- the identical `Render` loop: ensureEntries(0), body assembly, `entry[0] = marker + " ┃name: " + body[0]`, join + trailing newline.

Components owning their render state doesn't require 10× copy-paste: `toolBase` could own `Marker(e)`, plus generic `HandleCall`/`HandleResponse` driven by two per-tool closures (call-body builder, response-body builder), leaving each tool file ~20 lines. The divergence between copies is already showing: exec/fallback inline the progress-fail heuristic instead of calling `progressMarker`; fs_read previews via joined-string truncation while glob/grep/list re-split; fs_edit skips preview truncation entirely (compact check only); fs_write previews under *thought* verbosity for call bodies, which no other component does. Consolidate onto `toolBase`.

### M3. Duplicated failure/progress heuristics

`toolBase.settle` computes `e.failed`; fine. But the progress-fail substring check (`strings.Contains(lower(s), "fail") || strings.Contains("error")`) exists in `progressMarker` **and** is inlined in `tool_exec.go` and `tool_fallback.go`. Make both use `progressMarker`.

### M4. `views.Model` remains a god object

`views/root.go` grew from ~1100 to 1207 lines while every page model holds a `root *Model` back-pointer in every direction. Session bookkeeping, cost accounting, git/env stats fetching, subscription goroutine spawning, dialog coordination, and view switching all live on one type, with `chatModel` reaching into `m.root.err`, `m.chat.toolProgress`, etc. The declared shell/views/components split is half done: `views` is a bag of files sharing one mutable struct rather than components with interfaces. At minimum, extract cost accounting (costs.go) and env/git stats (gitinfo.go) into their own types embedded by `Model`.

### M5. `updateCurrName` falls through on unknown view

When the name isn't found it sets `m.msg = "unknown view: ..."` and then *still* calls `m.updateCurr(i)` with `i == -1`; `(-1 + 3) % 3` maps to index 2 ("info") silently. Pre-existing; cheap to fix (return early).

### M6. Stream merge only concatenates adjacent same-class text parts

`mergeStreamEvent` appends delta text to the last part only if that part is text with a matching `Thought` flag and no function call/response. Interleaved thought/non-thought deltas, or text after a function-call part, become separate parts that render as repeated thought boxes / info blocks. `component.sign` counts parts and summed text length, so reuse stays correct, but the render will show split blocks. Worth a test once H2 is fixed.

### M7. `refreshSessionStats` rescans all events on every stream batch

Each frame walks the full event list (`WorkDelta` loop, `completedTurns`, and `computeSessionCosts` calls `completedTurns` again). O(n²) over a long stream. The component cache protects rendering, not this scan.

### M8. Dead/commented code carried through the move

- `views/root.go`: commented `// main mainModel` / `// TODO, map this?` and stray `// sess: sess,` fragments in the initializer.
- `views/chat.go`: commented `SetContentLines` block and `// m.viewport.SoftWrap = false`.
- `views/keymaps.go`: `nav: key.NewBinding(key.WithKeys("doesnotexist"))` — either wire real nav keys or delete the binding.
- `messages/tool.go`: `_ = style` twice; the `style` parameter is dead (see H3).
- `limits.go`: the commented-out `defaultGuidance` block (see C3).
- Stale comment in `tool_cache.go`: "each is still constructed by name through newTool" — the function is `New`.

### M9. Help text drift

Chat help lists `ctrl+T cycle thinking...` (capital T; binding is lowercase `ctrl+t` — cosmetic) and both list and chat help advertise `n  new session`, which the chat keymap has no binding for. Help is user-facing documentation; keep it honest.

---

## Low

- `views/stream.go` flush ticker at `time.Second / 120`: name the constant (`streamFlushInterval`) and the intent.
- `utils.Selection.posAt` clamps row with `clampInt(vp.YOffset()+y, 0, len(lines)-1)` — clicks in padding below content anchor a phantom selection on the last line; consider ignoring clicks beyond `TotalLineCount`.
- `renderAgentTurn` prefixes each info line with `fmt.Sprintf("%-5d%s", ce.index, info)` — raw session event indices surfaced to users; intentional debug aid? If so, gate it.
- `Model.View` blanks every layer ID (`headerLayer.ID("")`, `l.ID("")`) while a dialog is open to force hit-testing through the dialog layer. Compositor is rebuilt per View() so this is safe, but it's subtle; a short comment would help.
- `alerts.parseColor` panics on invalid hex at init; constants only, acceptable, but one test asserting the four colors parse would lock it in.
- `initialChatModel` seeds the viewport with a hardcoded welcome string that survives until the first send.
- `readResult` calls `ToolStatus(resp, "")` — an always-empty key lookup carried from the old code; harmless but odd.
- Cache-field naming is inconsistent across the moved files: `gitInfoTextCache`/`turnTextCache` vs `envStatsCache` vs `eventCosts`/`turnCosts`.
- `listModel` sort comparator prints `fmt.Printf("WARN: unknown sort field %q ignored", s)` straight to stdout from inside a render-path sort — should go to the root error slot or be logged once outside the comparator.

---

## Positives worth keeping

- The `Tool` interface contract documented in `tool_component.go` is clean; the `New(name)` factory with fallback is the right shape.
- Component caching with separate `identity()`/`sign()` keys (event membership vs. render inputs) is well-reasoned, and the comments about the settle-transition staleness show real debugging history.
- `softWrapLines` cutting at width instead of dropping unbreakable tokens fixes a real truncation bug and is documented as such.
- Tests moved to `zzz_` names and the shared `testRenderModel` fixture keep coverage honest end-to-end through `Update`.
- `utils.Selection` gained clean normal/block modes with ANSI-aware column mapping — a solid module.

---

## Charm v2 conformance of the new components

Evaluated against `docs/refs/charm/` (AGENTS.md ten rules, components.md "Writing your own components", bubbletea.md Model contract, lipgloss.md layer/compositor facts, glamour-and-rendering.md, messages-and-keys.md, testing.md, tui-architecture.md).

### What they satisfy

- The bare `tea.Model` shape: `Init() Cmd`, `Update(Msg) (Model, Cmd)`, `View() tea.View` signatures all exist.
- Custom message types through `Update` (`CallMsg`/`ResponseMsg`/`ProgressMsg`/`InterruptMsg`) — consistent with "`Msg` is anything."
- Pointer-receiver setters, roughly matching components.md item 1.

That is the full extent of conformance. The refs define components by more than signatures; measured against that, these violate nearly every convention.

### Violations

1. **They are not models — Elm architecture cosplay.** `messages.ToolEntry` (tool.go:12-38) constructs a fresh component, synchronously pumps four messages through `Update`, discards it, and renders once. State never survives a round-trip, no `Cmd` is ever returned or folded, and nothing is retained across frames. It is a templating helper wearing a `tea.Model`. The component contract in components.md/bubbletea.md assumes a parent `Update` forwards to a child `Update` and folds the child's `Cmd`s (`child, cmd := m.viewport.Update(msg); m.viewport = child`) — none of that happens; `ToolEntry` calls `c.Update(msg)` from inside a render function on the UI goroutine.

2. **Wrong `View` level.** components.md item 4: "`View() string` (component-level) or `View() tea.View` (page-level). Components embedded in larger views usually render strings that the parent composes." Every tool component is an embedded, string-composed sub-view but carries the page-level signature; the real API is the non-interface `Render() string`, with `View()` existing only to satisfy `tea.Model`. Per the ref these should be component-level string renderers, not fake models.

3. **Global mutable style state.** Convention 5 requires `DefaultStyles(isDark)` + `SetStyles`; the messages package instead hardcodes fixed ansi-256 colors in package-level `var` blocks (`funcStyle`/`failureStyle`/`toolInfoStyle` in styles.go, border colors "2"/"3"/"4" in history.go) with no theming seam and no light/dark adaptation. testing.md lists "No global mutable style/theme state" and AGENTS.md flags it as a parallel-test hazard; `views/root.go`'s `applyConfigTheme`/`applyTheme` mutate the same globals.

4. **No constructor/options discipline.** Convention 1: `New(opts ...Option)` plus `SetWidth`/`SetHeight`, sizes read via methods. Here `New(name string)` is a factory switch over tool names; there's `SetWidth` but no height or `Width()`; verbosity/spinner/fallback-spinner are ad-hoc domain setters that make `toolBase` neither a Bubbles-style component nor a clean value type.

5. **Root reach-backs — the named anti-pattern.** tui-architecture.md §3: "Pages must never mutate shell state directly (`m.root.setPage(...)` reach-backs are a code smell)." `chatModel` calls `m.root.clearSession()`, `m.root.updateCurrName("list")`, `m.root.setState(...)`, writes `m.root.err`/`m.root.msg`/`m.root.asession`, and `root.go` reads `m.chat.toolProgress` and `m.chat.textarea.Focused()` directly. Navigation is not a message anywhere in the app. The refactor kept the god-object and added back-pointers in both directions.

6. **Rendering violates glamour-and-rendering.md.** Rule 1: "Creating a `TermRenderer` per frame is wasteful; cache one per (style, width) pair." `renderAgentTurn` (history.go) builds a `glamour.NewTermRenderer` on *every component re-render*. Rule 3 (volatile vs stable content): the component-signature bypass partially saves settled text, but agent turns mid-processing re-render entirely each tick.

7. **Mouse mode under-reports for the implemented gestures.** messages-and-keys.md/lipgloss.md: `CellMotion` gives wheel + clicks; `AllMotion` adds hover/**drag**. chat.go implements drag-selection (`sel.Drag` on `MouseMotionMsg`) while root.go pins `view.MouseMode = tea.MouseModeCellMotion` and claims in a comment that everything coexists. Under CellMotion the terminal does not emit motion-with-button events the way AllMotion does — either the drag path is dead in practice or it depends on terminal-specific behavior; needs verification, and the comment asserts what the mode does not promise.

8. **Layer ID blanking exploits a documented quirk without documenting the reliance.** lipgloss.md: "Layers with empty IDs are ignored" by `Hit`. root.go blanks every layer ID while a dialog is open to force hit-through. That works, but it means *no* layer is hittable, and the ordering between the blanking block and the later `comp.GetLayer(chatLayerInput)` cursor lookup is load-bearing and undocumented.

9. **No keymaps/help integration.** Convention 2/4: components carry a `key.Binding` KeyMap implementing `ShortHelp`/`FullHelp`. The tool components have no keymaps (they receive none) and the pages hand-roll prose help strings in `HelpText()` — tui-architecture.md §9 flags "Stringly-typed help instead of `key.Binding` groups" as an anti-pattern; the chat/list/info keymap structs implement `help.KeyMap` but their bindings are then concatenated manually rather than fed to `help.Model`.

10. **Tests don't use the recommended seams.** testing.md/tui-test-validation.md prescribe `View().Content` goldens after `ansi.Strip` + `WindowSizeMsg`, headless runs with `WithInput(nil)`/`WithColorProfile`, and service interfaces so constructors do no I/O. The zzz_ tests are reasonable pure-model direct-`Update` tests (layer 1), but there are no content goldens, no headless program tests, and constructors still touch runtimes — `InitialModel` requires non-nil `R`/`AR` for most paths and `initialSessionsModel` performs I/O, exactly the constructor-I/O problem the doc calls out as blocking fixture construction.

### Net

The `Tool`/`Dialog` interfaces are decent *application* contracts (factory + capability assertion, per tui-architecture.md §4), and the dialogs package (`Update`/`View`/`SetSize` + registry specs) matches the doc's `DialogSpec` sketch well. But the messages package's "components" are not Charm components at all — they are stateless render helpers routed through a fake model lifecycle — and the shell/page layer keeps the reach-back god-object the architecture doc explicitly warns against. If the goal was true components, the fix is: make tools plain renderers (string in, data/messages in; construct-and-dispose is fine but stop calling it a Model), give pages message-based navigation, and move theme state off package globals.

---

## Suggested triage order

1. Restore green tests: fix batched-exec `callBody` population (H2), decide the limits contract (C2/C3), align `limits_test.go`, restore or delete `Guidance`.
2. Per-entry interrupt markers (H1) and dedupe `marker`/`Render` into `toolBase` (M2/M3).
3. Resolve `limits.Configure` concurrency (C4): re-lock, or actually configure once at startup and stop calling it from `cue.go`.
4. Decide on placeholder dialogs (H4) and the esc-clears-session flow (H5) before more polish.
