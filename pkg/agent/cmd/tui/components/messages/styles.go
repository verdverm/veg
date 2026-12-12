package messages

import (
	"strconv"

	"charm.land/lipgloss/v2"
)

// Styles are the per-theme colors of the transcript components. Build one with
// DefaultStyles(isDark) or supply your own; components take them through
// SetStyles rather than reading any global.
type Styles struct {
	// ToolName is the color of the "┃name" bar leading a tool entry.
	ToolName lipgloss.Style
	// ToolInfo is the dim color for ranges, line counts, and diff stats that
	// ride along a call body.
	ToolInfo lipgloss.Style
	// Thought is the color of a thinking block's body.
	Thought lipgloss.Style
	// Failure is the color of the cross and bang markers on failed or
	// interrupted calls.
	Failure lipgloss.Style
}

// DefaultStyles returns the transcript palette for the terminal's mode.
// Colors are ansi-256 indexes so they downsample cleanly everywhere.
func DefaultStyles(isDark bool) Styles {
	return Styles{
		ToolName: colorStyle(3),
		ToolInfo: colorStyle(6),
		Thought:  colorStyle(8),
		Failure:  colorStyle(1),
	}
}

// colorStyle builds a foreground-only style from an ansi-256 index.
func colorStyle(n int) lipgloss.Style {
	return lipgloss.NewStyle().Foreground(lipgloss.Color(strconv.Itoa(n)))
}
