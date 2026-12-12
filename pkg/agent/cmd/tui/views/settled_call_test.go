package views

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"google.golang.org/genai"
)

// TestRenderSettledToolCallVisible checks that a completed tool call in the
// middle of an agent component still renders. Previously only the component's
// last event's block survived the pending/flush pipeline, so every earlier
// block (text and the tool box) was dropped: completed calls vanished while
// interrupted ones rendered because they ended the turn.
func TestRenderSettledToolCallVisible(t *testing.T) {
	events := testEvents{
		{Author: "user", LLMResponse: toolContent("user", &genai.Part{Text: "look at history.go"})},
		{Author: "agent", LLMResponse: toolContent("agent", &genai.Part{Text: "reading it now"})},
		{Author: "agent", LLMResponse: toolContent("agent", &genai.Part{FunctionCall: &genai.FunctionCall{
			ID: "call-1", Name: "fs_read", Args: map[string]any{"path": "history.go"},
		}})},
		{Author: "user", LLMResponse: toolContent("user", &genai.Part{FunctionResponse: &genai.FunctionResponse{
			ID: "call-1", Name: "fs_read", Response: map[string]any{"status": "ok", "content": "func renderMessages"},
		}})},
		{Author: "agent", LLMResponse: toolContent("agent", &genai.Part{Text: "found it"})},
	}

	m := testRenderModel(events, toolVerbosityFull, thoughtVerbosityLine)
	plain := ansi.Strip(strings.Join(renderMessages(m), "\n"))

	for _, want := range []string{"reading it now", "fs_read", "history.go", "found it"} {
		if !strings.Contains(plain, want) {
			t.Fatalf("renderMessages() missing %q:\n%s", want, plain)
		}
	}
}
