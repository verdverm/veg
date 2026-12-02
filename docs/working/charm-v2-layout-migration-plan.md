# Charm v2 Layout Migration Plan

Detailed specification of the layout/mouse architecture change required by
the Charm v2 upgrade: migrating the TUI from string-assembly layout to the
v2 layer/compositor architecture. This document supersedes the zone-based
mouse handling described in section 2 and expands
`docs/working/charm-v2-layout-mouse-gap.md` into an actionable plan.

Companion documents: `docs/working/charm-v2-missed-changes.md` (the
exhaustive v2 change audit; its items are absorbed into section 6 below)
and `docs/research/tui-test-validation.md`.

All framework claims below were verified against the pinned dependency
sources, not summaries:

- `charm.land/bubbletea/v2@v2.2.0` (module cache and `.extern/charmbracelet/bubbletea`)
- `charm.land/bubbles/v2@v2.2.2`
- `charm.land/lipgloss/v2@v2.1.1`

## 1. The missed change

Charm v2 is not an API rename. It changed the rendering contract:

| Concern | v1 model | v2 model |
| --- | --- | --- |
| View output | `View() string`, layout by `\n` and `fmt.Sprintf` | `View() tea.View`, a structured object: `Content`, `Cursor`, `MouseMode`, `OnMouse`, `AltScreen` |
| Layout | caller concatenates strings; positions implicit | `lipgloss.Layer` (ID/X/Y/Z, nested) + `Compositor` measures content and computes absolute bounds on every render |
| Overlays | string splicing | layers with z-order, drawn by the compositor |
| Mouse | app-level convention | `View.MouseMode` enables reporting; `View.OnMouse` hook runs against the last rendered view; `Compositor.Hit(x, y)` returns the top-most ID'd layer at a point |

The upgrade ported the API surface (import paths, `tea.View`, `KeyPressMsg`,
option constructors, styles) and left the v1 layout architecture in place.
Mouse support was then bolted on with hand-derived screen-row offsets, which
is exactly the class of code the v2 layout system exists to eliminate.

### Framework facts (verified)

- `lipgloss/layer.go`: `Layer` is pure data (content, x, y, z, children).
  `NewCompositor(...)` flattens the tree, measures each layer with
  `Width(content)`/`Height(content)`, computes absolute bounds recursively
  (`flattenRecursive`), sorts by z, and indexes layers by ID.
- `Compositor.Hit(x, y) LayerHit` walks highest-z first and returns the ID and
  measured bounds of the top-most ID'd layer containing the point. Layers
  with empty IDs are ignored.
- `Compositor.Render()` draws all layers onto a canvas sized to the union of
  layer bounds.
- `bubbletea/tea.go:84-126`: `View.OnMouse func(MouseMsg) Cmd` is stored with
  the rendered view; `cursed_renderer.go` `onMouse` invokes the hook from the
  last rendered view, so hit-testing always references the frame the user is
  looking at. No stale-geometry bookkeeping is needed in the model.
- Reference implementation: `bubbletea/examples/clickable/main.go`. Pattern:
  build ID'd layers, `comp := lipgloss.NewCompositor(root)`,
  `v.OnMouse` returns a `LayerHitMsg{ID, Mouse}` command from `comp.Hit`,
  `Update` dispatches on the ID. Drag, hover, click, and release are all
  routed this way, including dialogs.
- `bubbles/viewport/viewport.go:693-716`: the v2 viewport handles
  `tea.MouseWheelMsg` natively (`MouseWheelEnabled`, `MouseWheelDelta`,
  including horizontal wheel). Forwarding the mouse message to
  `viewport.Update` is sufficient; manual `ScrollUp/ScrollDown` wrappers are
  redundant.
- `bubbles/table` and `bubbles/textarea` have no mouse handling (verified by
  grep). Wheel over the table maps to `MoveUp/MoveDown`; wheel over the
  textarea must be synthesized as up/down key presses (its internal viewport
  is unexported).

## 2. Current state, per file

### 2.1 String-assembly layout (the root problem)

- `pkg/agent/cmd/tui/chat.go` `View()`:
  `fmt.Sprintf("%s\n\n%s\n%s\n%s\n%s", viewport, msg, activity, chatStatus, textarea)`
  then wrapped in `chatStyle` (which has `BorderTop(true)`). Component
  positions exist only as newline counts inside a format string.
