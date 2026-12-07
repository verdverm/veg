# Branch review: `tui-refactor-b-1`

## Scope and verdict

Reviewed `main...HEAD` at commit `37bc832` (`test(tui): content goldens and headless programs (plan layers 2-3)`), the new `pkg/tui` implementation and tests, and the related architecture and Charm documents:

- `docs/working/tui-cmd-and-refactor-plan-1-tracerbullet.md`
- `docs/working/tui-cmd-and-refactor-report-b.md`
- `docs/working/tui-cmd-and-refactor-report-c.md`
- `docs/working/charm-v2-report.md`
- `docs/working/charm-v2-layout-migration-plan.md`
- `docs/working/charm-v2-missed-changes.md`
- Pinned Bubble Tea, Bubbles, and Lip Gloss sources under `.extern/charm/`

The branch is a strong architectural start and follows the recommended shell/core/components/modules split closely. It makes particularly good use of Charm v2's declarative views, compositor, hit testing, commands, and component sizing APIs.

It is **not yet a complete or fully validated tracer bullet**. Several tests pass because they do not execute the same command behavior as Bubble Tea, one concrete dialog flow is broken, modal input isolation is incomplete, and theme changes do not propagate to retained pages. These should be fixed before beginning report C phase 2.

Approximate assessment:

- **Architectural adherence: 8.5/10**
- **Charm v2 implementation practices: 7.5/10**
- **Test/acceptance completeness: 5/10**
- **Overall readiness to finish the tracer bullet: 6.5/10**

The plan's status section is unusually candid and already identifies the largest test problem. That documentation is accurate; the issue is that the branch nevertheless presents steps 1-10 and most acceptance claims as reached while important evidence remains invalid.

## Findings, ordered by severity

### 1. High: the direct-model test drivers do not implement Bubble Tea v2 command semantics

Locations:

- `pkg/tui/golden_test.go:59-81`
- `pkg/tui/golden_test.go:92`
- `pkg/tui/shell/app_test.go:240-250`
- `pkg/tui/testdata/agent_sessions_*.golden`
- `pkg/tui/testdata/agent_chat_*.golden`
- `pkg/tui/testdata/agent_info_*.golden`

The golden helper recognizes batches using:

```go
if batch, ok := out.([]tea.Msg); ok {
    // ...
}
```

Bubble Tea v2 does not return `[]tea.Msg` from `tea.Batch`. It returns the exported `tea.BatchMsg`, whose underlying type is `[]tea.Cmd`. `tea.Sequence` returns the unexported `sequenceMsg`, also based on `[]tea.Cmd`. This is confirmed in `.extern/charm/bubbletea/commands.go:12-46` and command execution in `.extern/charm/bubbletea/tea.go:991-1053`.

The shell test driver is weaker still: it sends the returned `tea.BatchMsg` or `sequenceMsg` directly to `App.Update`, where it matches no command-related case and is forwarded to the page as an ordinary message. Neither driver expands command slices.

Consequences:

- `App.Init()` does not actually initialize async pages in golden tests.
- Sessions goldens contain an empty table and “no sessions”.
- Chat goldens contain “no transcript loaded for mock-1”.
- Info goldens cannot be trusted to exercise loaded detail content.
- Navigation tests do not reliably execute nested `Sequence(show, relayout)` behavior.
- The pure-model size tests can pass without proving that a real async page populated and laid itself out.
- Test failures are silent rather than reported as unsupported command messages.

This is not merely a missing edge case. It undermines the central evidence for steps 1, 2, 6, 7, and 9 and for the “content goldens for every page” acceptance target.

Recommended correction:

1. Introduce one shared test command driver rather than maintaining two subtly different copies.
2. Handle `tea.BatchMsg` explicitly.
3. Handle sequence command slices deliberately, documenting that reflection over the unexported type is a test-only compatibility mechanism. Alternatively, avoid requiring tests to introspect private messages by driving these workflows through the real headless program.
4. Fail on command recursion exhaustion and unexpected internal command-container messages instead of silently returning.
5. Preserve `tea.Sequence` ordering. A batch driver may execute synchronously for determinism, but must not claim to test batch concurrency.
6. Regenerate all goldens and review their diffs manually.
7. Assert meaningful fixture content in addition to comparing goldens, so an empty page cannot become the expected baseline unnoticed.

