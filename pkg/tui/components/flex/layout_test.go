package flex

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/verdverm/veg/pkg/tui/internal/goldentest"
)

func TestArrangeColumnSplitsFixedAndFlex(t *testing.T) {
	root := Column(
		Text("header").Fixed(0, 1),
		Text("body").WithFlex(1),
		Text("status").Fixed(0, 1),
	)
	l := Arrange(root, 20, 10)

	want := []Rect{
		{X: 0, Y: 0, W: 20, H: 1},
		{X: 0, Y: 1, W: 20, H: 8},
		{X: 0, Y: 9, W: 20, H: 1},
	}
	for i, w := range want {
		if got := l.Rects[i].Rect; got != w {
			t.Errorf("child %d rect = %+v, want %+v", i, got, w)
		}
	}
}

func TestArrangeRowWithFixedWidthSidebar(t *testing.T) {
	root := Row(
		Text("tree").Fixed(6, 0),
		Text("content").WithFlex(1),
	)
	l := Arrange(root, 20, 4)

	if got, want := l.Rects[0].Rect, (Rect{X: 0, Y: 0, W: 6, H: 4}); got != want {
		t.Errorf("sidebar = %+v, want %+v", got, want)
	}
	if got, want := l.Rects[1].Rect, (Rect{X: 6, Y: 0, W: 14, H: 4}); got != want {
		t.Errorf("content = %+v, want %+v", got, want)
	}
}

func TestFlexChildrenShareRemainderProportionally(t *testing.T) {
	root := Row(
		Text("a").WithFlex(1),
		Text("b").WithFlex(2),
	)
	l := Arrange(root, 10, 1)

	if w := l.Rects[0].Rect.W; w < 3 || w > 4 {
		t.Errorf("flex 1 child width = %d, want about a third of 10", w)
	}
	if w := l.Rects[1].Rect.W; w < 6 || w > 7 {
		t.Errorf("flex 2 child width = %d, want about two thirds of 10", w)
	}
	sum := l.Rects[0].Rect.W + l.Rects[1].Rect.W
	if sum != 10 {
		t.Errorf("flex children cover %d cells, want the whole main axis 10", sum)
	}
}

func TestAutoSizeMeasuresContent(t *testing.T) {
	root := Row(
		Text("name:   "),
		Text("value").WithFlex(1),
	)
	l := Arrange(root, 30, 1)

	if got, want := l.Rects[0].Rect.W, 8; got != want {
		t.Errorf("measured child width = %d, want %d", got, want)
	}
	if got, want := l.Rects[1].Rect.X, 8; got != want {
		t.Errorf("flex child starts at %d, want %d", got, want)
	}
}

func TestChildStretchesOnCrossAxisUnlessFixed(t *testing.T) {
	root := Row(
		Text("a"),
		Text("b").Fixed(0, 2),
	)
	l := Arrange(root, 10, 5)

	if got := l.Rects[0].Rect.H; got != 5 {
		t.Errorf("unfixed cross size = %d, want the parent height 5", got)
	}
	if got := l.Rects[1].Rect.H; got != 2 {
		t.Errorf("fixed cross size = %d, want 2", got)
	}
}

func TestZeroAndSmallAreasClamp(t *testing.T) {
	root := Column(Text("header").Fixed(0, 1), Text("body").WithFlex(1))

	for _, area := range [][2]int{{0, 0}, {10, 0}, {0, 10}, {10, 1}, {-5, 4}} {
		l := Arrange(root, area[0], area[1])
		for i, c := range l.Rects {
			if c.Rect.W < 0 || c.Rect.H < 0 {
				t.Errorf("area %v child %d has negative rect %+v", area, i, c.Rect)
			}
		}
	}
}

// lineWidths is the width of every line in s, for asserting a render never
// exceeds the area it was given.
func lineWidths(s string) []int {
	var out []int
	for _, line := range strings.Split(s, "\n") {
		out = append(out, ansi.StringWidth(line))
	}
	return out
}

func TestRenderNeverExceedsAreaWidth(t *testing.T) {
	got := Render(Column(Text("hi")), 5, 3)
	goldentest.RequireEqual(t, "render/text_small", got)
	for i, w := range lineWidths(got) {
		if w > 5 {
			t.Errorf("line %d width = %d, want at most 5: %q", i, w, got)
		}
	}
	if h := strings.Count(got, "\n") + 1; h != 3 {
		t.Errorf("render has %d lines, want the area height 3", h)
	}
}
