package agent

import (
	"strconv"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"charm.land/lipgloss/v2/table"

	"github.com/verdverm/veg/pkg/tui/components/flex"
	"github.com/verdverm/veg/pkg/tui/core"
)

// Layer IDs for the sessions page. Every hittable layer needs an ID: empty-ID
// layers are invisible to Compositor.Hit.
const (
	layerSessionsTable = "page.agent.sessions.table"
	layerSessionsHint  = "page.agent.sessions.hint"
)

// sessionsPage is the mock session table: lipgloss/table for rendering, a
// viewport for the clip, and NavigateMsg for leaving. Loading happens in Init as
// a command, never in the factory.
type sessionsPage struct {
	theme core.Theme
	state *State

	viewport viewport.Model
	cursor   int
	rows     []SessionSummary
	loadErr  error
	notice   string

	width, height int

	// rects come from the page's flex column: the table flexes, the hint is one
	// row. Layers and the viewport are sized from them.
	tableRect, hintRect flex.Rect
}

func newSessionsPage(ctx core.PageCtx, st *State) core.Page {
	return &sessionsPage{
		theme:    ctx.Theme,
		state:    st,
		viewport: viewport.New(),
	}
}

func (p *sessionsPage) Route() string { return RouteSessions }
func (p *sessionsPage) Title() string { return "sessions" }
func (p *sessionsPage) Init() tea.Cmd { return p.reload() }

// SetTheme implements core.ThemeReceiver. The table is rebuilt from the theme at
// render time via StyleFunc, but the viewport holds a rendered snapshot, so the
// content has to be re-rendered for the new theme to show.
func (p *sessionsPage) SetTheme(t core.Theme) {
	p.theme = t
	p.relayout()
}

// reload returns a command rather than loading inline, so the async path (and,
// later, staleness guarding) is the one being exercised.
func (p *sessionsPage) reload() tea.Cmd {
	return func() tea.Msg {
		sessions, err := p.state.Service().ListSessions()
		return sessionsLoadedMsg{sessions: sessions, err: err}
	}
}

type sessionsLoadedMsg struct {
	sessions []SessionSummary
	err      error
}

type sessionsDeletedMsg struct{ deleted SessionID }

func (p *sessionsPage) KeyBindings() []key.Binding {
	return append(navBindings, keyInfo)
}

func (p *sessionsPage) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		p.width = msg.Width
		p.height = msg.Height
		p.relayout()
		return p, nil

	case sessionsLoadedMsg:
		p.loadErr = msg.err
		if msg.err == nil {
			p.rows = msg.sessions
		}
		p.clampCursor()
		p.relayout()
		return p, nil

	case sessionsErrMsg:
		p.loadErr = msg.err
		p.relayout()
		return p, nil

	case sessionsDeletedMsg:
		for i, s := range p.rows {
			if s.ID == msg.deleted {
				rows := make([]SessionSummary, 0, len(p.rows)-1)
				rows = append(rows, p.rows[:i]...)
				rows = append(rows, p.rows[i+1:]...)
				p.rows = rows
				break
			}
		}
		p.clampCursor()
		p.relayout()
		p.notice = "deleted " + string(msg.deleted)
		return p, nil

	case tea.KeyPressMsg:
		switch {
		case key.Matches(msg, keyDown):
			p.cursor = min(p.maxCursor(), p.cursor+1)
			p.relayout()
			return p, nil
		case key.Matches(msg, keyUp):
			p.cursor = max(0, p.cursor-1)
			p.relayout()
			return p, nil
		case key.Matches(msg, keyEnter):
			return p, p.openRoute(PathChat)
		case key.Matches(msg, keyInfo):
			return p, p.openRoute(PathInfo)
		case key.Matches(msg, keyRefresh):
			return p, p.reload()
		case key.Matches(msg, keyDelete):
			return p, p.deleteCurrent()
		}
	}

	var cmd tea.Cmd
	p.viewport, cmd = p.viewport.Update(msg)
	return p, cmd
}

func (p *sessionsPage) maxCursor() int { return max(0, len(p.rows)-1) }

func (p *sessionsPage) clampCursor() {
	if p.cursor > p.maxCursor() {
		p.cursor = p.maxCursor()
	}
}

func (p *sessionsPage) current() (SessionSummary, bool) {
	if p.cursor >= len(p.rows) {
		return SessionSummary{}, false
	}
	return p.rows[p.cursor], true
}

func (p *sessionsPage) openRoute(build func(SessionID) string) tea.Cmd {
	sess, ok := p.current()
	if !ok {
		p.notice = "no session selected"
		p.relayout()
		return nil
	}
	return core.GoTo(build(sess.ID), nil)
}

func (p *sessionsPage) deleteCurrent() tea.Cmd {
	sess, ok := p.current()
	if !ok {
		p.notice = "no session selected"
		p.relayout()
		return nil
	}
	return func() tea.Msg {
		if err := p.state.Service().DeleteSession(sess.ID); err != nil {
			return sessionsErrMsg{err: err}
		}
		return sessionsDeletedMsg{deleted: sess.ID}
	}
}

