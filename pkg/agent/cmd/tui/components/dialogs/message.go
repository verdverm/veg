package dialogs

import (
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

const (
	messageDialogMaxWidth  = 60
	messageDialogMaxHeight = 5
)

type messageDialog struct {
	message string
	width   int
	height  int
}

func NewMessageDialog(message string) *messageDialog {
	return &messageDialog{message: message}
}

func (d *messageDialog) Update(tea.Msg) tea.Cmd {
	return nil
}

func (d *messageDialog) SetSize(width, height int) {
	d.width = max(0, width)
	d.height = max(0, height)
}

func (d *messageDialog) View() string {
	if d.width < 4 || d.height < 3 {
		return ""
	}

	width := min(d.width, messageDialogMaxWidth)
	height := min(d.height, messageDialogMaxHeight)
	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		Width(width-2).
		Height(height-2).
		Align(lipgloss.Center, lipgloss.Center).
		Render(d.message)
}
