# Pointer routing in pkg/tui

Second opinion on the shell's mouse handling. Scope: `pkg/tui/shell/app.go`,
`pkg/tui/core/{frame,input,dialog,page,keymap}.go`, the three `HandleMouse`
implementations, `pkg/agent/cmd/tui/views/{root,chat}.go`, the old
`utils/layout.go`, `.extern/charm/lipgloss/layer.go`, and `docs/refs/charm/`.

## 1. Current behavior

Every pointer event reaches exactly one place. `App.Update` returns early on
`tea.MouseMsg` (`shell/app.go:202-206`); the only delivery path is `View.OnMouse`
→ `LayerHitMsg` → `App.updateHit` (`shell/app.go:505-517`). From there the shell
decides what happens:

| # | Where | What the shell decides |
|---|---|---|
| a | `View`, `shell/app.go:552-565` | While a dialog is open, sets every page and chrome layer's ID to `""`. `Compositor.Hit` ignores ID-less layers, so rendering defines who is reachable. |
| b | `OnMouse`, `shell/app.go:574-590` | Click landing on an empty ID returns `nil`. Blank space, padding, and any region without an ID are dropped. |
| c | `updateHit`, `shell/app.go:506-510` | `if a.dialogs.IsOpen() { return a, nil }` — dialog open swallows all pointer hits. |
| d | `updateHit`, `shell/app.go:511-517` | Page must implement `core.MouseHandler`; otherwise the hit is silently dropped. |
| e | per page | `HandleMouse` is `switch id { ... }` (`sessions.go:265`, `chat.go:211`; `info.go` has none). Regions are unexported string constants; no widget below a page can own a rectangle. |

The dialog case is a concrete defect, not a phase note. The palette cannot scroll
its list or have an entry clicked, and the list dialog cannot be clicked. Two
points drop it independently: `updateHit` in the shell, and
`DialogManager.Update`'s `case tea.MouseMsg, LayerHitMsg: return nil`
(`core/dialog.go:150-157`). `List.Update` already forwards non-key messages to
its viewport (`components/dialogs/list.go:78-95`); that path is unreachable for
mouse input.

## 2. The old tree was not a component stack either

<!-- I didn't say it was a stack, I said clicks were handled locally, not with a global hit detection layer that it sounds like shell/runtime is - I wonder if this whole thing is poor prose, naming, and explanation by clankers... -->

`views/root.go:370-384`:

```go
case utils.LayerHitMsg:
    var cmd tea.Cmd
    switch {
    case msg.ID == dialogs.LayerID:
        cmd = m.dialogs.Update(msg.Mouse)
    case msg.ID == rootLayerHeader:
        // ignore
    default:
        if h, ok := m.curr.(utils.MouseHandler); ok {
            cmd = h.HandleMouse(msg.ID, msg.Mouse, msg.RelX, msg.RelY)
        }
    }
```

and `chat.go:153-215` is `switch id { case chatLayerMessages: ... case
chatLayerError: ... case chatLayerInput: ... }`. Same shape as the new tree: a
hit produces an ID, an ID is switched on twice (root, then page), the page looks
up its own constants. There was no down-then-up propagation.

Three things the old tree had that the new one lost:

- Dialogs received the pointer message (`m.dialogs.Update(msg.Mouse)`), by
their own layer ID.
- The page that drew the layers owned the ID set and the dispatch, so adding a
region was a local edit.
- `HandleMouse` was part of the `MouseHandler` interface every view implemented;
a missing handler was a compile error, not a runtime drop.

What the new shell adds beyond that is policy: ID clearing in `View`, the
`IsOpen` early return, and the capability gate.

## 3. The reference docs prescribe the same shape

<!-- The reference docs may not be correct and need to be revisited -->

- `docs/refs/charm/tui-architecture.md` §3 lists
  `mouseHandler interface{ HandleMouse(id string, msg tea.MouseMsg, relX, relY int) tea.Cmd }`
  and §2 the `OnMouse` closure producing `LayerHitMsg{ID, Mouse, RelX, RelY}`.
- `docs/refs/charm/lipgloss.md` ("The pointer-routing pattern"): "`Update` then
  dispatches on the layer ID. … Semantic, stable layer IDs are the routing keys."
- `tui-architecture.md` §5 rule 1: "If a modal dialog is open → dialog consumes
  everything." §4 assigns "consume-all input" to `DialogManager`.
