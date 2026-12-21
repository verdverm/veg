# Code Review: `pkg/tui/components/flex/box.go` — simplification pass (HEAD bba7dbb)

Scope: the `layerSpec`/metadata removal refactor. Model change: `Box.Children` went from `[]*lipgloss.Layer` (flex/size smuggled through ID-encoded `layerSpec` + global maps) to `[]any` of `*Box | *lipgloss.Layer`, with `*Box` children sized by the parent via `SetSize` and snapshotted through `View()`.

The direction is right — the `readSpec`/`writeSpec` string-encoding, the three global maps (`arrangedSizes`, `originalSizes`, `layerSpecs`), and the `*child = *layer` mutation hack are all gone. But the simplification dropped one input and the tests still read the old contract. Plus the `agent` module no longer builds.

## Test status (verified)

```sh
go test ./pkg/tui/components/flex/   # compiles; 5 failures
go build ./pkg/tui/modules/agent/    # build failure
```

All other packages and all golden/example tests pass.

---

## Findings

### F1 (blocker, box.go): flex children never get a cross-axis size

```go
for i, child := range b.Children {
    box, isBox := child.(*Box)
    if isBox && box != nil && box.Flex > 0 {
        flexTotal += box.Flex
        continue   // <-- skips crossSizes[i] entirely
    }
    ...
    crossSizes[i] = measure(child, !horizontal)
```

`continue` skips `crossSizes[i]`, so a flex child's cross size is `0`. Downstream:

- `width, height := sizes[i], crossSizes[i]` — a `*Box` flex child in a `DirRow` gets `SetSize(4, 0)`; `View()` bails on `height <= 0`; the composed layer content is `""`.
- Same for a flex child in a `DirColumn`: width 0, empty render.

Repro (scratch test, since removed): arrange of 12x3 over `[flex:1 box, nil, flex:2 box]` gives first box size `4 x 0`, view `""`; both returned layers have empty content.

This is the "calculations are off in Box" issue. Fix: compute `crossSizes[i]` for flex children before `continue` (measure + the `AlignStretch -> cross` branch). No golden currently nests unsized/flex boxes directly, so goldens should stay stable.

Related, smaller version of the same theme:

- F1a: positioning uses `crossOffset(measure(child, !horizontal), ...)` while sizing uses `crossSizes[i]`. After F1 is fixed these should agree; the old code consistently used `crossSizes[i]`. Use one value.
- F1b: a `*Box` child with neither `Flex` nor explicit `Width/Height` measures as 0 on both axes (`measure` returns the explicit fields) and silently collapses. The old layer path fell back to content size. Currently every golden nests boxes through `composed(box)` after an external `SetSize`, which papers over this. Decide: either `measure` of an unsized Box infers from children (like `Layers()` does at the root — see F5), or document that nested Boxes must be sized or given Flex.

### F2 (blocker, tests): 4 of the 5 failures read the old contract via `layerOf`

`layerOf(child any)` (golden_test.go) returns `lipgloss.NewLayer("")` for non-`*Layer` children — measuring a `*Box` child yields a silent blank instead of a type error. These tests were mechanically converted (`root.Children[i].GetX()` to `layerOf(root.Children[i]).GetX()`) but the assertions still expect the old metadata model where arranged sizes were reflected back onto the child layers:

| Test | Reads | Gets | Wants |
|---|---|---|---|
| `TestFlexChildrenShareRemainingMainAxis` | `layerOf(Box).content width` | 0 | 4 / 8 |
| `TestRepeatedArrangeIsStableAcrossResize` | same | 0 | `w/2`, `w-w/2` |
| `TestFlexRemainderGoesToLastFlexibleChild` | same | 0 | 2, 2, 4 |
| `TestLayersReturnsArrangedChildrenWithMetadata` | returned `Layers()` content width | 0 | 4 / 8 |

The main-axis math itself is correct (verified by trace): 12 distributes to 4/8 with flex 1/2; 11 to 5/6; 8 across three flex:1 gives 2/2/4 with remainder to last.

What needs to change in the tests:

