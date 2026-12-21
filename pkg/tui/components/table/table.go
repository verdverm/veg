// Package table is a selectable, scrollable table of string cells: column
// headings, data rows, a cursor, and a clipped view that keeps the cursor
// visible with the header pinned. It is domain-free — cells are strings and
// styling comes from the theme — so any module can render its own rows.
//
// The rendering is lipgloss/table's manual-height mode: it draws the header and
// border chrome, clips the data rows to the height, and shows an overflow row
// when more rows exist. This component owns the cursor, the scroll offset, the
// keys that move them, and the pointer mapping back to a row.
package table

import (
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"charm.land/lipgloss/v2/table"

	"github.com/verdverm/veg/pkg/tui/core"
)

// Column is one table column. Column widths are the renderer's business: it
// sizes them from the cell content and the available width.
type Column struct {
	Title string
}

// keymap is the navigation this component owns. A page declares these bindings
// through KeyBindings so the runtime routes arrows here instead of to itself.
type keymap struct {
	up, down, pageUp, pageDown, home, end key.Binding
}

func defaultKeymap() keymap {
	return keymap{
		up:       key.NewBinding(key.WithKeys("up", "k"), key.WithHelp("↑/k", "previous row")),
		down:     key.NewBinding(key.WithKeys("down", "j"), key.WithHelp("↓/j", "next row")),
		pageUp:   key.NewBinding(key.WithKeys("pgup", "ctrl+b"), key.WithHelp("pgup", "page up")),
		pageDown: key.NewBinding(key.WithKeys("pgdown", "ctrl+f"), key.WithHelp("pgdown", "page down")),
		home:     key.NewBinding(key.WithKeys("home", "g"), key.WithHelp("home", "first row")),
		end:      key.NewBinding(key.WithKeys("end", "G"), key.WithHelp("end", "last row")),
	}
}

// Model is a table component. Content is rebuilt in Update (relayout), never in
// View: rendering has to be repeatable without mutating the model.
type Model struct {
	columns []Column
	rows    [][]string

	cursor int
	offset int

	theme core.Theme
	keys  keymap

	width, height int

	// content is the rendered snapshot, visible is how many data rows the last
	// render showed, and chrome is the rendered rows above the first data row.
	content string
	visible int
	chrome  int
}

// New builds a table over the given columns and rows. The theme is copied in at
// construction and can be replaced with SetTheme.
func New(columns []Column, rows [][]string, t core.Theme) *Model {
	m := &Model{
		columns: columns,
		theme:   t,
		keys:    defaultKeymap(),
	}
	m.rows = cloneRows(rows)
	m.clampCursor()
	return m
}

func cloneRows(rows [][]string) [][]string {
	if len(rows) == 0 {
		return nil
	}
	out := make([][]string, len(rows))
	for i, row := range rows {
		out[i] = append([]string(nil), row...)
	}
	return out
}

// --- state ---

// Cursor is the selected data row index.
func (m *Model) Cursor() int { return m.cursor }

// Offset is the first visible data row.
func (m *Model) Offset() int { return m.offset }

// Rows is the number of data rows.
func (m *Model) Rows() int { return len(m.rows) }

// Selected returns the row under the cursor, if there is one.
func (m *Model) Selected() ([]string, bool) {
	if m.cursor >= len(m.rows) {
		return nil, false
	}
	return m.rows[m.cursor], true
}

// SetRows replaces the rows and keeps the cursor in range.
func (m *Model) SetRows(rows [][]string) {
	m.rows = cloneRows(rows)
	m.clampCursor()
	m.relayout()
}

// SetCursor selects a row by index, clamped into range. It reports the new
// index so a caller can tell whether the selection moved.
func (m *Model) SetCursor(i int) int {
	m.cursor = i
	m.clampCursor()
	m.relayout()
	return m.cursor
}

// Move shifts the cursor by delta, clamped into range.
func (m *Model) Move(delta int) {
	m.SetCursor(m.cursor + delta)
}

// SetTheme re-derives the styles and rebuilds the snapshot, so a light/dark flip
// shows up in the already-rendered content.
func (m *Model) SetTheme(t core.Theme) {
	m.theme = t
	m.relayout()
}

// SetSize sets the area the table may occupy. Height includes the header and
// border chrome, the same as the rendered table.
func (m *Model) SetSize(width, height int) {
	m.width = max(0, width)
	m.height = max(0, height)
	m.relayout()
}

func (m *Model) clampCursor() {
	if len(m.rows) == 0 {
		m.cursor = 0
		return
	}
	m.cursor = min(max(0, m.cursor), len(m.rows)-1)
}