- `docs/refs/charm/components.md` ("Where Bubbles ends"): Bubbles has no
  `mouse-zone routing (viewport wheel only)`. `messages-and-keys.md` says the
  same for table/textarea.

Consequences:

1. The implementation follows the doc. The defect at §1(c) is the doc's
   recommendation, so a change to the code also has to change §3/§5/§6 of
   `tui-architecture.md`.
2. "Consumes everything" is about delivery: the dialog gets the input, the page
   does not. `updateHit` returning `nil` means the dialog never receives it, so
   the current code violates the rule as written.
3. `tui-architecture.md` §6 argues against a target tree: "Keyboard focus is app
   state … pointer routing is geometry (which layer is under the cursor). Keep
   them separate … Routing on layer IDs from both paths unifies dialogs, panes,
   and pages." Answer: a target tree is also geometry — a child's rect is inside
   its parent's; the chain is deepest-first by containment. It adds no focus
   state, because the target is computed from the coordinate on every event. The
   exception is pointer capture for drag (§5.3), where the press target
   outlives the press; that is focus-like for a duration and should be recorded
   as the exception.

## 4. Constraints

- Only the root returns `tea.View`, and `OnMouse` runs against the last rendered
  frame. Coordinate → target conversion has to happen at the root: it is the
  only party with both the coordinate and the frame. The shell already records
  absolute layer offsets for cursors (`core.Offsets`, `core.StackLayers`).
- `lipgloss.Layer.layers` is unexported; the public surface is `AddLayers`,
  `GetLayer(id)`, and parent-relative `GetX/GetY` (`.extern/charm/lipgloss/layer.go:24,
  46-110`). `Compositor.Hit` is a flat scan of a z-sorted slice returning the
  first ID-bearing layer whose bounds contain the point (`layer.go:256-273`).
  There is no child accessor and no deepest-child hit.
- There is no pointer capture. Motion is reported at whatever is under the
  pointer.

None of these blocks a tree with bubbling; they mean the tree is app-owned. The
lipgloss layer tree stays the draw/z-order structure, and a target's rect is the
measured bounds of the layer it names, so drawn and clickable geometry cannot
diverge.

## 5. Proposed design

### 5.1 Target tree and dispatch

```go
// core/pointer.go
type Target struct {
    ID       string                    // "page.agent.chat.input"
    LayerIDs []string                  // layers covered; nil = parent's bounds
    OnEvent  func(PointerEvent) bool   // true = handled, stop bubbling
    Children []*Target
}

type PointerEvent struct {
    Mouse       tea.MouseMsg
    X, Y        int // absolute frame cell
    RelX, RelY  int // relative to this target
}

// Dispatch starts at the deepest target under the pointer and walks up until a
// handler returns true.
func Dispatch(root *Target, ev PointerEvent) (handled bool, cmd tea.Cmd)
```

Root step: ask `comp.Hit` for the layer ID, find the deepest `Target` whose
`LayerIDs` include it (comparing rects only when a target names no layer set),
call `Dispatch`.

### 5.2 Effect on existing code

- Removal of the ID-clearing block in `View` (`shell/app.go:552-565`).
  Reachability no longer depends on what is drawn.
- Removal of `updateHit`'s `IsOpen` early return and `DialogManager.Update`'s
  mouse drop. A modal becomes a barrier target that returns true for events
  outside the dialog; clicks inside a dialog bubble to its own children.
- Removal of the `MouseHandler` type-assertion gate. A page without targets
  contributes none; the event bubbles to the shell, which does nothing.
- Unknown regions resolve after the chain rather than before it.
- Widgets inside a page (palette viewport, transcript selection, list rows)
  register targets; the page stops switching on its children's IDs.
- Layer ID constants become internal to the package that draws the layers.

### 5.3 Pointer capture

Selection drag and double-click need a grab: on a handled press, remember the
target and deliver motion and release to it until release. The grab must be
cleared on navigation, resize, and dialog open. Decide whether the grab lives in
`core` or is a handler convention. There is no grab today.

### 5.4 Events nobody handles

`App.Update` currently drops all raw mouse messages. With a chain, decide the
outcome for wheel over chrome, hover, and right-click, and test it. Do not leave
it to whichever ancestor happens to see the event first.

## 6. Costs