- Assert on the arrangement contract, not layer content: `root.Children[i].(*Box).Width` (and `.Height` after F1). For `TestFlexChildrenShareRemainingMainAxis`, positions come from the returned layers of `Layers()` — layer X/Y is no longer mutated in place for `*Box` children.
- `TestLayersReturnsArrangedChildrenWithMetadata` wants returned-layer content widths 4/8. That cannot hold even with F1 fixed: `Box.View()` renders through `lipgloss.NewCanvas`, which (verified, lipgloss v2.1.1) does not pad short lines to canvas width — child `cell("two",4,3)` inside an 8-wide box renders 4-wide content. Under the new model the layer no longer carries the arranged size for Box children; assert `box.Width == 8` instead (and `layers[1].GetX() == 4` still holds).
- `layerOf` should hard-fail (or tests should type-assert) instead of returning a blank layer — it masked all four as `0` instead of "wrong type".

### F3 (design call, test): `TestLayersInfersUnspecifiedBoxSize` — stretch no longer pads

Fails with `stretched child height = 3, want 5`. The deleted `fit()` used to pad Layer content to the arranged cross size; in the new design Layer children are placed as-is and never resized (the transparent-composition stance the golden tests encode). Under that stance the assertion is obsolete: update it to expect 3 (content size) — stretch then only affects positioning — or reinstate content padding for `AlignStretch`, which contradicts the rest of the suite. Recommend: fix the test + rename, and state the stretch contract in `Box`/`AlignStretch` doc comments.

### F4 (blocker, callers): `pkg/tui/modules/agent` does not build

`Children []any` broke the two pages that treated children as layers directly:

- `chat.go:196-199` — `p.layout.Children[0].GetX()/GetY()` + `return p.layout.Children` as `[]*lipgloss.Layer`.
- `list.go:197-199,206` — same, plus `.GetContent()`.

These pages need a helper (e.g. a `flex.LayerChild(b, i)` asserting variant) or to consume `Box.Layers()` instead of reaching into `Children`. This is where "children are both inputs and positioned outputs" leaks: the pages rely on arrange mutating layer X/Y in place (true for `*Layer` children) and then re-wrap. Worth giving the pattern one named helper instead of per-page indexing.

### F5 (consistency): two auto-size paths that do not agree

`Layers()` infers root size when `Width/Height <= 0` (sum/max over `measure`), but `arrange` never infers for a nested `*Box` (F1b) and the inference ignores `Gap` entirely (row: `width += measure` only). Also the inference loop reads `*Box` children via their explicit fields, so a `Layers()` call on a root containing unsized flex boxes infers a too-small canvas. One measure/infer function, used by both paths.

### F6 (minor, box.go)

- Nil children still advance `pos += sizes[i] + gap + between` — each `nil` in a row consumes a real `gap`. Old code had the same quirk; now the type switch makes it trivial to skip nils entirely.
- `distributeFree(JustifyBetween)`: `free/(count-1)` silently loses the remainder; content stops short of the right edge by up to `count-2` cells. Old code identical — flagging, not regressing.
- `pos` adds a trailing `gap + between` after the last child. Harmless today; guard or comment.
- `*Box` children get anonymous layers from `View()` — `ID`/`Z` are not propagated to the composed layer. Fine for current goldens (they re-wrap via `composed()`), but hit-testing/mouse routing by ID over a nested Box tree will miss. Worth a doc note on `arrange`.
- Zero-dimension canvases do not clip as advertised: `NewCanvas(4,0).Compose(layer).Render()` returned the full 2-line content (verified on v2.1.1). `View()`'s `Width<=0 || Height<=0` guard is load-bearing — keep it, and do not "simplify" it away. Same check confirms canvas lines are not padded to canvas width, which several test expectations quietly assume.

---

## Recommended order

1. F1 in `arrange`: set `crossSizes[i]` for flex children (measure + stretch rule); align `crossOffset` input with `crossSizes[i]` (F1a).
2. F2/F3 test rewrite: assert `*Box` arrangement via `Box.Width/Height` and returned layer positions; make `layerOf` fail loudly on non-layers; fix the stretch expectation.
3. F4: add one accessor helper, update `chat.go`/`list.go` so `go build ./...` is green again.
4. F5/F6 as follow-ups; they do not block the suite.

No golden changes expected from 1-3 (goldens never nest unsized/flex `*Box` children; they pre-compose everything).

## Verification

```sh
go test ./pkg/tui/components/flex/ -v
go build ./...
veg env sync veg-cli-local   # full validation
```
