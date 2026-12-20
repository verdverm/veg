package agent

import (
	"maps"
	"slices"
	"strconv"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/verdverm/veg/pkg/tui/components/flex"
	"github.com/verdverm/veg/pkg/tui/core"
)

// infoTabs are the mock detail tabs. The names mirror what a real info page
// would show without pretending to compute it.
var infoTabs = []string{"summary", "messages", "state", "usage"}

// infoPage is the session detail page: tabs over the same snapshot the chat page
// renders.
type infoPage struct {
	theme core.Theme
	state *State
	sid   SessionID

	viewport viewport.Model
	tab      int

	snapshot SessionSnapshot
	loadErr  error

	width, height int

	// rects come from the page's flex column: the tab strip is one row, the body
	// flexes. Layers and the viewport are sized from them.
	tabsRect, bodyRect flex.Rect
}

func newInfoPage(ctx core.PageCtx, st *State, sid SessionID) core.Page {
	return &infoPage{
		theme:    ctx.Theme,
		state:    st,
		sid:      sid,
		viewport: viewport.New(),
	}
}

func (p *infoPage) Route() string { return PathInfo(p.sid) }
func (p *infoPage) Title() string { return "info " + string(p.sid) }
func (p *infoPage) Init() tea.Cmd { return p.load() }

// SetTheme implements core.ThemeReceiver. The tab body lives in the viewport as
// rendered content, so it has to be re-rendered rather than just restyled.
func (p *infoPage) SetTheme(t core.Theme) {
	p.theme = t
	p.relayout()
}

func (p *infoPage) load() tea.Cmd {
	sid := p.sid
	return func() tea.Msg {
		snap, err := p.state.Service().GetSession(sid)
		return infoLoadedMsg{sid: sid, snapshot: snap, err: err}
	}
}

type infoLoadedMsg struct {
	sid      SessionID
	snapshot SessionSnapshot
	err      error
}

func (p *infoPage) KeyBindings() []key.Binding {
	return []key.Binding{keyBack, keyNextTab, keyPrevTab, keyUp, keyDown}
}

func (p *infoPage) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		p.width = msg.Width
		p.height = msg.Height
		p.relayout()
		return p, nil

	case infoLoadedMsg:
		if msg.sid != p.sid {
			return p, nil
		}
		p.snapshot = msg.snapshot
		p.loadErr = msg.err
		p.relayout()
		return p, nil

	case tea.KeyPressMsg:
		switch {
		case key.Matches(msg, keyBack):
			// return p, core.GoTo(RouteSessions, nil)
		case key.Matches(msg, keyNextTab):
			p.tab = min(len(infoTabs)-1, p.tab+1)
			p.relayout()
			return p, nil
		case key.Matches(msg, keyPrevTab):
			p.tab = max(0, p.tab-1)
			p.relayout()
			return p, nil
		}
	}

	var cmd tea.Cmd
	p.viewport, cmd = p.viewport.Update(msg)
	return p, cmd
}

func (p *infoPage) relayout() {
	l := flex.Arrange(flex.Column(
		flex.Text("tabs").Fixed(0, 1),
		flex.Text("body").WithFlex(1),
	), p.width, p.height)
	p.tabsRect, p.bodyRect = l.Rects[0].Rect, l.Rects[1].Rect

	p.viewport.SetWidth(p.bodyRect.W)
	p.viewport.SetHeight(p.bodyRect.H)
	p.viewport.SetContent(p.renderTab(max(1, p.bodyRect.W)))
}

func (p *infoPage) renderTabs() string {
	rendered := make([]string, 0, len(infoTabs))
	for i, name := range infoTabs {
		if i == p.tab {
			rendered = append(rendered, p.theme.Selected().Render(name))
			continue
		}
		rendered = append(rendered, p.theme.Dim().Render(name))
	}
	return lipgloss.JoinHorizontal(lipgloss.Top, rendered...)
}

func (p *infoPage) renderTab(width int) string {
	if p.loadErr != nil {
		return p.theme.Err().Render(p.loadErr.Error())
	}
	var content string
	switch infoTabs[p.tab] {
	case "summary":
		content = p.renderSummary()
	case "messages":
		content = renderChatHistory(p.theme, 0, p.snapshot.Messages)
	case "state":
		content = p.renderState()
	case "usage":
		content = p.renderUsage()
	}
	return lipgloss.NewStyle().
		Width(width).
		MaxWidth(width).
		MaxHeight(p.viewport.Height()).
		Render(content)
}

func (p *infoPage) renderSummary() string {
	s := p.snapshot.Summary
	return lipgloss.JoinVertical(lipgloss.Left,
		pair(p.theme, "id", string(s.ID)),
		pair(p.theme, "title", s.Title),
		pair(p.theme, "agent", s.Agent),
		pair(p.theme, "model", s.Model),
		pair(p.theme, "environ", s.EnvName),
		pair(p.theme, "messages", strconv.Itoa(s.Messages)),
		pair(p.theme, "updated", s.UpdatedAt),
		pair(p.theme, "cost", money(p.theme, s.CostUSD)),
	)
}

func (p *infoPage) renderState() string {
	keys := slices.Sorted(maps.Keys(p.snapshot.State))
	lines := make([]string, 0, len(keys))
	for _, k := range keys {
		lines = append(lines, pair(p.theme, k, p.snapshot.State[k]))
	}
	if len(lines) == 0 {
		return p.theme.Dim().Render("state is empty")
	}
	return lipgloss.JoinVertical(lipgloss.Left, lines...)
}

func (p *infoPage) renderUsage() string {
	u := p.snapshot.Usage
	return lipgloss.JoinVertical(lipgloss.Left,
		pair(p.theme, "prompt", strconv.Itoa(u.PromptTokens)),
		pair(p.theme, "output", strconv.Itoa(u.OutputTokens)),
		pair(p.theme, "cached", strconv.Itoa(u.CachedTokens)),
		pair(p.theme, "cost", money(p.theme, u.CostUSD)),
	)
}

func pair(t core.Theme, k, v string) string {
	return "  " + t.Dim().Render(k+" ") + t.Text().Render(v)
}

func money(t core.Theme, usd float64) string {
	return t.Accent().Render("$" + strconv.FormatFloat(usd, 'f', 4, 64))
}

// Layers gives the tab strip and the body their own hittable regions.
func (p *infoPage) Layers() []*lipgloss.Layer {
	return []*lipgloss.Layer{
		lipgloss.NewLayer(p.renderTabs()).ID("page.agent.info.tabs").
			X(p.tabsRect.X).Y(p.tabsRect.Y),
		lipgloss.NewLayer(p.viewport.View()).ID("page.agent.info.body").
			X(p.bodyRect.X).Y(p.bodyRect.Y),
	}
}

// View is side-effect free: relayout belongs to Update, and the runtime renders
// this page through Layers().
func (p *infoPage) View() tea.View {
	return tea.NewView(lipgloss.JoinVertical(lipgloss.Left, p.renderTabs(), p.viewport.View()))
}
