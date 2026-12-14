package limits

import (
	"fmt"
	"iter"
	"strings"
	"testing"
	"time"

	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/model"
	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"

	"github.com/verdverm/veg/pkg/agent/config"
	"github.com/verdverm/veg/pkg/agent/models"
)

type testEvents []*session.Event

func (e testEvents) All() iter.Seq[*session.Event] {
	return func(yield func(*session.Event) bool) {
		for _, event := range e {
			if !yield(event) {
				return
			}
		}
	}
}
func (e testEvents) Len() int                { return len(e) }
func (e testEvents) At(i int) *session.Event { return e[i] }

type testSession struct{ events testEvents }

func (s *testSession) ID() string                { return "session" }
func (s *testSession) AppName() string           { return "app" }
func (s *testSession) UserID() string            { return "user" }
func (s *testSession) State() session.State      { return nil }
func (s *testSession) Events() session.Events    { return s.events }
func (s *testSession) LastUpdateTime() time.Time { return time.Time{} }

type testAgentContext struct {
	agent.ContextMock
	id      string
	session *testSession
}

func (c *testAgentContext) InvocationID() string { return c.id }
func (c *testAgentContext) Session() session.Session {
	if c.session == nil {
		return nil
	}
	return c.session
}

func testContext(id string) *testAgentContext { return &testAgentContext{id: id} }

