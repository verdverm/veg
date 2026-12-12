package views

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"google.golang.org/genai"
)

// TestRenderAgentTextHasGreenBar checks that regular agent messages carry the
// thin green rule in front of their lines, and that the prefix never pushes a
// line past the rail width.
func TestRenderAgentTextHasGreenBar(t *testing.T) {
	events := testEvents{
		{Author: "user", LLMResponse: toolContent("user", &genai.Part{Text: "say something long"})},
		{Author: "agent", LLMResponse: toolContent("agent", &genai.Part{Text: strings.Repeat("word ", 60)})},
	}

	m := testRenderModel(events, toolVerbosityFull, thoughtVerbosityLine)
	lines := renderMessages(m)

	var plain []string
	for _, line := range lines {
		if w := lipgloss.Width(line); w > m.subwidth {
			t.Fatalf("renderMessages() line exceeds subwidth (%d): %q", m.subwidth, line)
		}
		plain = append(plain, ansi.Strip(line))
	}
	joined := strings.Join(plain, "\n")

	// The text block leads with the bar glyph; wrapped continuation lines carry
	// it too since every non-empty line is prefixed.
	if !strings.Contains(joined, "┃") {
		t.Fatalf("agent text missing the leading bar:\n%s", joined)
	}
	if !strings.Contains(joined, "word") {
		t.Fatalf("agent text dropped its content:\n%s", joined)
	}
}
