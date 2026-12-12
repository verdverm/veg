package utils

import (
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// LayerHitMsg carries the ID of the layer under the pointer, the original
// mouse message, and coordinates relative to that layer's top-left cell
// (RelX, RelY). Components map selection/pointer positions from the relative
// coordinates so screen borders and offsets are handled centrally.
type LayerHitMsg struct {
	ID         string
	Mouse      tea.MouseMsg
	RelX, RelY int
}

type LayerProvider interface {
	Layers() []*lipgloss.Layer
}

type MouseHandler interface {
	HandleMouse(id string, msg tea.MouseMsg, relX, relY int) tea.Cmd
}

func IsLeftClick(msg tea.MouseMsg) bool {
	click, ok := msg.(tea.MouseClickMsg)
	return ok && click.Button == tea.MouseLeft
}

// StackLayers positions layers vertically by measured content height.
func StackLayers(layers ...*lipgloss.Layer) []*lipgloss.Layer {
	y := 0
	for _, l := range layers {
		l.Y(y)
		y += lipgloss.Height(l.GetContent())
	}
	return layers
}
