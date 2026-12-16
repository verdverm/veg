package policy

import (
	"testing"

	"google.golang.org/adk/v2/model"
	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"
)

func userText(id, invocation string) *session.Event {
	return &session.Event{
		ID:           id,
		InvocationID: invocation,
		Author:       "user",
		Content:      genai.NewContentFromText("hi", genai.RoleUser),
	}
}

// A turn is counted once per invocation, even when the user event is stored
// more than once (a resend or a splice). Counting it twice spends the
// maxTurns budget twice for one exchange.
func TestFoldEventCountsUserTurnOncePerInvocation(t *testing.T) {
	var state FoldState
	u := Usage{Session: ScopeUsage{ToolCalls: map[string]int{}}, Turn: ScopeUsage{ToolCalls: map[string]int{}}}
	u = FoldEvent(u, userText("u1", "inv-1"), &state)
	u = FoldEvent(u, userText("u2", "inv-1"), &state)
	if u.Session.Turns != 1 {
		t.Fatalf("session turns = %d, want 1 for one invocation", u.Session.Turns)
	}
	if u.Turn.Turns != 1 {
		t.Fatalf("turn turns = %d, want 1", u.Turn.Turns)
	}
}

// A turn counter must reset for a new invocation: the turn scope is per-
// invocation, and a tool call in invocation 2 must not inherit invocation 1's
// turn-scope counts.
func TestFoldEventResetsTurnScopePerInvocation(t *testing.T) {
	var state FoldState
	u := Usage{Session: ScopeUsage{ToolCalls: map[string]int{}}, Turn: ScopeUsage{ToolCalls: map[string]int{}}}
	u = FoldEvent(u, userText("u1", "inv-1"), &state)
	u = FoldEvent(u, &session.Event{
		ID: "r1", InvocationID: "inv-1", Author: "agent",
		Content: &genai.Content{Role: genai.RoleUser, Parts: []*genai.Part{
			{FunctionResponse: &genai.FunctionResponse{ID: "c1", Name: "fs_read"}},
		}},
	}, &state)
	if u.Turn.Calls != 1 || u.Session.Calls != 1 {
		t.Fatalf("calls = turn %d session %d, want 1/1", u.Turn.Calls, u.Session.Calls)
	}
	u = FoldEvent(u, userText("u2", "inv-2"), &state)
	if u.Turn.Calls != 0 {
		t.Fatalf("turn calls carried into the next invocation: %d", u.Turn.Calls)
	}
	if u.Session.Calls != 1 {
		t.Fatalf("session calls lost on invocation change: %d", u.Session.Calls)
	}
}

// The injected-context tag must keep working for every shape it can come back
// as from storage; a missed shape bills veg's own reads as model steps.
func TestIsInjectedContextEventShapes(t *testing.T) {
	for _, tt := range []struct {
		name  string
		value any
		want  bool
	}{
		{"bool true", true, true},
		{"bool false", false, false},
		{"string true", "true", true},
		{"string TRUE", "TRUE", true},
		{"string 1", "1", false},
		{"float true", float64(1), true},
		{"float zero", float64(0), false},
		{"int true", 1, true},
		{"nil", nil, false},
		{"other type", []any{}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			event := &session.Event{CustomMetadata: map[string]any{InjectedContextKey: tt.value}}
			if got := IsInjectedContextEvent(event); got != tt.want {
				t.Fatalf("IsInjectedContextEvent(%v) = %v, want %v", tt.value, got, tt.want)
			}
		})
	}
}

// An injected event with a function call in it must contribute nothing at all,
// not just skip the step: the model never requested these calls.
func TestEventDeltaInjectedEventContributesNothing(t *testing.T) {
	event := &session.Event{
		ID:             "i1",
		Author:         "agent",
		CustomMetadata: map[string]any{InjectedContextKey: true},
		Content: &genai.Content{Role: genai.RoleModel, Parts: []*genai.Part{
			{FunctionCall: &genai.FunctionCall{ID: "c1", Name: "fs_read"}},
		}},
	}
	delta := EventDelta(event)
	if delta.Steps != 0 || delta.Calls != 0 || len(delta.ToolCalls) != 0 || delta.OutputTokens != 0 {
		t.Fatalf("injected event contributed usage: %+v", delta)
	}
}

