# Charm v2 Report

This report describes the Charm v2 stack, the changes required for the veg TUI,
and the two planned chat dialogs: `ctrl+p` for a menu and `ctrl+t` for session
history. It is an upgrade reference, not an implementation report.

Repository baseline: `e4758a6` (2026-11-28). Upstream facts and versions were
checked against the Go module proxy and tagged package sources during this
review.

Implementation status: the Charm v2 baseline upgrade is complete at the reviewed
versions, including declarative views, background-color handling, and component
API migrations. `go install ./cmd/veg` and `veg version` pass. The `ctrl+p` and
`ctrl+t` dialogs remain unimplemented. The baseline descriptions below are
retained as the upgrade reference.

At the repository baseline, the TUI used Charm v1 directly. Neither dialog is implemented, and no
Charm v2 upgrade has started. The old repository porting pipeline is no longer
used. Any upgrade will be made through focused edits to the current source;
the archived files under `port/00-initial/` are historical material, not an
input or regeneration mechanism for this work.

## TL;DR

- Charm's v2 modules use the **`charm.land`** vanity domain. The corresponding
  `github.com/charmbracelet/*` v2 module paths are not valid substitutes.
- The verified v2 versions are Bubble Tea v2.2.0, Bubbles v2.2.2, Lip Gloss
  v2.1.1, Huh v2.0.3, and Glamour v2.0.1. The earlier reference to Glamour
  v2.2.0 was incorrect; that tag does not exist.
- Bubbles v2 includes a first-party `tree` component, removing the need for a
  third-party tree dependency for the session-history dialog.
- Bubble Tea v2 uses Ultraviolet for cell-buffer rendering and synchronized
  output. Lip Gloss v2 provides layers and composition for positioned overlays.
  These APIs make overlays cleaner, but veg must still implement dialog state,
  placement, input routing, and composition.
- The upgrade is focused but not merely an import rewrite. All TUI `View`
  methods change return type, alternate-screen setup becomes declarative, key
  events and component sizing change, and styles need explicit light/dark
  handling.
- Expected source scope is `pkg/agent/cmd/tui/` plus the Bubble Tea setup in
  `pkg/agent/cmd/main.go` and `pkg/agent/cmd/chat.go`. Agent, session, and ADK
  behavior should remain unchanged.

## Current repository context

Recent commits affect the baseline that an upgrade must preserve:

- `06522d4` upgraded the agent runtime to ADK v2 and adjusted related TUI event
  imports. It did not upgrade Charm.
- `d3d327d` fixed session creation and state persistence. It also added
  `Model.SetProgram`, `Program.Send(redrawMsg{})`, UI-thread session reloads,
  message forwarding to the active view, and redraw-loop handling. An upgrade
  must preserve this event flow rather than restore direct model mutation from
  the agent-event goroutine.
- `e4758a6` added this report and grouped the initial repository port assets
  under `port/00-initial/`. Current development edits the repository directly
  and does not rerun that porting process.

The active TUI consists of eight files under `pkg/agent/cmd/tui/`: `chat.go`,
`list.go`, `dash.go`, `info.go`, `msgs.go`, `styles.go`, `keymaps.go`, and
`root.go`. The two command entrypoints construct programs with
`tea.WithAltScreen()` and connect them to the root model with `SetProgram`.

The existing `a`, `m`, `e`, and `o` chat bindings are placeholders for other
UI work. There are currently no `ctrl+p` or `ctrl+t` bindings or dialog models.

## Versions

| Component | Current direct dependency | Verified v2 release |
|---|---|---|
| Bubble Tea | `github.com/charmbracelet/bubbletea` v1.3.10 | `charm.land/bubbletea/v2` v2.2.0 |
| Bubbles | `github.com/charmbracelet/bubbles` v1.0.0 | `charm.land/bubbles/v2` v2.2.2 |
| Lip Gloss | `github.com/charmbracelet/lipgloss` v1.1.1-dev pseudo-version | `charm.land/lipgloss/v2` v2.1.1 |
| Huh | `github.com/charmbracelet/huh` v1.0.0, indirect | `charm.land/huh/v2` v2.0.3 |
| Glamour | `github.com/charmbracelet/glamour` v0.10.0 | `charm.land/glamour/v2` v2.0.1 |
| Tree | No Bubbles tree in v1 | `charm.land/bubbles/v2/tree` in Bubbles v2.2.2 |

