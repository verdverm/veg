# Charm v2 Implementation Plan

## Purpose and starting point

Upgrade the existing Charm v1 TUI to the verified v2 stack, then implement the
`ctrl+p` menu-dialog and `ctrl+t` session-history side quests.

This plan covers direct edits to the current repository. Do not run or extend the
archived repository porting pipeline under `port/00-initial/`.

Read `docs/working/charm-v2-report.md` first for the technical findings. The
repository baseline for that report and this plan is `e4758a6` (2026-11-28).
The TUI still uses Charm v1 directly, and neither side quest is implemented.

Target versions:

| Module | Version |
|---|---|
| `charm.land/bubbletea/v2` | v2.2.0 |
| `charm.land/bubbles/v2` | v2.2.2 |
| `charm.land/lipgloss/v2` | v2.1.1 |
| `charm.land/glamour/v2` | v2.0.1 |
| `charm.land/huh/v2` | v2.0.3, only when a functional form/menu is added |

Glamour v2.2.0 does not exist. Do not use that version.

## Goals

- Upgrade the current views without changing agent, session, environment, or ADK
  behavior.
- Preserve the session and redraw fixes from `d3d327d`.
- Preserve light/dark styling through Bubble Tea's background-color query.
- Add a reusable, chat-scoped modal-dialog mechanism.
- Make `ctrl+p` open a centered dialog containing `hello from menu`.
- Make `ctrl+t` open a navigable tree of the current session's events, grouped by
  invocation, and allow an event to be selected and revealed in chat.
- Keep the implementation small. Do not build the eventual general menu system
  before its commands and actions are defined.

## Non-goals

- Rewriting the TUI or changing its existing list/chat/info navigation model.
- Upgrading ADK, Dagger, or unrelated dependencies.
- Adding mouse support, vim input, or a general command-palette framework.
- Changing session storage or event schemas.
- Adding Huh solely to display the initial static `ctrl+p` placeholder.

## Behavior that must not regress

The following current behavior is part of the upgrade contract:

- `Model.SetProgram` connects the running program in both command entrypoints.
- Agent-event goroutines call `Program.Send(redrawMsg{})`; they do not mutate UI
  models directly.
- `chatModel` handles `redrawMsg` on the UI thread, reloads the current session,
  updates messages/status, and surfaces asynchronous errors.
- The root forwards otherwise-unhandled messages to the active view and keeps
  the periodic redraw command alive.
- New-session creation defaults to a working-directory environment, passes the
  title, and reports errors.
- `$agent`, `$model`, `$env`, and `$preset` persist settings as session state
  deltas; `setSession` restores only values present in session state.

## Phase 1: Update the existing TUI to Charm v2

### Step 1: Upgrade dependencies and imports

Complete upgrade steps 1 through 3 as one buildable change. The package is
expected to be temporarily uncompilable between import and API edits.

- [ ] Update `go.mod` and `go.sum` to the four core target versions above. Keep
  Bubble Tea, Bubbles, and Lip Gloss on the reviewed versions together.
- [ ] Do not add Huh yet. It remains unnecessary for the static first menu
  dialog.
- [ ] Rewrite Charm imports only in:
  - `pkg/agent/cmd/tui/`
  - `pkg/agent/cmd/main.go`
  - `pkg/agent/cmd/chat.go`
- [ ] Change Glamour imports in `pkg/agent/cmd/tui/chat.go` and `msgs.go` to
  `charm.land/glamour/v2`.
- [ ] Leave support-library paths such as `github.com/charmbracelet/x/ansi`
  unchanged.
- [ ] Do not remove the existing local `google.golang.org/adk/v2 => ./.extern/adk`
  replacement or alter unrelated replacements.

Expected direct imports:

```go
tea "charm.land/bubbletea/v2"
"charm.land/bubbles/v2/help"
"charm.land/bubbles/v2/key"
"charm.land/bubbles/v2/table"
"charm.land/bubbles/v2/textarea"
"charm.land/bubbles/v2/textinput"
"charm.land/bubbles/v2/viewport"
"charm.land/lipgloss/v2"
"charm.land/glamour/v2"
```

### Step 2: Convert Bubble Tea and Bubbles APIs

#### View interface and program setup

- [ ] Change `View() string` to `View() tea.View` in:
  - `pkg/agent/cmd/tui/root.go`
  - `pkg/agent/cmd/tui/chat.go`
  - `pkg/agent/cmd/tui/list.go`
  - `pkg/agent/cmd/tui/dash.go`
  - `pkg/agent/cmd/tui/info.go`
