package flex

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestUpdateIsANoOp(t *testing.T) {
	if cmd := New(DirRow).Update(tea.WindowSizeMsg{Width: 10, Height: 5}); cmd != nil {
		t.Fatal("Update returned a command for a pure layout component")
	}
}

func TestLayersReturnsArrangedChildrenWithMetadata(t *testing.T) {
	first := writeSpec(cell("one", 4, 3).ID("one"), layerSpec{id: "one", flex: 1})
	second := writeSpec(cell("two", 4, 3).ID("two"), layerSpec{id: "two", flex: 2})
	root := New(DirRow, first, nil, second)
	root.SetSize(12, 3)

	layers := root.Layers()
	if len(layers) != 2 {
		t.Fatalf("Layers returned %d children, want 2 non-nil children", len(layers))
	}
	for i, tc := range []struct {
		id         string
		x, w, flex int
	}{{"one", 0, 4, 1}, {"two", 4, 8, 2}} {
		spec := readSpec(layers[i])
		if spec.id != tc.id || spec.flex != tc.flex {
			t.Errorf("child %d metadata = %+v, want id %q flex %d", i, spec, tc.id, tc.flex)
		}
		if spec.width != tc.w || spec.height != 3 {
			t.Errorf("child %d arranged size = %dx%d, want %dx3", i, spec.width, spec.height, tc.w)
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
	if got := root.Children[1].GetX(); got != 4 {
		t.Errorf("second child x = %d, want 4", got)
	}
	if got := lipglossHeight(root.Children[0]); got != 5 {
		t.Errorf("stretched child height = %d, want inferred height 5", got)
	}
	var nilBox *Box
	if got := nilBox.Layers(); got != nil {
		t.Errorf("nil Box Layers = %v, want nil", got)
	}
}

func TestRepeatedArrangeIsStableAcrossResize(t *testing.T) {
	root := New(DirRow,
		writeSpec(cell("left", 2, 3), layerSpec{flex: 1}),
		writeSpec(cell("right", 2, 3), layerSpec{flex: 1}),
	)
	for _, width := range []int{11, 20, 7, 11} {
		Arrange(root, width, 3)
		wantFirst := width / 2
		if got := lipglossWidth(root.Children[0]); got != wantFirst {
			t.Errorf("width %d: first child = %d, want %d", width, got, wantFirst)
		}
		if got := lipglossWidth(root.Children[1]); got != width-wantFirst {
			t.Errorf("width %d: second child = %d, want %d", width, got, width-wantFirst)
		}
	}
}

func TestFlexRemainderGoesToLastFlexibleChild(t *testing.T) {
	root := New(DirRow,
		writeSpec(cell("a", 1, 3), layerSpec{flex: 1}),
		writeSpec(cell("b", 1, 3), layerSpec{flex: 1}),
		writeSpec(cell("c", 1, 3), layerSpec{flex: 1}),
	)
	Arrange(root, 8, 3)
	for i, want := range []int{2, 2, 4} {
		if got := lipglossWidth(root.Children[i]); got != want {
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

func TestFitHandlesANSIAndWideRunes(t *testing.T) {
	red := lipgloss.NewStyle().Foreground(lipgloss.Color("#ff0000")).Render("red")
	for _, tc := range []struct {
		name, content, want string
	}{
		{"ansi", red, "re"},
		{"wide", "界", "界"},
		{"clipped", "界x", "界"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := fit(tc.content, 2, 1)
			if ansi.Strip(got) != tc.want {
				t.Errorf("fit = %q, want %q", ansi.Strip(got), tc.want)
			}
			if width := ansi.StringWidth(got); width != 2 {
				t.Errorf("width = %d, want 2", width)
			}
		})
	}
	if got := fit("content", 0, 2); got != "" {
		t.Errorf("zero-width fit = %q, want empty", got)
	}
}
