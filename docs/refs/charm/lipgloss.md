# Lip Gloss v2 — Styling, Layout, Layers

Source of truth: `.extern/charm/lipgloss/` (v2.1.1). Import as
`"charm.land/lipgloss/v2"`.

## Styles are pure values

`lipgloss.Style` is a value type (the v1 renderer was removed). Chain builders;
assign to copy:

```go
style := lipgloss.NewStyle().
    Bold(true).
    Foreground(lipgloss.Color("#FAFAFA")).
    Background(lipgloss.Color("#7D56F4")).
    Padding(1, 2).
    Width(22)

copy := style             // true copy
wild := style.Blink(true) // new value; original untouched
```

- `Inherit(other)` — fill only rules that are still unset on the receiver.
- `UnsetX()` methods remove rules so they are not inherited or copied.
- `Inline(true)` forces single-line render (ignores padding/margins/borders);
  `MaxWidth(n)` / `MaxHeight(n)` clip.
- Tabs render as 4 spaces by default; `TabWidth(2)`, `TabWidth(0)`,
  `TabWidth(lipgloss.NoTabConversion)`.
- Padding/margin shorthand follows CSS order (top, right, bottom, left):
  `Padding(1, 4, 2)`. Custom fill chars: `PaddingChar('·')`, `MarginChar('░')`.

## Colors

`lipgloss.Color(s)` is a **function** returning `image/color.Color` (v2 change;
`TerminalColor` is gone). It accepts ANSI 16 (`"5"`), ANSI 256 (`"201"`), and
hex truecolor (`"#EB4268"`). Named constants: `lipgloss.Red`,
`lipgloss.BrightCyan`, etc.

Utilities: `Darken(c, 0.5)`, `Lighten(c, 0.35)`, `Complementary(c)`,
`Alpha(c, 0.2)`, `Blend1D`, `Blend2D` (gradients),
`BorderForegroundBlend(c1, c2)` (gradient borders).

### Light/dark

The v1 `AdaptiveColor` moved to the `compat` package (compatibility only — it
performs blocking terminal detection and misses remote backgrounds). The v2
way inside Bubble Tea:

```go
func (m model) Init() tea.Cmd { return tea.RequestBackgroundColor }

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
    switch msg := msg.(type) {
    case tea.BackgroundColorMsg:
        m.styles = newStyles(msg.IsDark())
    }
}

func newStyles(dark bool) styles {
    ld := lipgloss.LightDark(dark)
    return styles{
        text: lipgloss.NewStyle().Foreground(ld(c("#f1f1f1"), c("#333333"))),
    }
}
```

Standalone (no Bubble Tea): `lipgloss.HasDarkBackground(os.Stdin, os.Stdout)`.
Component styles that auto-adapted in v1 must now be set explicitly:
`help.DefaultStyles(isDark)` and equivalents.

### Downsampling

`Style.Render` always emits full-fidelity ANSI. Downsampling happens at print
time: Bubble Tea v2 does it for the TUI; standalone code must use the
`lipgloss.Print/Println/Printf/Fprint/Sprint/...` family or a `colorprofile`
writer. `fmt.Print` of a rendered string emits raw truecolor.

## Borders

```go
lipgloss.NewStyle().
    Border(lipgloss.RoundedBorder()).
    BorderForeground(lipgloss.Color("228")).
    BorderTop(true).BorderLeft(true) // per-side enable; clockwise shorthand Border(border, t, r, b, l)
```

Presets: `NormalBorder`, `RoundedBorder`, `ThickBorder`, `DoubleBorder`,
`HiddenBorder`, `BlockBorder`, `InnerHalfBlock`, `OuterHalfBlock`, `MarkdownBorder`,
`ASCIIBorder`. Custom: build a `lipgloss.Border` struct of corner/edge strings.
Note `GetVerticalFrameSize()`/`GetHorizontalFrameSize()` include borders,
padding, and margins — use them instead of counting rows yourself.

## Joining, placing, measuring

