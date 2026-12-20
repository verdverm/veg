# Bubbles v2 — Component Library

Source of truth: `.extern/charm/bubbles/` (v2.2.2). Import as
`"charm.land/bubbles/v2/<pkg>"`.

## Universal conventions

All components follow the same patterns — respect them when wiring or writing
your own:

- **Constructor + options + setters.** `New(opts ...Option)` then
  `SetWidth`/`SetHeight`. No public size fields; reads are methods
  (`m.Width()`), writes are setters (`m.SetWidth(w)`).
- **Light/dark is explicit.** Styles come from `DefaultStyles(isDark)` or you
  set them via `SetStyles`. Nothing auto-adapts in v2.
- **Keys arrive as `tea.KeyPressMsg`** in `Update`; components handle their own
  keymaps internally, so forwarding messages is usually enough.
- **Keymaps implement `help.KeyMap`** (`ShortHelp() []key.Binding`,
  `FullHelp() [][]key.Binding`), which is how the help view auto-generates.

Forward messages from parent `Update` to child `Update` and fold child `Cmd`s:
`child, cmd := m.viewport.Update(msg); m.viewport = child`.

## Inventory

| Package | What | Notes |
|---|---|---|
| `textarea` | Multi-line editor | chat inputs, editors. Styles: `ta.Styles.Focused.CursorLine` etc. `SetCursorColumn`, `Cursor() *tea.Cursor`, `VirtualCursor()` default true |
| `textinput` | Single-line field | has suggestions API; `DefaultKeyMap` is a **function** now |
| `viewport` | Scrolling region | v2 features: native `MouseWheelMsg` handling (incl. horizontal), `SoftWrap`, `LeftGutterFunc`, `SetHighlights`/`HighlightNext`, `SetContentLines`, `StyleLineFunc`, `FillHeight`, `GetContent`. `New(WithWidth(w), WithHeight(h))` or setters. Forwarding mouse messages to it is sufficient — no manual scroll wrappers |
| `table` | Tabular data | `SetWidth`/`SetHeight`, custom row/column rendering. No mouse handling; synthesize up/down keys from wheel events |
| `list` | Browsable items | fuzzy filtering, pagination, spinner, status messages, `ItemDelegate` for per-item render/update |
| `tree` | **New in v2** | interactive expand/collapse tree: `New(root *Node, w, h)`, `DefaultKeyMap()` (function), `SetNodes`, `ToggleCurrentNode`, `ShortHelp/FullHelp`, styles per depth. Build your own `Node` hierarchy; nothing derives structure for you |
| `filepicker` | FS navigation | extension filters |
| `help` | Keybinding help view | renders `ShortHelp`/`FullHelp` from any `help.KeyMap`; `DefaultStyles(isDark)`, `SetWidth` |
| `key` | Bindings (non-visual) | see below |
| `spinner` | Loading indicator | custom `Frames` + `FPS` |
| `progress` | Progress bar | animated (spring) or static; gradient fills |
| `paginator` | Pagination logic | dots or numeric |
| `timer` / `stopwatch` | Time tracking | tick messages |
| `cursor` | Cursor model | `IsBlinked` (not `Blink`), `Blink()` command |

## The key.Binding system

```go
type KeyMap struct {
    Up   key.Binding
    Down key.Binding
}

var KeyMap = KeyMap{
    Up: key.NewBinding(
        key.WithKeys("k", "up"),        // keys
        key.WithHelp("↑/k", "move up"),  // help text
    ),
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
    switch msg := msg.(type) {
    case tea.KeyPressMsg:
        switch {
        case key.Matches(msg, KeyMap.Up):
        case key.Matches(msg, KeyMap.Down):
        }
    }
}
```

- `key.WithKeys("space")` — space is the string `"space"` in v2 (not `" "`).
- `key.WithDisabled()` — runtime enable/disable per context.
- Bindings carry help text; `help.Model` folds any `help.KeyMap` into a
  mini/full help view automatically. Compose keymaps across components to build
  contextual help.

## Writing your own components

A component is just a `tea.Model`-shaped value with:

1. `New(opts ...Option)` constructor; unexported fields; setters that return
   nothing (values often passed by value with pointer receivers for setters).
2. A `KeyMap` struct of `key.Binding`s implementing `ShortHelp`/`FullHelp`.
3. An `Update` that consumes `tea.KeyPressMsg` + its own message types and
   returns itself plus commands.
4. A `View() string` (component-level) or `View() tea.View` (page-level).
   Components embedded in larger views usually render strings that the parent
   composes or places in a layer. A container that must give its parent
   per-region identity (hit testing, cursor offsets) exposes
   `Layers() []*lipgloss.Layer` instead — the same shape the upstream
   `examples/clickable` uses — and leaves the single compositor to the root.
   Pick one; a component that renders its own compositor flattens its tree to a
   string and the parent's geometry is gone.
5. `DefaultStyles(isDark)` + `SetStyles` for theming without constructors.

Keep components free of application imports; they should be fed data and emit
messages the app interprets.

## Where Bubbles ends

Bubbles has no: router, dialog/overlay manager, command palette, focus
manager, mouse-zone routing (viewport wheel only), autocomplete popup for
textarea, or multi-pane workspace manager. Those are app-level concerns built
from layers + compositor + interfaces — see [tui-architecture.md](tui-architecture.md).