func testPolicy(t *testing.T, cfg config.Limits) *Policy {
	t.Helper()
	tokens, err := models.NewLocalTokenizer("", "o200k_base")
	if err != nil {
		t.Fatal(err)
	}
	p, err := Compile(config.ResolveLimits(config.Limits{}, &cfg), config.Guidance{}, tokens)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestBatchHierarchyAndUnlimited(t *testing.T) {
	one, two, unlimited := 1, 2, -1
	p := testPolicy(t, config.Limits{
		Session: config.SessionLimitConfig{Event: config.UnitLimits{MaxBatchSize: &two}},
		Tools:   config.ToolLimitConfig{Limits: config.UnitLimits{MaxBatchSize: &one}},
	})
	if err := p.CheckBatch("fs_read", 2); err == nil {
		t.Fatal("most specific batch limit should apply")
	}
	p = testPolicy(t, config.Limits{Tools: config.ToolLimitConfig{Limits: config.UnitLimits{MaxBatchSize: &unlimited}}})
	if err := p.CheckBatch("fs_read", 10000); err != nil {
		t.Fatalf("-1 must disable limit: %v", err)
	}
}

func TestToolSelectorPrecedence(t *testing.T) {
	max, group, exact := 100, 5, 2
	p := testPolicy(t, config.Limits{Tools: config.ToolLimitConfig{
		Limits: config.UnitLimits{MaxBatchSize: &max},
		Rules: map[string]config.ToolLimitRule{
			"*":       {Limits: config.UnitLimits{MaxBatchSize: &group}},
			"fs_read": {Limits: config.UnitLimits{MaxBatchSize: &exact}},
		},
	}})
	if got := p.BatchSize("fs_read", 10); got != 2 {
		t.Fatalf("exact selector limit = %d, want 2", got)
	}
}

func TestOutputPrefixAndMetadata(t *testing.T) {
	max := 2
	p := testPolicy(t, config.Limits{Tools: config.ToolLimitConfig{Limits: config.UnitLimits{MaxOutputTokens: &max}}})
	got := p.LimitItemOutput(testContext("output"), "exec", "one two three four five six seven eight nine ten eleven twelve thirteen fourteen fifteen sixteen")
	if got.Notice == "" || got.Content == "" || got.Original <= got.Kept {
		t.Fatalf("truncation result = %+v", got)
	}
	want := fmt.Sprintf("kept %d of %d tokens", got.Kept, got.Original)
	if !strings.Contains(got.Notice, want) {
		t.Fatalf("notice = %q, want %q", got.Notice, want)
	}
}

func TestPerToolGuidance(t *testing.T) {
	max := 2
	p, err := Compile(config.Limits{Tools: config.ToolLimitConfig{Limits: config.UnitLimits{MaxOutputTokens: &max}}}, config.Guidance{Tools: config.ToolGuidanceConfig{
		Guidance: config.UnitGuidance{MaxOutputTokens: "generic"},
		Rules:    map[string]config.ToolGuidanceRule{"exec": {Guidance: config.UnitGuidance{MaxOutputTokens: "exec-specific"}}},
	}}, Tokenizer())
	if err != nil {
		t.Fatal(err)
	}
	got := p.LimitItemOutput(testContext("guidance"), "exec", "one two three four five six seven eight")
	if !strings.Contains(got.Notice, "exec-specific") || strings.Contains(got.Notice, "generic") {
		t.Fatalf("notice = %q", got.Notice)
	}
}

func TestToolCallBudgetBeforeSideEffects(t *testing.T) {
	max := 1
	p := testPolicy(t, config.Limits{Tools: config.ToolLimitConfig{Limits: config.UnitLimits{MaxToolCalls: &max}}})
	ctx := testContext("calls")
	if got := p.GuardToolCall(ctx, "exec"); got != nil {
		t.Fatalf("first call rejected: %v", got)
	}
	if got := p.GuardToolCall(ctx, "exec"); got == nil {
		t.Fatal("second call should be rejected before execution")
	}
}

func callPart(id string) *genai.Part {
	return &genai.Part{FunctionCall: &genai.FunctionCall{ID: id, Name: "fs_read"}}
}

func TestEventToolCalls(t *testing.T) {
	max := 2
	p := testPolicy(t, config.Limits{Session: config.SessionLimitConfig{Event: config.UnitLimits{MaxToolCalls: &max}}})
	ctx := testContext("event")
	resp := &model.LLMResponse{Content: &genai.Content{Role: genai.RoleModel, Parts: []*genai.Part{
		{Text: "thinking"}, callPart("1"), callPart("2"), callPart("3"), callPart("4"),
	}}}
	limited := p.GuardModelResponse(ctx, resp)
	if limited == nil {
		t.Fatal("want replacement")
	}
	calls := 0
	for _, part := range limited.Content.Parts {
		if part.FunctionCall != nil {
			calls++
		}
	}
	if calls != 2 || len(resp.Content.Parts) != 5 {
		t.Fatalf("calls = %d, original parts = %d", calls, len(resp.Content.Parts))
	}
	if p.GuardModelResponse(ctx, &model.LLMResponse{Partial: true}) != nil {
		t.Fatal("partial responses pass through")
	}
}

func TestOversizedFunctionCallIsDropped(t *testing.T) {
	max := 2
	p := testPolicy(t, config.Limits{Session: config.SessionLimitConfig{Event: config.UnitLimits{MaxOutputTokens: &max}}})
	resp := &model.LLMResponse{Content: &genai.Content{Parts: []*genai.Part{{
		FunctionCall: &genai.FunctionCall{Name: "fs_write", Args: map[string]any{"content": "a very large value that must never be truncated and executed"}},
	}}}}
	limited := p.GuardModelResponse(testContext("oversized-call"), resp)
	for _, part := range limited.Content.Parts {
		if part.FunctionCall != nil {
			t.Fatalf("over-limit call survived: %#v", part.FunctionCall)
		}
	}
}

func TestSessionLimitsWithoutOutputTokenLimit(t *testing.T) {
	max := 1
	p := testPolicy(t, config.Limits{Session: config.SessionLimitConfig{Limits: config.SessionLimits{MaxTurns: &max}}})
	ctx := testContext("next")
	ctx.session = &testSession{events: testEvents{{
		InvocationID: "previous", Author: "user",
		LLMResponse: model.LLMResponse{Content: genai.NewContentFromText("hello", genai.RoleUser)},
	}}}
	if err := p.CheckSession(ctx); err == nil {
		t.Fatal("maxTurns was not enforced without maxOutputTokens")
	}
}

func TestSessionUsageUsesModelTokenMetadata(t *testing.T) {
	max := 10
	p := testPolicy(t, config.Limits{Session: config.SessionLimitConfig{Limits: config.SessionLimits{MaxOutputTokens: &max}}})
	ctx := testContext("tokens")
	ctx.session = &testSession{events: testEvents{{
		InvocationID: "tokens",
		LLMResponse:  model.LLMResponse{UsageMetadata: &genai.GenerateContentResponseUsageMetadata{CandidatesTokenCount: 8, ThoughtsTokenCount: 3}},
	}}}
	if got := p.sessionUsage(ctx).session.outputTokens; got != 11 {
		t.Fatalf("output tokens = %d, want exact metadata total 11", got)
	}
	resp := &model.LLMResponse{Content: genai.NewContentFromText("next", genai.RoleModel), UsageMetadata: &genai.GenerateContentResponseUsageMetadata{CandidatesTokenCount: 1}}
	if limited := p.GuardModelResponse(ctx, resp); limited == nil || !limited.TurnComplete {
		t.Fatal("provider-reported output token budget was not enforced")
	}
}

func TestTurnToolCallsIncludeCurrentEvent(t *testing.T) {
	max := 1
	p := testPolicy(t, config.Limits{Session: config.SessionLimitConfig{Turn: config.TurnLimits{UnitLimits: config.UnitLimits{MaxToolCalls: &max}}}})
	ctx := testContext("turn-calls")
	ctx.session = &testSession{events: testEvents{{
		InvocationID: "turn-calls",
		LLMResponse:  model.LLMResponse{Content: &genai.Content{Parts: []*genai.Part{{FunctionResponse: &genai.FunctionResponse{}}}}},
	}}}
	resp := &model.LLMResponse{Content: &genai.Content{Parts: []*genai.Part{callPart("2")}}}
	limited := p.GuardModelResponse(ctx, resp)
	for _, part := range limited.Content.Parts {
		if part.FunctionCall != nil {
			t.Fatal("second call in turn was not dropped")
		}
	}
}

func TestAggregateTurnOutputLimit(t *testing.T) {
	max := 12
	p := testPolicy(t, config.Limits{Session: config.SessionLimitConfig{Turn: config.TurnLimits{UnitLimits: config.UnitLimits{MaxOutputTokens: &max}}}})
	ctx := testContext("aggregate-output")
	if got := p.GuardToolResult(ctx, "exec", map[string]any{"content": "one two three four"}); got != nil {
		t.Fatalf("first result unexpectedly limited: %#v", got)
	}
	got := p.GuardToolResult(ctx, "exec", map[string]any{"content": "five six seven eight nine ten eleven twelve"})
	if got == nil || got["truncated"] != true || got["note"] == "" {
		t.Fatalf("aggregate result was not limited: %#v", got)
	}
}

func TestNilTokenizerBypassesOutputLimits(t *testing.T) {
	zero := 0
	p, err := Compile(config.Limits{Tools: config.ToolLimitConfig{Limits: config.UnitLimits{MaxOutputTokens: &zero}}}, config.Guidance{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := p.LimitItemOutput(testContext("nil-tokenizer"), "exec", "unmodified")
	if got.Content != "unmodified" || got.Notice != "" {
		t.Fatalf("nil-tokenizer result = %+v", got)
	}
}

func TestEventToolResultGuidance(t *testing.T) {
	max := 1
	p, err := Compile(config.Limits{Session: config.SessionLimitConfig{Event: config.UnitLimits{MaxOutputTokens: &max}}}, config.Guidance{
		Session: config.SessionGuidanceConfig{Event: config.UnitGuidance{MaxOutputTokens: "event-specific"}},
		Tools:   config.ToolGuidanceConfig{Guidance: config.UnitGuidance{MaxOutputTokens: "tool-specific"}},
	}, Tokenizer())
	if err != nil {
		t.Fatal(err)
	}
	got := p.GuardToolResult(testContext("event-guidance"), "exec", map[string]any{"content": "one two three four"})
	note, _ := got["note"].(string)
	if !strings.Contains(note, "event-specific") || strings.Contains(note, "tool-specific") {
		t.Fatalf("event guidance = %q", note)
	}
}

func TestZeroOutputTokensRetainsNothing(t *testing.T) {
	zero := 0
	p := testPolicy(t, config.Limits{Tools: config.ToolLimitConfig{Limits: config.UnitLimits{MaxOutputTokens: &zero}}})
	got := p.LimitItemOutput(testContext("zero"), "exec", "some output")
	if got.Content != "" || got.Kept != 0 || got.Notice == "" {
		t.Fatalf("zero-limit result = %+v", got)
	}
}

func TestLimitResponseCompletesTurn(t *testing.T) {
	if got := limitResponse("stop"); !got.TurnComplete {
		t.Fatal("limit response must complete the ADK turn without relying on unsupported EndInvocation callbacks")
	}
}

func TestStepCountsIgnoreUserPartsAndPairToolEvents(t *testing.T) {
	p := testPolicy(t, config.Limits{})
	ctx := testContext("steps")
	ctx.session = &testSession{events: testEvents{
		{InvocationID: "steps", Author: "user", LLMResponse: model.LLMResponse{Content: &genai.Content{Role: genai.RoleUser, Parts: []*genai.Part{{Text: "one"}, {Text: "two"}}}}},
		{InvocationID: "steps", LLMResponse: model.LLMResponse{Content: &genai.Content{Parts: []*genai.Part{callPart("1")}}}},
		{InvocationID: "steps", LLMResponse: model.LLMResponse{Content: &genai.Content{Parts: []*genai.Part{{FunctionResponse: &genai.FunctionResponse{}}}}}},
	}}
	if got := p.sessionUsage(ctx).session.steps; got != 1 {
		t.Fatalf("steps = %d, want one call/response pair", got)
	}
}
