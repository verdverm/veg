package policy

import (
	"context"
	"testing"

	"google.golang.org/adk/v2/model"
	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"

	"github.com/verdverm/veg/pkg/agent/config"
	"github.com/verdverm/veg/pkg/agent/models"
)

func textPart(text string) *genai.Part { return &genai.Part{Text: text} }

func modelResponse(content *genai.Content) model.LLMResponse {
	return model.LLMResponse{Content: content}
}

func userEvent(invocation, text string) *session.Event {
	return &session.Event{
		InvocationID: invocation,
		Author:       "user",
		LLMResponse:  modelResponse(genai.NewContentFromText(text, genai.RoleUser)),
	}
}

func modelEvent(invocation string, parts ...*genai.Part) *session.Event {
	return &session.Event{
		InvocationID: invocation,
		Author:       "agent",
		LLMResponse:  modelResponse(&genai.Content{Role: genai.RoleModel, Parts: parts}),
	}
}

func TestEventDeltaSkipsPartialsAndUserText(t *testing.T) {
	partial := modelEvent("inv", textPart("hi"))
	partial.Partial = true
	if delta := EventDelta(partial); delta.Steps != 0 || delta.Calls != 0 || delta.OutputTokens != 0 {
		t.Fatalf("partial event counted: %+v", delta)
	}
	if delta := EventDelta(userEvent("inv", "hello")); delta.Steps != 0 {
		t.Fatalf("user text counted as a step: %+v", delta)
	}
}

func TestEventDeltaCountsOneStepPerModelRoundTrip(t *testing.T) {
	// A model round trip with text, thinking, and parallel calls is one step.
	event := modelEvent("inv", textPart("reply"), callPart("1", "fs_read"), callPart("2", "exec"))
	delta := EventDelta(event)
	if delta.Steps != 1 {
		t.Fatalf("steps = %d, want 1", delta.Steps)
	}
	if delta.Calls != 0 {
		t.Fatalf("pending calls counted early: %d", delta.Calls)
	}
}

func TestEventDeltaCountsCallWhenResponseArrives(t *testing.T) {
	event := modelEvent("inv",
		&genai.Part{FunctionResponse: &genai.FunctionResponse{Name: "fs_read"}},
		&genai.Part{FunctionResponse: &genai.FunctionResponse{Name: "exec"}},
	)
	delta := EventDelta(event)
	if delta.Calls != 2 || delta.ToolCalls["fs_read"] != 1 || delta.ToolCalls["exec"] != 1 {
		t.Fatalf("delta = %+v", delta)
	}
	if delta.Steps != 0 {
		t.Fatalf("a function response must not add a step: %d", delta.Steps)
	}
}

func TestEventDeltaUsesProviderMetadata(t *testing.T) {
	event := modelEvent("inv", textPart("reply"))
	event.UsageMetadata = &genai.GenerateContentResponseUsageMetadata{CandidatesTokenCount: 8, ThoughtsTokenCount: 3}
	if delta := EventDelta(event); delta.OutputTokens != 11 {
		t.Fatalf("output tokens = %d, want 11", delta.OutputTokens)
	}
}

func TestIsUserTextEvent(t *testing.T) {
	if !IsUserTextEvent(userEvent("inv", "hello")) {
		t.Fatal("user text not detected")
	}
	// A user-role event without text (e.g. a state delta) is not a turn.
	delta := &session.Event{InvocationID: "inv", Author: "user"}
	if IsUserTextEvent(delta) {
		t.Fatal("state delta counted as user text")
	}
}

func TestFoldEventCountsTurnOnlyOncePerInvocation(t *testing.T) {
	u := Usage{Session: ScopeUsage{ToolCalls: map[string]int{}}, Turn: ScopeUsage{ToolCalls: map[string]int{}}}
	var state FoldState
	u = FoldEvent(u, userEvent("inv1", "first"), &state)
	u = FoldEvent(u, userEvent("inv1", "second"), &state)
	if u.Session.Turns != 1 || u.Turn.Turns != 1 {
		t.Fatalf("turns: session=%d turn=%d, want 1/1 (deduped per invocation)", u.Session.Turns, u.Turn.Turns)
	}
}

func TestFoldEventResetsTurnOnNewInvocation(t *testing.T) {
	u := Usage{Session: ScopeUsage{ToolCalls: map[string]int{}}, Turn: ScopeUsage{ToolCalls: map[string]int{}}}
	var state FoldState
	u = FoldEvent(u, userEvent("inv1", "hi"), &state)
	u = FoldEvent(u, modelEvent("inv1", textPart("reply")), &state)
	if u.Turn.Steps != 1 || u.Session.Steps != 1 {
		t.Fatalf("after inv1: turn=%+v session=%+v", u.Turn, u.Session)
	}
	// A new invocation resets turn-scoped counters but keeps the session's.
	u = FoldEvent(u, userEvent("inv2", "again"), &state)
	if u.Turn.Steps != 0 {
		t.Fatalf("turn steps not reset: %d", u.Turn.Steps)
	}
	if u.Session.Steps != 1 {
		t.Fatalf("session steps lost: %d", u.Session.Steps)
	}
	if u.Session.Turns != 2 || u.Turn.Turns != 1 {
		t.Fatalf("turns: session=%d turn=%d, want 2/1", u.Session.Turns, u.Turn.Turns)
	}
}