- [ ] Wrap final string content with `tea.NewView(content)`.
- [ ] In `root.Model.View`, compose the current child through
  `m.curr.View().Content` rather than treating the result as a string.
- [ ] Set `AltScreen = true` on the root view.
- [ ] Remove `tea.WithAltScreen()` from both `tea.NewProgram` calls in
  `pkg/agent/cmd/main.go` and `pkg/agent/cmd/chat.go`.
- [ ] Keep `SetProgram`, `p.Run()`, and `Program.Send` intact.

Bubble component methods such as `viewport.Model.View()`,
`textarea.Model.View()`, `table.Model.View()`, Bubbles tree `Model.View()`, and
Huh `Form.View()` still return strings. Only veg models implementing Bubble
Tea's top-level `tea.Model` interface need the `tea.View` return type.

#### Key messages

- [ ] Replace ordinary `case tea.KeyMsg:` branches with
  `case tea.KeyPressMsg:` in `root.go`, `chat.go`, `list.go`, `dash.go`, and
  `info.go`.
- [ ] Keep the existing `msg.String()` and `key.Matches` approach.
- [ ] Use `Code`, `Text`, and `Mod` for any new direct key-field access. Do not
  introduce v1 `Type`, `Runes`, or `Alt` access.

#### Viewports and component sizing

- [ ] Replace `viewport.New(width, height)` in `chat.go`, `dash.go`, and
  `info.go` with option-based construction:

  ```go
  viewport.New(viewport.WithWidth(width), viewport.WithHeight(height))
  ```

- [ ] Replace direct viewport `Width` and `Height` assignments with `SetWidth`
  and `SetHeight` in `chat.go`, `dash.go`, and `info.go`.
- [ ] Replace viewport width/height reads with `Width()` and `Height()` in
  rendering, Glamour wrapping, and content-width calculations.
- [ ] Leave the root model's own lowercase `width` and `height` fields alone.
- [ ] Keep the existing table `SetWidth` and `SetHeight` calls in `list.go`;
  those methods already exist in v1 and remain in v2.

#### Textarea

- [ ] Replace `ta.FocusedStyle.CursorLine` in `initialChatModel` with
  `ta.Styles.Focused.CursorLine`.
- [ ] Apply `textarea.DefaultStyles(isDark)` before reapplying veg-specific
  overrides such as the empty cursor-line style.
- [ ] Continue using veg's explicit bindings in `keymaps.go`. Current code does
  not derive from `textarea.DefaultKeyMap` or `textinput.DefaultKeyMap`, so no
  mechanical default-keymap change is required there.

#### Glamour

- [ ] Keep `NewTermRenderer`, `WithStylePath("dark")`, and `WithWordWrap`; these
  APIs are still present in Glamour v2.0.1.
- [ ] Do not add color-profile handling. Bubble Tea v2 handles terminal color
  downsampling for the rendered view.

### Step 3: Make light/dark state explicit

Use `pkg/agent/cmd/tui/styles.go`, currently only a package declaration, for
shared theme types/helpers rather than adding another parallel style file.

- [ ] Add an `isDark` field to the root model, initialized to `true` to preserve
  the current dark-first appearance before terminal detection completes.
- [ ] Include `tea.RequestBackgroundColor` in root initialization alongside the
  existing tick command, for example
  `tea.Batch(m.runTick(), tea.RequestBackgroundColor)`.
- [ ] Handle `tea.BackgroundColorMsg` in root `Update`, store `msg.IsDark()`, and
  reapply shared/component styles.
- [ ] Apply `help.DefaultStyles(isDark)` to the root help model.
- [ ] Replace the package-level `lipgloss.AdaptiveColor` values in `info.go`
  with explicit colors selected through `lipgloss.LightDark(isDark)` or an
  equivalent shared theme helper.
- [ ] Rebuild `activeTabStyle`, `inactiveTabStyle`, and `windowStyle` from the
  selected colors instead of capturing adaptive colors during package init.
  Both `info.go` and `dash.go` consume these styles.
- [ ] Keep Glamour's explicitly selected dark Markdown style unchanged unless a
  separate Markdown theme decision is requested.
- [ ] Do not use `lipgloss/v2/compat` for the main implementation. Background
  detection belongs in Bubble Tea's event loop.

While touching `root.go`, correct the stale tick comment that says the agent
goroutine mutates the model directly. Current code sends `redrawMsg` instead.

### Step 4: Validate the upgraded baseline before dialogs

