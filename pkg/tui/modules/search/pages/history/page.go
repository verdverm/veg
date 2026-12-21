// Package history is the search module's recent-routes page. It depends on the
// route vocabulary, never on the module that wires it up.
package history

import (
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/verdverm/veg/pkg/tui/core"
	"github.com/verdverm/veg/pkg/tui/modules/search/routes"
)

// page is the mock recent-routes list.
type page struct {
	theme core.Theme

	width, height int
}

// New builds the recent-routes page.
func New(ctx core.PageCtx) core.Page {
	return &page{theme: ctx.Theme}
}

func (p *page) Route() string { return routes.History }
func (p *page) Title() string { return "history" }
func (p *page) Init() tea.Cmd { return nil }

// SetTheme implements core.ThemeReceiver. Content is derived in View, so
// swapping the value is the whole update.
func (p *page) SetTheme(t core.Theme) { p.theme = t }

// SetSize implements core.Sizeable. The runtime calls this in Update with the
// page's slice of the frame; tea.WindowSizeMsg never reaches a page.
func (p *page) SetSize(w, h int) {
	p.width = w
	p.height = h
}

func (p *page) Update(msg tea.Msg) (tea.Model, tea.Cmd) { return p, nil }

func (p *page) View() tea.View {
	lines := []string{
		"agent/sessions/mock-1/chat",
		"agent/sessions/mock-2/chat",
		"agent/sessions/mock-1/info",
		routes.History,
	}
	rendered := make([]string, 0, len(lines))
	for _, l := range lines {
		rendered = append(rendered, "  "+p.theme.Text().Render(l))
	}
	content := lipgloss.JoinVertical(lipgloss.Left,
		p.theme.Heading().Render("recent routes"),
		lipgloss.JoinVertical(lipgloss.Left, rendered...),
	)
	if p.width > 0 {
		content = lipgloss.NewStyle().Width(p.width).MaxWidth(p.width).Render(content)
	}
	return tea.NewView(content)
}
