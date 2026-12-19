package flex

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// Rect is a region of cells. X and Y are the top-left cell relative to the
// layout's origin; W and H are the size. W and H are never negative, but may
// be zero when an area is too small for its content.
type Rect struct {
	X, Y int
	W, H int
}

// Layout is a box tree with computed rectangles. Box is the box that was laid
// out to produce this entry; Rects parallels Box.Children at every level, and
// each entry's Rect is absolute within the arranged area.
type Layout struct {
	Box   *Box
	Rect  Rect
	Rects []*Layout
}

// Arrange computes the rectangles for root inside an area of width w and
// height h with its origin at the top-left. Sizes are clamped at zero, so a
// child that does not fit gets an empty rectangle rather than a negative one.
func Arrange(root *Box, w, h int) *Layout {
	if root == nil {
		return nil
	}
	l := &Layout{Box: root, Rect: Rect{W: max(0, w), H: max(0, h)}}
	arrangeChildren(l)
	return l
}

func arrangeChildren(l *Layout) {
	b := l.Box
	if len(b.Children) == 0 {
		return
	}

	horizontal := b.Direction == DirRow
	mainSize := l.Rect.W
	if !horizontal {
		mainSize = l.Rect.H
	}

	gap := max(0, b.Gap)
	totalGap := gap * max(0, len(b.Children)-1)
	available := max(0, mainSize-totalGap)

	// First pass: fixed and measured children consume their space up front,
	// then flex children divide what is left. Fixed children never shrink
	// because a sibling asked for room; the container just overflows.
	sizes := make([]int, len(b.Children))
	flexes := make([]int, len(b.Children))
	fixed := 0
	totalFlex := 0
	for i, c := range b.Children {
		switch {
		case c.Flex > 0 && available > 0:
			flexes[i] = c.Flex
			totalFlex += c.Flex
		default:
			sizes[i] = min(max(0, mainOf(c, horizontal)), max(0, available-fixed))
			fixed += sizes[i]
		}
	}

	if totalFlex > 0 {
		remaining := max(0, available-fixed)
		distributed := 0
		for i := range b.Children {
			if flexes[i] == 0 {
				continue
			}
			sizes[i] = remaining * flexes[i] / totalFlex
			distributed += sizes[i]
		}
		// Integer division loses a few cells. The last flex child takes the
		// remainder so those children always fill the main axis exactly, which
		// is what makes a column of [header, flex, footer] fill its area.
		for i := len(b.Children) - 1; i >= 0; i-- {
			if flexes[i] == 0 {
				continue
			}
			sizes[i] += remaining - distributed
			break
		}
	}

	// Free space is whatever no child claimed; it only exists when nothing
	// flexes. Justify spends it, and an overflow degrades to start.
	used := 0
	for _, s := range sizes {
		used += s
	}
	free := max(0, available-used)
	lead, between := distributeFree(b.Justify, free, len(b.Children))

	pos := lead
	for i, c := range b.Children {
		main := sizes[i]
		crossSize, crossPos := crossOf(b, c, horizontal, l.Rect)

		r := Rect{X: l.Rect.X, Y: l.Rect.Y}
		if horizontal {
			r.X += pos
			r.W = main
			r.H = crossSize
			r.Y += crossPos
		} else {
			r.Y += pos
			r.H = main
			r.W = crossSize
			r.X += crossPos
		}
		pos += main + gap + between

		child := &Layout{Box: c, Rect: r}
		arrangeChildren(child)
		l.Rects = append(l.Rects, child)
	}
}

// distributeFree splits free space into a leading offset and a per-gap amount.
func distributeFree(j Justify, free, n int) (lead, between int) {
	if n == 0 {
		return 0, 0
	}
	switch j {
	case JustifyCenter:
		return free / 2, 0
	case JustifyEnd:
		return free, 0
	case JustifyBetween:
		if n > 1 {
			return 0, free / (n - 1)
		}
		return 0, 0
	default:
		return 0, 0
	}
}

// mainOf is the explicit main-axis size of b, or a measured size when the box
// is automatic.
func mainOf(b *Box, horizontal bool) int {
	if horizontal {
		if b.Width > 0 {
			return b.Width
		}
		return naturalWidth(b)
	}
	if b.Height > 0 {
		return b.Height
	}
	return naturalHeight(b)
}

// crossOf returns the cross-axis size for a child and its offset from the
// container's cross origin. Explicit sizes are honored; the container's Align
// decides where an honorably-sized child or a natural-size child sits.
func crossOf(parent, child *Box, horizontal bool, area Rect) (size, pos int) {
	avail := area.H
	explicit := child.Height
	natural := naturalHeight(child)
	if !horizontal {
		avail = area.W
		explicit = child.Width
		natural = naturalWidth(child)
	}

	switch {
	case explicit > 0:
		size = explicit
	case parent.Align == AlignStretch:
		return avail, 0
	case parent.Align == AlignStart:
		return natural, 0
	default:
		size = natural
	}

	switch parent.Align {
	case AlignCenter:
		pos = max(0, avail-size) / 2
	case AlignEnd:
		pos = max(0, avail-size)
	}
	return size, pos
}

// naturalWidth is the width b would take without a constraint: a leaf is as
// wide as its widest line, a container sums or maxes its children.
func naturalWidth(b *Box) int {
	if b.Width > 0 {
		return b.Width
	}
	if len(b.Children) == 0 {
		return widestLine(b.Content)
	}
	total := gapTotal(b)
	for _, c := range b.Children {
		w := naturalWidth(c)
		if b.Direction == DirRow {
			total += w
		} else {
			total = max(total, w)
		}
	}
	return total
}

// naturalHeight is the height b would take without a constraint.
func naturalHeight(b *Box) int {
	if b.Height > 0 {
		return b.Height
	}
	if len(b.Children) == 0 {
		return lineCount(b.Content)
	}
	total := gapTotal(b)
	for _, c := range b.Children {
		h := naturalHeight(c)
		if b.Direction == DirColumn {
			total += h
		} else {
			total = max(total, h)
		}
	}
	return total
}

func gapTotal(b *Box) int {
	n := len(b.Children) - 1
	if n <= 0 || b.Gap <= 0 {
		return 0
	}
	return b.Gap * n
}

func widestLine(s string) int {
	w := 0
	for _, line := range strings.Split(s, "\n") {
		w = max(w, ansi.StringWidth(line))
	}
	return w
}

func lineCount(s string) int {
	if s == "" {
		return 0
	}
	return strings.Count(s, "\n") + 1
}
