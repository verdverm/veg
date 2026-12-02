package tui

import (
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// LayerHitMsg carries the ID of the layer under the pointer.
type LayerHitMsg struct {
	ID    string
	Mouse tea.MouseMsg
}

type layerProvider interface {
	Layers() []*lipgloss.Layer
}

type mouseHandler interface {
	HandleMouse(id string, msg tea.MouseMsg) tea.Cmd
}

func isLeftClick(msg tea.MouseMsg) bool {
	click, ok := msg.(tea.MouseClickMsg)
	return ok && click.Button == tea.MouseLeft
}

// stackLayers positions layers vertically by measured content height.
func stackLayers(layers ...*lipgloss.Layer) []*lipgloss.Layer {
	y := 0
	for _, l := range layers {
		l.Y(y)
		y += lipgloss.Height(l.GetContent())
	}
	return layers
}
