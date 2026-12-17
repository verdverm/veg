// Package palette is the shell's command palette: a filterable list of
// contributed commands. It knows nothing about modules — entries are folded by
// the shell and handed in, and accepting an entry runs its command, which is
// typically core.GoTo or a core.OpenDialogMsg.
package palette

import (
	"sort"
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textinput"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/verdverm/veg/pkg/tui/core"
)

// DialogID is the palette's registration ID, referenced by the shell.
const DialogID = "palette"

// dialogMaxWidth caps the palette so it never fills a wide terminal.
const dialogMaxWidth = 64

// Source is what the shell provides so the palette is built at open time from
// the current folded command set.
type Source interface {
	Commands() []core.Command
}

// Spec registers the palette dialog.
func Spec(source Source) core.DialogSpec {
	return core.DialogSpec{
		ID:      DialogID,
		Binding: key.NewBinding(key.WithKeys("ctrl+space", "ctrl+k"), key.WithHelp("ctrl+space", "commands")),
		New: func(t core.Theme) core.Dialog {
			return New(source.Commands(), t)
		},
	}
}

// Model is the palette dialog.
type Model struct {
	all   []core.Command
	views []core.Command

	filter   textinput.Model
	viewport viewport.Model
	theme    core.Theme

	cursor int
	// maxRows caps how many entries are visible at once, however tall the frame
	// is: a palette that spans the screen stops being a palette.
	maxRows int

	keymap paletteKeymap

	width  int
	height int
}

type paletteKeymap struct {
	down, up, accept key.Binding
}

func (k paletteKeymap) ShortHelp() []key.Binding {
	return []key.Binding{k.down, k.up, k.accept}
}

func (k paletteKeymap) FullHelp() [][]key.Binding {
	return [][]key.Binding{k.ShortHelp()}
}

func defaultKeymap() paletteKeymap {
	return paletteKeymap{
		down:   key.NewBinding(key.WithKeys("down", "ctrl+n"), key.WithHelp("↓", "next")),
		up:     key.NewBinding(key.WithKeys("up", "ctrl+p"), key.WithHelp("↑", "previous")),
		accept: key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "run")),
	}
}

// New builds a palette over the given commands. No I/O, no goroutines.
func New(commands []core.Command, t core.Theme) *Model {
	filter := textinput.New()
	filter.Placeholder = "filter commands"
	filter.Prompt = "> "
	filter.Focus()

	return &Model{
		all:      commands,
		views:    sortedCommands(commands),
		filter:   filter,
		viewport: viewport.New(),
		theme:    t,
		maxRows:  12,
		keymap:   defaultKeymap(),
	}
}

func (m *Model) Filter() string          { return m.filter.Value() }
func (m *Model) Visible() []core.Command { return m.views }
func (m *Model) CursorIndex() int        { return m.cursor }
func (m *Model) YOffset() int            { return m.viewport.YOffset() }

// KeyBindings claims the palette's own navigation keys, so the shell's aliases
// cannot fire while the user is filtering.
func (m *Model) KeyBindings() []key.Binding {
	return []key.Binding{m.keymap.down, m.keymap.up, m.keymap.accept}
}

// Update consumes the palette's keys, then the filter, and re-filters on any
// other keystroke so the list tracks the query.
func (m *Model) Update(msg tea.Msg) tea.Cmd {
	if keypress, ok := msg.(tea.KeyPressMsg); ok {
		switch {
		case key.Matches(keypress, m.keymap.down):
			return m.move(1)
		case key.Matches(keypress, m.keymap.up):
			return m.move(-1)
		case key.Matches(keypress, m.keymap.accept):
			return m.accept()
		}
	}

	var cmd tea.Cmd
	m.filter, cmd = m.filter.Update(msg)
	if _, isKey := msg.(tea.KeyPressMsg); isKey {
		m.refilter()
	}
	return cmd
}

// move clamps the cursor and scrolls the viewport with it. Before this, moving
// past the visible rows advanced an index nothing rendered: the selection was
// off-screen and Enter ran an entry the user could not see.
func (m *Model) move(delta int) tea.Cmd {
	next := max(0, min(max(0, len(m.views)-1), m.cursor+delta))
	if next == m.cursor {
		return nil
	}
	m.cursor = next
	// Two separate jobs, and only one of them is scrolling: the marker is part
	// of the rendered content, so moving it has to re-render as well, or the ❯
	// stays on whatever row was drawn last.
	m.refresh()
	return nil
}

// refresh re-renders the entries and then pulls the cursor into view. Content
// first: SetContent keeps a YOffset that is still in range.
func (m *Model) refresh() {
	m.viewport.SetContent(m.renderItems())
	m.ensureVisible()
}

func (m *Model) ensureVisible() {
	// One row per entry: renderItems emits exactly one line each, so an entry
	// index is a line index.
	m.viewport.EnsureVisible(m.cursor, 0, m.viewport.Width())
}

