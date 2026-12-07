# Glamour v2 — Markdown Rendering

Source of truth: `.extern/charm/glamour/` (v2.0.1). Import as
`"charm.land/glamour/v2"`.

## Basic use

```go
out, err := glamour.Render(input, "dark") // "light", "notty", style name, or path

r, _ := glamour.NewTermRenderer(
    glamour.WithStylePath("dark"),
    glamour.WithWordWrap(width),
)
out, err = r.Render(markdown)
```

- `WithWordWrap` controls wrapping; re-create or re-render when the width
  changes. Watch wrap width vs. container width — mismatched wrapping is a
  common layout bug (the v2 guide's "Text wrapping issues" section).
- Style resolution: explicit style path, or `GLAMOUR_STYLE` env with
  `RenderWithEnvironmentConfig` / `WithEnvironmentConfig`.
- Custom styles are JSON stylesheets; see `styles/` and `styles/gallery/` in
  the source.

## Purity and color downsampling

Glamour v2 is **pure**: same input → same output, no terminal access, no
automatic style detection, no color-profile options. Output is full-fidelity
ANSI. Downsample at print time:

- Inside Bubble Tea: the program downsamples automatically — just put glamour
  output in `View().Content`.
- Standalone: `lipgloss.Print(out)` / `lipgloss.Fprint(os.Stderr, out)` or a
  `colorprofile` writer. `fmt.Print(out)` emits raw truecolor.

## Using it safely inside a TUI

1. **Renderer construction is not free.** Creating a `TermRenderer` per frame
   is wasteful; cache one per (style, width) pair and invalidate on resize.
2. **Rendering all history per update is O(history).** For chat-like views,
   render per-message or per-chunk keyed by event ID, cache the styled output,
   and re-render only changed content. Pass `SetContentLines`/cached strings to
   the viewport rather than rebuilding the whole document each tick.
3. **Volatile vs. stable content.** Spinners/status/activity lines should not
   force re-rendering of stable message content.
4. Glamour output can include multiple lines and its own margins — measure
   with `lipgloss.Height`/`Width` and expect per-block frames to affect layout.

## v2 changes worth knowing

- Import path `charm.land/glamour/v2`.
- Overline styles removed; custom style definitions may need updating when
  porting stylesheets.
- No `Overline`, no auto terminal-style detection — pass the style explicitly.