Routine repository validation allowed by `AGENTS.md`:

```sh
go install ./cmd/veg
veg version
```

Also run `gofmt` on every changed Go file.

Source checks:

- [ ] No direct Charm v1 imports remain in the TUI or its two command
  entrypoints.
- [ ] No `View() string` remains on a veg model assigned to `tea.Model`.
- [ ] No `tea.WithAltScreen`, ordinary `tea.KeyMsg` type switch, direct viewport
  dimension field, or `FocusedStyle` usage remains.
- [ ] `Program.Send`, UI-thread session reloads, state-delta persistence, and
  session creation code remain intact.

Request explicit authorization before running `go test` or other `veg`
commands, as required by `AGENTS.md`. With authorization, run focused TUI tests
and manually check both entrypoints:

- session list, sorting, session creation, and deletion;
- loading a session into chat and info;
- sending a message and receiving streamed events without resize input;
- `$agent`, `$model`, `$env`, `$preset`, and `$chat` behavior after reload;
- resizing and small-terminal behavior;
- alternate-screen entry/exit and clean quit;
- light/dark terminal rendering and Markdown output.

Do not start dialog implementation until this baseline builds and the manual
smoke path works.

## Phase 2: Add new dialog functionality

### Step 1: Add shared chat-dialog infrastructure

Suggested new files:

| File | Responsibility |
|---|---|
| `pkg/agent/cmd/tui/dialog.go` | Small dialog interface/lifecycle, size calculations, and layer composition |
| `pkg/agent/cmd/tui/menu_dialog.go` | Initial static `ctrl+p` dialog |
| `pkg/agent/cmd/tui/history_dialog.go` | Session-event tree and selection behavior |

Keep dialogs chat-scoped. Store the active dialog on `chatModel`, not on the
global root view switcher. A small internal interface is sufficient: update,
string view, resize, and completion/result handling. Adapt Bubbles tree or Huh
inside their wrappers rather than forcing either dependency into the shared
interface.

#### Input routing

- [ ] Add `menu` (`ctrl+p`) and `history` (`ctrl+t`) bindings to `chatKeymap` in
  `keymaps.go`, including short/full help entries where appropriate.
- [ ] Opening a dialog records whether the textarea was focused, then blurs it.
- [ ] Handle dialog-opening keys before forwarding ordinary input to the
  textarea, so `ctrl+p` cannot also edit or navigate the textarea.
- [ ] While a dialog is active, route key presses to the dialog instead of the
  textarea, viewport, table, or normal chat commands.
- [ ] Add a root-level modal gate before the existing global `n`, `?`, and `q`
  handling. Otherwise blurred-dialog input can accidentally create a session,
  toggle root help, or quit. Preserve `ctrl+c` as the global emergency quit;
  suppress other root shortcuts until the dialog closes.
- [ ] Handle `esc` in the dialog wrapper, close the dialog, and restore the
  textarea's previous focus state.
- [ ] Continue processing `redrawMsg`, ticks, errors, and resize messages while a
  dialog is open. Modal input must not stop agent-event rendering or session
  reloads.
- [ ] Ensure background components do not receive dialog key presses.

A useful `chatModel.Update` order is: sizing/background refresh, asynchronous
redraw handling, active-dialog message handling, then ordinary chat input. The
root modal gate must run before its normal global-key switch.

#### Rendering and geometry

- [ ] Render the existing chat content unchanged as the base layer.
- [ ] Render the active dialog in a bordered, dimension-bounded layer above it.
- [ ] Use `lipgloss.NewLayer`, `X`, `Y`, `Z`, and
  `lipgloss.NewCompositor(...).Render()` from Lip Gloss v2.
- [ ] Center within the chat content dimensions (`root.subwidth` and
  `root.subheight`), leaving the root header outside the overlay.
- [ ] Clamp dialog width, height, X, and Y for small terminals. Avoid negative
  origins and dimensions.
- [ ] Wrap the composed string in `tea.NewView`; preserve the root `AltScreen`
  setting.
- [ ] Do not add mouse hit-testing in the first implementation.

Reference rendering shape:

```go
base := lipgloss.NewLayer(chatContent).Z(0)
modal := lipgloss.NewLayer(dialogContent).X(x).Y(y).Z(1)
content := lipgloss.NewCompositor(base, modal).Render()
return tea.NewView(content)
```

### Step 2: Implement `ctrl+p`

Implement the task currently listed in `TASKS.md`, not the future full menu.

