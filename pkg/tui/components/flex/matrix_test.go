package flex

import (
	"strings"
	"testing"

	"github.com/verdverm/veg/pkg/tui/internal/goldentest"
)

// matrices replace hand-enumerated golden cases for the options a Box itself
// has. A matrix declares one arrangement and the axes to sweep; the cross
// product of the axis values becomes one golden per combination, and the golden
// name is derived from the matrix and the chosen values. Adding a value to an
// axis therefore adds a golden on `go test -update` without anything here being
// listed by hand.
//
// Two rules keep a matrix worth its goldens:
//
//   - Every axis has to be distinguishable. TestMatrixAxesChangeRendering
//     asserts that changing one axis changes the render for some combination of
//     the other axes. The justify cases once all matched because the fixture was
//     exactly as wide as its children: no free space meant justify had nothing
//     to distribute and the goldens froze that as correct.
//   - A fixture leaves slack along the axis under test, otherwise the option has
//     nothing to act on.
//
// The hand-written page goldens in golden_test.go stay as they are: they are
// about composed screens, not about sweeping an option.

// axisValue is one choice for an axis: the name becomes part of the golden
// filename, value is what a fixture reads back.
type axisValue struct {
	name  string
	value any
}

// axis is one Box option swept across a matrix.
type axis struct {
	name   string
	values []axisValue
}

// option is one point of a matrix: the chosen value for each axis.
type option map[string]axisValue

// direction reads a direction-valued axis. An absent axis yields DirRow, the
// zero Direction.
func (o option) direction(name string) Direction {
	v, _ := o[name].value.(Direction)
	return v
}

func (o option) justify() Justify {
	v, _ := o["justify"].value.(Justify)
	return v
}

func (o option) align() Align {
	v, _ := o["align"].value.(Align)
	return v
}

func (o option) gap() int {
	v, _ := o["gap"].value.(int)
	return v
}

func (o option) share() string {
	v, _ := o["share"].value.(string)
	return v
}

// matrix is one arrangement swept over its axes. build returns the root box and
// the area it is given, so a fixture can size itself for the direction it chose.
type matrix struct {
	name  string
	axes  []axis
	build func(option) (*Box, int, int)
}

var dirAxisValues = []axisValue{{"row", DirRow}, {"column", DirColumn}}

func dirAxis() axis { return axis{name: "dir", values: dirAxisValues} }

var matrices = []matrix{
	{
		name: "justify",
		axes: []axis{dirAxis(), {name: "justify", values: []axisValue{
			{"start", JustifyStart},
			{"center", JustifyCenter},
			{"end", JustifyEnd},
			{"between", JustifyBetween},
		}}},
		build: justifyFixture,
	},
	{
		name: "align",
		axes: []axis{dirAxis(), {name: "align", values: []axisValue{
			{"stretch", AlignStretch},
			{"start", AlignStart},
			{"center", AlignCenter},
			{"end", AlignEnd},
		}}},
		build: alignFixture,
	},
	{
		name: "gap",
		axes: []axis{dirAxis(), {name: "gap", values: []axisValue{
			{"0", 0}, {"1", 1}, {"2", 2},
		}}},
		build: gapFixture,
	},
	{
		name: "flex",
		axes: []axis{dirAxis(), {name: "share", values: []axisValue{
			{"equal", "equal"},
			{"uneven", "uneven"},
			{"none", "none"},
		}}},
		build: flexFixture,
	},
	{
		name: "nest",
		axes: []axis{
			{name: "outer", values: dirAxisValues},
			{name: "inner", values: dirAxisValues},
		},
		build: nestFixture,
	},
}

// justifyFixture leaves free space on the main axis of both directions: 9 cells
// for the row and 4 rows for the column.
func justifyFixture(o option) (*Box, int, int) {
	if o.direction("dir") == DirColumn {
		root := New(DirColumn, cell("left", 8, 3), cell("right", 8, 3))
		root.Justify = o.justify()
		return root, 8, 10
	}
	root := New(DirRow, cell("left", 8, 3), cell("right", 7, 3))
	root.Justify = o.justify()
	return root, 24, 3
}

// alignFixture uses a nested Box as its first child so stretch is visible: a
// Box child takes the full cross size under stretch and its own AlignEnd then
// reaches the far edge, while a plain layer is never resized and stretch is
// indistinguishable from start for it.
func alignFixture(o option) (*Box, int, int) {
	box := New(DirRow, cell("a", 4, 3))
	box.Align = AlignEnd
	if o.direction("dir") == DirColumn {
		root := New(DirColumn, box, cell("b", 5, 3))
		root.Align = o.align()
		return root, 10, 8
	}
	root := New(DirRow, box, cell("b", 4, 3))
	root.Align = o.align()
	return root, 8, 6
}