func TestAccountRebuildMatchesFold(t *testing.T) {
	events := []*session.Event{
		userEvent("inv1", "hi"),
		modelEvent("inv1", textPart("reply")),
		modelEvent("inv1", callPart("1", "fs_read")),
		modelEvent("inv1", &genai.Part{FunctionResponse: &genai.FunctionResponse{Name: "fs_read"}}),
		userEvent("inv2", "again"),
	}
	a := NewAccount()
	a.Rebuild(events)
	got := a.Snapshot()
	if got.Session.Turns != 2 || got.Session.Steps != 2 || got.Session.Calls != 1 {
		t.Fatalf("session usage = %+v", got.Session)
	}
	if got.Session.ToolCalls["fs_read"] != 1 {
		t.Fatalf("tool calls = %+v", got.Session.ToolCalls)
	}
	if got.Turn.Turns != 1 || got.Turn.Steps != 0 {
		t.Fatalf("turn usage = %+v", got.Turn)
	}
}

// Injected project context is veg's own bookkeeping, not model activity: it
// must not consume the model's step or per-tool call quotas, and it must not
// count as a turn. Anything tagged as injection contributes nothing.
func TestEventDeltaSkipsInjectedContext(t *testing.T) {
	call := modelEvent("inv", callPart("1", "fs_read"))
	call.CustomMetadata = map[string]any{InjectedContextKey: true}
	response := modelEvent("inv", &genai.Part{FunctionResponse: &genai.FunctionResponse{Name: "fs_read"}})
	response.CustomMetadata = map[string]any{InjectedContextKey: true}

	for name, event := range map[string]*session.Event{"call": call, "response": response} {
		delta := EventDelta(event)
		if delta.Steps != 0 || delta.Calls != 0 || len(delta.ToolCalls) != 0 {
			t.Fatalf("%s: injected event billed as model activity: %+v", name, delta)
		}
	}

	u := Usage{Session: ScopeUsage{ToolCalls: map[string]int{}}, Turn: ScopeUsage{ToolCalls: map[string]int{}}}
	var state FoldState
	u = FoldEvent(u, call, &state)
	u = FoldEvent(u, response, &state)
	if u.Session.Steps != 0 || u.Session.Calls != 0 || u.Turn.Steps != 0 || u.Turn.Calls != 0 {
		t.Fatalf("injection consumed quotas: session=%+v turn=%+v", u.Session, u.Turn)
	}

	// The tag round-trips through JSON: a decoder that hands back a string or
	// number must still be read as injected, or the tag is silently dropped and
	// veg's context reads are billed to the model.
	for name, value := range map[string]any{"string": "true", "number": float64(1), "int": 1} {
		other := modelEvent("inv", textPart("context"))
		other.CustomMetadata = map[string]any{InjectedContextKey: value}
		if !IsInjectedContextEvent(other) {
			t.Fatalf("%s form of the tag was not recognized", name)
		}
	}
}

func TestAccountSnapshotIsACopy(t *testing.T) {
	a := NewAccount()
	a.Observe(modelEvent("inv", &genai.Part{FunctionResponse: &genai.FunctionResponse{Name: "exec"}}))
	snap := a.Snapshot()
	snap.Session.ToolCalls["exec"] = 99
	if a.Snapshot().Session.ToolCalls["exec"] != 1 {
		t.Fatal("snapshot aliases account state")
	}
}

func TestAccountResetClearsUsage(t *testing.T) {
	a := NewAccount()
	a.Observe(modelEvent("inv", textPart("reply")))
	a.Reset()
	got := a.Snapshot()
	if got.Session.Steps != 0 || got.Session.Turns != 0 {
		t.Fatalf("usage after reset = %+v", got.Session)
	}
}

func TestHTTPTokenizerDrivesCountingThroughPolicy(t *testing.T) {
	// A provider-backed tokenizer is just a Truncator; the policy uses it.
	local, err := models.NewLocalTokenizer("", "o200k_base")
	if err != nil {
		t.Fatal(err)
	}
	p := compileLimits(t, config.Limits{Tools: config.ToolLimitConfig{Limits: config.UnitLimits{MaxOutputTokens: intp(3)}}})
	p.truncator = local
	if v := p.CheckToolResult(context.Background(), "exec", "one two three four five six"); v.Kind != Trim {
		t.Fatalf("verdict = %+v", v)
	}
}
