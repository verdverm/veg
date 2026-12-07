package home

import (
	"strings"

	"charm.land/bubbletea/v2"

	"github.com/verdverm/veg/pkg/tui/core"
)

// Page is the /home welcome page. All content is lorem/mock for this phase.
type Page struct {
	theme core.Theme
}

func New(theme core.Theme) *Page {
	return &Page{theme: theme}
}

func (p *Page) Route() string { return "home" }
func (p *Page) Title() string { return "home" }

func (p *Page) Init() tea.Cmd                         { return nil }
func (p *Page) Update(_ tea.Msg) (tea.Model, tea.Cmd) { return p, nil }

// View returns the page content; the shell wraps this string in a layer.
func (p *Page) StringView() string {
	t := p.theme
	var b strings.Builder
	b.WriteString(t.Accent().Bold(true).Render("veg tui") + "\n\n")
	b.WriteString(t.Text().Render("Welcome to the new veg terminal interface."))
	b.WriteString("\n\n")
	b.WriteString(t.Muted().Render(core.Lorem()))
	b.WriteString("\n\n")
	b.WriteString(t.Muted().Render("ctrl+space palette \u00b7 ctrl+? help \u00b7 esc back \u00b7 q quit"))
	return b.String()
}

func (p *Page) View() tea.View {
	return tea.NewView(p.StringView())
}

// Module registers the home page.
type Module struct {
	theme core.Theme
}

func NewModule(theme core.Theme) *Module {
	return &Module{theme: theme}
}

func (m *Module) Name() string { return "home" }

func (m *Module) Routes(r *core.Router) error {
	return r.Register("home", func(_ map[string]string) core.Page {
		return New(m.theme)
	})
}

func (m *Module) HelpSections() []core.HelpSection {
	return []core.HelpSection{{
		Title: "home",
		Keys:  [][2]string{{"esc", "back"}, {"q", "quit"}},
	}}
}

func (m *Module) StatusItems() []core.StatusItem {
	return []core.StatusItem{{Text: "ready"}}
}
