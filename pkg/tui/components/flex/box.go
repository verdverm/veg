package flex

// Direction is the main axis of a container: the axis its children are
// stacked along. The other axis is the cross axis.
type Direction int

const (
	// DirRow places children left to right. Width is the main axis.
	DirRow Direction = iota
	// DirColumn places children top to bottom. Height is the main axis.
	DirColumn
)

// Justify positions children along the main axis using the space they do not
// fill. Space left over only exists when no child has Flex set; flex children
// consume all of it. An overflowing container behaves like JustifyStart.
type Justify int

const (
	// JustifyStart puts children at the start of the main axis.
	JustifyStart Justify = iota
	// JustifyCenter centers the children as a group.
	JustifyCenter
	// JustifyEnd puts children at the end of the main axis.
	JustifyEnd
	// JustifyBetween puts free space between children, none at the ends.
	JustifyBetween
)

// Align positions and sizes children on the cross axis.
type Align int

const (
	// AlignStretch is the default: a child without an explicit cross-axis size
	// fills the container's cross axis. An explicit size is honored and the
	// child sits at the start.
	AlignStretch Align = iota
	// AlignStart keeps children at their natural cross size, at the start.
	AlignStart
	// AlignCenter keeps children at their natural cross size, centered.
	AlignCenter
	// AlignEnd keeps children at their natural cross size, at the end.
	AlignEnd
)

// Box is one node in a layout tree.
//
// A box with Children is a container and lays them out along Direction; its
// Content is ignored. A box without children is a leaf and renders Content.
//
// Width and Height are fixed sizes in cells on their own axis; zero is
// automatic. When the box is a child of a container, the axis matching the
// parent's direction is the main axis and the other is the cross axis:
//
//   - main axis: Flex > 0 takes a share of the space left after the other
//     children (Width / Height are ignored while Flex is set); otherwise the
//     Width (in a row) or Height (in a column) if non-zero; otherwise the box
//     is measured from its content.
//   - cross axis: Width or Height if non-zero, else stretched to the
//     container's cross size depending on the parent's Align.
//
// The root box of a [Render] or [Arrange] is given the whole area, so its own
// Width and Height do not apply there.
type Box struct {
	Direction Direction
	Children  []*Box
	Content   string

	// Gap is cells between adjacent children on the main axis.
	Gap int
	// Justify places children along the main axis; see [Justify].
	Justify Justify
	// Align places children on the cross axis; see [Align].
	Align Align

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
