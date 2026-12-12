package views

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"
)

// TestRenderMessagesStreamsPartialUpdates checks that an event whose content
// grows in place (streaming merges deltas under the same event ID) is
// re-rendered instead of served from the component cache.
func TestRenderMessagesStreamsPartialUpdates(t *testing.T) {
	partial := func(text string) *session.Event {
		return &session.Event{
			ID:      "evt-1",
			Author:  "agent",
			Partial: true,
			Content: &genai.Content{Role: "model", Parts: []*genai.Part{{Text: text}}},
		}
	}

	m := testRenderModel(nil, toolVerbosityPreview, thoughtVerbosityLine)
	m.session = testSession{events: testEvents{partial("hello")}}

	first := strings.Join(renderMessages(m), "\n")
	if !strings.Contains(first, "hello") {
		t.Fatalf("renderMessages() dropped initial streamed text:\n%s", first)
	}

	// Same event ID and part count, longer text: the signature must change so
	// the component re-renders with the growth.
	m.session = testSession{events: testEvents{partial("hello, world")}}
	second := ansi.Strip(strings.Join(renderMessages(m), "\n"))
	if !strings.Contains(second, "hello, world") {
		t.Fatalf("renderMessages() did not reflect streamed growth:\n%s (stale: %s)", second, first)
	}
}
