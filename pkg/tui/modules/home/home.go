// Package home is the tracer bullet's landing page: lorem content, one mock
// action, nothing else. It proves a module can register a path prefix, serve a
// page beneath it, contribute help, and be reachable from the command list
// with zero runtime changes.
package home

import (
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/verdverm/veg/pkg/runtime"
	"github.com/verdverm/veg/pkg/tui/core"
)

// Prefix is the path segment this module owns.
const Prefix = "home"

// Module returns the home registration. The core runtime is accepted so every
// module has the same constructor shape and can reach services when it needs
// them; home has no service use yet.
func Module(_ *runtime.Runtime) core.Module {
	m := core.NewModule("home", Prefix)
	m.SetRoute(handle)

	m.AddCommand(core.Command{
		ID:       "home.goto",
		Title:    "goto the home page",
		Group:    "home",
		Keywords: []string{"goto", "navigate"},
		Run:      core.GoTo(Prefix, nil),
	})
	m.AddCommand(core.Command{
		ID:       "home.refresh",
		Title:    "refresh mock status",
		Group:    "home",
		Keywords: []string{"mock", "status"},
		Run:      func() tea.Msg { return refreshedMsg{} },
	})
	m.AddHelp(core.BindingsSection("Home", refreshBinding))
	return m
}

// refreshedMsg is the refresh action's own result: the page decides what to
// show, the runtime never renders it.

var refreshBinding = key.NewBinding(
	key.WithKeys("r"),
	key.WithHelp("r", "refresh mock status"),
)

// handle serves the home page at the bare prefix; anything deeper is not home.
func handle(ctx core.PageCtx, rest []string, _ map[string]string) core.Page {
	if len(rest) > 0 {
		return nil
	}
	return &page{theme: ctx.Theme}
}

type refreshedMsg struct{}

type page struct {
	theme core.Theme

	width, height int
	notice        string
}

func (p *page) Route() string { return Prefix }
func (p *page) Title() string { return "welcome" }
func (p *page) Init() tea.Cmd { return nil }

// SetTheme implements core.ThemeReceiver. Content is derived in View, so
// swapping the value is the whole update.
func (p *page) SetTheme(t core.Theme) { p.theme = t }

func (p *page) KeyBindings() []key.Binding {
	return []key.Binding{refreshBinding}
}

func (p *page) HelpSections() []core.HelpSection {
	return []core.HelpSection{core.BindingsSection("Home", refreshBinding)}
}

func (p *page) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		p.width = msg.Width
		p.height = msg.Height
	case refreshedMsg:
		p.notice = "refreshed (mock)"
		return p, nil
	case tea.KeyPressMsg:
		if key.Matches(msg, refreshBinding) {
			return p, func() tea.Msg { return refreshedMsg{} }
		}
	}
	return p, nil
}

func (p *page) View() tea.View {
	return tea.NewView(p.body())
}

// body is the lorem welcome block. Content is width-clipped, which is what the
// 60/80/120 goldens catch.
func (p *page) body() string {
	title := p.theme.Heading().Render("veg tui")
	lead := p.theme.Text().Render("a mock runtime, no database, no container engine")
	bullets := []string{
		"ctrl+space   commands, anywhere",
		"ctrl+?       aggregated help from every module",
		"q / ctrl+c   quit",
	}
	lines := make([]string, 0, len(bullets))
	for _, b := range bullets {
		lines = append(lines, "  • "+p.theme.Text().Render(b))
	}

	content := lipgloss.JoinVertical(lipgloss.Left,
		title, lead, "", lipgloss.JoinVertical(lipgloss.Left, lines...),
	)
	if p.notice != "" {
		content = lipgloss.JoinVertical(lipgloss.Left, content, "", p.theme.Text().Render(p.notice))
	}

	if p.width > 0 {
		content = lipgloss.NewStyle().
			Width(p.width).
			MaxWidth(p.width).
			MaxHeight(max(0, p.height)).
			Render(content)
	}
	return content
}
