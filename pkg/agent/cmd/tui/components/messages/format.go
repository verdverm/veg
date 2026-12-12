package messages

// Formatting helpers shared by the transcript components. Token, duration,
// and environment formatting live in tui/utils and are reused as-is; this
// file only holds tool-specific value decoding.

import (
	"encoding/json"
	"fmt"
	"strings"
)

// ToolString renders a JSON value as display text.
func ToolString(value any) string {
	if value == nil {
		return ""
	}
	if text, ok := value.(string); ok {
		return text
	}
	return fmt.Sprint(value)
}

// ToolNumber decodes a JSON number as an int.
func ToolNumber(value any) (int, bool) {
	switch number := value.(type) {
	case int:
		return number, true
	case float64:
		return int(number), true
	case json.Number:
		parsed, err := number.Int64()
		return int(parsed), err == nil
	default:
		return 0, false
	}
}

// ToolObjects decodes a value as a list of objects, reporting whether it was.
func ToolObjects(value any) ([]map[string]any, bool) {
	if value == nil {
		return nil, false
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, false
	}
	var objects []map[string]any
	if err := json.Unmarshal(encoded, &objects); err != nil {
		return nil, false
	}
	return objects, true
}

// ToolJSON renders a value compactly when no field layout fits.
func ToolJSON(value any) string {
	encoded, err := json.Marshal(value)
	if err != nil {
		return fmt.Sprint(value)
	}
	return string(encoded)
}

// ToolStatus joins the non-empty status-ish fields of a result for display.
func ToolStatus(response map[string]any, key string) string {
	fields := []string{ToolString(response[key]), ToolString(response["status"]), ToolString(response["error"])}
	nonempty := fields[:0]
	for _, field := range fields {
		if field != "" {
			nonempty = append(nonempty, field)
		}
	}
	return strings.Join(nonempty, " ")
}

// ToolReadRange formats a read's startLine/endLine pair for display.
func ToolReadRange(response map[string]any) string {
	start, _ := ToolNumber(response["startLine"])
	end, _ := ToolNumber(response["endLine"])
	if start == 0 && end == 0 {
		return ":full"
	}
	if start == 0 {
		start = 1
	}
	if end == 0 {
		return fmt.Sprintf(":%d-", start)
	}
	return fmt.Sprintf(":%d-%d", start, end)
}

// LineCount counts a blob's lines, counting a trailing partial line too.
func LineCount(content string) int {
	if content == "" {
		return 0
	}
	lines := strings.Count(content, "\n")
	if !strings.HasSuffix(content, "\n") {
		lines++
	}
	return lines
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
