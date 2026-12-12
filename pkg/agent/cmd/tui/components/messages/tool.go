package messages

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
	"google.golang.org/genai"
)

// ToolCall renders one call (optionally paired with its response) into one
// line per logical entry. A batched call shows one marker per entry instead
// of stacking every spinner or check on the first line.
func ToolCall(d Deps, style lipgloss.Style, call *genai.FunctionCall, response *genai.FunctionResponse, interrupted bool) string {
	requests, batched := ToolObjects(call.Args["requests"])
	callBody := func(args map[string]any) string {
		if call.Name == "fs_write" {
			return FormatSingleFSWriteCall(d, args)
		}
		return FormatSingleToolCall(call.Name, args)
	}
	var callEntries []string
	if batched && len(requests) > 0 {
		for _, req := range requests {
			callEntries = append(callEntries, callBody(req))
		}
	} else {
		callEntries = []string{callBody(call.Args)}
	}

	var respEntries []string
	if response != nil && d.ToolVerbosity != ToolVerbosityCompact {
		// Format each result on its own so no joined-body splitting is
		// needed: entry i pairs with result i directly.
		if results, ok := ToolObjects(response.Response["results"]); ok && len(results) > 0 {
			for _, result := range results {
				body := FormatSingleToolResponse(response.Name, result)
				if d.ToolVerbosity == ToolVerbosityPreview {
					body = PreviewToolOutput(body)
				}
				respEntries = append(respEntries, body)
			}
		} else if joined := FormatToolResponse(response.Name, response.Response); joined != "" {
			if d.ToolVerbosity == ToolVerbosityPreview {
				joined = PreviewToolOutput(joined)
			}
			respEntries = []string{joined}
		}
	}

	nEntries := max(len(callEntries), len(respEntries))
	if nEntries == 0 {
		nEntries = 1
	}
	// The header rides with the first entry that has a call body; results
	// alone render without one.
	headerAt := -1
	for i := range nEntries {
		if i < len(callEntries) && callEntries[i] != "" {
			headerAt = i
			break
		}
	}
	entryMarker := func(i int) string {
		switch {
		case interrupted:
			return failureStyle.Render(IconBang)
		case response != nil:
			results, hasResults := ToolObjects(response.Response["results"])
			if hasResults && i < len(results) {
				return ToolResultMarker(results[i])
			}
			if !batched || len(requests) != nEntries {
				return ToolResultMarker(response.Response)
			}
			// Batched call whose results ran out before its requests.
			return ""
		default:
			if progress, ok := d.ToolProgress[call.ID]; ok && progress[i] != "" {
				return toolProgressMarker(progress[i], d.Spinner())
			}
			return d.Spinner()
		}
	}

	header := ""
	if headerAt >= 0 {
		header = style.Render("┃"+call.Name) + ": "
	}
	var entries []string
	for i := 0; i < nEntries; i++ {
		marker := entryMarker(i)
		if marker == "" && i >= len(callEntries) && i >= len(respEntries) {
			// Nothing to show for this slot; keep it out of the render.
			continue
		}
		body := []string{}
		if i < len(callEntries) && callEntries[i] != "" {
			body = append(body, callEntries[i])
		}
		if i < len(respEntries) && respEntries[i] != "" {
			body = append(body, strings.Split(respEntries[i], "\n")...)
		}
		if len(body) == 0 {
			entries = append(entries, marker+" "+strings.TrimSuffix(header, ": "))
			continue
		}
		// The marker leads the entry's first line.
		if headerAt == i {
			// The tool name rides on that line too: marker, then
			// "┃name:", then the body.
			body[0] = marker + " " + header + body[0]
		} else if marker != "" {
			body[0] = marker + " " + body[0]
		}
		entries = append(entries, strings.Join(body, "\n"))
	}
	if len(entries) == 0 {
		return FormatToolEntry(style, call.Name, "", entryMarker(0))
	}
	// The header rides with its entry; every entry gets its own line.
	return strings.Join(entries, "\n") + "\n"
}

// StandaloneToolResponse renders a tool result that arrived without its
// request (no matching call in the component).
func StandaloneToolResponse(d Deps, style lipgloss.Style, response *genai.FunctionResponse) string {
	if d.ToolVerbosity == ToolVerbosityCompact {
		return FormatToolEntry(style, response.Name, "", "")
	}
	output := FormatToolResponse(response.Name, response.Response)
	if d.ToolVerbosity == ToolVerbosityPreview {
		output = PreviewToolOutput(output)
	}
	return FormatToolEntry(style, response.Name, output, "")
}

// toolProgressMarker maps a live progress status to its glyph: spinner while
// running, cross on failure. Progress strings never render raw.
func toolProgressMarker(status, pending string) string {
	if s := strings.ToLower(status); strings.Contains(s, "fail") || strings.Contains(s, "error") {
		return failureStyle.Render(IconCross)
	}
	return pending
}

// ToolResultMarker maps a settled result to its glyph: a red cross for a
// failed status, nonzero exit code, or error field; a check otherwise.
func ToolResultMarker(result map[string]any) string {
	if s := ToolString(result["status"]); s != "" && s != "ok" && s != "success" {
		return failureStyle.Render(IconCross)
	}
	if code, ok := ToolNumber(result["exitCode"]); ok && code != 0 {
		return failureStyle.Render(IconCross)
	}
	if ToolString(result["error"]) != "" {
		return failureStyle.Render(IconCross)
	}
	return IconCheck
}

// FormatToolEntry renders one entry with the marker leading: the marker
// occupies the first columns and the bar follows it.
func FormatToolEntry(style lipgloss.Style, name, extra, marker string) string {
	prefix := ""
	if marker != "" {
		prefix = marker + " "
	}
	if extra == "" {
		return fmt.Sprintf("%s%s\n", prefix, style.Render("┃"+name))
	}
	return fmt.Sprintf("%s%s: %s\n", prefix, style.Render("┃"+name), extra)
}

// ToolEntryIndent aligns batched entries under their tool name.
func ToolEntryIndent(name string) string {
	return strings.Repeat(" ", len("┃"+name+": "))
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
