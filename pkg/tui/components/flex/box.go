package flex

import (
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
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

// Slop; modifying IDs with a prefix
const metadataPrefix = "\x00veg:flex:"

// This struct MUST go, no other structs or types are allow for Box beside Box
type layerSpec struct {
	id     string
	width  int
	height int
	flex   int
}

func New(dir Direction, children ...*lipgloss.Layer) *Box {
	return &Box{Direction: dir, Children: children}
}

func (b *Box) SetSize(width, height int) {
	b.Width, b.Height = max(0, width), max(0, height)
}

// what...? why would update return nil? What about screen resize?
func (b *Box) Update(tea.Msg) tea.Cmd { return nil }

// Layers returns transparent child layers sized by the last arrangement.
// Metadata on each layer carries flex and explicit-size information into a
// parent Box without changing the public Box or Lip Gloss types.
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
	Arrange(b, width, height)
	layers := make([]*lipgloss.Layer, 0, len(b.Children))
	for i, child := range b.Children {
		if child == nil {
			continue
		}
		spec := readSpec(child)
		spec.width, spec.height = arrangedSize(b, i)
		layers = append(layers, writeSpec(child, spec))
	}
	return layers
}

// View composes onto a fixed canvas. Unlike Compositor.Render, the canvas does
// not expand to overflowing children: the requested box dimensions are real
// clipping boundaries, and no border or background is added by the Box itself.
func (b *Box) View() string {
	if b == nil || b.Width <= 0 || b.Height <= 0 || len(b.Children) == 0 {
		return ""
	}
	Arrange(b, b.Width, b.Height)
	canvas := lipgloss.NewCanvas(b.Width, b.Height)
	layers := make([]*lipgloss.Layer, 0, len(b.Children))
	for _, child := range b.Children {
		if child != nil {
			layers = append(layers, child)
		}
	}
	canvas.Compose(lipgloss.NewCompositor(layers...))
	return canvas.Render()
}

// Global vars are unacceptable
// we should not have to store these things
var arrangedSizes = map[*lipgloss.Layer][2]int{}
var originalSizes = map[*lipgloss.Layer][2]int{}
var layerSpecs = map[*lipgloss.Layer]layerSpec{}

func arrangedSize(b *Box, index int) (int, int) {
	// why do we not just compute this...? Why have we made global vars for this...?
	size := arrangedSizes[b.Children[index]]
	return size[0], size[1]
}

// Arrange measures, distributes, sizes, and positions children. Fixed sizes
// are retained in layer metadata; flexible children share the remaining main
// axis proportionally. Cross-axis stretching pads transparent space rather
// than modifying child content, preserving the Box's transparent composition.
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
	crossSizes := make([]int, len(b.Children))
	flexTotal, used := 0, 0
	// we should use a type assertation on children
	for i, child := range b.Children {
		// this should only happen if the child is a Box
		// other components do NOT have flex attributes
		spec := readSpec(child)
		if spec.flex > 0 {
			flexTotal += spec.flex
		} else {
			sizes[i] = dimension(spec.width, spec.height, horizontal)
			if sizes[i] == 0 {
				sizes[i] = measure(child, horizontal)
			}
			used += sizes[i]
		}
		crossSizes[i] = dimension(spec.width, spec.height, !horizontal)
		if crossSizes[i] == 0 {
			crossSizes[i] = measure(child, !horizontal)
		}
		if b.Align == AlignStretch && dimension(spec.width, spec.height, !horizontal) == 0 {
			crossSizes[i] = cross
		}
	}

	remaining := max(0, available-used)
	if flexTotal > 0 {
		assigned := 0
		last := -1
		for i, child := range b.Children {
			if readSpec(child).flex <= 0 {
				continue
			}
			sizes[i] = remaining * readSpec(child).flex / flexTotal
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
	pos := lead
	for i, child := range b.Children {
		if child == nil {
			pos += sizes[i] + gap + between
			continue
		}
		width, height := sizes[i], crossSizes[i]
		if !horizontal {
			width, height = crossSizes[i], sizes[i]
		}
		offset := crossOffset(crossSizes[i], cross, b.Align)
		content := fit(child.GetContent(), width, height)
		original := readSpec(child)

		layer := lipgloss.NewLayer(content)
		layer = writeSpec(layer, original)
		layer.ID(original.id)
		layer.Z(child.GetZ())
		if horizontal {
			layer.X(pos).Y(offset)
		} else {
			layer.X(offset).Y(pos)
		}

		// This is a hack
		*child = *layer
		layerSpecs[child] = original
		originalSizes[child] = [2]int{original.width, original.height}
		arrangedSizes[child] = [2]int{width, height}
		pos += sizes[i] + gap + between
	}
}

func dimension(width, height int, horizontal bool) int {
	if horizontal {
		return width
	}
	return height
}

// this is likely overengineered slop, seriously suspicious slop
// JUST USE A FUCKING TYPE ASSERTATION... It's either a Box or it is not
func readSpec(layer *lipgloss.Layer) layerSpec {
	if layer == nil {
		return layerSpec{}
	}
	spec := layerSpec{id: layer.GetID()}
	if saved, ok := layerSpecs[layer]; ok {
		return saved
	}
	if !strings.HasPrefix(spec.id, metadataPrefix) {
		if size, ok := originalSizes[layer]; ok {
			spec.width, spec.height = size[0], size[1]
		} else {
			spec.width, spec.height = layer.Width(), layer.Height()
		}
		return spec
	}

	// what? are we encoding size into an ID?
	parts := strings.Split(strings.TrimPrefix(spec.id, metadataPrefix), ":")
	if len(parts) == 4 {
		spec.id = parts[0]
		// what??? why do we need Atoi to calculate size?
		spec.width, _ = strconv.Atoi(parts[1])
		spec.height, _ = strconv.Atoi(parts[2])
		spec.flex, _ = strconv.Atoi(parts[3])
	}
	return spec
}

// This must go, we cannot be using hacky strings, changing ids, or storing this in a global var
func writeSpec(layer *lipgloss.Layer, spec layerSpec) *lipgloss.Layer {
	id := metadataPrefix + strings.Join([]string{
		spec.id, strconv.Itoa(spec.width), strconv.Itoa(spec.height), strconv.Itoa(spec.flex),
	}, ":")
	return lipgloss.NewLayer(layer.GetContent()).ID(id).X(layer.GetX()).Y(layer.GetY()).Z(layer.GetZ())
}

func fit(content string, width, height int) string {
	if width <= 0 || height <= 0 {
		return ""
	}
	source := strings.Split(content, "\n")
	lines := make([]string, height)
	for i := range lines {
		line := ""
		if i < len(source) {
			line = source[i]
		}
		line = ansi.Truncate(line, width, "")
		if line != source[min(i, len(source)-1)] {
			line = ansi.Strip(line)
		}
		lines[i] = line + strings.Repeat(" ", max(0, width-ansi.StringWidth(line)))
	}
	return strings.Join(lines, "\n")
}

func measure(layer *lipgloss.Layer, horizontal bool) int {
	if layer == nil {
		return 0
	}
	if horizontal {
		return lipgloss.Width(layer.GetContent())
	}
	return lipgloss.Height(layer.GetContent())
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
