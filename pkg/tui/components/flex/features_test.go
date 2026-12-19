package flex

import (
	"testing"

	"github.com/verdverm/veg/pkg/tui/internal/goldentest"
)

func TestGapSeparatesChildrenOnMainAxis(t *testing.T) {
	root := Row(Text("a"), Text("b"), Text("c"))
	root.Gap = 2
	l := Arrange(root, 20, 1)

	want := []int{0, 3, 6}
	for i, x := range want {
		if got := l.Rects[i].Rect.X; got != x {
			t.Errorf("child %d x = %d, want %d", i, got, x)
		}
	}
}

func TestGapIsSpentBeforeFlexChildrenDivide(t *testing.T) {
	root := Row(Text("a").Fixed(4, 0), Text("b").WithFlex(1))
	root.Gap = 2
	l := Arrange(root, 20, 1)

	// 20 - gap 2 - fixed 4 = 14
	if got, want := l.Rects[1].Rect, (Rect{X: 6, W: 14, H: 1}); got != want {
		t.Errorf("flex child = %+v, want %+v", got, want)
	}
}

// With nothing flexing, Justify spends the space no child claimed.
func TestJustifyPositionsChildren(t *testing.T) {
	cases := map[string]struct {
		j    Justify
		want []int
	}{
		"start":   {JustifyStart, []int{0, 2}},
		"center":  {JustifyCenter, []int{3, 5}},
		"end":     {JustifyEnd, []int{6, 8}},
		"between": {JustifyBetween, []int{0, 8}},
	}

	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			root := Row(Text("aa"), Text("bb"))
			root.Justify = c.j
			l := Arrange(root, 10, 1)
			for i, x := range c.want {
				if got := l.Rects[i].Rect.X; got != x {
					t.Errorf("child %d x = %d, want %d", i, got, x)
				}
			}
		})
	}
}

func TestJustifyHasNoEffectWhenChildrenFlex(t *testing.T) {
	root := Row(Text("aa").WithFlex(1), Text("bb").WithFlex(1))
	root.Justify = JustifyCenter
	l := Arrange(root, 10, 1)

	if got := l.Rects[0].Rect.X; got != 0 {
		t.Errorf("first flex child x = %d, want 0: there is no free space to center", got)
	}
}

func TestAlignCrossAxis(t *testing.T) {
	cases := map[string]struct {
		a     Align
		wantY int
		wantH int
	}{
		"stretch": {AlignStretch, 0, 6},
		"start":   {AlignStart, 0, 1},
		"center":  {AlignCenter, 2, 1},
		"end":     {AlignEnd, 5, 1},
	}

	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			root := Row(Text("x"))
			root.Align = c.a
			l := Arrange(root, 4, 6)
			r := l.Rects[0].Rect
			if r.Y != c.wantY || r.H != c.wantH {
				t.Errorf("child = %+v, want y=%d h=%d", r, c.wantY, c.wantH)
			}
		})
	}
}

// An explicit cross size is honored under every alignment; Align only says
// where it sits in the leftover cross space.
func TestAlignHonorsExplicitCrossSize(t *testing.T) {
	root := Row(Text("x").Fixed(0, 2))
	root.Align = AlignCenter
	l := Arrange(root, 4, 6)

	if got, want := l.Rects[0].Rect, (Rect{X: 0, Y: 2, W: 1, H: 2}); got != want {
		t.Errorf("child = %+v, want %+v", got, want)
	}
}

func TestRenderGapAndJustify(t *testing.T) {
	root := Row(Text("left"), Text("right"))
	root.Gap = 3
	goldentest.RequireEqual(t, "render/row_gap", Render(root, 20, 1))

	centered := Row(Text("mid"))
	centered.Justify = JustifyCenter
	goldentest.RequireEqual(t, "render/row_center", Render(centered, 11, 1))
}

func TestRenderAlignCentersRowInsideColumn(t *testing.T) {
	root := Column(Text("top").Fixed(0, 1), Text("mid").Fixed(0, 1))
	root.Align = AlignCenter
	root.Gap = 1
	goldentest.RequireEqual(t, "render/column_center", Render(root, 9, 4))
}