The plan's §9 “OPEN BLOCKER” correctly describes this problem. It should remain a merge blocker for any claim that the tracer bullet is complete.

### 2. High: choosing an item from a contributed list dialog neither applies the selection nor closes the dialog

Locations:

- `pkg/tui/components/dialogs/list_spec.go:14-31`
- `pkg/tui/components/dialogs/list.go:78-88`
- `pkg/tui/modules/agent/agent.go:69-90`
- `pkg/tui/shell/app.go:235-236`

`ListSpec`'s `choose` callback returns a `tea.Cmd`, but `NewList` requires a callback returning `tea.Msg`. The adapter therefore returns the command itself as a message:

```go
return NewList(title, items(), func(item string) tea.Msg {
    // ...
    return choose(item)
}, t)
```

A `tea.Cmd` is a function value. Bubble Tea does not automatically execute a function value delivered as an ordinary message. The shell's fallback sends it to both dialog and page, neither of which handles it. As a result, pressing Enter in the agents/models/environments dialogs produces no selection and no close message.

The palette avoids this problem by returning `tea.Sequence(cmd.Run, core.CloseDialog())` directly from its `Update`. List dialogs need the same shape: execute the chosen command and close through returned commands, or emit a typed selection message handled synchronously by the owner and followed by close.

This path needs an integration test using the real agent module, not a fake dialog whose callback already returns a navigation message. Open each picker, choose an item, assert dialog closure, and assert that the module's selected state/status changes.

### 3. High: non-key messages bypass modal isolation and are delivered to both dialog and page

Locations:

- `pkg/tui/shell/app.go:233-236`
- `pkg/tui/core/dialog.go:85-95`

The fallback is:

```go
return a, tea.Sequence(a.dialogs.Update(msg), a.forward(msg))
```

An open dialog only causes keys and hit messages to take special paths. Every other message goes to the dialog and then the page. `DialogManager.Update` suppresses only mouse-related messages.

This creates several problems:

- `tea.PasteMsg` can reach a background page while a modal dialog is open, contrary to the explicit paste requirement in `charm-v2-layout-migration-plan.md` §6 and `charm-v2-missed-changes.md` §2.
- A dialog and page can both react to the same component command result.
- Cursor blink messages continue to drive the background textarea while a dialog owns the cursor.
- Future asynchronous module messages can mutate hidden page state without an explicit routing policy.

A modal should consume user-originated input, including paste, rather than broadcasting it. Non-input messages need an intentional policy too: route by typed owner/message where possible, and do not blindly send every command result to two models.

Add tests for focused paste, blurred paste, modal paste, cursor blink while modal, and ordinary async page loads. These tests should establish which messages remain eligible for background delivery instead of leaving that implicit.

### 4. High: light/dark changes update the shell theme but not retained page instances or open dialogs

Locations:

- `pkg/tui/shell/app.go:160-164`
- `pkg/tui/shell/app.go:92`
- `pkg/tui/core/page.go:21-24`
- Page constructors under `pkg/tui/modules/`

On `tea.BackgroundColorMsg`, the shell assigns a new `a.theme`. Pages, however, receive a copied `core.Theme` at factory construction and store it. The router's `PageCtx` is also constructed once. Retained pages therefore keep rendering with the startup theme, and an already-open dialog retains its old theme.

The current test only inspects `app.theme.IsDark()` and calls `View`; it does not inspect a real page's rendered output. Thus it passes while user-visible page styling remains stale.

Choose an explicit propagation mechanism, for example a small optional theme-update capability applied to pages/dialogs, or immutable rendering context supplied at render time. Avoid mutable global styles. Test a real page, retained page, status contribution, palette, and dialog through dark → light → dark transitions.

### 5. Medium: module selection state is mutated inside an asynchronous command rather than `Update`

Location: `pkg/tui/modules/agent/agent.go:69-90`

