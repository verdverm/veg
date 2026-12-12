package views

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"google.golang.org/genai"
)

// TestRenderToolCallBoxFitsRail checks that the bordered tool call box and
// its content stay inside the rail width: the box subtracts its own border
// and padding from the available inner width, so the rail never has to
// re-wrap or truncate its lines.
func TestRenderToolCallBoxFitsRail(t *testing.T) {
	events := testEvents{
		{Author: "user", LLMResponse: toolContent("user", &genai.Part{Text: "run something long"})},
		{Author: "agent", LLMResponse: toolContent("agent", &genai.Part{FunctionCall: &genai.FunctionCall{
			ID:   "call-1",
			Name: "exec",
			Args: map[string]any{"script": strings.Repeat("echo hello && ", 40) + "done"},
		}})},
	}

	m := testRenderModel(events, toolVerbosityFull, thoughtVerbosityLine)
	lines := renderMessages(m)

	for _, line := range lines {
		if w := lipgloss.Width(line); w > m.subwidth {
			t.Fatalf("renderMessages() line exceeds subwidth (%d): width=%d %q", m.subwidth, w, line)
		}
	}

	// The long script must wrap across lines inside the box, not be dropped:
	// lipgloss Wrap only breaks on spaces and discarded the backtick-quoted
	// token whole. Soft wrapping may split words across lines and every line
	// carries border/style noise, so compare stripped, whitespace-free content.
	var plain strings.Builder
	for _, line := range lines {
		stripped := strings.NewReplacer(" ", "", "│", "", "╭", "", "╮", "", "╰", "", "╯", "").Replace(ansi.Strip(line))
		plain.WriteString(stripped)
	}
	if !strings.Contains(plain.String(), "done") {
		t.Fatalf("renderMessages() truncated the wrapped script tail:\n%s", plain.String())
	}
}
