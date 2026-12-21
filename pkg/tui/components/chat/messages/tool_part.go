package messages

import (
	"strings"

	"charm.land/lipgloss/v2"
	"google.golang.org/genai"

	"github.com/verdverm/veg/pkg/tui/core"
)

// ToolPart pairs one function call with its response and delegates the entire
// body to that tool's dedicated component.
type ToolPart struct {
	component ToolComponent
	theme     core.Theme
	width     int
}

func newToolPart(ctx PartContext, call *genai.FunctionCall, response *genai.FunctionResponse) Part {
	return &ToolPart{
		component: NewTool(ToolContext{
			Deps: ctx.Deps, Style: ctx.Deps.Theme.Warn(), Call: call, Response: response, Interrupted: ctx.Interrupted,
		}),
		theme: ctx.Deps.Theme,
		width: ctx.Width,
	}
}

func (p *ToolPart) View() string {
	return borderedBlock(toolCallStyle(p.theme), max(1, p.width-4), p.component.View())
}

// SetContext rebuilds the renderer with the current presentation state while
// retaining the original call and response.
func (p *ToolPart) SetContext(ctx PartContext) {
	p.width = ctx.Width
	p.theme = ctx.Deps.Theme
	p.component = NewTool(ToolContext{
		Deps: ctx.Deps, Style: ctx.Deps.Theme.Warn(), Call: p.Call(), Response: p.Response(), Interrupted: ctx.Interrupted,
	})
}

// Call returns the call owned by this part.
func (p *ToolPart) Call() *genai.FunctionCall { return p.component.ToolCall() }

// Response returns the response owned by this part.
func (p *ToolPart) Response() *genai.FunctionResponse { return p.component.ToolResponse() }

func borderedBlock(style lipgloss.Style, width int, content string) string {
	content = strings.TrimRight(content, "\n")
	wrapped := lipgloss.NewStyle().MaxWidth(width).Render(softWrapLines(content, width))
	return style.Render(wrapped)
}

func softWrapLines(content string, width int) string {
	if width <= 0 {
		return content
	}
	var out []string
	for _, line := range strings.Split(content, "\n") {
		for lipgloss.Width(line) > width {
			cut := width
			for lipgloss.Width(line[:cut]) > width {
				cut--
			}
			out = append(out, line[:cut])
			line = line[cut:]
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}
