package utils

import (
	"strings"

	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/atotto/clipboard"
	"github.com/charmbracelet/x/ansi"
)

// selectionStyle renders an in-app text selection. Reverse video keeps it
// legible in both themes without picking a background color.
var selectionStyle = lipgloss.NewStyle().Reverse(true)

// WriteClipboard is indirected over clipboard.WriteAll so tests can capture
// copied text without an OS clipboard; set to clipboard.WriteAll by default.
var WriteClipboard = clipboard.WriteAll

type selectMode int

const (
	selectNormal selectMode = iota // contiguous text from start to end
	selectBlock                    // rectangular column span across rows
)

// selPos is a position in the viewport content: row indexes a content line,
// col is a display column (ANSI sequences have zero width). Storing positions
// rather than byte offsets lets normal and block mode share the same state.
type selPos struct {
	row, col int
}

// Selection tracks a drag selection over a viewport's content with
// just start, end, and mode. Highlighting reuses the viewport's built-in,
// grapheme- and ANSI-aware highlight ranges; copy extracts plain text.
//
// Gestures:
//   - plain click/drag: new normal-mode selection (start = end = pointer).
//   - shift+click/drag: keep start, restart the endpoint at the pointer.
//   - v with an active selection: toggle between normal and block mode.
type Selection struct {
	start, end selPos
	mode       selectMode
	Set        bool // an anchor has been established
	Selecting  bool // a drag is in progress
}

func (s *Selection) Has() bool { return s.Set && s.start != s.end }

// Click handles a left click. With shift and an existing anchor it restarts
// the endpoint in the current mode; otherwise it begins a new normal-mode
// selection.
func (s *Selection) Click(vp *viewport.Model, x, y int, shift bool) {
	p := posAt(vp, x, y)
	if shift && s.Set {
		s.end = p
	} else {
		s.start, s.end = p, p
		s.mode = selectNormal
		s.Set = true
	}
	s.Selecting = true
	s.apply(vp)
}

// ToggleBlock switches an active selection between normal and block mode.
func (s *Selection) ToggleBlock(vp *viewport.Model) {
	if !s.Selecting && !s.Has() {
		return
	}
	if s.mode == selectBlock {
		s.mode = selectNormal
	} else {
		s.mode = selectBlock
	}
	s.apply(vp)
}

// Drag moves the endpoint during an in-progress selection.
func (s *Selection) Drag(vp *viewport.Model, x, y int) {
	if !s.Selecting {
		return
	}
	s.end = posAt(vp, x, y)
	s.apply(vp)
}

// Release finishes a drag, discarding a zero-width selection.
func (s *Selection) Release(vp *viewport.Model) {
	s.Selecting = false
	if !s.Has() {
		s.Clear(vp)
	}
}

// Clear removes the selection and its highlight.
func (s *Selection) Clear(vp *viewport.Model) {
	s.start, s.end = selPos{}, selPos{}
	s.Set = false
	s.Selecting = false
	vp.ClearHighlights()
}

// bounds returns the normalized row/column rectangle covered by the selection.
func (s *Selection) bounds() (r1, c1, r2, c2 int) {
	r1, r2 = s.start.row, s.end.row
	if r1 > r2 {
		r1, r2 = r2, r1
	}
	c1, c2 = s.start.col, s.end.col
	if c1 > c2 {
		c1, c2 = c2, c1
	}
	return
}

func (s *Selection) apply(vp *viewport.Model) {
	if !s.Has() {
		vp.ClearHighlights()
		return
	}
	vp.HighlightStyle = selectionStyle
	vp.SelectedHighlightStyle = selectionStyle

	content := vp.GetContent()
	lines := strings.Split(content, "\n")

	if s.mode == selectNormal {
		// Order by true position (row, then col), not by independently
		// normalized rows/cols: dragging back above the anchor must keep the
		// anchor fixed instead of re-pairing rows with the wrong columns.
		a := offsetOf(lines, s.start)
		b := offsetOf(lines, s.end)
		vp.SetHighlights([][]int{{min(a, b), max(a, b)}})
		return
	}

	// Block mode: one ordered, non-overlapping match per row.
	r1, c1, r2, c2 := s.bounds()
	var matches [][]int
	for row := r1; row <= r2 && row < len(lines); row++ {
		base := lineStart(lines, row)
		lo := base + byteIndexForColumn(lines[row], c1)
		hi := base + byteIndexForColumn(lines[row], c2)
		if hi > lo {
			matches = append(matches, []int{lo, hi})
		}
	}
	vp.SetHighlights(matches)
}

// Text returns the selected plain text (ANSI stripped) for copying. Normal
// mode trims trailing padding per line; block mode preserves the rectangle.
func (s *Selection) Text(vp *viewport.Model) string {
	if !s.Has() {
		return ""
	}
	content := vp.GetContent()
	lines := strings.Split(content, "\n")

	if s.mode == selectNormal {
		a := offsetOf(lines, s.start)
		b := offsetOf(lines, s.end)
		lo, hi := min(a, b), max(a, b)
		hi = min(hi, len(content))
		lo = min(lo, hi)
		out := strings.Split(ansi.Strip(content[lo:hi]), "\n")
		for i := range out {
			out[i] = strings.TrimRight(out[i], " \t")
		}
		return strings.Join(out, "\n")
	}

	r1, c1, r2, c2 := s.bounds()
	var out []string
	for row := r1; row <= r2 && row < len(lines); row++ {
		lo := byteIndexForColumn(lines[row], c1)
		hi := byteIndexForColumn(lines[row], c2)
		out = append(out, ansi.Strip(lines[row][lo:hi]))
	}
	return strings.Join(out, "\n")
}

// CopyCmd writes the selected text to the OS clipboard.
func (s *Selection) CopyCmd(vp *viewport.Model) tea.Cmd {
	text := s.Text(vp)
	if text == "" {
		return nil
	}
	return func() tea.Msg {
		if err := WriteClipboard(text); err != nil {
			return ErrMsg(err)
		}
		return CopiedMsg{}
	}
}

// posAt maps viewport-relative coordinates (x, y) to a content position. y is
// a visible row; the content line is YOffset+y. x is a display column.
func posAt(vp *viewport.Model, x, y int) selPos {
	content := vp.GetContent()
	if content == "" {
		return selPos{}
	}
	lines := strings.Split(content, "\n")
	row := clampInt(vp.YOffset()+y, 0, len(lines)-1)
	return selPos{row: row, col: max(0, x)}
}

// offsetOf returns the byte offset of a content position within the content
// joined by '\n'.
func offsetOf(lines []string, p selPos) int {
	row := clampInt(p.row, 0, len(lines)-1)
	return lineStart(lines, row) + byteIndexForColumn(lines[row], p.col)
}

// lineStart returns the byte offset of the start of line row within the
// content joined by '\n'.
func lineStart(lines []string, row int) int {
	off := 0
	for i := 0; i < row && i < len(lines); i++ {
		off += len(lines[i]) + 1 // +1 for the '\n' join
	}
	return off
}

// byteIndexForColumn returns the byte index of the first grapheme occupying
// display column col within s, skipping ANSI escape sequences. A column past
// the end yields len(s).
func byteIndexForColumn(s string, col int) int {
	if col <= 0 {
		return 0
	}
	w, i, state := 0, 0, byte(0)
	rem := s
	for len(rem) > 0 {
		seq, width, n, ns := ansi.DecodeSequence(rem, state, nil)
		state = ns
		if seq == "\n" {
			break
		}
		if width > 0 {
			if w+width > col {
				return i
			}
			w += width
		}
		i += n
		rem = rem[n:]
	}
	return i
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