func gapFixture(o option) (*Box, int, int) {
	if o.direction("dir") == DirColumn {
		root := New(DirColumn, cell("top", 16, 3), cell("bottom", 16, 6))
		root.Gap = o.gap()
		return root, 16, 11
	}
	root := New(DirRow, cell("left", 8, 3), cell("right", 7, 3))
	root.Gap = o.gap()
	return root, 30, 3
}

// flexFixture gives each flexible child a nested Box: the parent assigns it a
// width, and JustifyEnd pushes its cell to the far edge of that area, which is
// what makes the share visible. Flex on a plain layer shows nothing because a
// layer is never resized.
func flexFixture(o option) (*Box, int, int) {
	dir := o.direction("dir")
	child := func(content string, flex int) *Box {
		box := New(dir, cell(content, 3, 3))
		box.Flex = flex
		box.Justify = JustifyEnd
		return box
	}
	var children []any
	switch o.share() {
	case "equal":
		children = []any{child("a", 1), child("b", 1)}
	case "uneven":
		children = []any{child("a", 1), child("b", 3)}
	default:
		// no share: both boxes take their content size, so the row stays left.
		children = []any{child("a", 0), child("b", 0)}
	}
	if dir == DirColumn {
		return New(DirColumn, children...), 8, 12
	}
	return New(DirRow, children...), 16, 3
}

// nestFixture places an inner Box inside an outer one and sweeps both
// directions: the inner box is measured, then arranged inside the area the
// outer box leaves it.
func nestFixture(o option) (*Box, int, int) {
	inner := New(o.direction("inner"), cell("one", 6, 3), cell("two", 6, 3))
	inner.Gap = 1
	if o.direction("outer") == DirColumn {
		root := New(DirColumn, cell("head", 20, 3), inner, cell("foot", 20, 3))
		root.Gap = 1
		return root, 20, 20
	}
	root := New(DirRow, cell("rail", 5, 9), inner, cell("side", 5, 9))
	root.Gap = 1
	return root, 30, 9
}

// options expands a matrix's axes into the cross product of their values, in
// axis order.
func options(m matrix) []option {
	out := []option{{}}
	for _, a := range m.axes {
		next := make([]option, 0, len(out)*len(a.values))
		for _, o := range out {
			for _, v := range a.values {
				combined := make(option, len(o)+1)
				for k, prev := range o {
					combined[k] = prev
				}
				combined[a.name] = v
				next = append(next, combined)
			}
		}
		out = next
	}
	return out
}

// goldenName derives the filename from the matrix and the chosen value of each
// axis, so a new axis value needs no bookkeeping.
func goldenName(m matrix, o option) string {
	parts := []string{m.name}
	for _, a := range m.axes {
		parts = append(parts, o[a.name].name)
	}
	return strings.Join(parts, "_")
}

func TestBoxMatrices(t *testing.T) {
	for _, m := range matrices {
		for _, o := range options(m) {
			name := goldenName(m, o)
			t.Run(name, func(t *testing.T) {
				root, w, h := m.build(o)
				goldentest.RequireEqual(t, name, borderedRender(root, w, h))
			})
		}
	}
}

// TestMatrixAxesChangeRendering is the guard that keeps a matrix honest. For
// every axis, no two of its values may produce the same set of renders over all
// combinations of the other axes: if they do, those goldens differ only by
// filename and the axis tests nothing.
func TestMatrixAxesChangeRendering(t *testing.T) {
	for _, m := range matrices {
		t.Run(m.name, func(t *testing.T) {
			// perValue[i][valueName] is the set of renders produced by that value
			// of axis i, across every combination of the other axes.
			perValue := make([]map[string]map[string]bool, len(m.axes))
			for i := range perValue {
				perValue[i] = map[string]map[string]bool{}
			}

			for _, o := range options(m) {
				root, w, h := m.build(o)
				out := borderedRender(root, w, h)
				for i, a := range m.axes {
					name := o[a.name].name
					if perValue[i][name] == nil {
						perValue[i][name] = map[string]bool{}
					}
					perValue[i][name][out] = true
				}
			}

			for i, a := range m.axes {
				for x := 0; x < len(a.values); x++ {
					for y := x + 1; y < len(a.values); y++ {
						nx, ny := a.values[x].name, a.values[y].name
						if sameRenderSet(perValue[i][nx], perValue[i][ny]) {
							t.Errorf("axis %q: %q and %q render identically in every combination: the axis tests nothing",
								a.name, nx, ny)
						}
					}
				}
			}
		})
	}
}

func sameRenderSet(a, b map[string]bool) bool {
	if len(a) != len(b) {
		return false
	}
	for k := range a {
		if !b[k] {
			return false
		}
	}
	return true
}
