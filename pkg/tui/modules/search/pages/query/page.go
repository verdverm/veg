// Package query is the search module's results page, configured by the term it
// renders. It depends on the route vocabulary, never on the module that wires
// it up.
package query

import (
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/verdverm/veg/pkg/tui/core"
	"github.com/verdverm/veg/pkg/tui/modules/search/routes"
)

// page renders lorem hits for one query term.
type page struct {
	theme core.Theme
	q     string

	width, height int
}

// New builds the results page for one query term.
func New(ctx core.PageCtx, q string) core.Page {
	return &page{theme: ctx.Theme, q: q}
}

func (p *page) Route() string { return routes.Prefix + "/" + p.q }
func (p *page) Title() string { return "query" }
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
	q := p.q
	if q == "" {
		q = "(no query)"
	}
	lines := make([]string, 0, 3)
	for i := 1; i <= 3; i++ {
		lines = append(lines, "  "+p.theme.Text().Render(
			strconv.Itoa(i)+". lorem ipsum result for "+strings.TrimSpace(q),
		))
	}
	content := lipgloss.JoinVertical(lipgloss.Left,
		p.theme.Heading().Render("results for "+q),
		lipgloss.JoinVertical(lipgloss.Left, lines...),
	)
	if p.width > 0 {
		content = lipgloss.NewStyle().Width(p.width).MaxWidth(p.width).Render(content)
	}
	return tea.NewView(content)
}
