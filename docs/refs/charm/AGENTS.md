# Charm v2 Reference for Agents — Spark Notes & Table of Contents

This directory is the reference set for agents building terminal UIs with the
Charm v2 stack (`charm.land/*` import paths). Everything here is verified
against the pinned upstream sources: Bubble Tea v2.2.0, Bubbles v2.2.2,
Lip Gloss v2.1.1, Glamour v2.0.1. Local checkouts of those sources live under
`.extern/charm/` — when in doubt about an API, read the source there, not from
memory.

## The stack in one paragraph

**Bubble Tea** is the runtime: an Elm-architecture event loop. You implement a
`Model` with `Init`, `Update(Msg) (Model, Cmd)`, and `View() tea.View`; the
framework delivers messages (keys, mouse, resize, timers, your own I/O results)
and executes `Cmd`s concurrently. **Lip Gloss** is the styling and layout
library: styles as pure values, borders/padding/alignment, and — the big v2
feature — **layers + a compositor** for positioned, hit-testable overlays.
**Bubbles** is the component library (textarea, table, viewport, tree, help,
spinner, …), all built on the same Model contract. **Glamour** renders Markdown
to styled terminal output. Supporting libraries under `charmbracelet/x` (ansi,
cellbuf, vt, teatest, golden) do the low-level terminal work and testing.

## Documents

| Doc | Contents |
|---|---|
| [bubbletea.md](bubbletea.md) | The runtime: Model/Cmd/Msg, program lifecycle, commands, exec, logging, websockets, testing, the full `tea.View` declarative surface, key/mouse/paste messages |
| [lipgloss.md](lipgloss.md) | Styling: styles as values, colors & light/dark, borders, layout utilities, measuring, tables/lists/trees, the layer + compositor system, printing & downsampling |
| [components.md](components.md) | Bubbles: every component, its constructor/setter conventions, keymaps, the help/key.Binding system, and patterns for writing your own components |
| [messages-and-keys.md](messages-and-keys.md) | Deep reference on messages: key fields & matching semantics, mouse event types, paste, focus, resize, background color, keyboard enhancements, window title/status/progress |
| [glamour-and-rendering.md](glamour-and-rendering.md) | Markdown rendering with Glamour, style paths, word wrap, color downsampling, and using it inside views safely |
| [testing.md](testing.md) | Headless testing: teatest/v2, golden files, program options for tests, the four test layers, and pitfalls |
| [tui-architecture.md](tui-architecture.md) | How to structure a real TUI application on top of these primitives: model composition, routing, dialogs, focus, background work, layout discipline |

## The ten rules (if you read nothing else)

1. **Elm loop only.** State lives in the model; all change flows through
   `Update`. Never mutate shared state from a goroutine — goroutines only
   `Program.Send(msg)` or run as `tea.Cmd`.
2. **Views are declarative.** `View() tea.View`. Alt screen, mouse mode,
   cursor, window title, focus reporting, paste — all are *fields on the view*
   set fresh every frame. There are no imperative toggles in v2.
3. **Commands are async.** Every `Cmd` runs in its own goroutine. Never block
   in `Init`, `Update`, or `View`; return a command instead. `tea.Batch` is
   concurrent, `tea.Sequence` is ordered, `tea.ExecProcess` blocks by design.
4. **Keys: match `tea.KeyPressMsg`**, by `msg.String()` or `Code`/`Text`/`Mod`.
   Space matches `"space"`, not `" "`. Paste is `tea.PasteMsg`, not a key flag.
5. **Mouse: match concrete types** (`MouseClickMsg`, `MouseWheelMsg`, …), get
   coordinates via `msg.Mouse()`, and enable reporting via
   `view.MouseMode`.
6. **Layout is measured, never guessed.** Size things with `lipgloss.Width/
   Height/Size` and `SetWidth/SetHeight` accessors. Layers + `Compositor.Hit`
   replace hand-derived screen-row arithmetic; empty-ID layers are invisible
   to hit tests.
7. **Styles are values.** Copy by assignment, chain builders, `Inherit` for
   fallbacks. Build a light/dark theme from `tea.BackgroundColorMsg.IsDark()`
   via `lipgloss.LightDark(isDark)`.
8. **Compose with interfaces, not switches.** Small optional capability
   interfaces (`key.Binding` help maps, `ShortHelp/FullHelp`, item delegates)
   are how Bubbles and well-structured apps aggregate behavior.
9. **Test the model, not the terminal.** Direct `Update` calls with synthetic
   messages, view-content goldens on `View().Content`, then headless programs
   (`teatest/v2`, `WithInput(nil)`, `WithWindowSize`, `WithColorProfile`).
10. **Read the source.** `.extern/charm/bubbletea/examples/` (~60 programs) is
    the pattern library; each package's `UPGRADE_GUIDE_V2.md` doubles as a
    v1→v2 delta map when you hit code written in v1 habits.

## Pinned versions

```text
charm.land/bubbletea/v2 v2.2.0
charm.land/bubbles/v2   v2.2.2
charm.land/lipgloss/v2  v2.1.1
charm.land/glamour/v2   v2.0.1
```

Import paths use the `charm.land` vanity domain. The
`github.com/charmbracelet/*` v2 paths are **not** valid substitutes. Support
libraries (`github.com/charmbracelet/x/ansi`, `colorprofile`, ultraviolet)
keep their original paths, so a v2 go.mod legitimately mixes both domains.
