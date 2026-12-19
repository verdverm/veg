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
// agent/model/environment picker. Choosing an item reports core.ChooseDialogMsg,
// which the runtime routes to the owner's registered Select, so the dialog stays
// domain-free and never carries a domain callback of its own.
type List struct {
	id       string
	title    string
	items    []string
	current  int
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

// NewList builds the dialog. id is the registration ID, which travels back with
// the choice so one owner can tell its own pickers apart.
func NewList(id, title string, items []string, t core.Theme) *List {
	return &List{
		id:       id,
		title:    title,
		items:    items,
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
			return d.move(-1)
		case key.Matches(keypress, d.keymap.down):
			return d.move(1)
		case key.Matches(keypress, d.keymap.enter):
			if d.current < len(d.items) {
				// The choice is a message the runtime resolves, not a command run
				// here: a picked item has to reach the owner's Update path.
				return func() tea.Msg {
					return core.ChooseDialogMsg{Dialog: d.id, Value: d.items[d.current]}
				}
			}
			return core.CloseDialog()
		}
	}

	var cmd tea.Cmd
	d.viewport, cmd = d.viewport.Update(msg)
	return cmd
}

// move clamps the cursor and scrolls the viewport with it. Returning to Update
// rather than leaving the cursor past the visible rows is the whole job of
// ensureVisible: a selection that is not drawn cannot be chosen.
func (d *List) move(delta int) tea.Cmd {
	next := clampIndex(d.current+delta, len(d.items))
	if next == d.current {
		return nil
	}
	d.current = next
	// The marker is part of the rendered content, so moving it has to re-render
	// as well as scroll — otherwise the ❯ stays on whatever row was drawn last.
	d.refresh()
	return nil
}

// refresh re-renders the items and then pulls the cursor into view. Content
// first: SetContent keeps a YOffset that is still in range.
func (d *List) refresh() {
	d.viewport.SetContent(d.renderItems())
	d.ensureVisible()
}

func clampIndex(i, n int) int {
	switch {
	case n <= 0:
		return 0
	case i < 0:
		return 0
	case i > n-1:
		return n - 1
	}
	return i
}

func (d *List) ensureVisible() {
	// One row per item: renderItems emits exactly one line each, so a row index
	// is a line index.
	d.viewport.EnsureVisible(d.current, 0, d.viewport.Width())
}

// SetTheme re-derives the styles and rebuilds content, which is what makes an
// already-open picker follow a light/dark flip.
func (d *List) SetTheme(t core.Theme) {
	d.theme = t
	d.relayout()
}

func (d *List) SetSize(width, height int) {
	d.width = max(0, width)
	d.height = max(0, height)
	d.relayout()
}

func (d *List) relayout() {
	if d.width <= 0 {
		return
	}

	dlgW := min(max(1, d.width), listMaxWidth)
	inner := max(1, dlgW-4)

	h := min(max(1, d.height-8), max(1, len(d.items)))
	d.viewport.SetWidth(inner)
	d.viewport.SetHeight(h)
	d.refresh()
}

// renderItems draws every item, not a window of them. The viewport owns the
// scroll offset, which is what lets a selection past the first page stay
// reachable; clipping here would defeat that.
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
