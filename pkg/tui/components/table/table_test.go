package table

// The component's contract: a header is pinned above the data, the visible
// window follows the cursor, and the pointer maps to the same rows the renderer
// drew. Each of these was previously the page's job, duplicated per page.

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/verdverm/veg/pkg/tui/core"
	"github.com/verdverm/veg/pkg/tui/internal/goldentest"
)

var testColumns = []Column{{Title: "ID"}, {Title: "Name"}}

func testRows(n int) [][]string {
	rows := make([][]string, n)
	for i := range rows {
		rows[i] = []string{"r" + string(rune('0'+i%10)), "row name"}
	}
	return rows
}

func sized(tb testing.TB, rows, w, h int) *Model {
	tb.Helper()
	m := New(testColumns, testRows(rows), core.DefaultTheme())
	m.SetSize(w, h)
	return m
}

func visibleRows(tb testing.TB, m *Model) []string {
	tb.Helper()
	lines := strings.Split(goldentest.Normalize(m.View()), "\n")
	if len(lines) < m.chrome {
		tb.Fatalf("rendered %d lines, want at least the %d chrome rows", len(lines), m.chrome)
	}
	return lines[m.chrome:]
}

// The header must not scroll away: only the data rows move when the cursor goes
// past the visible window.
func TestHeaderStaysPinnedWhileRowsScroll(t *testing.T) {
	m := sized(t, 20, 40, 8)
	first := strings.Split(goldentest.Normalize(m.View()), "\n")[:m.chrome]

	m.SetCursor(19)

	last := strings.Split(goldentest.Normalize(m.View()), "\n")[:m.chrome]
	if strings.Join(first, "\n") != strings.Join(last, "\n") {
		t.Errorf("the header changed when the cursor moved:\n%s\n%s", first, last)
	}
	if m.Offset() == 0 {
		t.Error("the window never scrolled, so the cursor is off-screen")
	}
}

// The window has to keep the cursor drawn: a selection that is not rendered
// cannot be acted on.
func TestCursorIsAlwaysInTheVisibleWindow(t *testing.T) {
	m := sized(t, 20, 40, 8)

	for _, target := range []int{0, 19, 0, 10, 19, 5} {
		m.SetCursor(target)
		if m.Cursor() != target {
			t.Fatalf("SetCursor(%d) left the cursor at %d", target, m.Cursor())
		}
		if m.Cursor() < m.Offset() || m.Cursor() >= m.Offset()+m.visible {
			t.Errorf("cursor %d is outside the window [%d,%d)",
				m.Cursor(), m.Offset(), m.Offset()+m.visible)
		}
		if !strings.Contains(strings.Join(visibleRows(t, m), "\n"), "r"+string(rune('0'+target%10))) {
			t.Errorf("the selected row %d is not rendered:\n%s", target, m.View())
		}
	}
}

// Movement clamps at both ends rather than wrapping or panicking.
func TestMovementClampsAtTheEnds(t *testing.T) {
	m := sized(t, 3, 40, 12)

	m.Move(-5)
	if m.Cursor() != 0 {
		t.Errorf("move up from the top landed on %d", m.Cursor())
	}
	m.Move(100)
	if m.Cursor() != 2 {
		t.Errorf("move down past the end landed on %d, want 2", m.Cursor())
	}

	m.SetCursor(1)
	m.Update(tea.KeyPressMsg{Code: tea.KeyHome})
	if m.Cursor() != 0 {
		t.Errorf("home left the cursor at %d", m.Cursor())
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnd})
	if m.Cursor() != 2 {
		t.Errorf("end left the cursor at %d", m.Cursor())
	}
}

