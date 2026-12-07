package core

import (
	"fmt"

	"charm.land/bubbletea/v2"
)

// NotFoundPage renders an unmatched route. It is a core page (not a module
// page) because the shell — not a feature module — owns the fallback.
type NotFoundPage struct {
	path string
}

func NewNotFound(params map[string]string) *NotFoundPage {
	p := &NotFoundPage{}
	if params != nil {
		p.path = params["path"]
	}
	return p
}

func (p *NotFoundPage) Route() string { return "not-found" }
func (p *NotFoundPage) Title() string { return "not found: " + p.path }

func (p *NotFoundPage) Init() tea.Cmd                         { return nil }
func (p *NotFoundPage) Update(_ tea.Msg) (tea.Model, tea.Cmd) { return p, nil }

func (p *NotFoundPage) View() tea.View {
	t := NewTheme(true)
	body := fmt.Sprintf("No page for %q\n\nPress esc to go home.", p.path)
	return tea.NewView(t.StatusErr().Render(body))
}