- [ ] Create the static dialog model in `menu_dialog.go`.
- [ ] Display exactly `hello from menu` inside the shared bordered dialog.
- [ ] Open it with `ctrl+p` from chat whether the textarea is focused or blurred.
- [ ] Close it with `esc` and restore prior focus.
- [ ] Verify that `n`, `q`, `?`, arrows, and Enter do not trigger root/chat
  actions behind the dialog.
- [ ] Verify resize behavior and continued agent-event redraws behind it.

Defer selectable commands, filtering, actions, and Huh integration until the
menu's actual entries are specified.

### Step 3: Implement the `ctrl+t` history tree

Use `charm.land/bubbles/v2/tree`, already supplied by Bubbles v2.2.2. No
third-party tree dependency is needed.

#### Snapshot and hierarchy

- [ ] On `ctrl+t`, require an active `root.session`. If none exists, show the
  existing error path rather than constructing a nil-session tree.
- [ ] Take a UI-thread snapshot with `slices.Collect(session.Events().All())`
  when opening the dialog. Do not rebuild the tree on every background redraw;
  rebuilding would reset selection and open/closed state. A reopen gets a fresh
  snapshot.
- [ ] Build `session -> invocation -> event` nodes.
- [ ] Group by `InvocationID` while preserving original event order. Use an
  ordered slice of groups plus an ID-to-group lookup, not map iteration.
- [ ] Keep events with an empty invocation ID in a clearly named fallback group,
  also in chronological order.
- [ ] Use the session title or ID as the root label and invocation IDs as group
  labels.
- [ ] Use concise, single-line event labels containing the original event index,
  author, and a content/function summary. Full text and tool output stay in chat
  or a later detail view.
- [ ] Store stable selection metadata in each event node's value: event ID and
  original event index. Use a small node-value type whose `String()` method
  returns the display label, since `GivenValue()` must still expose the
  metadata. Invocation IDs are group identifiers, not unique event identifiers.

The existing renderer in `msgs.go` already demonstrates event fields and part
classification: `Author`, `Content.Parts`, `Text`, `FunctionCall`, and
`FunctionResponse`. Reuse small summary helpers where practical, but do not feed
full Markdown/tool output into tree labels.

#### Tree behavior

- [ ] Construct with `tree.New(rootNode, width, height)` and resize through
  `SetSize`.
- [ ] Apply explicit dark/light tree styles through `SetStyles`.
- [ ] Keep the tree's navigation and expand/collapse bindings.
- [ ] Intercept Enter in `history_dialog.go`: select an event node, but let Enter
  on session/invocation nodes use the tree's normal toggle behavior.
- [ ] Close on `esc`; treat another `ctrl+t` while already open as a no-op. Do
  not stack dialogs.
- [ ] Note that Bubbles tree uses `ctrl+p` for up navigation. The root modal gate
  allows that binding to work inside the history dialog without reopening the
  menu.

Useful selection API: `tree.Model.NodeAtCurrentOffset()` followed by
`Node.GivenValue()`.

### Step 4: Reveal the selected event in chat

Selecting an event should have a visible, deterministic result: close the dialog
and scroll chat to that event.

- [ ] Refactor message rendering to retain the original event index alongside
  each rendered message, for example a small `renderedMessage` struct.
- [ ] Preserve a `renderMessages` wrapper for `info.go` if that minimizes churn.
- [ ] Do not infer event indices from slice positions after rendering. Current
  `renderMessages` can skip an event with nil user content, so the two indices
  can diverge.
- [ ] While `updateMessagesFromEvents` builds the final chat content, record each
  event's starting line offset and retain its event ID.
- [ ] Derive offsets from the final styled/wrapped chat content, not raw event
  text. Account for newlines inserted by `strings.Join` and use
  `lipgloss.Height` on the rendered message blocks.
- [ ] On selection, resolve by event ID first and original index as fallback,
  close the dialog, call the viewport's v2 `SetYOffset`, and restore the
  textarea's previous focus state.
- [ ] Clamp the requested offset to the available content and handle a missing
  event without panicking. Show a normal UI error if the selected event no
  longer exists.
- [ ] Preserve normal `GotoBottom` behavior for new incoming events after the
  selection has been made.

If offset mapping proves unreliable during implementation, stop and review the
selection UX before substituting a silent no-op. A detail-preview dialog is a
possible explicit alternative, but it is not the default plan.

### Step 5: Add a functional menu later, only when specified

This step is not required to close the current `ctrl+p` side quest.

When actual menu entries and actions are defined:

- [ ] Add `charm.land/huh/v2` v2.0.3 as a direct dependency.
- [ ] Replace the static menu body with an embedded Huh form/select.
- [ ] Follow the Bubble Tea embedding example in Huh's README, not its blocking
  `form.Run()` standalone path.
- [ ] Handle `huh.StateCompleted` and `huh.StateAborted` in the menu wrapper.
- [ ] Use `WithWidth`, `WithHeight`, and `WithTheme(huh.ThemeCharm(isDark))` or a
  veg-specific theme.
- [ ] Keep all key routing and overlay composition in the shared dialog layer.
- [ ] Add filtering only when the menu has enough entries to benefit from it.

### Step 6: Final verification and documentation

- [ ] Run `gofmt` and the permitted build/version commands.
- [ ] With explicit authorization, run focused `pkg/agent/cmd/tui` tests.
- [ ] Manually exercise both dialogs from focused and blurred chat states, during
  streaming, and at several terminal sizes.
- [ ] Confirm no root shortcuts fire behind a modal and no background component
  consumes modal input.
- [ ] Confirm history grouping order, empty invocation handling, nil content,
  function events, expand/collapse, selection, and missing-session behavior.
- [ ] Confirm session creation, state restoration, and streaming redraw behavior
  again after dialog integration.
- [ ] Update the two side-quest checkboxes in `TASKS.md` only after their manual
  acceptance paths pass.
- [ ] Update `docs/working/charm-v2-report.md` status language so it no longer
  says the upgrade/dialogs are unimplemented.

## Focused test plan

Add focused tests under `pkg/agent/cmd/tui/` when test execution is authorized.
Prefer table-driven tests and small fake session/event fixtures.

1. **Modal routing:** `n`, `q`, `?`, and ordinary Enter do not reach root/chat
   handlers; `ctrl+c` still quits; `esc` restores prior textarea focus.
2. **Redraw while modal:** `redrawMsg` reloads the session and does not close or
   reset the active dialog.
3. **Geometry:** normal and tiny dimensions produce nonnegative, bounded layer
   origins and sizes.
4. **History hierarchy:** invocation grouping preserves event order, handles
   empty invocation IDs, and retains event IDs/indices.
5. **History labels:** nil content, text, function calls, and function responses
   produce bounded single-line summaries without full tool output.
6. **Selection mapping:** skipped events do not shift event indices; Unicode and
   multiline rendered messages produce the expected offsets; missing events
   return an error.
7. **Tree Enter behavior:** invocation nodes toggle and event nodes select.

## Repository reference map

### Files to edit

| Path | Relevant symbols/sections |
|---|---|
| `go.mod` | Direct Charm requirements near the top; local ADK replacement near the bottom |
| `pkg/agent/cmd/main.go` | `Main`, `tea.NewProgram`, `SetProgram` |
| `pkg/agent/cmd/chat.go` | `Chat`, `tea.NewProgram`, `SetProgram` |
| `pkg/agent/cmd/tui/root.go` | `Model`, `SetProgram`, `sendRedraw`, `Init`, `Update`, `View`, `currDims`, `createSession`, `setState`, `setSession` |
| `pkg/agent/cmd/tui/chat.go` | `initialChatModel`, `Update`, `View`, `refresh`, `updateChatStatus`, `updateMessagesFromEvents` |
| `pkg/agent/cmd/tui/list.go` | `initialSessionsModel`, `Update`, `View`, table sizing |
| `pkg/agent/cmd/tui/dash.go` | Viewport construction/sizing, key handling, `View`, shared tab styles |
| `pkg/agent/cmd/tui/info.go` | Viewport construction/sizing, adaptive colors, `View`, `renderTabMessages` |
| `pkg/agent/cmd/tui/msgs.go` | `renderMessages`, event/part classification, Markdown rendering |
| `pkg/agent/cmd/tui/keymaps.go` | `rootKeymapDefaults`, `chatKeymap`, `chatKeymapDefaults` |
| `pkg/agent/cmd/tui/styles.go` | Empty style file intended for shared v2 theme helpers |
| `TASKS.md` | Current `ctrl+p` and `ctrl+t` side-quest definitions |

### Files to read but not change for this work

| Path | Reason |
|---|---|
| `docs/working/charm-v2-report.md` | Verified versions, breaking changes, and upstream findings |
| `pkg/agent/services/session/session.go` | veg session implementation context |
| `pkg/agent/services/session/storage_session.go` | Stored event/session behavior if history data questions arise |
| `pkg/agent/runtime/handlers/common/session.go` | Session retrieval used by the TUI |
| `pkg/agent/runtime/handlers/common/chat.go` | Agent event stream used by `sendMessage` |
| `.extern/adk/session/session.go` | `Session`, `Events`, and `Event` definitions; local replacement selected by `go.mod` |