- `pkg/agent/cmd/tui/list.go` `View()`:
  `baseStyle.Render(table) + "\n"`, optionally
  `fmt.Sprintf("%s\n%s", input, t)`. `baseStyle` is a full normal border.
- `pkg/agent/cmd/tui/info.go` `View()`: `strings.Builder` accumulation of a
  tab row, `"\n"`, then `windowStyle.Render(viewport)`, wrapped in `docStyle`.
- `pkg/agent/cmd/tui/root.go` `View()`: header string (`JoinHorizontal` of
  status + title), `"\n"`, then `curr.View().Content` appended. Header height
  is implicitly 1 row; nothing measures it.
- `pkg/agent/cmd/tui/dialog.go` `render()`: the only compositor use in the
  repo. Two anonymous layers (base z0, dialog z1), no IDs, no `Hit`. Dialogs
  are a special case everywhere else (`m.dialogs.active != nil` checks in
  key handling and in the interim mouse path).

### 2.2 Interim mouse code (to be deleted)

Unstaged diff plus untracked `pkg/agent/cmd/tui/mouse.go`:

- `mouse.go`: `mouseZone` struct, `mouseZoneProvider` interface
  (`mouseZone() mouseZone`), `inZone`, `Model.updateMouse` with dialog
  special-casing and blanket consumption of motion/release events.
- `root.go`: `zones *mouseZone` field, capture in `View()`, early-return
  dispatch in `Update()`, `view.MouseMode = tea.MouseModeCellMotion`.
- `chat.go`: `mouseZone()`, `routeWheel`, `routeClick`, `viewportRows`,
  `scrollViewport`. Hardcodes "viewport starts at screen row 1".
- `list.go`: `mouseZone()` with `y <= inputH` sort-input arithmetic.
- `info.go`: `mouseZones() []mouseZone` with tab re-rendering and
  `windowStyle.GetVerticalFrameSize() / 2` frame guessing.

Concrete defects already present in this interim code, demonstrating why the
approach is wrong:

1. **The chat offsets are off by one.** `chatStyle` has `BorderTop(true)`, so
   the rendered viewport starts at screen row 2 (header row 0, border row 1),
   not row 1 as `viewportRows()` claims. Wheel events on the first viewport
   row hit the border; clicks near the input boundary are misrouted.
2. **The info zones are dead code.** The provider interface requires
   `mouseZone() mouseZone`; `infoModel` only defines `mouseZones() []mouseZone`.
   The type assertion in `root.go` never succeeds for info, so info has no
   mouse support at all despite the code existing.
3. **The list zone ignores the `baseStyle` border frame** around the table.
4. Every offset re-encodes a fact (header height, border rows, padding) that
   the renderer already computes, and silently breaks when any of them
   changes. The header is dynamic (title + error text) and will wrap.

## 3. Target architecture

One compositor per frame, built in `root.View()`, containing ID'd layers for
every interactive region. Mouse routing is `OnMouse` + `Hit` + a
`LayerHitMsg` dispatched in `root.Update()`. Dialogs are layers in the same
tree, not a special case.

```
root layer (no ID, background/base)
├── "header"            (root status + title row, measured height)
├── view layers         (from the active view, positioned below header)
│   ├── chat:  "chat.messages", "chat.status", "chat.input"
│   ├── list:  "list.input" (only in sort mode), "list.table"
│   └── info:  "info.tab.0".."info.tab.N", "info.content"
└── "dialog"            (only when open, highest z, centered)
```

### 3.1 New file: `pkg/agent/cmd/tui/layout.go`

Replaces `mouse.go`. Contents:

```go
// layer IDs
const (
    layerHeader   = "header"
    layerDialog   = "dialog"
    layerChatMsgs = "chat.messages"
    layerChatStat = "chat.status"
    layerChatIn   = "chat.input"
    layerListTab  = "list.table"
    layerListIn   = "list.input"
    layerInfoTab  = "info.tab."   // + strconv.Itoa(i)
    layerInfoBody = "info.content"
)

// LayerHitMsg is emitted by View.OnMouse after Compositor.Hit.
type LayerHitMsg struct {
    ID    string
    Mouse tea.MouseMsg
}

// layerProvider is implemented by views that compose as layers.
type layerProvider interface {
    // Layers returns the view's content layers, positioned relative to
    // (0, 0) of the view area. The root offsets them below the header.
    Layers() []*lipgloss.Layer
}
```

