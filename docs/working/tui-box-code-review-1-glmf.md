# Code review: `pkg/tui/components/flex/box.go` (review 1, glmf)

Scope: commits `5215020`, `ecad3ed`, `bba7dbb` (the box simplification work) against the
reference implementation at `c42ca4d` ("restore flex layout and bordered tests") and the
upstream analogue `.extern/charm/x/pony/box.go`.

## Test status

```
go test ./pkg/tui/...
```

| Package | Status |
| --- | --- |
| `pkg/tui/components/flex` | **FAIL** — 5 failing tests |
| `pkg/tui` | ok |
| `pkg/tui/modules/agent` | **build failed** |
| everything else under `pkg/tui/...` | ok |

### 1. Build breakage: `pkg/tui/modules/agent`

The commit changed `Box.Children` from `[]*lipgloss.Layer` (c42ca4d) to `[]any`, which is
the right simplification (Box children are now `*Box` or `*lipgloss.Layer`), but the
module call sites were never migrated:

```
pkg/tui/modules/agent/chat.go:196:26: p.layout.Children[0].GetX undefined (type any has no field or method GetX)
pkg/tui/modules/agent/chat.go:196:57: p.layout.Children[0].GetY undefined (type any has no field or method GetY)
pkg/tui/modules/agent/chat.go:199:9: cannot use p.layout.Children (variable of type []any) as []*lipgloss.Layer value in return statement
pkg/tui/modules/agent/list.go:197:64: p.layout.Children[0].GetContent undefined (type any has no field or method GetContent)
pkg/tui/modules/agent/list.go:199:26: p.layout.Children[0].GetX undefined (type any has no field or method GetX)
pkg/tui/modules/agent/list.go:199:57: p.layout.Children[0].GetY undefined (type any has no field or method GetY)
pkg/tui/modules/agent/list.go:206:9: cannot use p.layout.Children (variable of type []any) as []*lipgloss.Layer value in return statement
```

Both files already own the pieces needed for the migration. `chat.go` (`Layers()` at line
193) rebuilds two layers in place; `list.go` (`relayout()` at line 197 and `Layers()` at
line 205) does the same. The migration is mechanical — type-assert the `any` to
`*lipgloss.Layer` before calling `GetX`/`GetY`/`GetContent`, and return the layer slice
via the same filtering helper the flex tests use — but it must land in the same commit
series as the API change.

Note: this breakage also hides `pkg/tui` coverage of the agent pages; the reported `ok`
for `pkg/tui` is not evidence those pages still work.

### 2. Failing tests in `pkg/tui/components/flex`

All five failures share one root cause (see §3.1), not five independent bugs:

| Test | Symptom |
| --- | --- |
| `TestLayersReturnsArrangedChildrenWithMetadata` | flex child widths = 0, want 4/8 |
| `TestLayersInfersUnspecifiedBoxSize` | stretched height 3, want inferred 5 |
| `TestRepeatedArrangeIsStableAcrossResize` | flex child widths = 0 for every width |
| `TestFlexRemainderGoesToLastFlexibleChild` | flex child widths = 0, want 2/2/4 |
| `TestFlexChildrenShareRemainingMainAxis` | flex child widths = 0, second child x = 0 |

Every failing assertion reads a **flex `*Box` child** through `layerOf(root.Children[i])`
or `lipglossWidth(layers[i])`. Every non-flex path (`*lipgloss.Layer` children, gap,
justify, align, nesting, golden files) passes.

## Design review

Overall direction is good. Compared to `c42ca4d`, this commit:

- deleted the `\x00veg:flex:` metadata-in-layer-ID hack, the `readSpec`/`writeSpec`
  string encoding, and the two package-level `map[*lipgloss.Layer][2]int` globals
  (`arrangedSizes`, `originalSizes`). All of that was stateful, fragile, and leaked
  between Boxes — removing it is the right call.
- replaced metadata-flex with `Box.Flex` + `Children []any`, so flex is a property of a
  container rather than a tag on a layer. This matches how the tests and the agent pages
  want to build layouts.
