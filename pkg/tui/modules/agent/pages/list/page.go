// Package list is the agent module's sessions list page. It depends on the
// session data model and the route vocabulary, never on the module that wires
// it up.
package list

import (
	"fmt"
	"strconv"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/verdverm/veg/pkg/tui/components/flex"
	"github.com/verdverm/veg/pkg/tui/components/table"
	"github.com/verdverm/veg/pkg/tui/core"
	"github.com/verdverm/veg/pkg/tui/modules/agent/routes"
	"github.com/verdverm/veg/pkg/tui/modules/agent/session"
)

// Layer IDs for the list page.
const (
	layerListTable = "page.agent.list.table"
	layerListHint  = "page.agent.list.hint"
)

// listColumns mirrors the sessions list in pkg/agent/cmd/tui/views/list.go.
var listColumns = []table.Column{
	{Title: "Pos"},
	{Title: "Title"},
	{Title: "Turns:Events"},
	{Title: "Last Update"},
	{Title: "ID"},
}

// listPage is the session list, rendered with the generic table component. The
// page is the view; there is no separate sessions page.
type listPage struct {
	theme core.Theme
	svc   session.Service

	table   *table.Model
	loadErr error
	notice  string

	width, height int

	// layout owns the page's flex column. Its arranged layers are shared by
	// rendering and pointer hit testing.
	layout *flex.Box
}

// New builds the sessions list page over a session service.
func New(ctx core.PageCtx, svc session.Service) core.Page {
	return &listPage{
		theme: ctx.Theme,
		svc:   svc,
		table: table.New(listColumns, nil, ctx.Theme),
	}
}

func (p *listPage) Route() string { return routes.List }
func (p *listPage) Title() string { return "sessions" }
func (p *listPage) Init() tea.Cmd { return p.load() }

// SetTheme implements core.ThemeReceiver. The table rebuilds its snapshot from
// the theme, the hint is derived in View.
func (p *listPage) SetTheme(t core.Theme) {
	p.theme = t
	p.table.SetTheme(t)
	p.relayout()
}

// load fetches the mock session rows as a command, never in the factory.
func (p *listPage) load() tea.Cmd {
	return func() tea.Msg {
		sessions, err := p.svc.ListSessions()
		return listLoadedMsg{sessions: sessions, err: err}
	}
}

type listLoadedMsg struct {
	sessions []session.SessionSummary
	err      error
}

type listDeletedMsg struct{ deleted session.SessionID }

type listErrMsg struct{ err error }

func (p *listPage) KeyBindings() []key.Binding {
	return append(p.table.KeyBindings(), keyEnter, keyRefresh, keyDelete, keyInfo)
}

// SetSize implements core.Sizeable. The runtime calls this in Update with the
// page's slice of the frame; tea.WindowSizeMsg never reaches a page.
func (p *listPage) SetSize(w, h int) {
	p.width = w
	p.height = h
	p.relayout()
}

func (p *listPage) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case listLoadedMsg:
		p.loadErr = msg.err
		if msg.err == nil {
			p.table.SetRows(sessionRows(msg.sessions))
		}
		p.relayout()
		return p, nil

	case listDeletedMsg:
		p.notice = "deleted " + string(msg.deleted)
		p.relayout()
		return p, p.load()

	case listErrMsg:
		p.loadErr = msg.err
		p.relayout()
		return p, nil

	case tea.KeyPressMsg:
		p.table.Update(msg)
		p.relayout()
		switch {
		case key.Matches(msg, keyEnter):
			return p, p.openChat()
		case key.Matches(msg, keyRefresh):
			return p, p.load()
		case key.Matches(msg, keyDelete):
			return p, p.deleteCurrent()
		case key.Matches(msg, keyInfo):
			return p, core.GoTo("info", nil)
		}
		return p, nil
	}
	return p, nil
}

// sessionRows builds the table's string cells, mirroring the old TUI's list:
// zero-based position, turns:events, and the session id last.
func sessionRows(sessions []session.SessionSummary) [][]string {
	rows := make([][]string, 0, len(sessions))
	for i, s := range sessions {
		rows = append(rows, []string{
			strconv.Itoa(i), s.Title,
			fmt.Sprintf("%d:%d", s.Turns, s.Events),
			s.UpdatedAt, string(s.ID),
		})
	}
	return rows
}

// selectedID is the id of the row under the cursor, read from the same row the
// table rendered, so the pointer mapping and the keyboard agree.
func (p *listPage) selectedID() (session.SessionID, bool) {
	row, ok := p.table.Selected()
	if !ok || len(row) == 0 {
		return "", false
	}
	return session.SessionID(row[len(row)-1]), true
}

func (p *listPage) openChat() tea.Cmd {
	sid, ok := p.selectedID()
	if !ok {
		p.notice = "no session selected"
		p.relayout()
		return nil
	}
	return core.GoToDest(routes.PathChat(sid))
}

func (p *listPage) deleteCurrent() tea.Cmd {
	sid, ok := p.selectedID()
	if !ok {
		p.notice = "no session selected"
		p.relayout()
		return nil
	}
	return func() tea.Msg {
		if err := p.svc.DeleteSession(sid); err != nil {
			return listErrMsg{err: err}
		}
		return listDeletedMsg{deleted: sid}
	}
}

func (p *listPage) relayout() {
	if p.width <= 0 || p.height <= 0 {
		return
	}
	if p.layout == nil {
		p.layout = flex.New(flex.DirColumn)
	}
	p.layout.SetSize(p.width, p.height)
	p.table.SetSize(p.width, max(0, p.height-1))
	// The table renders shorter than the space it was given; size it to what it
	// actually renders so the hint sits directly under it.
	p.table.SetSize(p.width, lipgloss.Height(p.table.View()))
	p.setLayoutChildren()
	flex.Arrange(p.layout, p.width, p.height)
}

func (p *listPage) setLayoutChildren() {
	p.layout.Children = []any{
		lipgloss.NewLayer(p.table.View()).ID(layerListTable),
		lipgloss.NewLayer(p.hintView()).ID(layerListHint),
	}
}

func (p *listPage) Layers() []*lipgloss.Layer {
	if p.layout == nil {
		return nil
	}
	return p.layout.Layers()
}

func (p *listPage) hintView() string {
	if p.notice != "" {
		return p.notice
	}
	return "enter chat · j/k move · D delete · r refresh"
}

func (p *listPage) HandleMouse(id string, msg tea.MouseMsg, relX, relY int) tea.Cmd {
	if id != layerListTable {
		return nil
	}
	return p.table.HandleMouse(msg, relX, relY)
}

// View is side-effect free: relayout belongs to Update, and the runtime renders
// this page through Layers().
func (p *listPage) View() tea.View {
	return tea.NewView(p.table.View())
}