The agent/model/environment callbacks directly assign `st.selected.*` from the function executed as a `tea.Cmd`. Commands run outside the ordered model update loop. This is contrary to the Elm discipline the plan otherwise follows and will become a race risk when real services, overlapping commands, or tests exercise these callbacks.

Return a typed selection message containing the selection kind/value. Handle it in the agent page/module update path, mutate state there, and emit `core.SetStatus` as a command. The current race suite is green partly because it never exercises this selection flow.

The same principle matters for `MockStore`: the tracer bullet's commands call its mutable methods without synchronization. That is acceptable only while command execution is tightly controlled; a real adapter must define concurrency/cancellation semantics before overlapping loads and deletes are introduced.

### 6. Medium: `View` is not fully side-effect free despite that being a stated invariant

Locations:

- `pkg/tui/core/dialog.go:98-114`
- `pkg/tui/shell/app.go:488-502`

`DialogManager.Layer`, called by `App.View`, invokes `active.SetSize`, asks the dialog to render, and writes `overlayX/overlayY` into the manager. Dialog `SetSize` implementations also resize viewports and rebuild content.

This is less dangerous than the repaired cursor aliasing, but it still means rendering mutates model state. It can produce first-frame sizing differences, makes repeated renders semantically significant, and conflicts with the code's “View must stay pure” rationale.

Move dialog size forwarding into `Update` on window-size/dialog-open transitions and treat frame assembly as read-only composition. Cursor geometry may be derived from local immutable values or returned frame geometry, rather than persisted by rendering. Add a test that calls `View` repeatedly and between unrelated messages and verifies identical content/cursor and no model-state changes.

### 7. Medium: palette and list scrolling do not ensure the selection remains visible

Locations:

- `pkg/tui/components/palette/palette.go:214-242`
- `pkg/tui/components/dialogs/list.go:114-132`

The palette renders only indexes `[0, visible)`, regardless of `m.cursor`. Moving below the initial visible range updates the selected index but the selected row is not rendered. There is no scrolling offset or `EnsureVisible` call.

The generic list puts all items into a viewport but never adjusts the viewport offset when `current` moves beyond its height. Its `MaxHeight` rendering also clips content before the viewport can meaningfully scroll through it.

Add direct component tests with more commands/items than fit, repeated down/up movement, resize from short to tall, empty results, and selection acceptance after scrolling. These packages currently report `[no test files]`.

### 8. Medium: sessions mouse selection does not account for the table header and borders

Location: `pkg/tui/modules/agent/sessions.go:216-228`

The click handler assigns:

```go
p.cursor = min(p.maxCursor(), p.viewport.YOffset()+relY)
```

But `lipgloss/table` renders top/header/separator rows before the first data row. Clicking the header selects the first session, and data-row clicks are offset. This contradicts the goal that borders and offsets be handled correctly by the layer system: compositor-relative coordinates are correct, but the component still needs its own content-row mapping.

Test clicks on top border, header, separator, each data row, below the data, and with a nonzero viewport offset. Derive the first data row from the table rendering contract rather than assuming layer row zero is data row zero.

### 9. Medium: cursor handling works at the shell-contract level, but real-component coverage is absent

Locations:

- `pkg/tui/shell/app.go:543-563`
- `pkg/tui/components/palette/palette.go:263-265`
- `pkg/tui/modules/agent/chat.go:195-202`

The shell's design is good: pages/dialogs declare cursors, the shell adds recorded absolute layer offsets, and cursor values are copied before offsetting. The repaired accumulation bug was important.

However, current tests use fake cursors rather than real `textinput`/`textarea` components. Both Bubbles components default to virtual cursors; their `Cursor()` methods return nil unless virtual cursor mode is disabled and the component is focused. Therefore returning those cursors today does not itself create a hardware cursor, and the virtual cursor remains embedded in content. That is a valid Charm approach, but it should be explicitly recorded and tested.

If real hardware cursors are enabled later, the current adapters must also add dialog heading/border/padding offsets; adding only the outer layer position will be wrong. Do not classify that conditional future issue as a current default-config failure.