func (m *Model) clampOffset() {
	m.offset = min(max(0, m.offset), max(0, len(m.rows)-1))
}

// --- input ---

// KeyBindings are the keys the component consumes, so the page can declare
// them and the runtime stops treating them as aliases of its own.
func (m *Model) KeyBindings() []key.Binding {
	return []key.Binding{m.keys.up, m.keys.down, m.keys.pageUp, m.keys.pageDown, m.keys.home, m.keys.end}
}

// Update consumes the navigation keys. Any other message is not the table's.
func (m *Model) Update(msg tea.Msg) tea.Cmd {
	keypress, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return nil
	}
	switch {
	case key.Matches(keypress, m.keys.down):
		m.Move(1)
	case key.Matches(keypress, m.keys.up):
		m.Move(-1)
	case key.Matches(keypress, m.keys.pageDown):
		m.Move(m.page())
	case key.Matches(keypress, m.keys.pageUp):
		m.Move(-m.page())
	case key.Matches(keypress, m.keys.home):
		m.SetCursor(0)
	case key.Matches(keypress, m.keys.end):
		m.SetCursor(len(m.rows) - 1)
	}
	return nil
}

// page is how many rows one page-down moves: a screen of rows minus the
// selected row, so the next page keeps one line of context.
func (m *Model) page() int {
	return max(1, m.visible-1)
}

// HandleMouse maps wheel and click events. relY is relative to the table's
// top-left cell; the chrome above the first data row selects nothing.
func (m *Model) HandleMouse(msg tea.MouseMsg, relX, relY int) tea.Cmd {
	switch msg.Mouse().Button {
	case tea.MouseWheelUp:
		m.Move(-1)
	case tea.MouseWheelDown:
		m.Move(1)
	case tea.MouseLeft:
		if core.IsLeftClick(msg) {
			m.click(relY)
		}
	}
	return nil
}

// click selects the data row under a layer-relative row. Rows above the first
// data row are chrome — top border, header, separator — and select nothing, the
// same way a click on the header must not pick whichever row scrolled there.
func (m *Model) click(relY int) {
	if relY < m.chrome || len(m.rows) == 0 {
		return
	}
	row := m.offset + relY - m.chrome
	m.SetCursor(min(len(m.rows)-1, row))
}

// --- rendering ---

// View is the last rendered snapshot. Sizing and cursor moves rebuild it in
// Update, so calling View is side-effect free.
func (m *Model) View() string { return m.content }

// relayout renders the table and settles the offset so the cursor is visible.
//
// Two facts only the renderer knows drive the scroll: how many data rows fit in
// the height, and how many chrome rows sit above the first one. The first pass
// measures both; when the cursor is outside that window the offset moves and a
// second pass renders the settled view. The loop is bounded because each move
// only pulls the cursor into the window the previous pass reported.
func (m *Model) relayout() {
	if m.width <= 0 || m.height <= 0 {
		m.content = ""
		return
	}
	m.clampOffset()
	for range 3 {
		t := m.build()
		content := t.Render()
		m.visible = t.VisibleRows()
		m.chrome = headerRows(t)

		next := m.offset
		if m.visible > 0 {
			if m.cursor < next {
				next = m.cursor
			}
			if m.cursor >= next+m.visible {
				next = m.cursor - m.visible + 1
			}
		}
		next = min(max(0, next), max(0, len(m.rows)-1))
		if next == m.offset {
			m.content = content
			return
		}
		m.offset = next
	}
}

// build constructs the lipgloss table for the current state. It is a method so
// the click mapping and the renderer read the same border contract.
func (m *Model) build() *table.Table {
	headers := make([]string, len(m.columns))
	for i, c := range m.columns {
		headers[i] = c.Title
	}

	t := table.New().
		Headers(headers...).
		Wrap(false).
		Width(max(1, m.width)).
		YOffset(m.offset).
		StyleFunc(func(row, col int) lipgloss.Style {
			switch row {
			case table.HeaderRow:
				return m.theme.Heading()
			case m.cursor:
				return m.theme.Selected()
			default:
				return m.theme.Text()
			}
		})

	for _, row := range m.rows {
		cells := make([]string, len(m.columns))
		copy(cells, row)
		t.Row(cells...)
	}

	if m.height > 0 {
		t.Height(m.height)
	}
	return t
}

// headerRows is how many rendered lines sit above the first data row: the
// header line plus whatever borders lipgloss/table draws around it. Header cells
// are never wrapped, so the header block is always one line tall.
func headerRows(t *table.Table) int {
	rows := 1
	if t.GetBorderTop() {
		rows++
	}
	if t.GetBorderHeader() {
		rows++
	}
	return rows
}
