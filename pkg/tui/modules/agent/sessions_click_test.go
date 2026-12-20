package agent

// Mouse row mapping. The compositor hands the page a layer-relative row, and
// lipgloss/table draws chrome (top border, header, separator) above the first
// data row. Assuming layer row 0 is data row 0 selected the first session when
// the user clicked the header, and offset every real row by three.

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/verdverm/veg/pkg/tui/core"
)

// sizedPage is a sessions page with rows loaded and a real size, which is the
// only state in which a click means anything.
func sizedPage(tb testing.TB, n, w, h int) *sessionsPage {
	tb.Helper()

	store := NewMockStore()
	sessions, err := store.ListSessions()
	if err != nil {
		tb.Fatal(err)
	}
	if n > len(sessions) {
		tb.Fatalf("the fixture has %d sessions, cannot build %d", len(sessions), n)
	}

	p := newSessionsPage(core.PageCtx{Theme: core.DefaultTheme()}, NewState(store)).(*sessionsPage)
	p.Update(tea.WindowSizeMsg{Width: w, Height: h})
	p.Update(sessionsLoadedMsg{sessions: sessions[:n]})
	return p
}

func clickRow(tb testing.TB, p *sessionsPage, relY int) {
	tb.Helper()
	p.HandleMouse(layerSessionsTable, tea.MouseClickMsg{Button: tea.MouseLeft, Y: relY}, 0, relY)
}

// TestClickBelowTheHeaderMapsToDataRows covers every row of table chrome, then
// every data row, then past the end.
func TestClickBelowTheHeaderMapsToDataRows(t *testing.T) {
	p := sizedPage(t, 3, 80, 24)

	headRows := tableHeaderRows(p.table())
	if headRows != 3 {
		t.Fatalf("header block is %d rows, want 3 (top border, header, separator) — "+
			"the table's border contract changed and the click mapping must follow it", headRows)
	}

	// Every chrome row selects nothing. The failure mode is a click on the
	// header moving the cursor, which is exactly what the old code did.
	for _, relY := range []int{0, 1, 2} {
		p.cursor = 2
		clickRow(t, p, relY)
		if p.cursor != 2 {
			t.Errorf("click on table chrome at layer row %d moved the cursor to %d", relY, p.cursor)
		}
	}

	for row := range 3 {
		p.cursor = 2
		clickRow(t, p, headRows+row)
		if p.cursor != row {
			t.Errorf("click on data row %d (layer row %d) selected index %d, want %d",
				row, headRows+row, p.cursor, row)
		}
	}

	// Past the last row: clamp, never index out of range.
	p.cursor = 0
	clickRow(t, p, headRows+9)
	if p.cursor != 2 {
		t.Errorf("click below the data set the cursor to %d, want the last index 2", p.cursor)
	}
}

// The viewport offset is part of the mapping: once scrolled, a click on the
// first visible row is not data row zero.
func TestClickAccountsForTheViewportOffset(t *testing.T) {
	// height 4 leaves a 3-row body under a 7-row table, so the viewport can
	// actually scroll and the offset is real.
	p := sizedPage(t, 3, 80, 4)

	headRows := tableHeaderRows(p.table())
	p.viewport.SetYOffset(1)
	if p.viewport.YOffset() != 1 {
		t.Fatal("the viewport refused the offset; the mapping below would prove nothing")
	}

	p.cursor = 0
	clickRow(t, p, headRows)
	if p.cursor != 1 {
		t.Errorf("click at the top of a scrolled table selected %d, want 1", p.cursor)
	}
}

func TestClickOnAnotherLayerIsIgnored(t *testing.T) {
	p := sizedPage(t, 3, 80, 24)
	headRows := tableHeaderRows(p.table())

	p.cursor = 2
	p.HandleMouse(layerSessionsHint, tea.MouseClickMsg{Button: tea.MouseLeft}, 0, headRows)
	if p.cursor != 2 {
		t.Errorf("a click on the hint layer moved the cursor to %d", p.cursor)
	}
}

func TestWheelMovesTheCursorWithinBounds(t *testing.T) {
	p := sizedPage(t, 3, 80, 24)

	wheel := func(b tea.MouseButton) {
		p.HandleMouse(layerSessionsTable, tea.MouseWheelMsg{Button: b}, 0, 0)
	}

	wheel(tea.MouseWheelDown)
	if p.cursor != 1 {
		t.Fatalf("after wheel down cursor = %d, want 1", p.cursor)
	}
	for range 5 {
		wheel(tea.MouseWheelDown)
	}
	if p.cursor != 2 {
		t.Errorf("wheel down overran: cursor = %d, want 2", p.cursor)
	}
	for range 5 {
		wheel(tea.MouseWheelUp)
	}
	if p.cursor != 0 {
		t.Errorf("wheel up underran: cursor = %d, want 0", p.cursor)
	}
}

// The header contract has to agree with what actually renders, or the click
// mapping is off by however many rows the table drew.
func TestHeaderRowsMatchTheRenderedTable(t *testing.T) {
	p := sizedPage(t, 3, 80, 24)

	lines := strings.Split(p.renderTable(80), "\n")
	if len(lines) < 3 {
		t.Fatalf("table rendered %d lines, want at least 3", len(lines))
	}

	headRows := tableHeaderRows(p.table())
	if got := lines[0]; !strings.Contains(got, "┌") {
		t.Errorf("first rendered row is %q, want the top border the mapping assumes", got)
	}
	if got := lines[headRows]; !strings.Contains(got, string(SeedSessionIDs[0])[:8]) {
		t.Errorf("row %d is %q, want the first data row the mapping assumes", headRows, got)
	}
}