// selectedID is the entry the marker belongs to, resolved by ID rather than by
// index. Two contributed commands may share a title, and a duplicate at the
// wrong index would mark the wrong row.
func (m *Model) selectedID() string {
	if m.cursor >= len(m.views) {
		return ""
	}
	return m.views[m.cursor].ID
}

func (m *Model) refilter() {
	m.views = filtered(m.all, m.filter.Value())
	m.cursor = 0
	m.relayout()
}

// accept runs the selected entry and closes. Enter after typing a filter is
// therefore "run the best match", which is the point of a palette.
func (m *Model) accept() tea.Cmd {
	if m.cursor >= len(m.views) {
		return core.CloseDialog()
	}
	cmd := m.views[m.cursor]
	if cmd.Run == nil {
		return core.CloseDialog()
	}
	return tea.Sequence(cmd.Run, core.CloseDialog())
}

// filtered keeps commands whose ID, title, group, or keywords contain every
// whitespace-separated term, case-insensitively. Substring matching is
// deliberate: "sess chat" matches "go to session chat".
func filtered(all []core.Command, filter string) []core.Command {
	terms := strings.Fields(strings.ToLower(filter))
	if len(terms) == 0 {
		return sortedCommands(all)
	}
	var out []core.Command
	for _, c := range all {
		haystack := strings.ToLower(strings.Join(append([]string{c.ID, c.Title, c.Group}, c.Keywords...), " "))
		match := true
		for _, term := range terms {
			if !strings.Contains(haystack, term) {
				match = false
				break
			}
		}
		if match {
			out = append(out, c)
		}
	}
	return sortedCommands(out)
}

func sortedCommands(in []core.Command) []core.Command {
	out := make([]core.Command, len(in))
	copy(out, in)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Group != out[j].Group {
			return out[i].Group < out[j].Group
		}
		return out[i].Title < out[j].Title
	})
	return out
}

// SetTheme re-derives the styles and rebuilds content, so a palette open across
// a light/dark flip does not keep the theme it was built with.
func (m *Model) SetTheme(t core.Theme) {
	m.theme = t
	m.relayout()
}

func (m *Model) SetSize(width, height int) {
	m.width = max(0, width)
	m.height = max(0, height)
	m.relayout()
}

func (m *Model) relayout() {
	if m.width <= 0 {
		return
	}

	dlgW := min(max(1, m.width), dialogMaxWidth)
	inner := max(1, dlgW-6)

	m.filter.SetWidth(inner)

	rows := max(1, m.height-10)
	if m.maxRows > 0 {
		rows = min(rows, m.maxRows)
	}

	m.viewport.SetWidth(inner)
	m.viewport.SetHeight(rows)
	m.refresh()
}

// renderItems draws every matching entry and lets the viewport scroll them: a
// cap here would clip the list the offset is trying to reach. Width is clamped
// per line, so a long title is truncated rather than wrapped onto a second row —
// which is what keeps an entry index and a line index the same number.
func (m *Model) renderItems() string {
	inner := max(1, m.viewport.Width())
	selected := m.selectedID()

	lines := make([]string, 0, len(m.views))
	for _, c := range m.views {
		title := c.Title
		if title == "" {
			title = c.ID
		}

		group := ""
		if c.Group != "" {
			group = "  " + c.Group
		}
		// Two cells of gutter, then the group column. The group is decoration
		// and the title is what is being chosen, so the title gives up width
		// first and the group is dropped second.
		budget := max(0, inner-2)
		title = ansi.Truncate(title, max(1, budget-lipgloss.Width(group)), "…")
		group = ansi.Truncate(group, max(0, budget-lipgloss.Width(title)), "")

		// The marker is part of the selected run, so every row keeps the same
		// two-cell gutter and the titles stay in one column.
		if c.ID == selected {
			lines = append(lines, m.theme.Selected().Render("❯ "+title)+m.theme.Dim().Render(group))
			continue
		}
		lines = append(lines, "  "+m.theme.Text().Render(title)+m.theme.Dim().Render(group))
	}
	if len(lines) == 0 {
		lines = append(lines, m.theme.Dim().Render("  no matching commands"))
	}
	return lipgloss.JoinVertical(lipgloss.Left, lines...)
}

func (m *Model) View() string {
	if m.width < 8 || m.height < 5 {
		return ""
	}
	dlgW := min(max(1, m.width), dialogMaxWidth)
	inner := max(1, dlgW-6)

	body := lipgloss.JoinVertical(lipgloss.Left,
		m.theme.Heading().Render("commands"),
		m.filter.View(),
		m.viewport.View(),
		lipgloss.NewStyle().Width(inner).Align(lipgloss.Right).
			Render(m.theme.Dim().Render("enter run | esc close | type to filter")),
	)
	return m.theme.Dialog().
		Width(dlgW-2).
		Padding(0, 1).
		Render(body)
}

// DialogCursor reports the filter's cursor, relative to this dialog's rendered
// content. The shell adds the overlay's centered position.
func (m *Model) DialogCursor() *tea.Cursor {
	return m.filter.Cursor()
}
