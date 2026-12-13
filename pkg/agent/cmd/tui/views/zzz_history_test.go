package views

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"google.golang.org/genai"
)

// TestRenderUserPromptIsBorderedComponent checks that a user prompt renders
// with a full border on every side, distinguishing it from agent output.
func TestRenderUserPromptIsBorderedComponent(t *testing.T) {
	events := testEvents{{
		Author:      "user",
		LLMResponse: toolContent("user", &genai.Part{Text: "do the thing"}),
	}}

	lines := renderMessages(testRenderModel(events, toolVerbosityPreview, thoughtVerbosityLine))
	plain := ansi.Strip(strings.Join(lines, "\n"))

	if !strings.Contains(plain, "do the thing") {
		t.Fatalf("renderMessages() dropped the prompt text:\n%s", plain)
	}
	// The rounded border draws corner glyphs; their presence proves the box
	// frames the whole prompt rather than a single styled line.
	for _, glyph := range []string{"╭", "╰", "│"} {
		if !strings.Contains(plain, glyph) {
			t.Fatalf("renderMessages() prompt is missing %q:\n%s", glyph, plain)
		}
	}
}

// TestRenderAgentOutputHasNoClosedBorder checks that agent output uses the
// left rail only: no right or bottom border segments anywhere.
func TestRenderAgentOutputHasNoClosedBorder(t *testing.T) {
	events := testEvents{{
		Author:      "agent",
		LLMResponse: toolContent("agent", &genai.Part{Text: "agent says hi"}),
	}}

	lines := renderMessages(testRenderModel(events, toolVerbosityPreview, thoughtVerbosityLine))
	plain := ansi.Strip(strings.Join(lines, "\n"))

	if !strings.Contains(plain, "agent says hi") {
		t.Fatalf("renderMessages() dropped agent text:\n%s", plain)
	}
	if !strings.Contains(plain, "│") {
		t.Fatalf("renderMessages() agent output has no left rail:\n%s", plain)
	}
	for _, glyph := range []string{"╭", "╰", "┐", "┘"} {
		if strings.Contains(plain, glyph) {
			t.Fatalf("renderMessages() agent output should not have a closed border (%q):\n%s", glyph, plain)
		}
	}
}

// TestRenderMessagesReusesComponents checks that rendering twice at the same
// width returns identical lines, which is what keeps the frame clock from
// re-rendering settled history.
func TestRenderMessagesReusesComponents(t *testing.T) {
	events := testEvents{
		{Author: "user", LLMResponse: toolContent("user", &genai.Part{Text: "hi"})},
		{Author: "agent", LLMResponse: toolContent("agent", &genai.Part{Text: "hello"})},
	}
	m := testRenderModel(events, toolVerbosityPreview, thoughtVerbosityLine)

	first := renderMessages(m)
	second := renderMessages(m)

	if len(first) != len(second) {
		t.Fatalf("renderMessages() length changed between renders: %d vs %d", len(first), len(second))
	}
	for i := range first {
		if first[i] != second[i] {
			t.Fatalf("renderMessages() line %d changed between renders:\n%q\n%q", i, first[i], second[i])
		}
	}
}

func TestRenderUserPromptWrapsWithoutTruncating(t *testing.T) {
	prompt := "first line\nsecond line with enough words to wrap without losing any tokens"
	events := testEvents{{
		Author:      "user",
		LLMResponse: toolContent("user", &genai.Part{Text: prompt}),
	}}
	m := testRenderModel(events, toolVerbosityPreview, thoughtVerbosityLine)
	m.subwidth = 32
	plain := ansi.Strip(strings.Join(renderMessages(m), "\n"))
	for _, want := range []string{"first line", "second line", "losing", "any tokens"} {
		if !strings.Contains(plain, want) {
			t.Fatalf("wrapped prompt lost %q:\n%s", want, plain)
		}
	}
	for _, line := range strings.Split(plain, "\n") {
		if lipgloss.Width(line) > m.subwidth {
			t.Fatalf("wrapped prompt exceeds width %d: %q", m.subwidth, line)
		}
	}
}
