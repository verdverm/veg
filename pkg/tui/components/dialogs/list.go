package dialogs

import (
	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/verdverm/veg/pkg/tui/core"
)

// listMaxWidth caps the list dialog width.
const listMaxWidth = 60

// List is a single-select list dialog — the shape every module needs for a mock
// agent/model/environment picker. Choosing an item sends whatever message the
// caller supplies via chosen, so the dialog stays domain-free.
type List struct {
	title    string
	items    []string
	current  int
	chosen   func(item string) tea.Msg
	theme    core.Theme
	viewport viewport.Model

	keymap listKeymap

	width  int
	height int
}

type listKeymap struct {
	up, down, enter key.Binding
}

func (k listKeymap) ShortHelp() []key.Binding {
	return []key.Binding{k.up, k.down, k.enter}
}

func (k listKeymap) FullHelp() [][]key.Binding {
	return [][]key.Binding{k.ShortHelp()}
}

func defaultListKeymap() listKeymap {
	return listKeymap{
		up:    key.NewBinding(key.WithKeys("up", "k"), key.WithHelp("↑/k", "up")),
		down:  key.NewBinding(key.WithKeys("down", "j"), key.WithHelp("↓/j", "down")),
		enter: key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "choose")),
	}
}

// NewList builds the dialog. chosen converts the picked item into the message
// the shell or page handles; nil means choosing only closes the dialog.
func NewList(title string, items []string, chosen func(item string) tea.Msg, t core.Theme) *List {
	return &List{
		title:    title,
		items:    items,
		chosen:   chosen,
		theme:    t,
		viewport: viewport.New(),
		keymap:   defaultListKeymap(),
	}
}

func (d *List) Current() int { return d.current }

func (d *List) KeyBindings() []key.Binding {
	return []key.Binding{d.keymap.up, d.keymap.down, d.keymap.enter}
}

func (d *List) Update(msg tea.Msg) tea.Cmd {
	if keypress, ok := msg.(tea.KeyPressMsg); ok {
		switch {
		case key.Matches(keypress, d.keymap.up):
			d.current = max(0, d.current-1)
			return nil
		case key.Matches(keypress, d.keymap.down):
			d.current = min(max(0, len(d.items)-1), d.current+1)
			return nil
		case key.Matches(keypress, d.keymap.enter):
			if d.current < len(d.items) && d.chosen != nil {
				item := d.items[d.current]
				return func() tea.Msg { return d.chosen(item) }
			}
			return core.CloseDialog()
		}
	}

	var cmd tea.Cmd
	d.viewport, cmd = d.viewport.Update(msg)
	return cmd
}

func (d *List) SetSize(width, height int) {
	d.width = max(0, width)
	d.height = max(0, height)

	dlgW := min(max(1, d.width), listMaxWidth)
	inner := max(1, dlgW-4)

	h := min(max(1, d.height-8), max(1, len(d.items)))
	d.viewport.SetWidth(inner)
	d.viewport.SetHeight(h)
	d.viewport.SetContent(d.renderItems())
}

func (d *List) renderItems() string {
	lines := make([]string, 0, len(d.items))
	for i, item := range d.items {
		if i == d.current {
			lines = append(lines, d.theme.Selected().Render("❯ "+item))
			continue
		}
		lines = append(lines, "  "+d.theme.Text().Render(item))
	}
	if len(lines) == 0 {
		lines = append(lines, d.theme.Dim().Render("  nothing to choose"))
	}
	return lipgloss.NewStyle().
		Width(d.viewport.Width()).
		MaxWidth(d.viewport.Width()).
		MaxHeight(d.viewport.Height()).
		Render(lipgloss.JoinVertical(lipgloss.Left, lines...))
}

func (d *List) View() string {
	if d.width < 6 || d.height < 5 {
		return ""
	}
	dlgW := min(max(1, d.width), listMaxWidth)
	inner := max(1, dlgW-4)

	body := lipgloss.JoinVertical(lipgloss.Left,
		d.theme.Heading().Render(d.title),
		lipgloss.NewStyle().Width(inner).Align(lipgloss.Right).
			Render(d.theme.Dim().Render("enter choose | esc close")),
		d.viewport.View(),
	)
	return d.theme.Dialog().
		Width(dlgW-2).
		Padding(0, 1).
		Render(body)
}
