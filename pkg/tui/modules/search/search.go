// Package search is a second mock module, present to prove the architecture
// claim: a new feature area is a directory plus one registration line. It owns
// the `search` prefix; `search/history` and `search/<term>` are its own paths.
package search

import (
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/verdverm/veg/pkg/tui/core"
)

// Prefix is the path segment this module owns.
const Prefix = "search"

// ArgQuery names the query argument, so a caller can pass a term without
// encoding it in the path: GoTo(Prefix, map[string]string{ArgQuery: "mock"}).
const ArgQuery = "q"

// Module returns the search registration.
func Module() core.Module {
	m := core.NewModule("search", Prefix)
	m.SetRoute(handle)
	m.AddCommand(core.Command{
		ID:       "search.query.mock",
		Title:    "search mock results",
		Group:    "search",
		Keywords: []string{"search", "lorem"},
		Run:      core.GoTo(Prefix+"/mock", nil),
	})
	m.AddHelp(core.ProseSection("Search",
		"placeholder module: history lists lorem rows, query renders lorem hits",
	))
	return m
}

// handle reads the rest of the path: "history" is the list, any other first
// segment is the query term. The term may also arrive as an argument.
func handle(ctx core.PageCtx, rest []string, args map[string]string) core.Page {
	if len(rest) > 0 && rest[0] == "history" {
		return &historyPage{theme: ctx.Theme}
	}
	q := args[ArgQuery]
	if len(rest) > 0 {
		q = rest[0]
	}
	return &queryPage{theme: ctx.Theme, q: q}
}

type historyPage struct {
	theme core.Theme
	width int
}

func (p *historyPage) Route() string { return Prefix + "/history" }
func (p *historyPage) Title() string { return "history" }
func (p *historyPage) Init() tea.Cmd { return nil }

// SetTheme implements core.ThemeReceiver. Content is derived in View, so
// swapping the value is the whole update.
func (p *historyPage) SetTheme(t core.Theme) { p.theme = t }

func (p *historyPage) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if size, ok := msg.(tea.WindowSizeMsg); ok {
		p.width = size.Width
	}
	return p, nil
}

func (p *historyPage) View() tea.View {
	lines := []string{
		"agent/sessions/mock-1/chat",
		"agent/sessions/mock-2/chat",
		"agent/sessions/mock-1/info",
		"search/history",
	}
	rendered := make([]string, 0, len(lines))
	for _, l := range lines {
		rendered = append(rendered, "  "+p.theme.Text().Render(l))
	}
	return tea.NewView(clamp(p.theme, p.width, 0, lipgloss.JoinVertical(lipgloss.Left,
		p.theme.Heading().Render("recent routes"),
		lipgloss.JoinVertical(lipgloss.Left, rendered...),
	)))
}

type queryPage struct {
	theme core.Theme
	q     string
	width int
}

func (p *queryPage) Route() string { return Prefix + "/" + p.q }
func (p *queryPage) Title() string { return "query" }
func (p *queryPage) Init() tea.Cmd { return nil }

// SetTheme implements core.ThemeReceiver. Content is derived in View, so
// swapping the value is the whole update.
func (p *queryPage) SetTheme(t core.Theme) { p.theme = t }

func (p *queryPage) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if size, ok := msg.(tea.WindowSizeMsg); ok {
		p.width = size.Width
	}
	return p, nil
}

func (p *queryPage) View() tea.View {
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
	return tea.NewView(clamp(p.theme, p.width, 0, lipgloss.JoinVertical(lipgloss.Left,
		p.theme.Heading().Render("results for "+q),
		lipgloss.JoinVertical(lipgloss.Left, lines...),
	)))
}

func clamp(t core.Theme, width, height int, content string) string {
	if width <= 0 {
		return content
	}
	return lipgloss.NewStyle().
		Width(width).
		MaxWidth(width).
		MaxHeight(max(0, height)).
		Render(content)
}