The module graph already mixes v1 and v2 Charm packages. Dagger's `idtui`
brings in `charm.land/glamour/v2` v2.0.1 and `charm.land/lipgloss/v2` v2.0.5
indirectly, while the veg TUI imports the v1 packages directly. Ultraviolet
and Huh v1 are also present indirectly through that path. Their presence does
not mean the veg TUI has been upgraded.

Support libraries such as `github.com/charmbracelet/x/ansi`, Ultraviolet, and
`colorprofile` retain their `github.com/charmbracelet/*` paths. A v2 `go.mod`
therefore legitimately mixes both domains.

## Import path changes

```go
// v1
"github.com/charmbracelet/bubbletea"
"github.com/charmbracelet/bubbles/textarea"
"github.com/charmbracelet/lipgloss"
"github.com/charmbracelet/glamour"

// v2
tea "charm.land/bubbletea/v2"
"charm.land/bubbles/v2/textarea"
"charm.land/lipgloss/v2"
"charm.land/glamour/v2"
```

Import rewrites must be limited to the modules being upgraded. In particular,
they must not rewrite support-library imports such as
`github.com/charmbracelet/x/ansi`.

Bubbles v2, Bubble Tea v2, and Lip Gloss v2 are companion upgrades and should
be updated together. Use a coherent, reviewed version set rather than changing
one component independently.

## Required changes in veg

The following items come from the tagged Bubble Tea, Bubbles, Lip Gloss, and
Glamour v2 upgrade guides and are mapped to current veg call sites.

### 1. Declarative views and alternate-screen setup

Every model used through the current `tea.Model` interface has a `View() string`
method. In Bubble Tea v2 the interface requires `View() tea.View`.

This affects `root.go`, `chat.go`, `list.go`, `dash.go`, and `info.go`. String
content can be wrapped with `tea.NewView(content)`. The root view must also set
`AltScreen = true`, replacing `tea.WithAltScreen()` in both
`pkg/agent/cmd/main.go` and `pkg/agent/cmd/chat.go`.

The direct upgrade is to return `tea.View` from each model and compose child
`Content` deliberately in the root. Keeping child rendering as string helpers
would also require decoupling their update methods from `tea.Model`. The current
`curr tea.Model` field makes this a cross-file interface change, not an isolated
root-model edit.

`tea.NewProgram` and `Program.Send` still exist, so the recent redraw mechanism
can remain. Its containing view and program options still require the changes
above.

### 2. Key events

Change `case tea.KeyMsg:` to `case tea.KeyPressMsg:` in `root.go`, `chat.go`,
`list.go`, `dash.go`, and `info.go` when handling ordinary key presses.
`tea.KeyMsg` is now an interface covering both presses and releases.

The current code primarily uses `msg.String()` and `key.Matches`, so its key
handling is otherwise close to v2. Code that later accesses key fields must use
`Code`, `Text`, and `Mod` instead of the v1 `Type`, `Runes`, and `Alt` fields.

### 3. Viewport construction and dimensions

`viewport.New(width, height)` becomes either:

```go
viewport.New(viewport.WithWidth(width), viewport.WithHeight(height))
```

or `viewport.New()` followed by `SetWidth` and `SetHeight`.

This affects constructors in `chat.go`, `dash.go`, and `info.go`. Direct
viewport assignments such as
`m.viewport.Width = ...` and `m.viewport.Height = ...` become setters, and
reads such as `m.viewport.Width` become `m.viewport.Width()`.

The root model's own lowercase `width` and `height` fields are unrelated and do
not need accessor changes. The table already uses `SetWidth` and `SetHeight` in
v1, so those calls remain valid.

### 4. Textarea and text input APIs

`chat.go` must replace:

```go
ta.FocusedStyle.CursorLine = lipgloss.NewStyle()
```