```go
lipgloss.JoinHorizontal(lipgloss.Bottom, a, b, c)
lipgloss.JoinVertical(lipgloss.Center, a, b)
lipgloss.Place(w, h, lipgloss.Center, lipgloss.Bottom, block)      // whitespace padding
lipgloss.PlaceHorizontal / PlaceVertical

w := lipgloss.Width(block)   // visible cells, ANSI-aware
h := lipgloss.Height(block)
w, h := lipgloss.Size(block)
lipgloss.Wrap(styled, 40, " ") // ANSI-preserving word wrap
```

**Always measure; never hardcode geometry.** These functions are the standing
way to stack views vertically (`stackLayers` style helpers position by
`lipgloss.Height`).

## Layers and the Compositor

The first-party overlay system (`layer.go`). `Layer` is pure data: content,
position relative to parent, z, ID, children.

```go
root := lipgloss.NewLayer(bg).ID("bg")
root.AddLayers(
    lipgloss.NewLayer(chatView).ID("chat.messages").Y(headerH),
    lipgloss.NewLayer(dialogView).ID("dialog").Z(1),
)
comp := lipgloss.NewCompositor(root)
out := comp.Render()
```

Key facts (verified in `lipgloss/layer.go`):

- Bounds are **computed at flatten time** from content (`Width`/`Height`),
  so dynamic sizes and resizes are handled by construction. Do not cache them.
- `Compositor.Hit(x, y) LayerHit` walks **highest z first** and returns the
  top-most layer whose bounds contain the point. **Layers with empty IDs are
  ignored** — an ID-less dialog layer is invisible to hit tests.
- `LayerHit` provides `ID()`, `Layer()`, `Bounds() image.Rectangle` (absolute
  screen coordinates).
- `GetLayer(id)` returns the layer, but `GetX()/GetY()` are **parent-relative**;
  only `Hit` bounds are absolute. Cursor positioning needs an app convention
  over the known tree, not `GetLayer` arithmetic.
- `Refresh()` re-flattens after mutating the tree; creating a new compositor
  each frame (from `View`) is simpler and what `examples/clickable` does.
- `Render()` composes onto a canvas sized to the union of layer bounds.

### The pointer-routing pattern

From `bubbletea/examples/clickable/main.go` — the canonical app integration:

```go
func (m model) View() tea.View {
    root := lipgloss.NewLayer(bg).ID("bg")
    for i, d := range m.dialogs { root.AddLayers(d.view().Z(i+1)) }
    comp := lipgloss.NewCompositor(root)

    var v tea.View
    v.AltScreen = true
    v.MouseMode = tea.MouseModeAllMotion
    v.OnMouse = func(msg tea.MouseMsg) tea.Cmd {
        return func() tea.Msg {
            m := msg.Mouse()
            if id := comp.Hit(m.X, m.Y).ID(); id != "" {
                return LayerHitMsg{ID: id, Mouse: msg}
            }
            return nil
        }
    }
    v.SetContent(comp.Render())
    return v
}
```

`LayerHitMsg` is not a Charm type — the example defines it locally along with
its own `Update` case. An app can widen it (relative coordinates, hit bounds,
other payload) but should keep that message its own type.

`Update` then dispatches on the layer ID. `OnMouse` runs against the last
rendered frame, so hit testing is never stale — no geometry bookkeeping needed.
Semantic, stable layer IDs ("chat.input", "list.table") are the routing keys.

## Sub-packages

- `lipgloss/table` — declarative tables with `StyleFunc(row, col)`, header row,
  markdown/ASCII borders.
- `lipgloss/list` — rendering-only lists, nestable, custom enumerators
  (`Arabic`, `Roman`, `Bullet`, `Tree`, or your own function).
- `lipgloss/tree` — rendering-only trees (`Root().Child(...)`), styled
  enumerators. Distinct from Bubbles' interactive `tree` (see
  [components.md](components.md)).
- `lipgloss/canvas` — cell-based canvas for free placement.
- `lipgloss/compat` — v1 `AdaptiveColor`/`CompleteColor` shims; do not use for
  new code.
