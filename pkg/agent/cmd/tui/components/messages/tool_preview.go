package messages

import (
	"strings"
)

// progressMarker maps a live progress status to its glyph: spinner while
// running, cross on failure.
func progressMarker(status string) string {
	if s := strings.ToLower(status); strings.Contains(s, "fail") || strings.Contains(s, "error") {
		return failureStyle.Render(IconCross)
	}
	return fallbackSpinner
}

// PreviewToolOutput truncates a rendered tool output to a preview-sized
// window.
func PreviewToolOutput(output string) string {
	const maxLines = 12
	const maxRunes = 2000

	runes := []rune(output)
	truncated := false
	if len(runes) > maxRunes {
		output = string(runes[:maxRunes])
		truncated = true
	}
	lines := strings.Split(output, "\n")
	if len(lines) > maxLines {
		output = strings.Join(lines[:maxLines], "\n")
		truncated = true
	}
	if truncated {
		output += "\n... output truncated; ctrl+o for full output"
	}
	return output
}

// RecentLines returns the last count lines of text.
func RecentLines(text string, count int) string {
	text = strings.TrimSuffix(text, "\n")
	lines := strings.Split(text, "\n")
	if len(lines) > count {
		lines = lines[len(lines)-count:]
	}
	return strings.Join(lines, "\n")
}
