package agent

import (
	"strconv"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/verdverm/veg/pkg/tui/components/flex"
	"github.com/verdverm/veg/pkg/tui/components/table"
	"github.com/verdverm/veg/pkg/tui/core"
)

// Layer IDs for the agent list page.
const (
	layerAgentListTable = "page.agent.list.table"
	layerAgentListHint  = "page.agent.list.hint"
)

// agentColumns is the agent list table's column set. Sub-agent counts are part
// of an agent's composition rather than a list column, so they are left out: at
// narrow widths the description earns the space more than a second count.
var agentColumns = []table.Column{
	{Title: "Agent"},
	{Title: "Model"},
	{Title: "Environ"},
	{Title: "Tools"},
	{Title: "Description"},
}

// listPage is the agent list: a generic table over the module's Service, with a
// hint line under it. Loading happens in Init as a command, never in the factory.
type listPage struct {
	theme core.Theme
	state *State

	table   *table.Model
	loadErr error

	width, height int

	// rects come from the page's flex column: the table flexes, the hint is one
	// row. The table component is sized from them.
	tableRect, hintRect flex.Rect
}

func newListPage(ctx core.PageCtx, st *State) core.Page {
	p := &listPage{
		theme: ctx.Theme,
		state: st,
	}
	p.table = table.New(agentColumns, nil, ctx.Theme)
	return p
}

func (p *listPage) Route() string { return RouteList }
func (p *listPage) Title() string { return "agents" }
func (p *listPage) Init() tea.Cmd { return p.reload() }

// SetTheme implements core.ThemeReceiver. The table renders into a snapshot, so
// the new theme has to be pushed into it rather than only stored here.
func (p *listPage) SetTheme(t core.Theme) {
	p.theme = t
	p.table.SetTheme(t)
	p.relayout()
}

// reload is a command, so the async load path is the one exercised.
func (p *listPage) reload() tea.Cmd {
	return func() tea.Msg {
		agents, err := p.state.Service().ListAgents()
		return agentsLoadedMsg{agents: agents, err: err}
	}
}

type agentsLoadedMsg struct {
	agents []AgentSummary
	err    error
}

// KeyBindings declares the table's navigation keys plus nothing else: the list
// is read-only in this phase.
func (p *listPage) KeyBindings() []key.Binding {
	return append(p.table.KeyBindings(), keyRefresh)
}

func (p *listPage) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		p.width = msg.Width
		p.height = msg.Height
		p.relayout()
		return p, nil

	case agentsLoadedMsg:
		p.loadErr = msg.err
		if msg.err == nil {
			p.table.SetRows(agentRows(msg.agents))
		}
		p.relayout()
		return p, nil

	case tea.KeyPressMsg:
		if key.Matches(msg, keyRefresh) {
			return p, p.reload()
		}
		p.table.Update(msg)
		return p, nil
	}
	return p, nil
}

// agentRows converts the service rows into the table's string cells.
func agentRows(agents []AgentSummary) [][]string {
	rows := make([][]string, 0, len(agents))
	for _, a := range agents {
		rows = append(rows, []string{
			a.Name, a.Model, a.Environ,
			strconv.Itoa(a.Tools), a.Description,
		})
	}
	return rows
}

func (p *listPage) relayout() {
	l := flex.Arrange(flex.Column(
		flex.Text("table").WithFlex(1),
		flex.Text("hint").Fixed(0, 1),
	), p.width, p.height)
	p.tableRect, p.hintRect = l.Rects[0].Rect, l.Rects[1].Rect

	p.table.SetSize(p.tableRect.W, p.tableRect.H)
}

func (p *listPage) hintLine() string {
	if p.loadErr != nil {
		return p.theme.Err().Render(p.loadErr.Error())
	}
	if p.table.Rows() == 0 {
		return p.theme.Dim().Render("no agents · r refreshes from the mock store")
	}
	return p.theme.Dim().Render("j/k move · g/G first/last · r refresh")
}

// HelpSections documents the table's keys alongside the module's own sections.
func (p *listPage) HelpSections() []core.HelpSection {
	return []core.HelpSection{core.BindingsSection("Agent list", p.KeyBindings()...)}
}

func (p *listPage) Layers() []*lipgloss.Layer {
	return []*lipgloss.Layer{
		lipgloss.NewLayer(p.table.View()).ID(layerAgentListTable).
			X(p.tableRect.X).Y(p.tableRect.Y),
		lipgloss.NewLayer(p.hintLine()).ID(layerAgentListHint).
			X(p.hintRect.X).Y(p.hintRect.Y),
	}
}

func (p *listPage) HandleMouse(id string, msg tea.MouseMsg, relX, relY int) tea.Cmd {
	if id != layerAgentListTable {
		return nil
	}
	return p.table.HandleMouse(msg, relX, relY)
}

// View is side-effect free: relayout belongs to Update, and the runtime renders
// this page through Layers().
func (p *listPage) View() tea.View {
	return tea.NewView(lipgloss.JoinVertical(lipgloss.Left,
		p.table.View(), p.hintLine(),
	))
}