// sessionsErrMsg carries a delete failure back into the page's own state.
type sessionsErrMsg struct{ err error }

// Selected is exposed for tests: the cursor position is the page's own state.
func (p *sessionsPage) Selected() SessionID {
	sess, _ := p.current()
	return sess.ID
}

// relayout sizes the viewport and re-renders. The cursor is part of the rendered
// content, so any cursor move re-renders.
func (p *sessionsPage) relayout() {
	l := flex.Arrange(flex.Column(
		flex.Text("table").WithFlex(1),
		flex.Text("hint").Fixed(0, 1),
	), p.width, p.height)
	p.tableRect, p.hintRect = l.Rects[0].Rect, l.Rects[1].Rect

	p.viewport.SetWidth(p.tableRect.W)
	p.viewport.SetHeight(p.tableRect.H)
	p.viewport.SetContent(p.renderTable(max(1, p.tableRect.W)))
}

func (p *sessionsPage) renderTable(width int) string {
	return p.table().Width(max(1, width)).Render()
}

// table builds the table from the current rows. It is a method rather than an
// inline block in renderTable because the click mapping has to ask the same
// border contract the renderer uses, and the two must not be able to disagree.
func (p *sessionsPage) table() *table.Table {
	cursor := p.cursor + 1 // +1: row 0 is the header in lipgloss/table

	t := table.New().
		Headers("ID", "Title", "Agent", "Model", "Env", "Msgs", "Updated").
		StyleFunc(func(row, col int) lipgloss.Style {
			switch row {
			case table.HeaderRow:
				return p.theme.Heading()
			case cursor:
				return p.theme.Selected()
			default:
				return p.theme.Text()
			}
		})

	for _, s := range p.rows {
		t.Row(
			string(s.ID), s.Title, s.Agent, s.Model, s.EnvName,
			strconv.Itoa(s.Messages), s.UpdatedAt,
		)
	}
	return t
}

func (p *sessionsPage) hintLine() string {
	if p.notice != "" {
		return p.theme.Text().Render(p.notice)
	}
	if p.loadErr != nil {
		return p.theme.Err().Render(p.loadErr.Error())
	}
	if len(p.rows) == 0 {
		return p.theme.Dim().Render("no sessions · r refreshes from the mock store")
	}
	return p.theme.Dim().Render("enter chat · i info · j/k move · D delete · r refresh")
}

func (p *sessionsPage) Layers() []*lipgloss.Layer {
	return []*lipgloss.Layer{
		lipgloss.NewLayer(p.viewport.View()).ID(layerSessionsTable).
			X(p.tableRect.X).Y(p.tableRect.Y),
		lipgloss.NewLayer(p.hintLine()).ID(layerSessionsHint).
			X(p.hintRect.X).Y(p.hintRect.Y),
	}
}

// tableHeaderRows is how many rendered rows sit above the first data row, from
// lipgloss/table's border contract: top border, header, header separator. It is
// read from the table's own border flags rather than assumed to be zero, which
// is what made a click on the header select the first session.
//
// Header cells are always truncated rather than wrapped by the table, so the
// header block is exactly one row tall.
func tableHeaderRows(t *table.Table) int {
	rows := 1
	if t.GetBorderTop() {
		rows++
	}
	if t.GetBorderHeader() {
		rows++
	}
	return rows
}

// handleTableClick maps a layer-relative row to a data row. Rows above the
// first data row — top border, header, separator — are chrome of the table and
// select nothing.
//
// One rendered line is assumed to be one data row. That holds until a cell
// wraps to a second line, which lipgloss/table exposes no per-row height for;
// a wrapped row shifts only the rows below it, and the selection stays inside
// the table.
func (p *sessionsPage) handleTableClick(relY int) {
	headRows := tableHeaderRows(p.table())
	row := p.viewport.YOffset() + relY - headRows
	if row < 0 {
		return
	}
	p.cursor = min(p.maxCursor(), row)
	p.relayout()
}

func (p *sessionsPage) HandleMouse(id string, msg tea.MouseMsg, relX, relY int) tea.Cmd {
	if id != layerSessionsTable {
		return nil
	}
	switch msg.Mouse().Button {
	case tea.MouseWheelUp:
		p.cursor = max(0, p.cursor-1)
		p.relayout()
	case tea.MouseWheelDown:
		p.cursor = min(p.maxCursor(), p.cursor+1)
		p.relayout()
	case tea.MouseLeft:
		if core.IsLeftClick(msg) {
			p.handleTableClick(relY)
		}
	}
	return nil
}

// View is side-effect free: relayout belongs to Update. The runtime renders this
// page through Layers(), and content is rebuilt on every size, cursor, and
// data-change message.
func (p *sessionsPage) View() tea.View {
	return tea.NewView(lipgloss.JoinVertical(lipgloss.Left,
		p.viewport.View(), p.hintLine(),
	))
}
