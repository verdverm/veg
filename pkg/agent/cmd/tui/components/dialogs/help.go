package dialogs

import (
	"fmt"

	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

const helpDialogMaxWidth = 80

type helpDialogModel struct {
	content  string
	viewport viewport.Model
	width    int
	height   int
}

func NewHelpDialog(content string) *helpDialogModel {
	return &helpDialogModel{
		content:  content,
		viewport: viewport.New(),
	}
}

func (d *helpDialogModel) Update(msg tea.Msg) tea.Cmd {
	var cmd tea.Cmd
	d.viewport, cmd = d.viewport.Update(msg)
	return cmd
}

func (d *helpDialogModel) SetSize(width, height int) {
	d.width = max(0, width)
	d.height = max(0, height)
	if d.width < 4 || d.height < 5 {
		return
	}

	dialogWidth := min(d.width, helpDialogMaxWidth)
	innerWidth := max(1, dialogWidth-4)
	content := lipgloss.NewStyle().Width(innerWidth).Render(d.content)
	dialogHeight := min(d.height, lipgloss.Height(content)+4)

	d.viewport.SetWidth(innerWidth)
	d.viewport.SetHeight(max(1, dialogHeight-4))
	d.viewport.SetContent(content)
}

func (d *helpDialogModel) View() string {
	if d.width < 4 || d.height < 5 {
		return ""
	}

	dialogWidth := min(d.width, helpDialogMaxWidth)
	footer := "esc close"
	if d.viewport.TotalLineCount() > d.viewport.Height() {
		footer = fmt.Sprintf("%s | up/down scroll | %3.0f%%", footer, d.viewport.ScrollPercent()*100)
	}
	footer = lipgloss.NewStyle().
		Width(max(1, dialogWidth-4)).
		Align(lipgloss.Right).
		Render(footer)

	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color("5")).
		Width(dialogWidth-2).
		Padding(0, 1).
		Render(d.viewport.View() + "\n" + footer)
}
