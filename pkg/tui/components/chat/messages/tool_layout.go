package messages

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
	"google.golang.org/genai"
)

// toolBody supplies the tool-specific content for one request/result pair.
// toolLayout only composes those bodies; all content decisions stay in the
// concrete tool component.
type toolBody interface {
	Call(map[string]any) string
	Response(map[string]any) string
}

// renderTool lays out one or more request/result pairs for a component.
func renderTool(ctx ToolContext, body toolBody) string {
	if ctx.Call == nil {
		return renderStandaloneToolResponse(ctx, body)
	}

	requests, batched := ToolObjects(ctx.Call.Args["requests"])
	callEntries := []string{body.Call(ctx.Call.Args)}
	if batched && len(requests) > 0 {
		callEntries = callEntries[:0]
		for _, request := range requests {
			callEntries = append(callEntries, body.Call(request))
		}
	}

	results, hasResults := toolResults(ctx.Response)
	var responseEntries []string
	if ctx.Response != nil && ctx.Deps.ToolVerbosity != ToolVerbosityCompact {
		if hasResults && len(results) > 0 {
			for _, result := range results {
				responseEntries = append(responseEntries, toolResponseBody(ctx, body, result))
			}
		} else if response := toolResponseBody(ctx, body, ctx.Response.Response); response != "" {
			responseEntries = []string{response}
		}
	}

	count := max(1, len(callEntries), len(responseEntries))
	headerAt := -1
	for i, entry := range callEntries {
		if entry != "" {
			headerAt = i
			break
		}
	}

	entries := make([]string, 0, count)
	for i := range count {
		marker := toolMarker(ctx, i, batched, len(requests), count, results, hasResults)
		lines := make([]string, 0, 2)
		if i < len(callEntries) && callEntries[i] != "" {
			lines = append(lines, callEntries[i])
		}
		if i < len(responseEntries) && responseEntries[i] != "" {
			lines = append(lines, strings.Split(responseEntries[i], "\n")...)
		}
		if len(lines) == 0 {
			if marker == "" {
				continue
			}
			entries = append(entries, marker+" "+ctx.Style.Render("┃"+ctx.Call.Name))
			continue
		}
		prefix := ""
		if marker != "" {
			prefix = marker + " "
		}
		if i == headerAt {
			prefix += ctx.Style.Render("┃"+ctx.Call.Name) + ": "
		}
		lines[0] = prefix + lines[0]
		entries = append(entries, strings.Join(lines, "\n"))
	}
	if len(entries) == 0 {
		return FormatToolEntry(ctx.Style, ctx.Call.Name, "", toolMarker(ctx, 0, batched, len(requests), count, results, hasResults))
	}
	return strings.Join(entries, "\n") + "\n"
}

func renderStandaloneToolResponse(ctx ToolContext, body toolBody) string {
	if ctx.Response == nil {
		return ""
	}
	if ctx.Deps.ToolVerbosity == ToolVerbosityCompact {
		return FormatToolEntry(ctx.Style, ctx.Response.Name, "", "")
	}
	return FormatToolEntry(ctx.Style, ctx.Response.Name, toolResponseBody(ctx, body, ctx.Response.Response), "")
}

func toolResponseBody(ctx ToolContext, body toolBody, response map[string]any) string {
	output := body.Response(response)
	if ctx.Deps.ToolVerbosity == ToolVerbosityPreview {
		output = PreviewToolOutput(output)
	}
	return output
}

func toolResults(response *genai.FunctionResponse) ([]map[string]any, bool) {
	if response == nil {
		return nil, false
	}
	return ToolObjects(response.Response["results"])
}

func toolMarker(ctx ToolContext, index int, batched bool, requests, entries int, results []map[string]any, hasResults bool) string {
	if ctx.Interrupted {
		return failureStyle(ctx.Deps.Theme).Render(IconBang)
	}
	if ctx.Response != nil {
		if hasResults && index < len(results) {
			return toolResultMarker(ctx, results[index])
		}
		if !batched || requests != entries {
			return toolResultMarker(ctx, ctx.Response.Response)
		}
		return ""
	}
	if progress, ok := ctx.Deps.ToolProgress[ctx.Call.ID]; ok && progress[index] != "" {
		status := strings.ToLower(progress[index])
		if strings.Contains(status, "fail") || strings.Contains(status, "error") {
			return failureStyle(ctx.Deps.Theme).Render(IconCross)
		}
	}
	return strings.TrimSpace(pendingMarker(ctx.Deps))
}

func pendingMarker(deps Deps) string {
	if deps.Spinner != "" {
		return deps.Spinner
	}
	return "…"
}

func responseOrJSON(response map[string]any, body string) string {
	if body == "" {
		return ToolJSON(response)
	}
	return body
}

func toolResultMarker(ctx ToolContext, result map[string]any) string {
	if status := ToolString(result["status"]); status != "" && status != "ok" && status != "success" {
		return failureStyle(ctx.Deps.Theme).Render(IconCross)
	}
	if code, ok := ToolNumber(result["exitCode"]); ok && code != 0 {
		return failureStyle(ctx.Deps.Theme).Render(IconCross)
	}
	if ToolString(result["error"]) != "" {
		return failureStyle(ctx.Deps.Theme).Render(IconCross)
	}
	return IconCheck
}

// FormatToolEntry renders one tool header and optional body.
func FormatToolEntry(style lipgloss.Style, name, body, marker string) string {
	prefix := ""
	if marker != "" {
		prefix = marker + " "
	}
	if body == "" {
		return fmt.Sprintf("%s%s\n", prefix, style.Render("┃"+name))
	}
	return fmt.Sprintf("%s%s: %s\n", prefix, style.Render("┃"+name), body)
}

// PreviewToolOutput truncates output to the preview window.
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