The ADK `Event` definition is in `.extern/adk/session/session.go`, not a separate
`event.go`. Relevant fields are `ID`, `Timestamp`, `InvocationID`, `Author`, and
the embedded `model.LLMResponse` containing `Content`.

## Exact upstream references

These are concrete local paths on the development machine, so the next agent
does not need to locate or download the modules again. On another machine,
substitute the corresponding directory under `$(go env GOMODCACHE)`.

### Bubble Tea v2.2.0

Directory: `/Users/tony/go/pkg/mod/charm.land/bubbletea/v2@v2.2.0/`

- `UPGRADE_GUIDE_V2.md`
  - `View Returns a tea.View Now`
  - `Key Messages`
  - `Removed Program Options`
  - `Complete Before & After`
- `tea.go`
  - `Model` interface and `View` struct near the top
  - `NewView` and `SetContent`
  - `NewProgram`
  - `Program.Send`

### Bubbles v2.2.2

Directory: `/Users/tony/go/pkg/mod/charm.land/bubbles/v2@v2.2.2/`

- `UPGRADE_GUIDE_V2.md`
  - `2a. tea.KeyMsg -> tea.KeyPressMsg`
  - `2b. Exported Width/Height Fields -> Getter/Setter Methods`
  - `Textarea`
  - `Textinput`
  - `Viewport`
  - `4. Light and Dark Styles`
- `textarea/textarea.go`: `DefaultStyles`, `Styles`, dimension methods
- `viewport/viewport.go`: constructor options, accessors, `SetYOffset`
- `tree/tree.go`: `DefaultKeyMap`, `New`, `Update`, `SetSize`, `SetNodes`,
  `NodeAtCurrentOffset`
- `tree/node.go`: `Root`, `Child`, `GivenValue`, `Open`, `Close`, `IsOpen`
- `tree/styles.go`: dark/light style constructors
- `tree/tree_test.go`: complete `Root(...).Child(...)` construction examples

### Lip Gloss v2.1.1

Directory: `/Users/tony/go/pkg/mod/charm.land/lipgloss/v2@v2.1.1/`

- `UPGRADE_GUIDE_V2.md`
  - `Color System`
  - `Background Detection and Adaptive Colors`
  - `With Bubble Tea`
- `color.go`: `LightDark`
- `layer.go`: `NewLayer`, positioning/z-index methods, `NewCompositor`,
  `Compositor.Render`
- `canvas.go`: lower-level cell composition if `Compositor.Render` is insufficient
- `canvas_test.go`: minimal canvas rendering examples

### Glamour v2.0.1

Directory: `/Users/tony/go/pkg/mod/charm.land/glamour/v2@v2.0.1/`

- `UPGRADE_GUIDE_V2.md`: import path, removed automatic style detection, color
  downsampling
- `glamour.go`: `NewTermRenderer`, `WithStylePath`, `WithWordWrap`

### Huh v2.0.3, deferred until a functional menu

Directory: `/Users/tony/go/pkg/mod/charm.land/huh/v2@v2.0.3/`

- `README.md`
  - `Select`
  - `Themes`
  - `What about Bubble Tea?` for embedded, non-blocking forms
- `form.go`: form states, `Update`, `View`, `WithWidth`, `WithHeight`,
  `WithTheme`
- `field_select.go`: select options and filtering
- `UPGRADE_GUIDE_V2.md`: v2 theme and Bubble Tea integration changes

## Exact Git references

No history search is needed for the relevant baseline changes:

```sh
# ADK v2 baseline and TUI session import changes
git show 06522d4 -- \
  pkg/agent/cmd/tui/root.go \
  pkg/agent/cmd/tui/list.go \
  pkg/agent/cmd/tui/msgs.go

# Session creation, state persistence, redraws, and program wiring
git show d3d327d -- \
  pkg/agent/cmd/tui/root.go \
  pkg/agent/cmd/tui/chat.go \
  pkg/agent/cmd/main.go \
  pkg/agent/cmd/chat.go

# Original report and archived port-layout context
git show e4758a6 -- \
  docs/working/charm-v2-report.md \
  TASKS.md
```

Commit `d3d327d` is the most important regression reference. Compare its
`root.go` and `chat.go` changes if redraw or session-state behavior regresses.