// A model event carrying only a function call is one step. Its response later
// counts the call. Both must not double-count the step.
func TestEventDeltaCallAndResponseSpendOneStep(t *testing.T) {
	call := &session.Event{
		ID: "m1", Author: "agent",
		Content: &genai.Content{Role: genai.RoleModel, Parts: []*genai.Part{
			{FunctionCall: &genai.FunctionCall{ID: "c1", Name: "fs_read"}},
		}},
	}
	response := &session.Event{
		ID: "r1", Author: "agent",
		Content: &genai.Content{Role: genai.RoleUser, Parts: []*genai.Part{
			{FunctionResponse: &genai.FunctionResponse{ID: "c1", Name: "fs_read"}},
		}},
	}
	callDelta, responseDelta := EventDelta(call), EventDelta(response)
	if callDelta.Steps != 1 {
		t.Fatalf("call event steps = %d, want 1", callDelta.Steps)
	}
	if responseDelta.Steps != 0 {
		t.Fatalf("response event steps = %d, want 0", responseDelta.Steps)
	}
	if responseDelta.Calls != 1 || responseDelta.ToolCalls["fs_read"] != 1 {
		t.Fatalf("response did not count the call: %+v", responseDelta)
	}
}

// Rebuild must reproduce exactly what observing the same events one by one
// produced: a reload that disagrees with the live account enforces different
// limits than the ones the session actually ran under.
func TestAccountRebuildMatchesObserve(t *testing.T) {
	events := []*session.Event{
		userText("u1", "inv-1"),
		{ID: "m1", InvocationID: "inv-1", Author: "agent",
			LLMResponse: model.LLMResponse{Content: genai.NewContentFromText("hello", genai.RoleModel), UsageMetadata: &genai.GenerateContentResponseUsageMetadata{CandidatesTokenCount: 40}}},
		{ID: "r1", InvocationID: "inv-1", Author: "agent", Content: &genai.Content{Role: genai.RoleUser, Parts: []*genai.Part{
			{FunctionResponse: &genai.FunctionResponse{ID: "c1", Name: "fs_read", Response: map[string]any{"status": "ok"}}},
		}}},
	}
	live := NewAccount()
	for _, event := range events {
		live.Observe(event)
	}
	rebuilt := NewAccount()
	rebuilt.Rebuild(events)
	liveSnap, rebuiltSnap := live.Snapshot(), rebuilt.Snapshot()
	if liveSnap.Session.Steps != rebuiltSnap.Session.Steps || liveSnap.Session.Calls != rebuiltSnap.Session.Calls ||
		liveSnap.Session.Turns != rebuiltSnap.Session.Turns || liveSnap.Session.OutputTokens != rebuiltSnap.Session.OutputTokens ||
		liveSnap.Turn.Steps != rebuiltSnap.Turn.Steps || liveSnap.Turn.Calls != rebuiltSnap.Turn.Calls ||
		liveSnap.Turn.Turns != rebuiltSnap.Turn.Turns || liveSnap.Turn.OutputTokens != rebuiltSnap.Turn.OutputTokens {
		t.Fatalf("rebuild = %+v, live = %+v", rebuiltSnap, liveSnap)
	}
	if liveSnap.Session.ToolCalls["fs_read"] != rebuiltSnap.Session.ToolCalls["fs_read"] {
		t.Fatalf("rebuild tool calls = %+v, live = %+v", rebuiltSnap.Session.ToolCalls, liveSnap.Session.ToolCalls)
	}
	if liveSnap.Session.Steps != 1 || liveSnap.Session.Calls != 1 || liveSnap.Session.Turns != 1 {
		t.Fatalf("usage = %+v", liveSnap)
	}
	if liveSnap.Session.OutputTokens != 40 {
		t.Fatalf("output tokens = %d, want 40", liveSnap.Session.OutputTokens)
	}
}

// A session with no observed events must report zero usage, not nil maps: the
// checks index into ToolCalls.
func TestAccountSnapshotZeroValueUsable(t *testing.T) {
	a := NewAccount()
	u := a.Snapshot()
	if u.Session.ToolCalls == nil || u.Turn.ToolCalls == nil {
		t.Fatalf("new account has nil tool call maps: %+v", u)
	}
	if u.Session.Steps != 0 || u.Session.Turns != 0 || u.Session.Calls != 0 {
		t.Fatalf("new account is not zero: %+v", u)
	}
}
