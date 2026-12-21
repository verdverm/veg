// Package info is a third mock module with one path and no state, included for
// the same reason as search: adding an area must stay a directory plus one line
// in the composition root.
package info

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/verdverm/veg/pkg/runtime"
	"github.com/verdverm/veg/pkg/tui/core"
)

// Prefix is the path segment this module owns.
const Prefix = "info"

// Module returns the info registration.
func Module(_ *runtime.Runtime) core.Module {
	m := core.NewModule("info", Prefix)
	m.SetRoute(handle)
	return m
}

func handle(ctx core.PageCtx, rest []string, _ map[string]string) core.Page {
	if len(rest) > 0 {
		return nil
	}
	return &page{theme: ctx.Theme}
}

type page struct {
	theme core.Theme
	width int
}

func (p *page) Route() string { return Prefix }
func (p *page) Title() string { return "about" }
func (p *page) Init() tea.Cmd { return nil }

// SetTheme implements core.ThemeReceiver. Content is derived in View, so
// swapping the value is the whole update.
func (p *page) SetTheme(t core.Theme) { p.theme = t }

func (p *page) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if size, ok := msg.(tea.WindowSizeMsg); ok {
		p.width = size.Width
	}
	return p, nil
}

func (p *page) View() tea.View {
	blocks := []string{
		"veg tui — tracer bullet",
		"core: contracts only, charm + stdlib",
		"components: dialogs, commandlist, flex",
		"modules: home, agent, search, info",
		"runtime: the only model that returns a view",
	}
	lines := make([]string, 0, len(blocks))
	for _, b := range blocks {
		lines = append(lines, "  "+p.theme.Text().Render(b))
	}
	content := lipgloss.JoinVertical(lipgloss.Left,
		p.theme.Heading().Render("layers"),
		lipgloss.JoinVertical(lipgloss.Left, lines...),
		"",
		p.theme.Dim().Render(strings.Repeat("· ", 20)),
	)
	if p.width > 0 {
		content = lipgloss.NewStyle().Width(p.width).MaxWidth(p.width).Render(content)
	}
	return tea.NewView(content)
}
