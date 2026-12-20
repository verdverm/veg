package flex

import "charm.land/lipgloss/v2"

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

// Text returns a leaf box rendering s.
func Text(s string) *Box { return &Box{Content: s} }

// Row returns a container laying children left to right.
func Row(children ...*Box) *Box {
	return &Box{Direction: DirRow, Children: children}
}

// Column returns a container laying children top to bottom.
func Column(children ...*Box) *Box {
	return &Box{Direction: DirColumn, Children: children}
}

// Fixed sets both axis sizes on b and returns it, for building trees inline.
func (b *Box) Fixed(width, height int) *Box {
	b.Width, b.Height = width, height
	return b
}

// WithFlex sets b's flex weight and returns it. Flex is exported for direct
// use; WithFlex exists so a tree can be built as one expression.
func (b *Box) WithFlex(n int) *Box {
	b.Flex = n
	return b
}
