package agent

// The agent list page: the table is a generic component, so what this file pins
// is the page's side of the contract — the rows come from the service as a
// command, the table's keys reach the table, and the page repaints itself when
// its own data, size, or theme changes.

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/verdverm/veg/pkg/tui/core"
	"github.com/verdverm/veg/pkg/tui/internal/goldentest"
)

func listAt(tb testing.TB, w, h int) *listPage {
	tb.Helper()
	store := NewMockStore()
	p := newListPage(core.PageCtx{Theme: core.DefaultTheme()}, NewState(store)).(*listPage)
	p.Update(tea.WindowSizeMsg{Width: w, Height: h})

	agents, err := store.ListAgents()
	if err != nil {
		tb.Fatal(err)
	}
	p.Update(agentsLoadedMsg{agents: agents})
	return p
}

func listContent(tb testing.TB, p *listPage) string {
	tb.Helper()
	var parts []string
	for _, l := range p.Layers() {
		parts = append(parts, l.GetContent())
	}
	return goldentest.Normalize(strings.Join(parts, "\n"))
}

// The table only renders after the load command lands, so the page must ask for
// its rows from Init rather than reading them in the factory.
func TestListPageLoadsInInit(t *testing.T) {
	store := NewMockStore()
	p := newListPage(core.PageCtx{Theme: core.DefaultTheme()}, NewState(store)).(*listPage)

	cmd := p.Init()
	if cmd == nil {
		t.Fatal("Init returned no load command")
	}
	msg, ok := cmd().(agentsLoadedMsg)
	if !ok {
		t.Fatalf("Init command produced %T, want agentsLoadedMsg", cmd())
	}
	if len(msg.agents) == 0 {
		t.Fatal("the mock fixture is empty")
	}
	if p.table.Rows() != 0 {
		t.Error("the factory loaded rows before the command ran")
	}
}

func TestListPageRendersTheServiceRows(t *testing.T) {
	p := listAt(t, 100, 20)
	content := listContent(t, p)

	// Headings plus a row only the fixture contains, and the hint line.
	for _, want := range []string{"Agent", "Model", "Environ", "Tools", "coding_assist"} {
		if !strings.Contains(content, want) {
			t.Errorf("agent list is missing %q:\n%s", want, content)
		}
	}
	if !strings.Contains(content, "r refresh") {
		t.Errorf("the hint line is absent:\n%s", content)
	}
}

// The table owns j/k/g/G/pgup/pgdown. The page has to forward them, and has to
// declare them so the runtime does not treat them as its own aliases.
func TestListPageForwardsTableKeys(t *testing.T) {
	p := listAt(t, 100, 20)
	bindings := p.KeyBindings()
	if len(bindings) < 2 {
		t.Fatalf("page declares %d bindings, want the table's plus refresh", len(bindings))
	}

	p.Update(tea.KeyPressMsg{Code: 'j', Text: "j"})
	if got := p.table.Cursor(); got != 1 {
		t.Errorf("j moved the cursor to %d, want 1", got)
	}
	p.Update(tea.KeyPressMsg{Code: 'k', Text: "k"})
	if got := p.table.Cursor(); got != 0 {
		t.Errorf("k moved the cursor to %d, want 0", got)
	}
	p.Update(tea.KeyPressMsg{Code: 'G', Text: "G"})
	if got, want := p.table.Cursor(), p.table.Rows()-1; got != want {
		t.Errorf("G moved the cursor to %d, want %d", got, want)
	}
}

// r reloads through the service; the cursor survives and the rows are rebuilt.
func TestListPageRefreshReloads(t *testing.T) {
	p := listAt(t, 100, 20)
	p.table.SetCursor(2)

	_, cmd := p.Update(tea.KeyPressMsg{Code: 'r', Text: "r"})
	if cmd == nil {
		t.Fatal("r returned no command")
	}
	msg, ok := cmd().(agentsLoadedMsg)
	if !ok {
		t.Fatalf("r produced %T, want agentsLoadedMsg", cmd())
	}
	p.Update(msg)
	if got := p.table.Rows(); got == 0 {
		t.Error("refresh emptied the table")
	}
	if got := p.table.Cursor(); got != 2 {
		t.Errorf("refresh moved the cursor to %d, want it kept at 2", got)
	}
}

// A click on the table layer selects its row; the hint layer selects nothing.
func TestListPageRoutesClicksToTheTable(t *testing.T) {
	p := listAt(t, 100, 20)
	p.table.SetCursor(0)

	p.HandleMouse(layerAgentListHint, tea.MouseClickMsg{Button: tea.MouseLeft}, 0, 9)
	if got := p.table.Cursor(); got != 0 {
		t.Errorf("a click on the hint layer moved the cursor to %d", got)
	}

	// Row 4 of the layer is the second data row: 3 chrome rows, then data.
	p.HandleMouse(layerAgentListTable, tea.MouseClickMsg{Button: tea.MouseLeft, Y: 4}, 0, 4)
	if got := p.table.Cursor(); got != 1 {
		t.Errorf("clicking the second data row selected %d, want 1", got)
	}
}

// The table holds a rendered snapshot, so the page has to push a theme change
// into it; storing the theme on the page alone is not enough.
func TestListPageThemeChangeReachesTheTable(t *testing.T) {
	p := listAt(t, 100, 20)
	before := p.table.View()
	p.SetTheme(core.NewTheme(false))
	if p.table.View() == before {
		t.Error("the table snapshot did not follow the theme change")
	}
}

// A resize re-sizes the table from the flex column, so the rendered table still
// fits the window it was given.
func TestListPageResizeResizesTheTable(t *testing.T) {
	p := listAt(t, 100, 20)
	wide := p.table.View()

	p.Update(tea.WindowSizeMsg{Width: 50, Height: 10})
	if p.table.View() == wide {
		t.Error("the table did not re-render for the smaller size")
	}
	if got := len(strings.Split(p.table.View(), "\n")); got > 10 {
		t.Errorf("the table rendered %d rows into a 10 row window", got)
	}
}

// A load failure is reported in the hint line rather than swallowed, and the
// page keeps rendering.
func TestListPageSurfacesLoadErrors(t *testing.T) {
	p := listAt(t, 100, 20)
	p.Update(agentsLoadedMsg{err: ErrNotFound})
	if !strings.Contains(listContent(t, p), ErrNotFound.Error()) {
		t.Errorf("the load error is not shown:\n%s", listContent(t, p))
	}
}