Recommended tests:

- Verify the current virtual-cursor decision in focused and blurred chat/palette states.
- If switching to hardware cursors, test exact positions with Unicode, wrapped input, scrolling, borders, padding, dialog centering, and repeated `View` calls.
- Ensure dialog cursor precedence does not leave a background virtual cursor visibly active.

### 10. Medium: the async/background-work proof is unimplemented

Locations:

- `pkg/tui/core/mock.go`
- `pkg/tui/app.go`
- `docs/working/tui-cmd-and-refactor-plan-1-tracerbullet.md` §3.7, §6, and §9

`MockEventSource` is unused. No page subscribes, receives revision-tagged events, drops stale revisions, or shuts down a producer through application lifecycle handling. The plan's status explicitly calls this file dead code.

Therefore the following goals are not demonstrated:

- background events arrive through the real program;
- stale revisions are ignored;
- producers stop cleanly;
- race tests exercise async behavior;
- navigation does not incorrectly terminate background observation.

Prefer a module-owned command/subscription with explicit cancellation over adding `*tea.Program` or a sender reach-back. Keep lifecycle independent of the visible page, as report C requires. Remove the unused implementation if the tracer bullet deliberately defers this proof; do not count its existence as coverage.

## Architecture and plan adherence

### What is implemented particularly well

#### Minimal page contract and optional capabilities

`pkg/tui/core/page.go` follows report C rather than report B's earlier fat-interface idea. `Page` contains only `tea.Model`, `Route`, and `Title`; layers, mouse, keys, help, commands, cursor, and focus are opt-in capabilities. This is a strong fit for composable Charm applications and avoids forcing simple pages to implement irrelevant behavior.

#### Correct shell ownership of terminal declarations

`pkg/tui/shell/app.go` is the single composition point for `tea.View` fields: `AltScreen`, `MouseMode`, `WindowTitle`, `OnMouse`, and `Cursor`. Child pages contribute content/declarations rather than independently controlling the terminal. This is exactly the important v2 architectural shift described in report B §1.2.

#### Measured layout and idiomatic hit testing

The frame uses one compositor, semantic layer IDs, measured stacking, absolute hit bounds, and layer-relative mouse coordinates. Raw mouse messages are swallowed to avoid double delivery. This is closely aligned with upstream's clickable example and the layout migration plan.

The decision to record known offsets instead of relying on parent-relative `GetLayer` coordinates is technically sound and directly addresses report C §2.6.

#### Typed navigation and retained parameterized pages

Navigation is a message, not a root switch or page reaching into shell state. Router retention keys include route parameters, preventing drafts from leaking between sessions. Back/forward branch truncation and empty-history handling have dedicated fixes and tests. Unknown routes become recoverable pages.

#### Module boundaries and import direction

The core/components/modules/shell/composition-root split is cleaner than the original directory sketch and resolves the shell/core cycle. `deps_test.go` checks transitive dependencies, not only direct imports, and also prevents cross-module imports. The composition root is the only place that knows all module constructors.

#### Editor-aware keys and dialog lifecycle

The shell distinguishes editor-safe globals from editor-owned keys, reserves Escape/Ctrl+C in dialogs, supports same-key close, and suspends/restores page focus. The pure-model tests cover many important conflict cases. This is a significant improvement over blindly matching globals before a focused textarea.

#### Appropriate use of commands and sequence

Page loading is initiated by `Init` commands rather than constructor I/O, and ordered operations use `tea.Sequence`. This is the right Charm model. The problems are in command result routing and test execution, not the basic decision to use commands.

#### Immutable theme values

Using a `Theme` value with `lipgloss.LightDark` eliminates package-global style mutation and is the correct foundation. The remaining defect is propagation to existing consumers, not the theme representation.

#### Scope preservation

No files under `pkg/agent` changed in `main...HEAD`, so the existing agent TUI was left untouched as required. The new TUI remains mock-only and does not prematurely pull in agent runtime, CUE, Dagger, ADK, or database behavior.

### Deliberate divergences that are reasonable