Notes:

- `Layers()` replaces the string-returning composition role of `View()`.
  Views keep `View() tea.View` for the `tea.Model` interface, but root no
  longer concatenates `curr.View().Content`; it calls `Layers()` and
  composites. (Alternative: keep `View()` as the sole entry point and have
  it return layers via a side channel - rejected, it reintroduces hidden
  state.)
- Vertical stacking inside a view is computed from measured content
  (`lipgloss.Height(rendered)`), in one place per view, not from constants.
  A small helper `stackLayers(layers ...*lipgloss.Layer)` that sets each
  layer's Y to the cumulative measured height of the previous ones removes
  even that repetition.

### 3.2 `root.go`

Delete:

- `zones *mouseZone` field.
- The `m.updateMouse(msg)` early-return block in `Update()`.
- The zone capture block in `View()`.
- The header `doc.WriteString` / `curr.Content` concatenation.

Add / change:

- `View()`:
  1. Render the header string as today, wrap in
     `lipgloss.NewLayer(header).ID(layerHeader)`.
  2. `headerH := lipgloss.Height(header)` - measured, not assumed 1.
  3. Get `layers := m.curr.(layerProvider).Layers()`, offset each by
     `Y(headerH)` (or nest them under a container layer placed at
     `Y(headerH)`; nesting keeps view-local coordinates intact and is the
     cleaner option).
  4. If `m.dialogs.active != nil`, get the dialog layer from the dialog
     manager (section 3.6) and add it with the highest z.
  5. `comp := lipgloss.NewCompositor(rootLayer)`.
  6. `v := tea.NewView(comp.Render())`, `v.AltScreen = true`,
     `v.MouseMode = tea.MouseModeCellMotion`.
  7. `v.OnMouse = func(msg tea.MouseMsg) tea.Cmd { ... comp.Hit(x, y) ...
     return LayerHitMsg{ID, Mouse} }` exactly as the clickable example.
     The closure captures `comp`, which is the frame being rendered; the
     renderer guarantees it is the frame hit-tested.
- `Update()`: add a `case LayerHitMsg:` that dispatches on ID prefix:
  - `layerDialog` -> `m.dialogs.update(msg.Mouse)` (dialog mouse handling;
    initially consume-only, matching current behavior).
  - `layerHeader` -> ignore.
  - otherwise -> forward to the active view via a new
    `mouseHandler` interface: `HandleMouse(id string, msg tea.MouseMsg) tea.Cmd`.
  - Keep the existing tick/sequence discipline: return
    `tea.Sequence(cmd, tickCmd)` consistent with the other branches.
- Sizing decision (explicit, do not silently change): `WindowSizeMsg`
  currently sets `m.height = msg.Height - 1` and `m.width = msg.Width - 1`.
  The compositor sizes itself to layer bounds, so the `-1` shrink becomes
  unnecessary. Preserve it during migration to keep frames byte-identical,
  then remove it in a follow-up with visual verification. Record whichever
  choice is made here.

### 3.3 `chat.go`

Delete: `mouseZone()`, `routeWheel`, `routeClick`, `viewportRows`,
`scrollViewport`, and the `vp.MouseWheelDelta = 3` line if the native
viewport default (3, verified in `viewport.go:151`) is acceptable.

Add `Layers()`:

```go
func (m *chatModel) Layers() []*lipgloss.Layer {
    // prompt styling as today
    msgs := lipgloss.NewLayer(m.viewport.View()).ID(layerChatMsgs)
    status := lipgloss.NewLayer(strings.Join([]string{
        m.root.msg, m.activity, m.chatStatus,
    }, "\n")).ID(layerChatStat)
    input := lipgloss.NewLayer(m.textarea.View()).ID(layerChatIn)
    return stackLayers(msgs, status, input) // Y from measured heights
}
```

