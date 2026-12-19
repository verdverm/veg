package core

import (
	"image"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// LayerHitMsg carries the ID of the layer under the pointer, the original mouse
// message, and coordinates relative to that layer's top-left cell. Components
// map pointer positions from relative coordinates, so borders and offsets are
// handled centrally by the runtime.
type LayerHitMsg struct {
	ID         string
	Mouse      tea.MouseMsg
	RelX, RelY int
}

// StackLayers positions layers vertically by measured content height and
// returns each layer's offset. Measured stacking is the only vertical layout
// primitive here: nothing counts rows, so a header that grows cannot desync the
// page area.
func StackLayers(layers ...*lipgloss.Layer) map[string]image.Point {
	offsets := make(map[string]image.Point, len(layers))
	y := 0
	for _, l := range layers {
		l.Y(y)
		if id := l.GetID(); id != "" {
			offsets[id] = image.Point{Y: y}
		}
		y += lipgloss.Height(l.GetContent())
	}
	return offsets
}

// IsLeftClick reports whether a pointer event is a left-button press.
func IsLeftClick(msg tea.MouseMsg) bool {
	click, ok := msg.(tea.MouseClickMsg)
	return ok && click.Button == tea.MouseLeft
}

// Offsets records absolute layer positions the runtime itself computed. Cursor
// placement needs absolute coordinates, but lipgloss exposes no child list and
// GetX/GetY are parent-relative, so the positions are recorded while the frame
// is assembled rather than read back from the tree.
type Offsets struct {
	points map[string]image.Point
}

func NewOffsets() *Offsets { return &Offsets{points: make(map[string]image.Point)} }

func (o *Offsets) Set(id string, p image.Point) {
	if id == "" {
		return
	}
	o.points[id] = p
}

// SetAll records a stack result at a common origin: each entry becomes
// origin + its relative point.
func (o *Offsets) SetAll(stack map[string]image.Point, origin image.Point) {
	for id, p := range stack {
		o.points[id] = image.Point{X: origin.X + p.X, Y: origin.Y + p.Y}
	}
}

func (o *Offsets) Get(id string) (image.Point, bool) {
	p, ok := o.points[id]
	return p, ok
}
