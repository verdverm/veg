package dialogs

import (
	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/verdverm/veg/pkg/tui/core"
)

// helpMaxWidth caps the help dialog so prose stays readable on wide terminals.
const helpMaxWidth = 80

// Help is a scrollable, aggregated help dialog. Closing is the runtime's esc
// handling; scrolling is claimed via KeyBindings so the runtime's aliases cannot
// steal the arrows.
type Help struct {
	sections []core.HelpSection
	content  string
	viewport viewport.Model
	theme    core.Theme

	keymap helpKeymap

	width  int
	height int
}

type helpKeymap struct {
	down, up key.Binding
}

func (k helpKeymap) ShortHelp() []key.Binding {
	return []key.Binding{k.down, k.up}
}

func (k helpKeymap) FullHelp() [][]key.Binding {
	return [][]key.Binding{k.ShortHelp()}
}

func defaultHelpKeymap() helpKeymap {
	return helpKeymap{
		down: key.NewBinding(key.WithKeys("down", "j", "pgdown"), key.WithHelp("↓/j", "scroll")),
		up:   key.NewBinding(key.WithKeys("up", "k", "pgup"), key.WithHelp("↑/k", "scroll up")),
	}
}

func NewHelp(sections []core.HelpSection, t core.Theme) *Help {
	return &Help{
		sections: sections,
		content:  core.RenderHelpSections(sections, t, 0),
		viewport: viewport.New(),
		theme:    t,
		keymap:   defaultHelpKeymap(),
	}
}

func (d *Help) KeyBindings() []key.Binding {
	return []key.Binding{d.keymap.down, d.keymap.up}
}

func (d *Help) Update(msg tea.Msg) tea.Cmd {
	var cmd tea.Cmd
	d.viewport, cmd = d.viewport.Update(msg)
	return cmd
}

// SetTheme re-derives the styles and re-renders, so help opened across a
// light/dark flip follows it instead of keeping the theme it was built with.
func (d *Help) SetTheme(t core.Theme) {
	d.theme = t
	d.content = core.RenderHelpSections(d.sections, t, 0)
	d.relayout()
}

func (d *Help) SetSize(width, height int) {
	d.width = max(0, width)
	d.height = max(0, height)
	d.relayout()
}

func (d *Help) relayout() {
	if d.width < 4 || d.height < 5 {
		return
	}

	dlgW := min(d.width, helpMaxWidth)
	inner := max(1, dlgW-4)

	content := lipgloss.NewStyle().Width(inner).Render(d.content)
	dlgH := min(d.height, lipgloss.Height(content)+4)

	d.viewport.SetWidth(inner)
	d.viewport.SetHeight(max(1, dlgH-4))
	d.viewport.SetContent(content)
}

func (d *Help) View() string {
	if d.width < 4 || d.height < 5 {
		return ""
	}

	dlgW := min(d.width, helpMaxWidth)
	footer := "esc close"
	if d.viewport.TotalLineCount() > d.viewport.Height() {
		footer = "esc close | up/down scroll"
	}
	footer = lipgloss.NewStyle().
		Width(max(1, dlgW-4)).
		Align(lipgloss.Right).
		Render(d.theme.Dim().Render(footer))

	return d.theme.Dialog().
		Width(dlgW-2).
		Padding(0, 1).
		Render(d.viewport.View() + "\n" + footer)
}