- The `chatStyle` border-top becomes either a styled background layer or a
  border on the messages layer; whichever is chosen, its rows are part of
  the measured content and can never desync hit bounds.
- `CHAT_HEIGHT_TRIM_LENGTH = 6` and the `viewport.SetHeight(...)` arithmetic
  in `Update()` remain the sizing source for the components themselves
  (bubbles components need explicit heights). The layout change does not
  require touching them, but the magic 6 should be re-derived from the
  status block's measured height in a follow-up; note it, do not bundle it.

Add `HandleMouse(id string, msg tea.MouseMsg) tea.Cmd`:

- `layerChatMsgs`:
  - `tea.MouseWheelMsg`: forward the message to `m.viewport.Update(msg)` -
    native wheel handling, including horizontal. Delete the manual
    ScrollUp/ScrollDown wrappers.
  - `tea.MouseClickMsg` (left): `m.textarea.Blur()`.
- `layerChatIn`:
  - wheel: synthesize `tea.KeyPressMsg{Code: tea.KeyUp/KeyDown}` into
    `m.textarea.Update` (textarea has no wheel support; keep the existing
    synthesis approach, it is correct).
  - click: `m.textarea.Focus()`.
- `layerChatStat`: ignore.

### 3.4 `list.go`

Delete: `mouseZone()`.

Add `Layers()`:

- `list.input` layer only when `m.mode == "sort"`, then `list.table` layer
  (`baseStyle.Render(m.table.View())`), stacked with measured heights.
- The border stays inside the table layer's content; its frame is measured,
  not guessed.

Add `HandleMouse`:

- `layerListTab`: wheel -> `m.table.MoveDown(3)` / `MoveUp(3)` (table has no
  native wheel; keep this mapping). Click -> no-op for now (row selection by
  click is a feature decision, not part of this migration).
- `layerListIn`: click -> `m.input.Focus()`. Wheel -> ignore.

### 3.5 `info.go`

Delete: `mouseZones()` (dead code today, section 2.2 item 2).

Add `Layers()`:

- One layer per rendered tab, ID `layerInfoTab + strconv.Itoa(i)`, positioned
  by cumulative measured tab widths (X stacking; `lipgloss.Width(rendered)`).
