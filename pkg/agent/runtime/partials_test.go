package runtime

import (
	"strings"
	"testing"

	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"
)

func partialText(id, text string) *session.Event {
	return &session.Event{
		ID:      id,
		Partial: true,
		Content: &genai.Content{Role: genai.RoleModel, Parts: []*genai.Part{{Text: text}}},
	}
}

// Streaming text deltas for the same event ID must concatenate in order, with
// no gap and no duplication.
func TestMergePartialEventConcatenatesText(t *testing.T) {
	merged := mergePartialEvent(nil, partialText("e1", "Hello "))
	merged = mergePartialEvent(merged, partialText("e1", "world"))
	if got := merged.Content.Parts[0].Text; got != "Hello world" {
		t.Fatalf("merged text = %q", got)
	}
	if len(merged.Content.Parts) != 1 {
		t.Fatalf("deltas were kept as separate parts: %#v", merged.Content.Parts)
	}
}

// A thinking delta must not be glued onto ordinary text or the other way
// around: the two kinds are distinguished by the Thought flag.
func TestMergePartialEventSeparatesThoughtFromText(t *testing.T) {
	merged := mergePartialEvent(nil, partialText("e1", "thinking"))
	merged.Content.Parts[0].Thought = true
	merged = mergePartialEvent(merged, partialText("e1", "answer"))
	if len(merged.Content.Parts) != 2 {
		t.Fatalf("thought and text were merged into one part: %#v", merged.Content.Parts)
	}
	if merged.Content.Parts[0].Text != "thinking" || merged.Content.Parts[1].Text != "answer" {
		t.Fatalf("parts = %#v", merged.Content.Parts)
	}
}

// A function call delta with an ID that already exists replaces that call
// instead of appending a second copy: the model would otherwise see two calls
// with the same ID and only one response.
func TestMergePartialEventReplacesFunctionCallByID(t *testing.T) {
	first := &session.Event{
		ID:      "e1",
		Partial: true,
		Content: &genai.Content{Role: genai.RoleModel, Parts: []*genai.Part{
			{FunctionCall: &genai.FunctionCall{ID: "c1", Name: "fs_read", Args: map[string]any{"path": "a"}}},
		}},
	}
	delta := &session.Event{
		ID:      "e1",
		Partial: true,
		Content: &genai.Content{Role: genai.RoleModel, Parts: []*genai.Part{
			{FunctionCall: &genai.FunctionCall{ID: "c1", Name: "fs_read", Args: map[string]any{"path": "b"}}},
		}},
	}
	merged := mergePartialEvent(first, delta)
	if len(merged.Content.Parts) != 1 {
		t.Fatalf("duplicate function call: %#v", merged.Content.Parts)
	}
	if merged.Content.Parts[0].FunctionCall.Args["path"] != "b" {
		t.Fatalf("call delta did not replace the earlier args: %#v", merged.Content.Parts[0].FunctionCall)
	}
}

// A delta with no content must keep the accumulated content:
// losing it drops the whole streamed answer.
func TestMergePartialEventNilContentKeepsPrevious(t *testing.T) {
	merged := mergePartialEvent(nil, partialText("e1", "kept"))
	merged = mergePartialEvent(merged, &session.Event{ID: "e1", Partial: true})
	if merged.Content == nil {
		t.Fatal("content dropped")
	}
	if got := merged.Content.Parts[0].Text; got != "kept" {
		t.Fatalf("text = %q", got)
	}
}

// A tool call without an ID cannot be matched to a response, so a repeated
// streaming delta for it must not be emitted as two call parts: the model
// would see two calls and only one response can be matched to them.
func TestMergePartialEventFunctionCallWithoutID(t *testing.T) {
	first := &session.Event{
		ID:      "e1",
		Partial: true,
		Content: &genai.Content{Role: genai.RoleModel, Parts: []*genai.Part{
			{FunctionCall: &genai.FunctionCall{Name: "exec"}},
		}},
	}
	delta := first
	merged := mergePartialEvent(first, delta)
	if len(merged.Content.Parts) != 1 {
		t.Fatalf("call without an ID was duplicated: %#v", merged.Content.Parts)
	}
}

// finalizeInterruptedPartials must store every accumulated partial, flagged as
// not-yet-final and with a fresh timestamp, so an interrupted stream is not
// lost on reload. Partials of the same author accumulate into one record, so
// distinct authors are used here to observe each one.
func TestFinalizeInterruptedPartials(t *testing.T) {
	base, prompt := newInterruptedCallsTestRuntime(t)
	if _, err := base.S.Create(t.Context(), &session.CreateRequest{
		AppName: prompt.AppName, UserID: prompt.UserID, SessionID: prompt.SessionID,
	}); err != nil {
		t.Fatal(err)
	}
	first := partialText("p1", "one")
	first.Author = "agent"
	second := partialText("p2", "two")
	second.Author = "other"
	if err := base.finalizeInterruptedPartials(t.Context(), prompt, []*session.Event{first, second}); err != nil {
		t.Fatal(err)
	}
	stored, err := base.S.Get(t.Context(), &session.GetRequest{
		AppName: prompt.AppName, UserID: prompt.UserID, SessionID: prompt.SessionID,
	})
	if err != nil {
		t.Fatal(err)
	}
	got := 0
	for event := range stored.Session.Events().All() {
		if !strings.HasPrefix(event.ID, "p") {
			continue
		}
		got++
		if !event.Partial || event.Interrupted || event.TurnComplete {
			t.Fatalf("partial flags = partial:%v interrupted:%v turnComplete:%v", event.Partial, event.Interrupted, event.TurnComplete)
		}
		if event.Timestamp.IsZero() {
			t.Fatal("partial stored without a timestamp")
		}
	}
	if got != 2 {
		t.Fatalf("stored %d partials, want 2", got)
	}
}