- dropped the `fit()` content-resize pass. Layers are now measured and positioned but
  never rewritten, which is honest about what a compositor does and matches
  `.extern/charm/x/pony/box.go`'s "shrink area, child lays itself out" philosophy.

But the simplification cut out the flex-distribution plumbing *and* the cross-axis
sizing of Box children together, and the rebuild is incomplete. The rest of this review
is the accounting.

## Correctness review of `box.go` (HEAD `bba7dbb`)

### 3.1 `crossSizes` is never computed for flex children (primary bug)

In `arrange()`, the measuring loop:

```go
for i, child := range b.Children {
    box, isBox := child.(*Box)
    if isBox && box != nil && box.Flex > 0 {
        flexTotal += box.Flex
        continue          // <-- skips crossSizes[i] for every flex child
    }
    sizes[i] = measure(child, horizontal)
    ...
    crossSizes[i] = measure(child, !horizontal)
    if b.Align == AlignStretch { crossSizes[i] = cross }
}
```

`crossSizes[i]` stays 0 for every flex child. Later, the placement loop derives
`width, height := sizes[i], crossSizes[i]` and calls `c.SetSize(width, height)`, so a
flex Box always receives cross size 0. Because `Box.View()` returns `""` when
`Height <= 0` (or `Width <= 0`), every flex child renders nothing. Verified by probe:

```
case1 box 0: w=4 h=0 view=""
case1 box 1: w=8 h=0 view=""      // 12-wide row, flex 1 : flex 2
```

This is exactly what the five failing tests report (`child width = 0` comes from
`lipglossWidth(NewLayer(""))`).

Fix direction (cross axis is independent of gap and of main-axis distribution):

```go
if isBox && box != nil && box.Flex > 0 {
    flexTotal += box.Flex
    crossSizes[i] = cross          // flex children stretch to the parent cross size
    continue
}
```

For a Box child with an explicit cross size the stretch should respect that size, but
HEAD has no way to distinguish "unset" from "explicitly 0" — see §3.4.

### 3.2 `crossOffset` re-measures instead of using the arranged size

```go
offset := crossOffset(measure(child, !horizontal), cross, b.Align)
```

For a Box child whose content is smaller than the arranged cross size this measures the
child's *intrinsic* content, not the `crossSizes[i]` the placement loop just computed.
Two consequences:

- `AlignCenter`/`AlignEnd` center on content height instead of the box height, so a
  stretched Box that was given extra cross space is misaligned; `crossSizes` is computed
  and then partially ignored here.
- After fixing §3.1 the two callsites disagree with each other (one knows the flex cross
  size, one re-measures content), which will resurface as inconsistent alignment in the
  golden files.

Use the already-computed value: `crossOffset(crossSizes[i], cross, b.Align)`.

### 3.3 `Layers()` size inference is asymmetric

```go
if width <= 0 || height <= 0 {
    for _, child := range b.Children {
        if b.Direction == DirRow {
            width += measure(child, true)
            height = max(height, measure(child, false))
        } else {
            width = max(width, measure(child, true))
            height += measure(child, false)
        }
    }
}
```

- It runs when *either* dimension is unset, then assigns *both*. A Box with an explicit
  width but no height silently gets an inferred width too. `View()` can never render an
  auto-width row with a fixed height — which is the common chat-page shape.
- `measure()` handles `*Box` by reading `c.Width`/`c.Height`, i.e. the child's *arranged*
  size from the last `arrange()` pass, not its content. For a never-arranged Box child
  (the `TestLayersInfersUnspecifiedBoxSize` case) both are 0, so inference contributes
  nothing. The pre-simplification version went through layer content; this version has no
  content path for Box children at all. To restore inference, `measure` needs a
  Box branch that recurses into content measurement (sum over the child Box's layers in
  its direction), or the Box child must carry an explicit size.
- An empty `Children` list infers 0×0 and `Layers()` returns nothing, which is fine, but
  the `if width <= 0 || height <= 0` gate means the loop still runs over every child even
  when only one axis is missing — worth restructuring into two independent `if` blocks
  once `measure` can actually report content size.