// A click on the table chrome selects nothing, and a click on a data row
// selects that row — mapped through the same offset the renderer used.
func TestClickMapsThroughTheResolvedOffset(t *testing.T) {
	m := sized(t, 20, 40, 8)
	m.SetCursor(19)

	for _, relY := range []int{0, 1, 2} {
		m.SetCursor(19)
		m.click(relY)
		if m.Cursor() != 19 {
			t.Errorf("a click on chrome row %d moved the cursor to %d", relY, m.Cursor())
		}
	}

	m.SetCursor(19)
	before := m.Offset()
	m.click(m.chrome)
	if m.Cursor() != before {
		t.Errorf("clicking the first visible row selected %d, want %d", m.Cursor(), before)
	}

	m.SetCursor(0)
	m.click(m.chrome + 1)
	if m.Cursor() != 1 {
		t.Errorf("clicking the second data row selected %d, want 1", m.Cursor())
	}
	m.click(m.chrome + 9)
	if m.Cursor() != 9 {
		t.Errorf("clicking a data row below the cursor selected %d, want 9", m.Cursor())
	}
	m.click(m.chrome + 100)
	if m.Cursor() != m.Rows()-1 {
		t.Errorf("clicking below the rows selected %d, want the last", m.Cursor())
	}
}

// Wheel events move the cursor with it, so the wheel and the click agree.
func TestWheelMovesTheCursor(t *testing.T) {
	m := sized(t, 10, 40, 8)
	m.HandleMouse(tea.MouseWheelMsg{Button: tea.MouseWheelDown}, 0, 0)
	if m.Cursor() != 1 {
		t.Fatalf("wheel down landed on %d", m.Cursor())
	}
	m.HandleMouse(tea.MouseWheelMsg{Button: tea.MouseWheelUp}, 0, 0)
	m.HandleMouse(tea.MouseWheelMsg{Button: tea.MouseWheelUp}, 0, 0)
	if m.Cursor() != 0 {
		t.Errorf("wheel up underran to %d", m.Cursor())
	}
}

// The rendered table must not exceed the size it was given, or the page around
// it overflows the terminal.
func TestRenderedSizeIsBoundedByTheArea(t *testing.T) {
	for _, size := range []struct{ w, h int }{{40, 8}, {60, 12}, {100, 6}} {
		m := sized(t, 20, size.w, size.h)
		for _, line := range strings.Split(m.View(), "\n") {
			if got := lipgloss.Width(line); got > size.w {
				t.Errorf("line is %d cells at width %d: %q", got, size.w, goldentest.Normalize(line))
			}
		}
		if got := lipgloss.Height(m.View()); got > size.h {
			t.Errorf("table is %d rows at height %d", got, size.h)
		}
	}
}

// An empty data set still renders the header and stays clickable without
// indexing anything out of range.
func TestEmptyTableIsSafe(t *testing.T) {
	m := sized(t, 0, 40, 8)
	m.Move(1)
	m.click(m.chrome)
	if m.Cursor() != 0 {
		t.Errorf("empty table cursor = %d", m.Cursor())
	}
	if _, ok := m.Selected(); ok {
		t.Error("empty table reported a selection")
	}
	if !strings.Contains(goldentest.Normalize(m.View()), "ID") {
		t.Errorf("empty table lost its header:\n%s", m.View())
	}
	m.SetSize(0, 0)
	if m.View() != "" {
		t.Errorf("a zero-size table rendered %q", m.View())
	}
}

// A theme change has to reach the rendered snapshot: content is built in Update,
// so storing the theme alone would leave the old colors on screen.
func TestThemeChangeReRendersTheSnapshot(t *testing.T) {
	m := sized(t, 3, 40, 8)
	before := m.View()
	m.SetTheme(core.NewTheme(false))
	if m.View() == before {
		t.Error("the rendered snapshot did not change with the theme")
	}
	if goldentest.Normalize(m.View()) != goldentest.Normalize(before) {
		t.Error("the theme changed the content, not just the styling")
	}
}

// SetRows keeps the cursor in range, so a shrinking fixture cannot leave the
// selection past the end.
func TestSetRowsClampsTheCursor(t *testing.T) {
	m := sized(t, 10, 40, 8)
	m.SetCursor(9)
	m.SetRows(testRows(2))
	if m.Rows() != 2 || m.Cursor() != 1 {
		t.Errorf("rows=%d cursor=%d, want 2 and 1", m.Rows(), m.Cursor())
	}
}
