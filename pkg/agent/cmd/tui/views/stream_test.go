package views

import (
	"testing"

	"google.golang.org/adk/v2/model"
	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"
)

func TestRecordStreamEventAccumulatesPartials(t *testing.T) {
	m := testRenderModel(nil, toolVerbosityPreview, thoughtVerbosityFull)
	m.currSid = "session"
	m.recordStreamEvent("session", streamThoughtEvent("event-1", "first ", true))
	m.recordStreamEvent("session", streamThoughtEvent("event-1", "second", true))

	events := m.chatEvents()
	if len(events) != 1 {
		t.Fatalf("chatEvents() returned %d events, want 1", len(events))
	}
	parts := events[0].Content.Parts
	if len(parts) != 1 || parts[0].Text != "first second" || !parts[0].Thought {
		t.Fatalf("accumulated thought parts = %#v", parts)
	}

	m.recordStreamEvent("session", streamThoughtEvent("event-1", "first second", false))
	if got := len(m.chatEvents()); got != 0 {
		t.Fatalf("chatEvents() returned %d transient events after final event, want 0", got)
	}
}

func TestMergeStreamEventSeparatesThoughtAndResponseText(t *testing.T) {
	m := testRenderModel(nil, toolVerbosityPreview, thoughtVerbosityFull)
	m.currSid = "session"
	m.recordStreamEvent("session", streamThoughtEvent("event-1", "reasoning", true))
	m.recordStreamEvent("session", &session.Event{
		ID: "event-1", Author: "agent",
		LLMResponse: model.LLMResponse{Partial: true, Content: genai.NewContentFromText("answer", genai.RoleModel)},
	})

	parts := m.chatEvents()[0].Content.Parts
	if len(parts) != 2 || !parts[0].Thought || parts[1].Thought || parts[0].Text != "reasoning" || parts[1].Text != "answer" {
		t.Fatalf("merged parts = %#v", parts)
	}
}

func streamThoughtEvent(id, text string, partial bool) *session.Event {
	return &session.Event{
		ID: id, Author: "agent",
		LLMResponse: model.LLMResponse{
			Partial: partial,
			Content: &genai.Content{Role: genai.RoleModel, Parts: []*genai.Part{{Text: text, Thought: true}}},
		},
	}
}
