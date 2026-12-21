package messages

import (
	"charm.land/lipgloss/v2"
	"google.golang.org/genai"
)

// ToolCall constructs and renders one tool component.
func ToolCall(d Deps, style lipgloss.Style, call *genai.FunctionCall, response *genai.FunctionResponse, interrupted bool) string {
	return NewTool(ToolContext{Deps: d, Style: style, Call: call, Response: response, Interrupted: interrupted}).View()
}
