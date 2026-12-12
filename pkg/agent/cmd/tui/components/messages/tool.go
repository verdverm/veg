package messages

import (
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"google.golang.org/genai"
)

// ToolEntry constructs the tool's component, feeds it the call and paired
// response (and any progress), and returns its rendered View. The shell owns
// no knowledge of individual tools beyond constructing them by name.
func ToolEntry(d Deps, style lipgloss.Style, call *genai.FunctionCall, response *genai.FunctionResponse, interrupted bool) string {
	_ = style
	c := New(call.Name)
	c.SetWidth(0)
	c.SetSpinner(d.Spinner)
	c.SetVerbosity(d.ToolVerbosity, d.ThoughtVerbosity)

	emit := func(msg tea.Msg) {
		model, _ := c.Update(msg)
		if comp, ok := model.(Tool); ok {
			c = comp
		}
	}
	emit(CallMsg{Call: call})
	if response != nil {
		emit(ResponseMsg{Response: response})
	}
	for i, status := range d.ToolProgress[call.ID] {
		emit(ProgressMsg{Index: i, Status: status})
	}
	if interrupted {
		emit(InterruptMsg{})
	}
	return c.Render()
}

// StandaloneToolResponse renders a tool result that arrived without its
// request (no matching call in the transcript).
func StandaloneToolResponse(d Deps, style lipgloss.Style, response *genai.FunctionResponse) string {
	_ = style
	if d.ToolVerbosity == ToolVerbosityCompact {
		return FormatToolEntry(style, response.Name, "", "")
	}
	c := New(response.Name)
	c.SetSpinner(d.Spinner)
	c.SetVerbosity(d.ToolVerbosity, d.ThoughtVerbosity)
	model, _ := c.Update(ResponseMsg{Response: response})
	if comp, ok := model.(Tool); ok {
		c = comp
	}
	return c.Render()
}