- A separate `shell` package is a justified response to the import cycle.
- A single active dialog is sufficient for this phase; a stack is not required yet.
- The local golden helper avoids an additional dependency and provides the necessary normalization/update behavior.
- Native headless program options are preferable to the incompatible v2 `teatest` version described in the docs.
- Page-area sizing is forwarded to pages, fixing a real layout defect and establishing a useful contract.

### Acceptance criteria status

| Plan target | Assessment |
| --- | --- |
| `veg tui` opens home with mock content | Implemented structurally; build-only CLI validation was not run in this review |
| Initial and deep routes, unknown route | Implemented and tested |
| Palette and local navigation, back/forward | Implemented; direct tests need correct command semantics |
| Aggregated help | Implemented; real dialog content/visual coverage missing |
| Dialog open/consume/close/toggle/focus | Key lifecycle covered; picker selection and paste isolation broken |
| Four test layers | Layers 1-3 present; layer 4 deliberately omitted |
| Content goldens at three widths | Files exist, but async fixture states are invalid/stale |
| Race and repeated tests clean | Commands run clean; meaningful async/selection paths are not exercised |
| Domain-free core/components | Strongly implemented and lint-enforced |
| Existing agent TUI untouched | Confirmed from branch diff |
| Async mock/revision proof | Not implemented |
| Light/dark re-render | Shell-only; retained page/dialog propagation missing |
| Cursor convention | Shell convention strong; real component behavior under-specified |

## Test review

### Validation run during this review

```sh
go test ./pkg/tui/...
go test -race ./pkg/tui/...
go test -count=20 ./pkg/tui/...
go vet ./pkg/tui/...
git diff --check main...HEAD
```

All completed successfully. `go install ./cmd/veg` and `veg version` were not run because this was a review rather than routine build validation.

These green commands should not be interpreted as acceptance. They coexist with invalid goldens and an untested concrete picker flow.

### Highest-value missing tests

1. Shared command-driver tests for batch, nested sequence, ordering, nil commands, and recursion limits.
2. Loaded fixture assertions before golden comparison.
3. Real agent dialog selection → module state → status → close.
4. Modal paste and non-key message ownership.
5. Real theme propagation through retained pages and open dialogs.
6. Palette/list selection visibility beyond one viewport.
7. Sessions table mouse row mapping.
8. Real component virtual/hardware cursor behavior.
9. Async event revision, shutdown, and race behavior.
10. Dialog content goldens and narrow/short-window behavior.
11. Repeated `View` purity checks.
12. A true end-to-end palette accept test through the headless program, not only filtering and direct navigation messages.

### Harness/documentation mismatches

- The plan specifies `WithoutSignalHandler`; `runProgram` deliberately retains the default handler. Either choice can work, but implementation and documentation should agree.
- The plan says to fix `TERM`; the harness fixes color profile and window size but not `TERM`.
- The headless comments emphasize final-model assertions, but output-based assertions can be affected by renderer coalescing/repaints. Prefer final model/content where possible and reserve terminal output for renderer-specific assertions.
- Terminal-byte goldens were deliberately skipped. That is a defensible scope choice, but it means “all four layers present” is not satisfied. Record it as an accepted scope change rather than a completed requirement.

## Recommended order before phase 2

1. Fix and share the command test driver; fail loudly on unsupported internal command messages.
2. Regenerate/review goldens and add non-empty fixture assertions.
3. Fix list selection commands and add real agent-module integration tests.
4. Define modal/non-key routing, including paste, and move selection mutation into `Update`.
5. Propagate theme changes to retained pages/dialogs and test actual rendering.
6. Remove render-time dialog sizing/mutation where practical.
7. Fix palette/list visibility and sessions mouse row mapping.
8. Specify virtual versus hardware cursor behavior and test the real components.
9. Either implement the async revision/lifecycle proof or explicitly defer it and remove dead mock code.
10. Update the plan's status/acceptance checklist to distinguish implemented, validated, deliberately deferred, and blocked items.

Only then should report C phase 2 begin. The service seam and shell design are worth preserving; these fixes do not require an architectural rewrite.
