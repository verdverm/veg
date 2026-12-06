package tui

import (
	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/table"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// agentsDialogModel is a single-column select of configured agents.
// Enter emits selectNameMsg with title "agent", esc closes.
type agentsDialogModel struct {
	table  table.Model
	width  int
	height int

	enterKey key.Binding
}

func newAgentsDialog(names []string, curr string) *agentsDialogModel {
	d := &agentsDialogModel{
		table: table.New(
			table.WithFocused(true),
		),
		enterKey: key.NewBinding(
			key.WithKeys("enter"),
			key.WithHelp("enter", "select"),
		),
	}

	styles := table.DefaultStyles()
	styles.Header = styles.Header.
		BorderStyle(lipgloss.NormalBorder()).
		BorderForeground(lipgloss.Color("240")).
		BorderBottom(true).
		Bold(false)
	styles.Selected = styles.Selected.
		Foreground(lipgloss.Color("229")).
		Background(lipgloss.Color("57")).
		Bold(false)
	d.table.SetStyles(styles)

	nameW := len("agent")
	rows := make([]table.Row, 0, len(names))
	for _, n := range names {
		nameW = max(nameW, len(n))
		rows = append(rows, table.Row{n})
	}
	d.table.SetColumns([]table.Column{
		{Title: "agent", Width: nameW},
	})
	d.table.SetRows(rows)

	for i, n := range names {
		if n == curr {
			d.table.SetCursor(i)
			break
		}
	}

	return d
}

func (d *agentsDialogModel) Update(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		if key.Matches(msg, d.enterKey) {
			row := d.table.SelectedRow()
			if len(row) == 0 || row[0] == "" {
				return nil
			}
			name := row[0]
			return func() tea.Msg { return selectNameMsg{title: "agent", name: name} }
		}
	}
	t, _ := d.table.Update(msg)
	d.table = t
	return nil
}

func (d *agentsDialogModel) SetSize(width, height int) {
	d.width = max(0, width)
	d.height = max(0, height)
	if d.width < modelsDialogMinWidth || d.height < modelsDialogMinHeight {
		return
	}

	dialogWidth := min(d.width, modelsDialogMaxWidth)
	innerWidth := dialogWidth - modelsDialogPaddingCols
	headerH := lipgloss.Height(d.table.View()) - d.table.Height()
	d.table.SetWidth(innerWidth)
	// show all entries when they fit, otherwise fill the dialog and scroll
	maxTableHeight := d.height - modelsDialogTotalChrome
	wantedTableHeight := len(d.table.Rows()) + headerH
	d.table.SetHeight(max(1, min(maxTableHeight, wantedTableHeight)))
}

func (d *agentsDialogModel) View() string {
	if d.width < modelsDialogMinWidth || d.height < modelsDialogMinHeight {
		return ""
	}

	dialogWidth := min(d.width, modelsDialogMaxWidth)

	body := "no agents configured"
	if len(d.table.Rows()) > 0 {
		body = d.table.View()
	}

	footer := "enter select | esc close"
	footer = lipgloss.NewStyle().
		Width(dialogWidth - modelsDialogPaddingCols).
		Align(lipgloss.Right).
		Render(footer)

	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color("5")).
		Width(dialogWidth - modelsDialogBorderCols).
		Padding(0, 1).
		Render(body + "\n" + footer)
}