This is the `TestLayersInfersUnspecifiedBoxSize` failure (`stretched child height = 3,
want inferred height 5`): the test expects inference from the tallest sibling's content;
HEAD cannot do it.

### 3.4 "Unset" and "explicitly zero" are indistinguishable

`SetSize` clamps with `max(0, w)`; `measure` reads `c.Width`/`c.Height`; both the stretch
check (`if b.Align == AlignStretch`) and the flex branch treat any non-positive value as
"stretch me". An author who legitimately wants a zero-size child (the golden tests
contain `cell("body", 0, 0)` and `cell("gone", 4, 3)` / `cell("kept", 0, 0)` cases) cannot
express it through a `*Box` child — it works today only because those cases use
`*lipgloss.Layer` children. Not a current test failure, but it is the same class of bug
as §3.1 and will bite as soon as flex-zero children appear in real pages. The c42ca4d
design avoided it only accidentally, via the metadata string.

Recommendation: keep `Width`/`Height` as the flex-box API, but state in the doc comment
that ≤0 means "derive from parent", and add an explicit `Sized()`/auto predicate rather
than spreading `> 0` checks across `measure`, `arrange`, and `Layers`.

### 3.5 `Arrange` on a Box with unsized children silently no-ops content

`Arrange(b, w, h)` sizes flex children and calls `c.SetSize`, but a non-flex, non-layer
Box child with `Width/Height == 0` keeps both zero and renders `""` through `View()`.
There is no `fit`-style fallback anymore, so any page that builds a Box tree and calls
`Arrange` directly (the `list.go`/`chat.go` pattern) gets invisible children unless every
Box was sized by hand. The golden tests all call `SetSize` on every level, which is why
they pass. `TestRepeatedArrangeIsStableAcrossResize` encodes the expected contract —
repeated `Arrange` calls with different widths must rescale flex children, and it fails
today for the same §3.1 reason.

### 3.6 Minor

- `View()` gates on `len(b.Children) == 0` and returns `""`; combined with §3.4 a Box
  with children but zero size is indistinguishable from an empty Box in the render. The
  `TestBorderedZeroAreasRenderNothing` golden covers the empty case; fine for now.
- `distributeFree`/`crossOffset`/`measure` are unchanged from c42ca4d and are correct;
  no action.
- Nil-child handling in `arrange` is inconsistent between loops: the placement loop's
  type switch skips nils, but the measuring and flex-distribution loops do not have an
  explicit nil guard (`child.(*Box)` on a nil interface correctly returns false, so they
  are measured as 0 — consistent by accident). A single `if child == nil { continue }`
  guard at the top of each loop would make the intent explicit and cheap.
- `Update` returning nil is intentional (pure layout component, resize handled by the
  page via `SetSize`/`relayout`); the in-source comment questioning it ("what...? why
  would update return nil? What about screen resize?") reads like an unreviewed TODO and
  should be deleted or reworded.

## Interface review vs. upstream

`.extern/charm/x/pony/box.go` keeps margin/padding/border and child-Layout recursion out
of the parent, and — critically — always computes the *cross* size for the child. The veg
`Box` has no border/padding/margin at all (composition handles it), which is a cleaner
split and I would keep it that way; but the cross-size lesson from pony applies directly
to §3.1.

## Recommended order of work

1. Migrate `pkg/tui/modules/agent/chat.go` and `list.go` to `Children []any` (unblocks
   the build; mechanical).
2. Fix §3.1: give flex children a cross size in the measuring loop.
3. Fix §3.2: `crossOffset(crossSizes[i], ...)` instead of re-measuring.
4. Fix §3.3: make `measure` handle `*Box` content, and split the width/height inference
   gates in `Layers()`.
5. Re-record goldens only after 1–4; with the current failures the goldens are not
   exercising the flex path at all (flex children render empty), so today's "passing"
   goldens are vacuous for that feature.
6. Then address §3.4/§3.5 as follow-ups if the zero-size semantics matter for real pages.
