package flex

import (
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

type Direction int

const (
	DirRow Direction = iota
	DirColumn
)

type Justify int

const (
	JustifyStart Justify = iota
	JustifyCenter
	JustifyEnd
	JustifyBetween
)

type Align int

const (
	AlignStretch Align = iota
	AlignStart
	AlignCenter
	AlignEnd
)

type Box struct {
	Children []any

	Direction Direction
	Gap       int
	Justify   Justify
	Align     Align

	Width  int
	Height int
	Flex   int
}

func New(dir Direction, children ...any) *Box {
	return &Box{Direction: dir, Children: children}
}

func (b *Box) SetSize(width, height int) {
	b.Width, b.Height = max(0, width), max(0, height)
}

// what...? why would update return nil? What about screen resize?
func (b *Box) Update(tea.Msg) tea.Cmd { return nil }

// Layers arranges the children and returns them for composition.
func (b *Box) Layers() []*lipgloss.Layer {
	if b == nil {
		return nil
	}
	width, height := b.Width, b.Height
	if width <= 0 || height <= 0 {
		for _, child := range b.Children {
			if b.Direction == DirRow {
				width += measure(child, true)
				height = max(height, measure(child, false))
			} else {
				width = max(width, measure(child, true))
				height += measure(child, false)
			}
		}
	}
	return arrange(b, width, height)
}

// View composes onto a fixed canvas. Unlike Compositor.Render, the canvas does
// not expand to overflowing children: the requested box dimensions are real
// clipping boundaries, and no border or background is added by the Box itself.
func (b *Box) View() string {
	if b == nil || b.Width <= 0 || b.Height <= 0 || len(b.Children) == 0 {
		return ""
	}
	canvas := lipgloss.NewCanvas(b.Width, b.Height)
	canvas.Compose(lipgloss.NewCompositor(arrange(b, b.Width, b.Height)...))
	return canvas.Render()
}

// Arrange measures, distributes, sizes, and positions children. Only Box
// children take part in flex sizing; every other child is measured and placed
// as-is and lays itself out.
func Arrange(b *Box, w, h int) {
	arrange(b, w, h)
}

func arrange(b *Box, w, h int) []*lipgloss.Layer {
	if b == nil {
		return nil
	}
	w, h = max(0, w), max(0, h)
	horizontal := b.Direction == DirRow
	main, cross := h, w
	if horizontal {
		main, cross = w, h
	}

	gap := max(0, b.Gap)
	available := max(0, main-gap*max(0, len(b.Children)-1))
	sizes := make([]int, len(b.Children))
	crossSizes := make([]int, len(b.Children))
	flexTotal, used := 0, 0
	for i, child := range b.Children {
		box, isBox := child.(*Box)
		if isBox && box != nil && box.Flex > 0 {
			flexTotal += box.Flex
			continue
		}
		sizes[i] = measure(child, horizontal)
		used += sizes[i]
		crossSizes[i] = measure(child, !horizontal)
		if b.Align == AlignStretch {
			crossSizes[i] = cross
		}
	}

	remaining := max(0, available-used)
	if flexTotal > 0 {
		assigned := 0
		last := -1
		for i, child := range b.Children {
			box, isBox := child.(*Box)
			if !isBox || box == nil || box.Flex <= 0 {
				continue
			}
			sizes[i] = remaining * box.Flex / flexTotal
			assigned += sizes[i]
			last = i
		}
		if last >= 0 {
			sizes[last] += remaining - assigned
		}
		used = available
	} else {
		used = min(used, available)
	}

	lead, between := distributeFree(b.Justify, max(0, available-used), len(b.Children))
	layers := make([]*lipgloss.Layer, 0, len(b.Children))
	pos := lead
	for i, child := range b.Children {
		width, height := sizes[i], crossSizes[i]
		if !horizontal {
			width, height = crossSizes[i], sizes[i]
		}
		offset := crossOffset(measure(child, !horizontal), cross, b.Align)
		switch c := child.(type) {
		case *Box:
			if c != nil {
				c.SetSize(width, height)
				layer := lipgloss.NewLayer(c.View())
				if horizontal {
					layer.X(pos).Y(offset)
				} else {
					layer.X(offset).Y(pos)
				}
				layers = append(layers, layer)
			}
		case *lipgloss.Layer:
			if c != nil {
				if horizontal {
					c.X(pos).Y(offset)
				} else {
					c.X(offset).Y(pos)
				}
				layers = append(layers, c)
			}
		}
		pos += sizes[i] + gap + between
	}
	return layers
}

func measure(child any, horizontal bool) int {
	switch c := child.(type) {
	case *Box:
		if c == nil {
			return 0
		}
		if horizontal {
			return c.Width
		}
		return c.Height
	case *lipgloss.Layer:
		if c == nil {
			return 0
		}
		if horizontal {
			return lipgloss.Width(c.GetContent())
		}
		return lipgloss.Height(c.GetContent())
	}
	return 0
}

func crossOffset(size, available int, align Align) int {
	switch align {
	case AlignCenter:
		return max(0, available-size) / 2
	case AlignEnd:
		return max(0, available-size)
	default:
		return 0
	}
}

func distributeFree(justify Justify, free, count int) (lead, between int) {
	switch justify {
	case JustifyCenter:
		return free / 2, 0
	case JustifyEnd:
		return free, 0
	case JustifyBetween:
		if count > 1 {
			return 0, free / (count - 1)
		}
	}
	return 0, 0
}
