package search

import (
	"strings"

	"charm.land/bubbletea/v2"

	"github.com/verdverm/veg/pkg/tui/core"
)

// HistoryPage is the search-history placeholder (lorem).
type HistoryPage struct {
	theme core.Theme
}

func NewHistoryPage(theme core.Theme) *HistoryPage { return &HistoryPage{theme: theme} }

func (p *HistoryPage) Route() string                         { return "search.history" }
func (p *HistoryPage) Title() string                         { return "search history" }
func (p *HistoryPage) Init() tea.Cmd                         { return nil }
func (p *HistoryPage) Update(_ tea.Msg) (tea.Model, tea.Cmd) { return p, nil }

func (p *HistoryPage) View() tea.View {
	t := p.theme
	body := t.Accent().Bold(true).Render("Search History") + "\n\n" +
		t.Muted().Render("placeholder \u2014 "+core.Lorem())
	return tea.NewView(body)
}

// SearchPage is the search placeholder (lorem).
type SearchPage struct {
	theme core.Theme
}

func NewSearchPage(theme core.Theme) *SearchPage { return &SearchPage{theme: theme} }

func (p *SearchPage) Route() string                         { return "search.search" }
func (p *SearchPage) Title() string                         { return "search" }
func (p *SearchPage) Init() tea.Cmd                         { return nil }
func (p *SearchPage) Update(_ tea.Msg) (tea.Model, tea.Cmd) { return p, nil }

func (p *SearchPage) View() tea.View {
	t := p.theme
	body := t.Accent().Bold(true).Render("Search") + "\n\n" +
		t.Muted().Render("placeholder \u2014 "+strings.Repeat("lorem ", 10))
	return tea.NewView(body)
}
