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
	maxFit int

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

	m := &Model{
		all:      commands,
		views:    sortedCommands(commands),
		filter:   filter,
		viewport: viewport.New(),
		theme:    t,
		maxFit:   12,
		keymap:   defaultKeymap(),
	}
	return m
}

func (m *Model) Filter() string          { return m.filter.Value() }
func (m *Model) Visible() []core.Command { return m.views }
func (m *Model) CursorIndex() int        { return m.cursor }

// KeyBindings claims the palette's own navigation keys, so the shell's aliases
// cannot fire while the user is filtering.
func (m *Model) KeyBindings() []key.Binding {
	return []key.Binding{m.keymap.down, m.keymap.up, m.keymap.accept}
}

// Update consumes the palette's keys, then the filter, and re-filters on any
// keystroke so the list tracks the query.
func (m *Model) Update(msg tea.Msg) tea.Cmd {
	if keypress, ok := msg.(tea.KeyPressMsg); ok {
		switch {
		case key.Matches(keypress, m.keymap.down):
			m.cursor = min(max(0, len(m.views)-1), m.cursor+1)
			return nil
		case key.Matches(keypress, m.keymap.up):
			m.cursor = max(0, m.cursor-1)
			return nil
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

func (m *Model) refilter() {
	m.views = filtered(m.all, m.filter.Value())
	m.cursor = 0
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

func (m *Model) SetSize(width, height int) {
	m.width = max(0, width)
	m.height = max(0, height)

	dlgW := min(max(1, m.width), dialogMaxWidth)
	inner := max(1, dlgW-6)

	m.filter.SetWidth(inner)

	fit := max(1, m.height-10)
	if m.maxFit > 0 {
		fit = min(fit, m.maxFit)
	}

	m.viewport.SetWidth(inner)
	m.viewport.SetHeight(fit)
	m.viewport.SetContent(m.renderItems(fit))
}

// renderItems draws at most visible rows. The cap is a parameter rather than
// read back from state set by SetSize, so a tall frame after a short one can
// grow the list again instead of being stuck at the smallest height so far.
func (m *Model) renderItems(visible int) string {
	lines := make([]string, 0, min(len(m.views), visible))
	for i, c := range m.views {
		if i >= visible {
			break
		}
		title := c.Title
		if title == "" {
			title = c.ID
		}
		group := ""
		if c.Group != "" {
			group = "  " + m.theme.Dim().Render(c.Group)
		}
		if i == m.cursor {
			lines = append(lines, m.theme.Selected().Render("❯ "+title)+group)
			continue
		}
		lines = append(lines, "  "+m.theme.Text().Render(title)+group)
	}
	if len(lines) == 0 {
		lines = append(lines, m.theme.Dim().Render("  no matching commands"))
	}
	return lipgloss.NewStyle().
		Width(m.viewport.Width()).
		MaxWidth(m.viewport.Width()).
		MaxHeight(m.viewport.Height()).
		Render(lipgloss.JoinVertical(lipgloss.Left, lines...))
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
