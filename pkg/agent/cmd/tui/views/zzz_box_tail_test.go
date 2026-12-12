package views

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"google.golang.org/genai"
)

// TestRenderToolCallBoxNoBlankTail checks that the bordered tool call box has
// no blank line between its content and the bottom border: tool entries end
// with a newline, which used to render as an empty row inside the box.
func TestRenderToolCallBoxNoBlankTail(t *testing.T) {
	events := testEvents{
		{Author: "user", LLMResponse: toolContent("user", &genai.Part{Text: "read it"})},
		{Author: "agent", LLMResponse: toolContent("agent", &genai.Part{FunctionCall: &genai.FunctionCall{
			ID: "c1", Name: "fs_read", Args: map[string]any{"path": "README.md"},
		}})},
	}

	m := testRenderModel(events, toolVerbosityFull, thoughtVerbosityLine)
	lines := renderMessages(m)

	found := false
	for i, line := range lines {
		if !strings.Contains(ansi.Strip(line), "╰") {
			continue
		}
		found = true
		if i == 0 || strings.TrimSpace(ansi.Strip(lines[i-1])) == "" {
			t.Fatalf("blank line inside the tool box, above the bottom border (line %d):\n%s", i, strings.Join(lines, "\n"))
		}
	}
	if !found {
		t.Fatalf("renderMessages() produced no tool box:\n%s", strings.Join(lines, "\n"))
	}
}
