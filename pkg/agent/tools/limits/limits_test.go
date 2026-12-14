package limits

import (
	"strings"
	"testing"

	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/model"
	"google.golang.org/genai"

	"github.com/verdverm/veg/pkg/agent/config"
	"github.com/verdverm/veg/pkg/agent/models"
)

type testAgentContext struct {
	agent.ContextMock
	id string
}

func (c *testAgentContext) InvocationID() string { return c.id }
func (c *testAgentContext) EndInvocation()       {}

func testContext(id string) agent.Context {
	return &testAgentContext{id: id}
}

func testPolicy(t *testing.T, cfg config.Limits) *Policy {
	t.Helper()
	tokens, err := models.NewLocalTokenizer("", "o200k_base")
	if err != nil {
		t.Fatal(err)
	}
	p, err := Compile(config.ResolveLimits(config.Limits{}, &cfg), tokens)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestBatchAndExplicitZero(t *testing.T) {
	max := 2
	p := testPolicy(t, config.Limits{Tools: config.ToolLimitConfig{Limits: config.UnitLimits{MaxBatchSize: &max}}})
	if err := p.CheckBatch(testContext("a"), "fs_read", 3); err == nil {
		t.Fatal("batch above limit should fail")
	}
	zero := 0
	p = testPolicy(t, config.Limits{Tools: config.ToolLimitConfig{Limits: config.UnitLimits{MaxBatchSize: &zero}}})
	if err := p.CheckBatch(testContext("b"), "fs_read", 10000); err != nil {
		t.Fatalf("zero must disable limit: %v", err)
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
	if got := p.BatchSize(testContext("p"), "fs_read"); got != 2 {
		t.Fatalf("exact selector limit = %d, want 2", got)
	}
}

func TestOutputPrefixAndMetadata(t *testing.T) {
	max := 2
	p := testPolicy(t, config.Limits{Guidance: "custom guidance", Tools: config.ToolLimitConfig{Limits: config.UnitLimits{MaxOutputTokens: &max}}})
	got := p.LimitItemOutput(testContext("output"), "exec", "one two three four five six seven eight nine ten eleven twelve thirteen fourteen fifteen sixteen")
	if got.Notice == "" || got.Content == "" || got.Original <= got.Kept {
		t.Fatalf("truncation result = %+v", got)
	}
	if !strings.Contains(got.Notice, "custom guidance") || !strings.Contains(got.Notice, "maxOutputTokens") {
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
	p.BeginInvocation(ctx)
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

func TestPerInvocationPolicyIsolation(t *testing.T) {
	one, two := 1, 2
	p1 := testPolicy(t, config.Limits{Tools: config.ToolLimitConfig{Limits: config.UnitLimits{MaxBatchSize: &one}}})
	p2 := testPolicy(t, config.Limits{Tools: config.ToolLimitConfig{Limits: config.UnitLimits{MaxBatchSize: &two}}})
	c1, c2 := testContext("policy-1"), testContext("policy-2")
	p1.BeginInvocation(c1)
	p2.BeginInvocation(c2)
	if PolicyFor(c1).BatchSize(c1, "exec") != 1 || PolicyFor(c2).BatchSize(c2, "exec") != 2 {
		t.Fatal("invocation policies overwrote one another")
	}
}