- **Runtime dispatch path.** To learn what a click does, all handlers on the
path must be read, versus one `switch`. Mitigations: a debug helper that prints
the handler path for a coordinate; per-page tests asserting the path for three
points (inside a child, on its border, outside) so an accidental `true` shows as
a diff; leaf handlers return `true` only when they act.
- **Relative coordinates per ancestor.** The page currently maps
`viewport.YOffset() + relY - headRows` (`sessions.go:265`, tested in
`sessions_click_test.go`). That mapping moves to the region that draws the rows,
next to the border contract. Correct, but a move.
- **State that did not exist.** Pointer capture and the double-click window
(§5.3).

## 7. Decisions before implementing

1. Target tree in `core` built by pages, or an opaque subtree per page with only
   the root visible to the shell? Prefer `LayerContributor` returning the tree so
   layers and targets are one object; do not add a third registration list.
2. Modal barrier: a shell-owned node or a dialog-contributed one? Either way,
   the outcome of a click outside the dialog must be explicit (swallow, close,
   bubble) and tested.
3. Hit test: keep `comp.Hit` for the top layer and use target rects for the
   chain, rather than reimplementing z-order.
4. Scope: this change now, or alongside the port? See §8.

The key path has the same shape of problem and is out of scope here:
`core.EditorClaimed` switches on `code 'd','k','q'` and `core.HelpKeyMatches`
special-cases `ctrl+?` by ID (`core/keymap.go:55-97`). A scope chain would remove
both. Do not land pointer changes in a way that fixes the key path's current
shape.

## 8. Sequencing

`tui-sketch-port-chat-report.md` Phase D lists `HandleMouse` among the
capabilities each ported page keeps, and says to keep the click mapping from
`sessions_click_test.go`. A port done to that text copies the flat switch into
three pages and `components/selection`. The dispatch change should land before
Phase D, for the same reason the report argues the module handler contract
should land before Phase B.

| File | Change |
| --- | --- |
| `pkg/tui/core/pointer.go` (new) | `Target`, `PointerEvent`, `Dispatch`, grab state |
| `pkg/tui/core/frame.go` | `LayerHitMsg` removed or internal to `OnMouse`; add absolute-rect reporting beside `Offsets` |
| `pkg/tui/core/page.go` | `MouseHandler` replaced by a target contributor; one contract with `LayerContributor` |
| `pkg/tui/core/dialog.go` | `DialogManager.Update` stops dropping mouse; barrier target; `IsOpen` no longer a dispatch gate |
| `pkg/tui/shell/app.go` | Delete the `tea.MouseMsg` swallow, the `IsOpen` early return, the capability gate, the ID-clearing block; add the cursor→target lookup and `Dispatch` call |
| `pkg/tui/modules/agent/{sessions,chat,info}.go` | Build target subtrees; move the row mapping next to the rows |
| `pkg/tui/components/{dialogs,palette}` | Entries/rows as targets; `List.Update`'s viewport path receives mouse |
| Tests | Leaf wins; parent decline bubbles; barrier claims; unhandled space is a no-op after the chain; dialog clickable; wheel in palette; `sessions_click_test.go` retained and driven through `Dispatch` |

Docs to change in the same work:

| Doc | Current text | Change |
| --- | --- | --- |
| `tui-architecture.md` §3 | `mouseHandler` interface | region declares a handler, unhandled bubbles |
| `tui-architecture.md` §5 rule 1 | modal consumes everything | keep rule, add: the dialog receives it; the shell never drops it |
| `tui-architecture.md` §6 | pointer routing is geometry via layer IDs | target tree is also geometry; pointer grab is the documented exception |
| `lipgloss.md` pointer pattern | layer IDs are the routing keys | ID names the drawn region; reachability is not the ID's job |
| `tui-sketch-port-chat-report.md` §2.1, §3.4, Phase D | `HandleMouse` retained; error line "not clickable and has no layer ID" | mark superseded |

One piece of supporting evidence for the change, from §3.4 of the port report:
the old chat had a click-to-copy error line (`chat.go:190-198`, `chatLayerError`).
The new tree lost it because the shell's status bar has no layer ID. A region's
clickability being encoded in whether it was given an ID is the cost of the
current design.

## 9. Summary

- The complaint is valid: a click should reach the most specific region that
  handles it, and unhandled clicks should go up.
- The old tree did not work that way; it was an ID switch in two functions. The
  new part is the shell-side policy — ID clearing, the `IsOpen` return, the
  capability gate — and the dialog mouse drop.
- `docs/refs/charm/` recommends the ID switch and needs the same correction.
- The shell keeps the hit test; the tree decides who the hit reaches. A modal is
  a node that claims the event, not an `if` in `Update`.
