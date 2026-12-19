package flex

import (
	"testing"

	"github.com/verdverm/veg/pkg/tui/internal/goldentest"
)

// The chat page composition from the TUI sketch: chat history flexes, activity
// and error rows are present only when set, the input is measured, and session
// info has a fixed height.
func TestNestedLayoutChatPageColumn(t *testing.T) {
	root := Column(
		Text("chat history").WithFlex(1),
		Text("activity").Fixed(0, 1),
		Text("error").Fixed(0, 1),
		Text("input").Fixed(0, 2),
		Text("session info").Fixed(0, 1),
	)
	l := Arrange(root, 40, 12)

	// chat history takes what is left: 12 - 1 - 1 - 2 - 1 = 7
	if got, want := l.Rects[0].Rect, (Rect{X: 0, Y: 0, W: 40, H: 7}); got != want {
		t.Errorf("chat history = %+v, want %+v", got, want)
	}
	if got, want := l.Rects[3].Rect, (Rect{X: 0, Y: 9, W: 40, H: 2}); got != want {
		t.Errorf("input = %+v, want %+v", got, want)
	}
	if got, want := l.Rects[4].Rect, (Rect{X: 0, Y: 11, W: 40, H: 1}); got != want {
		t.Errorf("session info = %+v, want %+v", got, want)
	}
}

func TestRowInsideColumnNests(t *testing.T) {
	// explorer: a fixed tree column beside a flexible content column, both
	// inside the flexible body of a runtime column.
	root := Column(
		Text("header").Fixed(0, 1),
		Row(
			Text("tree").Fixed(10, 0),
			Column(
				Text("title").Fixed(0, 1),
				Text("content").WithFlex(1),
			).WithFlex(1),
		).WithFlex(1),
		Text("status").Fixed(0, 1),
	)
	l := Arrange(root, 30, 10)

	row := l.Rects[1]
	if got, want := row.Rect, (Rect{X: 0, Y: 1, W: 30, H: 8}); got != want {
		t.Fatalf("row = %+v, want %+v", got, want)
	}
	if got, want := row.Rects[0].Rect, (Rect{X: 0, Y: 1, W: 10, H: 8}); got != want {
		t.Errorf("tree = %+v, want %+v", got, want)
	}
	content := row.Rects[1]
	if got, want := content.Rect, (Rect{X: 10, Y: 1, W: 20, H: 8}); got != want {
		t.Fatalf("content = %+v, want %+v", got, want)
	}
	if got, want := content.Rects[1].Rect, (Rect{X: 10, Y: 2, W: 20, H: 7}); got != want {
		t.Errorf("nested flex child = %+v, want %+v", got, want)
	}
}

// Nested rectangles are absolute: a child's X/Y already includes its parent's
// origin, which is what lets a page hand a rect straight to a hit test.
func TestNestedChildrenAreAbsolute(t *testing.T) {
	root := Column(
		Text("a").Fixed(0, 2),
		Row(Text("b").Fixed(3, 0), Text("c").WithFlex(1)).WithFlex(1),
	)
	l := Arrange(root, 10, 6)

	c := l.Rects[1].Rects[1]
	if got, want := c.Rect, (Rect{X: 3, Y: 2, W: 7, H: 4}); got != want {
		t.Errorf("grandchild = %+v, want %+v", got, want)
	}
}

func TestRenderColumnFillsArea(t *testing.T) {
	root := Column(
		Text("veg ▸ home").Fixed(0, 1),
		Text("body").WithFlex(1),
		Text("q quit").Fixed(0, 1),
	)
	goldentest.RequireEqual(t, "render/column", Render(root, 20, 6))
}

func TestRenderNestedRowColumn(t *testing.T) {
	root := Row(
		Text("tree\n-").Fixed(8, 0),
		Column(
			Text("title").Fixed(0, 1),
			Text("content line").WithFlex(1),
		).WithFlex(1),
	)
	goldentest.RequireEqual(t, "render/nested", Render(root, 24, 4))
}

func TestRenderClipsOverflow(t *testing.T) {
	root := Column(
		Text("a very long line that does not fit"),
	)
	goldentest.RequireEqual(t, "render/clip", Render(root, 12, 2))
}

func TestRenderEmptyAndZeroSizes(t *testing.T) {
	for _, c := range []struct {
		name string
		w, h int
	}{
		{"zero", 0, 0},
		{"width_only", 6, 0},
		{"height_only", 0, 2},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := Render(Column(Text("hi")), c.w, c.h)
			goldentest.RequireEqual(t, "render/"+c.name, got)
		})
	}
}
