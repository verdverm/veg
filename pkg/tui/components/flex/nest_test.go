package flex

import "testing"

func TestNestedChatPageColumn(t *testing.T) {
	root := New(DirColumn,
		cell("chat history", 40, 5),
		cell("activity", 40, 1),
		cell("error", 40, 1),
		cell("input", 40, 3),
		cell("session info", 40, 3),
	)
	Arrange(root, 40, 13)

	for i, want := range []int{0, 5, 6, 7, 10} {
		if got := layerOf(root.Children[i]).GetY(); got != want {
			t.Errorf("child %d y = %d, want %d", i, got, want)
		}
	}
}

func TestRowViewNestsInsideColumn(t *testing.T) {
	row := New(DirRow, cell("tree", 10, 5), cell("content", 20, 5))
	row.SetSize(30, 5)
	nested := cell(render(row), 32, 7)

	root := New(DirColumn, cell("header", 32, 3), nested, cell("status", 32, 3))
	Arrange(root, 32, 13)

	if got := nested.GetY(); got != 3 {
		t.Errorf("nested row y = %d, want 3", got)
	}
	if got := layerOf(root.Children[2]).GetY(); got != 10 {
		t.Errorf("status y = %d, want 10", got)
	}
}

func TestNestedLayersArePositionedFromAbsoluteParentCoordinates(t *testing.T) {
	inner := New(DirRow, cell("b", 3, 3), cell("c", 7, 3))
	inner.SetSize(10, 3)
	nested := cell(render(inner), 12, 5)

	root := New(DirColumn, cell("a", 12, 3), nested)
	Arrange(root, 12, 8)

	if got := nested.GetY(); got != 3 {
		t.Errorf("nested layer y = %d, want 3", got)
	}
	if got := layerOf(inner.Children[1]).GetX(); got != 3 {
		t.Errorf("inner child x = %d, want 3 within its composed render", got)
	}
}
