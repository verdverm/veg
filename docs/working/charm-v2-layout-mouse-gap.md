# Charm v2 Migration Gap: View Layout and Mouse Handling

This document records a known gap in the Charm v2 upgrade of the veg TUI: the
upgrade did not migrate view composition to the v2 layer/compositor
architecture. It is the gap specification remediated by
`charm-v2-layout-migration-plan.md` (per-file plan) and is one entry in the
broader audit in `charm-v2-missed-changes.md`.

## What happened

The Charm v2 migration (`charm-v2-report.md`) ported the API surface: v2 import
paths (`charm.land/*`), `View() tea.View`, `tea.KeyPressMsg`, viewport option
constructors and accessors, textarea styles, light/dark styles, and glamour
imports. It did not change how views are composed.

Every view still assembles its content as one concatenated string:

- `chat.go` `View()`: `fmt.Sprintf("%s\n\n%s\n%s\n%s\n%s", ...)`
- `list.go` `View()`: `fmt.Sprintf("%s\n%s", ...)`
- `info.go` `View()`: `doc.WriteString` accumulation

This is v1-era string-assembly layout carried into v2.

## Why that is a problem

Bubble Tea v2 delivers mouse events to the root model with absolute screen
coordinates, and `tea.View.OnMouse` plus `lipgloss.Compositor.Hit` are the
framework-supported way to route an event to the component under the pointer
(see `bubbletea` example `examples/clickable/main.go`; `lipgloss/layer.go`
`Compositor.Hit`, layer.go:289-306).

String-concatenated views do not know where their components sit on screen.
Component positions are implicit in newline placement inside format strings, so
any hit-testing against such views must reverse-engineer row offsets from the
format strings by hand. Those offsets are:

- fragile: any layout change (dynamic header height, error text, extra status
  lines, style frame changes) silently invalidates them;
- duplicated: every hand-derived constant re-encodes a fact the renderer
  already knows;
- unmeasured: component heights and frames should come from the rendered
  output (`lipgloss.Height`/`Width`) or from compositor flattening, not from
  reading source code.

The header row height in particular is dynamic, so hardcoded offsets like
"content starts at screen row 1" are wrong as soon as the header wraps or
grows.

## What the v2 stack provides and what was not used

- `lipgloss.Layer` with `ID()`, `X()`, `Y()`, `Z()`, `AddLayers()` (nesting)
  — `lipgloss/layer.go:51-90`.
- `Compositor.Hit(x, y) LayerHit` returns the top-most z-ordered layer
  containing a point, with ID and measured bounds — `layer.go:289-306`.
- `Compositor.flatten()` measures content and computes absolute positions
  recursively on every render — `layer.go:254-273`. Dynamic sizes and resizes
  are handled by construction.
- `tea.View.OnMouse` converts mouse events into app-dispatchable messages;
  the official pattern is an `OnMouse` hook that emits a layer-hit message
  with the hit layer's ID (`examples/clickable/main.go`).

The repo uses layers exactly once: `dialog.go render()` composites the dialog
overlay with `NewLayer`/`NewCompositor`, for rendering only, without `Hit`.

## The intended architecture

- Each view composites its interactive components as ID'd layers:
  - chat: `chat.messages` and `chat.input`
  - info: one layer per tab plus `info.content`
  - list: `list.table` and `list.input`
- Root sets `MouseMode` and an `OnMouse` that emits a layer-hit message.
- Root `Update` dispatches on the layer ID, which routes wheel scrolling and
  click-to-focus to whatever is under the pointer, regardless of keyboard
  focus.
- Dialogs unify under the same mechanism: a hit on a dialog layer routes to
  the dialog manager, removing the dialog special case.

## Interim state

An interim zone-based hit-testing implementation
(`pkg/agent/cmd/tui/mouse.go`, zone registration in `chat.go`, `list.go`,
`info.go`, capture in `root.go`) was added before this gap was understood. It
contains the fragile hand-derived offsets described above. It is a stopgap and
should be replaced by the layered architecture, then removed.

## Sources

- `docs/working/charm-v2-report.md` (upgrade scope; layers mentioned only as
  dialog primitives, lines 33 and 222)
- `docs/working/charm-v2-missed-changes.md` (audit placing this gap among the
  other missed v2 changes)
- `.extern/charmbracelet/lipgloss/layer.go`
- `.extern/charmbracelet/bubbletea/examples/clickable/main.go`
- `.extern/charmbracelet/bubbletea/mouse.go`, `tea.go` (`OnMouse`, `MouseMode`)
