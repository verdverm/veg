package flex

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestArrangeColumnUsesContentHeights(t *testing.T) {
	root := New(DirColumn,
		cell("header", 20, 3),
		cell("body", 20, 5),
		cell("status", 20, 3),
	)
	Arrange(root, 20, 13)

	for i, want := range []int{0, 3, 8} {
		if got := layerOf(root.Children[i]).GetY(); got != want {
			t.Errorf("child %d y = %d, want %d", i, got, want)
		}
	}
}

func TestArrangeRowWithFixedWidthSidebar(t *testing.T) {
	root := New(DirRow, cell("tree", 6, 5), cell("content", 14, 5))
	Arrange(root, 20, 5)

	if got := layerOf(root.Children[0]).GetX(); got != 0 {
		t.Errorf("sidebar x = %d, want 0", got)
	}
	if got := layerOf(root.Children[1]).GetX(); got != 6 {
		t.Errorf("content x = %d, want 6", got)
	}
}

func TestFlexChildrenShareRemainingMainAxis(t *testing.T) {
	root := New(DirRow,
		&Box{Children: []any{cell("a", 1, 3)}, Flex: 1},
		&Box{Children: []any{cell("b", 1, 3)}, Flex: 2},
	)
	Arrange(root, 12, 3)
	if got := lipglossWidth(layerOf(root.Children[0])); got != 4 {
		t.Errorf("flex 1 child width = %d, want 4", got)
	}
	if got := lipglossWidth(layerOf(root.Children[1])); got != 8 {
		t.Errorf("flex 2 child width = %d, want 8", got)
	}
	if got := layerOf(root.Children[1]).GetX(); got != 4 {
		t.Errorf("second child x = %d, want 4", got)
	}
}

func TestEachLayerKeepsItsMeasuredWidth(t *testing.T) {
	root := New(DirRow, cell("a", 3, 3), cell("b", 7, 3))
	Arrange(root, 20, 3)

	if got := lipglossWidth(layerOf(root.Children[0])); got != 3 {
		t.Errorf("first child width = %d, want 3", got)
	}
	if got := lipglossWidth(layerOf(root.Children[1])); got != 7 {
		t.Errorf("second child width = %d, want 7", got)
	}
}

func TestAutoSizeMeasuresBorderedContent(t *testing.T) {
	root := New(DirRow, label("name:"), label("value"))
	Arrange(root, 30, 3)

	if got := lipglossWidth(layerOf(root.Children[0])); got != 7 {
		t.Errorf("measured child width = %d, want 7 including borders", got)
	}
	if got := layerOf(root.Children[1]).GetX(); got != 7 {
		t.Errorf("second child x = %d, want 7", got)
	}
}

func TestCrossAxisDoesNotResizeLayerContent(t *testing.T) {
	root := New(DirRow, cell("a", 4, 3), cell("b", 4, 5))
	Arrange(root, 10, 7)

	for i, want := range []int{3, 5} {
		if got := lipglossHeight(layerOf(root.Children[i])); got != want {
			t.Errorf("child %d height = %d, want %d", i, got, want)
		}
	}
}

func TestZeroAndSmallAreasKeepValidCoordinates(t *testing.T) {
	root := New(DirColumn, cell("header", 10, 3), cell("body", 10, 3))
	for _, area := range [][2]int{{0, 0}, {10, 0}, {0, 10}, {10, 1}, {-5, 4}} {
		Arrange(root, area[0], area[1])
		for i, child := range root.Children {
			l := layerOf(child)
			if l.GetX() < 0 || l.GetY() < 0 {
				t.Errorf("area %v child %d position = (%d,%d)", area, i, l.GetX(), l.GetY())
			}
		}
	}
}

func TestViewUsesSetSizeAndKeepsStyledBorders(t *testing.T) {
	root := New(DirColumn, cell("one", 5, 3), cell("two", 5, 3))
	root.SetSize(5, 6)
	got := root.View()
	if h := strings.Count(got, "\n") + 1; h != 6 {
		t.Errorf("view has %d lines, want 6", h)
	}
	if !strings.Contains(ansi.Strip(got), "╭───╮") {
		t.Errorf("view does not contain child borders: %q", got)
	}
}

func TestEmptyViewHasNoLayersToRender(t *testing.T) {
	root := New(DirRow)
	root.SetSize(5, 3)
	if got := root.View(); got != "" {
		t.Errorf("empty view = %q, want empty", got)
	}
}

func lineWidths(s string) []int {
	var widths []int
	for _, line := range strings.Split(s, "\n") {
		widths = append(widths, ansi.StringWidth(line))
	}
	return widths
}
