package flex

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// Render arranges root into a w by h area and returns the composed string.
// Layout happens at exactly w by h cells, but trailing spaces on each line are
// trimmed the way a terminal and lipgloss trim them; leading padding is kept,
// so alignment inside the area survives. The result has exactly h lines unless
// h is zero.
func Render(root *Box, w, h int) string {
	l := Arrange(root, w, h)
	if l == nil {
		return ""
	}
	lines := renderLayout(l)
	for i, line := range lines {
		lines[i] = strings.TrimRight(line, " ")
	}
	return strings.Join(lines, "\n")
}

// renderLayout returns exactly l.Rect.H lines, each ansi width l.Rect.W.
func renderLayout(l *Layout) []string {
	h, w := l.Rect.H, l.Rect.W
	if h <= 0 {
		return nil
	}

	lines := make([]string, h)
	if len(l.Box.Children) == 0 {
		return renderContent(l.Box.Content, w, h)
	}

	// Children never overlap under flex, so each row is filled left to right:
	// scroll past the child's column with spaces, then append its line. Written
	// widths are tracked instead of measured, so styled content is never
	// re-parsed. Rows no child reaches are padded at the end.
	written := make([]int, h)
	for _, child := range l.Rects {
		if child.Rect.W <= 0 || child.Rect.H <= 0 {
			continue
		}
		dy := child.Rect.Y - l.Rect.Y
		dx := child.Rect.X - l.Rect.X
		for i, cl := range renderLayout(child) {
			y := dy + i
			if y < 0 || y >= h {
				continue
			}
			if pad := dx - written[y]; pad > 0 {
				lines[y] += strings.Repeat(" ", pad)
				written[y] += pad
			}
			lines[y] += cl
			written[y] += child.Rect.W
		}
	}

	for i := range lines {
		lines[i] = padLine(lines[i], w)
	}
	return lines
}

// renderContent clips content to exactly w cells wide and h lines tall,
// padding short lines and missing rows with spaces.
func renderContent(content string, w, h int) []string {
	out := make([]string, h)
	if w <= 0 {
		return out
	}
	src := strings.Split(content, "\n")
	for i := range h {
		line := ""
		if i < len(src) {
			line = src[i]
		}
		out[i] = padLine(ansi.Truncate(line, w, ""), w)
	}
	return out
}

// padLine fills s with spaces to exactly w cells, assuming s is not wider.
func padLine(s string, w int) string {
	if n := w - ansi.StringWidth(s); n > 0 {
		return s + strings.Repeat(" ", n)
	}
	return s
}
