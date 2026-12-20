package flex

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestUpdateIsANoOp(t *testing.T) {
	if cmd := New(DirRow).Update(tea.WindowSizeMsg{Width: 10, Height: 5}); cmd != nil {
		t.Fatal("Update returned a command for a pure layout component")
	}
}

func TestLayersReturnsArrangedChildrenWithMetadata(t *testing.T) {
	first := &Box{Children: []any{cell("one", 4, 3).ID("one")}, Flex: 1}
	second := &Box{Children: []any{cell("two", 4, 3).ID("two")}, Flex: 2}
	root := New(DirRow, first, nil, second)
	root.SetSize(12, 3)

	layers := root.Layers()
	if len(layers) != 2 {
		t.Fatalf("Layers returned %d children, want 2 non-nil children", len(layers))
	}
	for i, tc := range []struct {
		x, w int
	}{{0, 4}, {4, 8}} {
		if got := lipglossWidth(layers[i]); got != tc.w {
			t.Errorf("child %d width = %d, want %d", i, got, tc.w)
		}
		if got := layers[i].GetX(); got != tc.x {
			t.Errorf("child %d x = %d, want %d", i, got, tc.x)
		}
	}
}

func TestLayersInfersUnspecifiedBoxSize(t *testing.T) {
	root := New(DirRow, cell("one", 4, 3), cell("two", 6, 5))
	layers := root.Layers()
	if len(layers) != 2 {
		t.Fatalf("Layers returned %d children, want 2", len(layers))
	}
	if got := layerOf(root.Children[1]).GetX(); got != 4 {
		t.Errorf("second child x = %d, want 4", got)
	}
	if got := lipglossHeight(layerOf(root.Children[0])); got != 5 {
		t.Errorf("stretched child height = %d, want inferred height 5", got)
	}
	var nilBox *Box
	if got := nilBox.Layers(); got != nil {
		t.Errorf("nil Box Layers = %v, want nil", got)
	}
}

func TestRepeatedArrangeIsStableAcrossResize(t *testing.T) {
	root := New(DirRow,
		&Box{Children: []any{cell("left", 2, 3)}, Flex: 1},
		&Box{Children: []any{cell("right", 2, 3)}, Flex: 1},
	)
	for _, width := range []int{11, 20, 7, 11} {
		Arrange(root, width, 3)
		wantFirst := width / 2
		if got := lipglossWidth(layerOf(root.Children[0])); got != wantFirst {
			t.Errorf("width %d: first child = %d, want %d", width, got, wantFirst)
		}
		if got := lipglossWidth(layerOf(root.Children[1])); got != width-wantFirst {
			t.Errorf("width %d: second child = %d, want %d", width, got, width-wantFirst)
		}
	}
}

func TestFlexRemainderGoesToLastFlexibleChild(t *testing.T) {
	root := New(DirRow,
		&Box{Children: []any{cell("a", 1, 3)}, Flex: 1},
		&Box{Children: []any{cell("b", 1, 3)}, Flex: 1},
		&Box{Children: []any{cell("c", 1, 3)}, Flex: 1},
	)
	Arrange(root, 8, 3)
	for i, want := range []int{2, 2, 4} {
		if got := lipglossWidth(layerOf(root.Children[i])); got != want {
			t.Errorf("child %d width = %d, want %d", i, got, want)
		}
	}
}

func TestNilBoxAndChildrenAreSafe(t *testing.T) {
	Arrange(nil, 10, 10)
	var nilBox *Box
	if got := nilBox.View(); got != "" {
		t.Errorf("nil Box View = %q, want empty", got)
	}
	root := New(DirRow, nil, cell("ok", 4, 3), nil)
	root.SetSize(4, 3)
	if got := ansi.Strip(root.View()); !strings.Contains(got, "ok") {
		t.Errorf("view with nil siblings = %q, want visible content", got)
	}
}

func TestArrangePreservesLayerPointerAndZIndex(t *testing.T) {
	child := cell("x", 4, 3).ID("child").Z(7)
	root := New(DirRow, child)
	Arrange(root, 4, 3)
	if root.Children[0] != child {
		t.Fatal("Arrange replaced the child layer pointer")
	}
	if got := child.GetZ(); got != 7 {
		t.Errorf("z = %d, want preserved z-index 7", got)
	}
	if got := child.GetID(); got != "child" {
		t.Errorf("id = %q, want child", got)
	}
}
