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

	// Width and Height are the box size. Auto means the dimension comes from
	// the children; any non-negative value, including zero, is explicit.
	Width  int
	Height int
	Flex   int

	// autoW and autoH remember an Auto dimension after a parent's arrange
	// writes the arranged size back into Width and Height, so the next
	// arrange re-derives it from the children instead of reusing that size.
	autoW, autoH bool
}

// Auto asks a Box to size a dimension from its children.
const Auto = -1

func New(dir Direction, children ...any) *Box {
	return &Box{
		Direction: dir,
		Children:  children,
		Width:     Auto,
		Height:    Auto,
		autoW:     true,
		autoH:     true,
	}
}

func (b *Box) SetSize(width, height int) {
	b.Width, b.Height = max(0, width), max(0, height)
	b.autoW, b.autoH = false, false
}

// setArranged records the size a parent's arrange gave this box. Width and
// Height become the arranged size for View; the auto flags stay, so the next
// arrange measures the children again.
func (b *Box) setArranged(width, height int) {
	b.Width, b.Height = max(0, width), max(0, height)
}

// size reports the extent to measure along one axis: the children's extent
// while the dimension is Auto, otherwise the recorded size.
func (b *Box) size(horizontal bool) int {
	if b == nil {
		return 0
	}
	if horizontal {
		if b.autoW {
			w, _ := b.contentSize()
			return w
		}
		return b.Width
	}
	if b.autoH {
		_, h := b.contentSize()
		return h
	}
	return b.Height
}

// extent resolves Auto for rendering: the recorded size, or the children's
// extent for a dimension that was never arranged.
func (b *Box) extent() (int, int) {
	w, h := b.Width, b.Height
	if w < 0 || h < 0 {
		aw, ah := b.contentSize()
		if w < 0 {
			w = aw
		}
		if h < 0 {
			h = ah
		}
	}
	return w, h
}

// contentSize sums the children along the main axis and takes the largest
// cross size, which is what an auto dimension resolves to.
func (b *Box) contentSize() (width, height int) {
	gap := max(0, b.Gap)
	row := b.Direction == DirRow
	var main, cross int
	for i, child := range b.Children {
		if i > 0 {
			main += gap
		}
		w, h := measure(child, true), measure(child, false)
		if row {
			main += w
			cross = max(cross, h)
		} else {
			main += h
			cross = max(cross, w)
		}
	}
	if row {
		return main, cross
	}
	return cross, main
}

// what...? why would update return nil? What about screen resize?
func (b *Box) Update(tea.Msg) tea.Cmd { return nil }

// Layers arranges the children and returns them for composition.
func (b *Box) Layers() []*lipgloss.Layer {
	if b == nil {
		return nil
	}
	return arrange(b, b.size(true), b.size(false))
}

// View renders the whole tree onto one canvas. Boxes never render themselves:
// arrange returns nested layers, and composing them is the root's job. Nested
// box IDs and Z survive because nothing is flattened until here.
func (b *Box) View() string {
	if b == nil || len(b.Children) == 0 {
		return ""
	}
	w, h := b.extent()
	if w <= 0 || h <= 0 {
		return ""
	}
	canvas := lipgloss.NewCanvas(w, h)
	canvas.Compose(lipgloss.NewCompositor(arrange(b, w, h)...))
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
		} else {
			sizes[i] = measure(child, horizontal)
			used += sizes[i]
		}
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
		offset := crossOffset(crossSizes[i], cross, b.Align)
		switch c := child.(type) {
		case *Box:
			if c != nil {
				c.setArranged(width, height)
				// Nested layers stay layers: the child's tree hangs under one
				// parent layer at this child's relative position, so the single
				// compositor at the root computes absolute coordinates.
				layer := lipgloss.NewLayer("", arrange(c, width, height)...)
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
		return c.size(horizontal)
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
