package flex

import "testing"

func TestGapSeparatesChildrenOnMainAxis(t *testing.T) {
	root := New(DirRow, cell("a", 3, 3), cell("b", 3, 3), cell("c", 3, 3))
	root.Gap = 2
	Arrange(root, 20, 3)

	for i, want := range []int{0, 5, 10} {
		if got := layerOf(root.Children[i]).GetX(); got != want {
			t.Errorf("child %d x = %d, want %d", i, got, want)
		}
	}
}

func TestGapReducesSpaceAvailableToChildren(t *testing.T) {
	root := New(DirRow, cell("a", 8, 3), cell("b", 12, 3))
	root.Gap = 2
	Arrange(root, 14, 3)

	// Both layers keep their content size. Only the first fits in the 12
	// cells left by the gap; the second is clamped to zero for positioning.
	if got := layerOf(root.Children[0]).GetX(); got != 0 {
		t.Errorf("first child x = %d, want 0", got)
	}
	if got := layerOf(root.Children[1]).GetX(); got != 10 {
		t.Errorf("second child x = %d, want 10", got)
	}
}

func TestJustifyPositionsChildren(t *testing.T) {
	cases := map[string]struct {
		j    Justify
		want []int
	}{
		"start":   {JustifyStart, []int{0, 4}},
		"center":  {JustifyCenter, []int{3, 7}},
		"end":     {JustifyEnd, []int{6, 10}},
		"between": {JustifyBetween, []int{0, 10}},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			root := New(DirRow, cell("aa", 4, 3), cell("bb", 4, 3))
			root.Justify = tc.j
			Arrange(root, 14, 3)
			for i, want := range tc.want {
				if got := layerOf(root.Children[i]).GetX(); got != want {
					t.Errorf("child %d x = %d, want %d", i, got, want)
				}
			}
		})
	}
}

func TestFlexFieldDoesNotChangeLayerMeasurement(t *testing.T) {
	root := New(DirRow, cell("aa", 4, 3), cell("bb", 4, 3))
	root.Flex = 1
	layerOf(root.Children[0]).ID("first")
	root.Justify = JustifyCenter
	Arrange(root, 14, 3)

	if got := layerOf(root.Children[0]).GetX(); got != 3 {
		t.Errorf("first child x = %d, want 3: layer size comes from content", got)
	}
}

func TestAlignCrossAxis(t *testing.T) {
	cases := map[string]struct {
		a     Align
		wantY int
	}{
		"stretch": {AlignStretch, 0},
		"start":   {AlignStart, 0},
		"center":  {AlignCenter, 2},
		"end":     {AlignEnd, 5},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			root := New(DirRow, cell("x", 4, 3))
			root.Align = tc.a
			Arrange(root, 8, 8)
			if got := layerOf(root.Children[0]).GetY(); got != tc.wantY {
				t.Errorf("child y = %d, want %d", got, tc.wantY)
			}
		})
	}
}

func TestAlignUsesMeasuredCrossSize(t *testing.T) {
	root := New(DirRow, cell("x", 4, 5))
	root.Align = AlignCenter
	Arrange(root, 8, 9)

	if got := layerOf(root.Children[0]).GetY(); got != 2 {
		t.Errorf("child y = %d, want 2", got)
	}
}
