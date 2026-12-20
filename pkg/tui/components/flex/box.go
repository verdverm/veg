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
	Children []*lipgloss.Layer

	Direction Direction
	Gap       int
	Justify   Justify
	Align     Align

	Width  int
	Height int
	Flex   int
}

// New returns a Box that lays children along dir. A Box is a Charm component:
// a constructor, a sizing setter, Update, and a string View.
func New(dir Direction, children ...*lipgloss.Layer) *Box {
	return &Box{Direction: dir, Children: children}
}

// SetSize sets the area the box lays its children out in.
func (b *Box) SetSize(width, height int) {
	b.Width, b.Height = max(0, width), max(0, height)
}

// Update consumes nothing: the children are lipgloss layers, which are pure
// data, so there is no child model to forward to and no key of its own.
func (b *Box) Update(tea.Msg) tea.Cmd { return nil }

// Layers exposes the children as the box's layers, so a page can contribute a
// box through core.LayerContributor.
func (b *Box) Layers() []*lipgloss.Layer { return b.Children }

// View arranges the children in the box's area and renders them through a
// lipgloss compositor, the same rendering path the rest of the TUI uses.
func (b *Box) View() string {
	Arrange(b, b.Width, b.Height)
	if len(b.Children) == 0 {
		return ""
	}
	return lipgloss.NewCompositor(b.Children...).Render()
}

// Arrange places b's child layers inside a w by h area using their measured
// content sizes. The children are lipgloss layers, so positioning is just
// X and Y on each layer: X/Y are set, never added, and the compositor owns
// the drawing.
//
// A child takes the size its content measures on the main axis; nothing else
// exists to size a layer, so main-axis sizes are content and overflow clamps
// at zero. Gap separates adjacent children. Justify spends the space no child
// claimed, and Align offsets each child on the cross axis.
func Arrange(b *Box, w, h int) {
	if b == nil {
		return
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
	used := 0
	for i, c := range b.Children {
		sizes[i] = min(measure(c, horizontal), max(0, available-used))
		used += sizes[i]
	}

	lead, between := distributeFree(b.Justify, max(0, available-used), len(b.Children))

	pos := lead
	for i, c := range b.Children {
		offset := crossOffset(measure(c, !horizontal), cross, b.Align)
		if c != nil {
			if horizontal {
				c.X(pos).Y(offset)
			} else {
				c.X(offset).Y(pos)
			}
		}
		pos += sizes[i] + gap + between
	}
}

// measure is the content size of a layer on one axis, zero for nil.
func measure(l *lipgloss.Layer, width bool) int {
	if l == nil {
		return 0
	}
	if width {
		return lipgloss.Width(l.GetContent())
	}
	return lipgloss.Height(l.GetContent())
}

// crossOffset positions a child of size n on a cross axis of size avail.
func crossOffset(n, avail int, a Align) int {
	switch a {
	case AlignCenter:
		return max(0, avail-n) / 2
	case AlignEnd:
		return max(0, avail-n)
	default:
		return 0
	}
}

// distributeFree splits free space into a leading offset and a per-gap amount.
func distributeFree(j Justify, free, n int) (lead, between int) {
	switch j {
	case JustifyCenter:
		return free / 2, 0
	case JustifyEnd:
		return free, 0
	case JustifyBetween:
		if n > 1 {
			return 0, free / (n - 1)
		}
	}
	return 0, 0
}