- `info.content` layer: `windowStyle.Render(m.viewport.View())` below the tab
  row, Y from the measured tab-row height. The `windowStyle` frame is inside
  the layer content; if wheel should only scroll when over the inner
  viewport, the content layer can be split into frame (no ID) + inner
  viewport (ID'd) - optional refinement, not required for correctness of
  scroll routing.

Add `HandleMouse`:

- `info.tab.N`: click -> set `m.activeTab = N`, `m.renderTab()`.
- `layerInfoBody`: wheel -> forward to `m.viewport.Update(msg)` (native).

### 3.6 `dialog.go`

Change `render(base string, width, height int) string` to:

```go
// layer returns the centered dialog layer, or nil when no dialog is open.
func (d *dialogManager) layer(width, height int) *lipgloss.Layer {
    if d.active == nil { return nil }
    d.active.SetSize(width, height)
    content := d.active.View()
    if content == "" { return nil }
    x := max(0, (width-lipgloss.Width(content))/2)
    y := max(0, (height-lipgloss.Height(content))/2)
    return lipgloss.NewLayer(content).ID(layerDialog).X(x).Y(y).Z(1)
}
```

- Root adds this layer to the same compositor. Because `Hit` walks highest-z
  first, a click on the dialog returns `layerDialog`; clicks outside the
  dialog bounds fall through to the view layers underneath. Decision
  (explicit): current interim behavior consumes ALL mouse events while a
  dialog is open. The layer architecture makes "click outside closes /
  passes through" trivial, but preserving consume-all is the conservative
  default: while a dialog is open, root can either (a) only register the
  dialog layer plus an ID'd full-screen backdrop layer that swallows hits,
  or (b) dispatch non-dialog hits normally. Choose (a) for parity, note (b)
  as the follow-up.
- `dialogs.update` gains mouse message handling (initially consume-only).
- The `m.dialogs.active != nil` special case disappears from the mouse path
  entirely; it remains in key handling (out of scope here).

### 3.7 Deletions summary

| File | Remove |
| --- | --- |
| `mouse.go` | entire file |
| `root.go` | `zones` field, `updateMouse` call, zone capture in `View` |
| `chat.go` | `mouseZone`, `routeWheel`, `routeClick`, `viewportRows`, `scrollViewport` |
| `list.go` | `mouseZone` |
| `info.go` | `mouseZones` |
| `dialog.go` | `render(base, ...)` string-compositing signature |

No hand-derived screen-row constant may remain. Grep acceptance check:
no `y: 1`, `subheight - 1` hitbox arithmetic, or `GetVerticalFrameSize() / 2`
in mouse-related code.

## 4. Message flow (after migration)

```
terminal mouse event
  -> bubbletea renderer calls lastView.OnMouse(msg)
  -> closure: comp.Hit(msg.Mouse().X, .Y) -> LayerHit{ID}
  -> cmd returns LayerHitMsg{ID, Mouse}
  -> root.Update: case LayerHitMsg
       "dialog"        -> dialogs.update(msg.Mouse)
       "header" / ""   -> ignore
       default         -> curr.(mouseHandler).HandleMouse(ID, msg.Mouse)
  -> view routes by ID: viewport.Update(wheel) / table.Move / focus / tab switch
```

No zone capture, no stale-frame reasoning, no dialog special case, no
per-view hitbox registration. Resize correctness is structural: the next
`View()` rebuilds and re-measures the compositor, and `OnMouse` always
belongs to the last rendered view.

## 5. Migration order

Each step builds and is visually checked before the next; the tree this
migration starts from contains the zone-based handling described in section
2 and is expected to compile before step 1 begins. If it does not compile,
fixing the compile errors is part of step 1. Interim code is deleted in the
same step that replaces it (no dead code left behind).

1. `layout.go`: IDs, `LayerHitMsg`, `layerProvider`, `mouseHandler`,
   `stackLayers`. Root compositor + `OnMouse` + `LayerHitMsg` dispatch,
   header as a measured layer. Views temporarily expose a single ID'd layer
   wrapping their existing `View().Content` so the tree is complete from
   day one.
2. Chat: real `chat.messages` / `chat.status` / `chat.input` layers,
   `HandleMouse`, delete chat zone code. Fixes the off-by-one border defect.
3. List: `list.table` / `list.input` layers, `HandleMouse`, delete list zone
   code.
4. Info: tab layers + content layer, `HandleMouse`, delete dead `mouseZones`.
5. Dialogs: `dialogManager.layer`, backdrop decision, delete `render(base)`
   and the mouse-path dialog special case.
6. Delete the zone-based mouse handling and the `zones` field (by this point
   nothing references them; if step 1 already removed the dispatch, this
   step is verification).
7. Update `docs/working/charm-v2-report.md` so its "Required changes" item
   list covers the layout/mouse architecture as a required item, alongside
   the API changes; this plan and the gap doc are its specification.

Validation per repo rules: `go install ./cmd/veg` and `veg version` only;
`gofmt` on changed files. Headless TUI tests are the right verification tool
for this refactor (see `docs/research/tui-test-validation.md`); any headless
harness constructs programs with `tea.WithWindowSize` (and
`tea.WithColorProfile` where color output is asserted). The validation set
must additionally cover paste routing, cursor visibility, and light/dark
re-render per section 6.

## 6. Required v2 behavior items absorbed from `charm-v2-missed-changes.md`

These are upgrade requirements, not layout-refactor steps. Each is assigned
so no audit finding is left without an owner. Item numbers refer to
`charm-v2-missed-changes.md`.

| Item | Requirement | Owner in this plan |
| --- | --- | --- |
| 1 (space) | Printable-key bindings match on `Code`/`Text`, never `" "` string matching | Acceptance criterion 8; standing rule for new bindings in `keymaps.go` |
| 2 (paste) | Paste handling defined for all three input states: focused (reaches textarea `Update`), blurred (explicit drop or forward - decision required), modal (no leak into background components) | Decision entry; test in the validation set |
| 3 (cursor) | Chat input cursor surfaced: set `View.Cursor` from the textarea's `Cursor()` in root `View()`, or record a virtual-cursor-only decision and verify both focus states | Decision entry; implemented in root `View()` with the compositor |
| 4 (downsampling) | Rendering glamour/lipgloss strings outside the program goes through `lipgloss.Writer` or a `colorprofile` writer; no current consumers, standing rule | Acceptance/standing rule |
| 5 (mouse API) | Mouse handling uses v2 message types and `View.MouseMode` exclusively; no v1 `MouseEvent`/action dispatch | Satisfied by sections 3-4; acceptance criterion |
| 6 (key fields) | Same rule as item 1 for shifted/international keys; verify chat input repeat behavior under a v2 terminal | Acceptance criterion 8 |
| 7 (removals/renames) | Checked: not applicable to veg call sites | none |
| 8 (test options) | Headless harnesses use `tea.WithWindowSize` / `tea.WithColorProfile` | Validation section |
| 9 (viewport features) | Selection-offset mapping evaluates `GetContent()`/`StyleLineFunc`/highlights and records the choice; `SoftWrap` evaluated against wrap-width plumbing | Decision entry for the selection-mapping work |
| 10 (bubbles) | `help` models constructed via `New` and sized via `SetWidth`; other components checked-not-applicable | Acceptance criterion 11 |
| 11 (glamour) | `WithWordWrap` re-verified when viewport width plumbing changes; no custom style JSON in use | Note on the selection-mapping decision |

## 7. Acceptance criteria

1. No view composes layout with `fmt.Sprintf` newline strings or
   `strings.Builder` row accumulation; all positioning is layer X/Y from
   measured content.
2. Exactly one compositor per frame, built in root, containing header, view,
   and dialog layers.
3. Mouse routing is exclusively `OnMouse` -> `Hit` -> `LayerHitMsg` -> ID
   dispatch. `mouse.go` and all zone symbols are gone.
4. Wheel scrolls the chat viewport via native `viewport.Update` handling;
   chat input wheel synthesis and table Move mapping preserved.
5. Click-to-focus (chat input, list sort input) and tab clicks (info) work,
   including immediately after a resize and when the header wraps to more
   than one row.
6. Dialog open/close mouse behavior matches the chosen parity decision
   (section 3.6), with no `dialogs.active` check in the mouse path.
7. The chat border-top off-by-one and the dead info zones are gone as a
   consequence of the architecture, not patched.
8. No printable-key binding matches a key via `msg.String()` against `" "`
   or other printable strings (missed-changes items 1, 6).
9. Paste behavior is defined and tested for focused, blurred, and modal
   states (missed-changes item 2).
10. The chat input cursor is visible in focused and blurred states, via
    `View.Cursor` or a recorded virtual-cursor-only decision
    (missed-changes item 3).
11. `help` models are constructed and sized via the v2 `New`/`SetWidth` API
    (missed-changes item 10).

## 8. Related v2 gaps noticed during this audit (separate decisions)

Not part of this migration, recorded so they are not lost:

- `View.Cursor` is never set. In v2 the terminal cursor is renderer metadata
  (`tea.View.Cursor`); the chat textarea's cursor position/blink is not
  currently surfaced, so the hardware cursor is absent in chat input.
- The `WindowSizeMsg` `-1` shrink on both dimensions (section 3.2).
- `CHAT_HEIGHT_TRIM_LENGTH = 6` magic constant (section 3.3).

## Sources

- `docs/working/charm-v2-layout-mouse-gap.md` (problem record)
- `docs/working/charm-v2-report.md`, `charm-v2-plan.md` (original upgrade scope)
- `docs/research/tui-test-validation.md` (headless validation approach)
- `.extern/charmbracelet/bubbletea/examples/clickable/main.go` (reference pattern)
- `.extern/charmbracelet/lipgloss/layer.go` and module cache
  `charm.land/lipgloss/v2@v2.1.1/layer.go` (Layer, Compositor, Hit, Render)
- module cache `charm.land/bubbletea/v2@v2.2.0/tea.go:84-126`,
  `cursed_renderer.go` `onMouse` (View struct, OnMouse dispatch)
- module cache `charm.land/bubbles/v2@v2.2.2/viewport/viewport.go:693-716`
  (native wheel), `table/table.go`, `textarea/textarea.go` (no mouse support)
- veg files audited: `pkg/agent/cmd/tui/{root,chat,list,info,dialog,mouse,styles}.go`