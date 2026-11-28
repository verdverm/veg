# Charm v2 Report

What the "v2-line" update of the charm stack looks like, and what it means for
the veg TUI (`pkg/agent/cmd/tui`) and the two side quests (ctrl+p menu dialog,
ctrl+t session-history tree). Facts verified against the module proxy and the
published sources (2026-02), not from memory.

## TL;DR

- No project was renamed, but Charm moved its **publish paths** to a vanity
  domain: **`charm.land`**. All v2 modules live there; the `github.com/charmbracelet/*`
  v2 paths fail with a module-path mismatch.
- The v2 generation is real and tagged, not vaporware: bubbletea v2.2.0,
  bubbles v2.2.2, lipgloss v2.1.1, huh v2.0.3, glamour v2.2.0.
- Bubbles v2 **now ships a first-party `tree` component** - that removes the
  third-party dependency question for the ctrl+t side quest.
- bubbletea v2 is built on `charmbracelet/ultraviolet` (cell-buffer renderer,
  layered rendering, synchronized output). That is the mechanism behind real
  overlay dialogs.
- Upgrade is mechanical: there is a shipped `UPGRADE_GUIDE_V2.md` in
  `charm.land/bubbles/v2` (it even says it is written for LLM-assisted
  migration). veg's TUI surface is small (chat.go, list.go, dash.go, info.go,
  msgs.go, styles.go, keymaps.go, root.go), so a v1 -> v2 port is a modest

## Versions (as of 2026-02)

| v1 (veg today) | v2 line (charm.land) |
|---|---|
| bubbletea v1.3.10 | `charm.land/bubbletea/v2` v2.2.0 |
| bubbles v1.0.0 | `charm.land/bubbles/v2` v2.2.2 |
| lipgloss v1.1.1-dev | `charm.land/lipgloss/v2` v2.1.1 |
| huh (indirect) v1.0.0 | `charm.land/huh/v2` v2.0.3 |
| glamour v0.10.0 | `charm.land/glamour/v2` v2.2.0 |
| - | `charm.land/bubbles/v2/tree` (new, first-party) |
| - | ultraviolet (bubbletea v2's renderer, via github.com/charmbracelet) |

Only the core bubbles/lipgloss/bubbletea/huh moved to charm.land so far;
support libs (`x/ansi`, `ultraviolet`, `colorprofile`, ...) still publish under
`github.com/charmbracelet/*`. A v2 go.mod therefore mixes both paths.

## Import path changes

```go
// v1 (today)
"github.com/charmbracelet/bubbletea"
"github.com/charmbracelet/bubbles/textarea"
"github.com/charmbracelet/lipgloss"

// v2
tea "charm.land/bubbletea/v2"
"charm.land/bubbles/v2/textarea"
"charm.land/lipgloss/v2"
```

`x/ansi` imports inside charm sources become `github.com/charmbracelet/x/ansi`
(still), so a sed sweep must be path-aware: `charmbracelet/bubbletea ->
charm.land/bubbletea/v2`, etc., but leave the support libs alone.

## Key breaking changes relevant to veg's TUI

From `UPGRADE_GUIDE_V2.md` in bubbles v2 (skimmed; full per-component sections
exist for cursor, filepicker, help, list, paginator, progress, spinner,
stopwatch, table, textarea, textinput, timer, viewport):

1. `tea.KeyMsg` -> `tea.KeyPressMsg` (v2 event model; also new
   `ReleaseMsg`/text events).
2. Exported `Width`/`Height` fields -> `SetWidth`/`SetHeight` +
   `Width()`/`Height()` methods. veg touches `ta.SetWidth`, `vp.SetWidth`, and
   `m.Width`/`m.Height` patterns everywhere (every `Update` resize branch).
3. `DefaultKeyMap` variables -> functions: `textarea.DefaultKeyMap()`,
   `list.DefaultKeyMap()`, etc. Affects veg's `keymaps.go` defaults if we
   derive from bubble keymaps.
4. Textarea styles restructured: `ta.FocusedStyle.CursorLine` ->
   `ta.Styles.Focused...`; `DefaultStyles(isDark bool)`. chat.go uses exactly
   the old form.
5. `AdaptiveColor` -> `LightDark` with an `isDark bool` (or `compat` package
   for a quick port). styles.go uses colors; check for AdaptiveColor usage.
6. lipgloss v2: `lipgloss.NewStyle()` largely unchanged; colorprofile-aware
   rendering moves into the program. `lipgloss.Place` still exists for
   centering.
7. bubbletea v2 `NewProgram` same shape; renderer is ultraviolet; supports
   synchronized output and querying terminal capabilities.

## Impact on the side quests

### ctrl+p menu dialog

On v1 we were choosing between `huh` v1 (indirect dep today) and a
lipgloss-boxed `bubbles/list` with no true overlay. On v2:

- `charm.land/huh/v2` v2.0.3 is a direct, current dep - a select/form dialog
  themed with lipgloss v2, matching the stack.
- ultraviolet's layered rendering under bubbletea v2 makes a real floating
  dialog (menu over chat) feasible without swapping the whole view state.
- Recommendation unchanged in spirit: a dialog view state in the chat model
  backed by `huh` select (with its built-in filtering) is the smallest correct
  build.

### ctrl+t session history tree

- v1: no first-party tree; we were facing `evertras/bubble-tree` (third-party)
  or an indented `bubbles/list` delegate.
- v2: `charm.land/bubbles/v2/tree` exists (Model + Node, Open/Close/IsOpen,
  per-node styles, selection). A session -> turn -> message/event tree maps
  directly onto `*tree.Node` children. This becomes the recommended option -
  first-party, expand/collapse built in, consistent keybinding style.

## Migration shape for veg

- Mechanical (sed/`go fix`-style): import path rewrite across
  `pkg/agent/cmd/tui` plus the `charm.land` module additions to go.mod.
- Hand edits (small, per-file): KeyMsg->KeyPressMsg, Width/Height accessors,
  textarea style struct, glamour v2 (`charm.land/glamour/v2`, same API
  surface for the dark renderer chat.go uses), light/dark color handling.
- Pin exact versions since the v2 API is still moving (huh v2 and
  bubbletea v2 minor versions keep landing).
- The current TUI keeps working on v1, so the v2 port can be done on its own
  timeline without touching agent behavior - it is a render-layer change
  only.

## Scratch verification

Verified by resolving the v2 modules against the module proxy and reading
the published sources; no repo files were changed for this report.