with the corresponding `ta.Styles.Focused.CursorLine` assignment.

`DefaultKeyMap` variables became functions for several components, including
`textarea` and `textinput`. Current veg keymaps define their own bindings and do
not derive from those defaults, so there is no required `keymaps.go` edit for
this item today. New component customizations must use the function form.

### 5. Light/dark styles

`info.go` defines two `lipgloss.AdaptiveColor` values. Lip Gloss v2 moves that
compatibility type to `lipgloss/v2/compat` and replaces the root-package pattern
with explicit `lipgloss.LightDark(isDark)` selection.

Bubble Tea v2 can request the terminal background and deliver a
`tea.BackgroundColorMsg`. That is the preferred approach inside the event loop.
The `compat` package is a quicker compatibility option, but performs blocking
terminal detection outside the Bubble Tea event loop and does not detect remote
client backgrounds over SSH.

Help and other component defaults no longer auto-adapt in the same way. Apply
`help.DefaultStyles(isDark)` and equivalent component styles where preserving
light/dark behavior matters.

### 6. Glamour

Glamour v2 retains the APIs used by `chat.go` and `msgs.go`:
`NewTermRenderer`, `WithStylePath("dark")`, and `WithWordWrap(width)`. The direct
change for those call sites is therefore the import path.

Glamour v2 removes automatic style detection and color-profile options. veg
already selects the dark style explicitly and does not use those removed
options. Bubble Tea v2 handles terminal color downsampling for rendered output.

## Dialog implications

### `ctrl+p` menu dialog

Huh v2 is a suitable direct dependency for a select/form-based menu and includes
filtering support. It does not provide the surrounding chat-dialog behavior for
free.

The implementation still needs:

- a `ctrl+p` binding and chat-level dialog state;
- focus and input routing between the textarea, background view, and dialog;
- cancel, submit, and resize behavior;
- explicit positioning and composition over the chat view.

Lip Gloss v2 layers, `Compositor`, and `Canvas` provide the composition
primitives. They improve overlay rendering but do not replace the state and
input work above. A Huh select is a reasonable choice for the eventual menu;
a small custom menu may be simpler for the initial "hello from menu" task.

### `ctrl+t` session-history tree

Bubbles v2's `tree` package provides `Model` and `Node`, selection,
expand/collapse behavior, and per-node styling. This is now the preferred tree
UI primitive over `evertras/bubble-tree` or a manually indented list.

The component does not derive history structure automatically. veg must map its
session events into nodes, decide how turns and event types are grouped, retain
stable session/event identifiers for selection, and define what selecting a
message or event does. Dialog state, input routing, resizing, and overlay
composition are shared requirements with `ctrl+p`.

## Upgrade approach

Work directly in the current source tree. Do not use the archived repository
port scripts.

1. Upgrade Bubble Tea, Bubbles, and Lip Gloss together, then update the direct
   Glamour import to v2.0.1.
2. Convert all view implementations and alternate-screen setup as one coherent
   change so every model continues to satisfy `tea.Model`.
3. Update key messages, viewport construction/accessors, textarea styles, and
   light/dark handling at the call sites listed above.
4. Preserve session creation, persisted state deltas, UI-thread session reloads,
   `Program.Send` redraws, and periodic redraw behavior from `d3d327d`.
5. Validate the upgraded baseline before implementing either dialog.
6. Add shared dialog state/composition first, then build `ctrl+p` and `ctrl+t` on
   that foundation.

The upgrade should remain confined to the terminal UI and its two command
entrypoints. It is not an agent-runtime or ADK migration.

## Verification sources

Checked during this review:

- current `go.mod`, `go.sum`, TUI source, and recent Git history;
- Go module-proxy version lists and tagged module source;
- `UPGRADE_GUIDE_V2.md` in Bubble Tea v2.2.0, Bubbles v2.2.2, Lip Gloss v2.1.1,
  and Glamour v2.0.1;
- Bubbles v2.2.2 `tree` source and Huh v2.0.3 select/filtering source.

This was a documentation review. No Charm dependencies or Go source files were
changed.
