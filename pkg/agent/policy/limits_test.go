package policy

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"google.golang.org/adk/v2/model"
	"google.golang.org/genai"

	"github.com/verdverm/veg/pkg/agent/config"
	"github.com/verdverm/veg/pkg/agent/models"
)

func intp(v int) *int { return &v }

func localTokens(t *testing.T) Truncator {
	t.Helper()
	tokens, err := models.NewLocalTokenizer("", "o200k_base")
	if err != nil {
		t.Fatal(err)
	}
	return tokens
}

// compileLimits compiles a policy from limits only, with the built-in defaults
// merged underneath.
func compileLimits(t *testing.T, limits config.Limits) *Policy {
	t.Helper()
	p, err := Compile(config.ResolvePolicy(config.Policy{}, &config.Policy{Limits: limits}), localTokens(t))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func compilePolicy(t *testing.T, c config.Policy) *Policy {
	t.Helper()
	p, err := Compile(config.ResolvePolicy(config.Policy{}, &c), localTokens(t))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestBatchHierarchyAndUnlimited(t *testing.T) {
	p := compileLimits(t, config.Limits{
		Tools: config.ToolLimitConfig{Limits: config.UnitLimits{MaxBatchSize: intp(1)}},
	})
	if err := p.CheckBatch("fs_read", 2); err == nil {
		t.Fatal("tool batch limit should apply")
	}
	p = compileLimits(t, config.Limits{Tools: config.ToolLimitConfig{Limits: config.UnitLimits{MaxBatchSize: intp(-1)}}})
	if err := p.CheckBatch("fs_read", 10000); err != nil {
		t.Fatalf("-1 must disable limit: %v", err)
	}
}

func TestToolSelectorPrecedence(t *testing.T) {
	p := compileLimits(t, config.Limits{Tools: config.ToolLimitConfig{
		Limits: config.UnitLimits{MaxBatchSize: intp(100)},
		Rules: map[string]config.ToolLimitRule{
			"*":       {MaxBatchSize: intp(5)},
			"fs_read": {MaxBatchSize: intp(2)},
		},
	}})
	if got := p.BatchSize("fs_read", 10); got != 2 {
		t.Fatalf("exact selector limit = %d, want 2", got)
	}
	if got := p.BatchSize("exec", 10); got != 5 {
		t.Fatalf("wildcard selector limit = %d, want 5", got)
	}
}

func TestOutputPrefixAndMetadata(t *testing.T) {
	p := compileLimits(t, config.Limits{Tools: config.ToolLimitConfig{Limits: config.UnitLimits{MaxOutputTokens: intp(2)}}})
	got := p.LimitItemOutput(context.Background(), "exec", "one two three four five six seven eight nine ten eleven twelve thirteen fourteen fifteen sixteen")
	if got.Notice == "" || got.Content == "" || got.Original <= got.Kept {
		t.Fatalf("truncation result = %+v", got)
	}
	want := fmt.Sprintf("kept %d of %d tokens", got.Kept, got.Original)
	if !strings.Contains(got.Notice, want) {
		t.Fatalf("notice = %q, want %q", got.Notice, want)
	}
}

func TestPerToolGuidance(t *testing.T) {
	p := compilePolicy(t, config.Policy{
		Limits: config.Limits{Tools: config.ToolLimitConfig{Limits: config.UnitLimits{MaxOutputTokens: intp(2)}}},
		Guidance: config.Guidance{Tools: config.ToolGuidanceConfig{
			Guidance: config.UnitGuidance{MaxOutputTokens: "generic"},
			Rules:    map[string]config.ToolGuidanceRule{"exec": {MaxOutputTokens: "exec-specific"}},
		}},
	})
	got := p.LimitItemOutput(context.Background(), "exec", "one two three four five six seven eight")
	if !strings.Contains(got.Notice, "exec-specific") || strings.Contains(got.Notice, "generic") {
		t.Fatalf("notice = %q", got.Notice)
	}
}

func callPart(id, name string) *genai.Part {
	return &genai.Part{FunctionCall: &genai.FunctionCall{ID: id, Name: name}}
}

func TestParallelToolCallsStepLimit(t *testing.T) {
	p := compileLimits(t, config.Limits{Step: config.StepLimits{MaxToolCalls: intp(2)}})
	v := p.CheckParallelCalls(4)
	if v.Kind != Trim || v.Keep != 2 || v.Scope != "step" || v.Limit != "maxToolCalls" {
		t.Fatalf("verdict = %+v", v)
	}
	if allowed := p.CheckParallelCalls(2); allowed.Kind != Allow {
		t.Fatalf("at-limit verdict = %+v", allowed)
	}
}

func TestCheckSessionUsesSuppliedUsage(t *testing.T) {
	p := compileLimits(t, config.Limits{Session: config.SessionLimits{MaxTurns: intp(1)}})
	if v := p.CheckSession(Usage{Session: ScopeUsage{Turns: 1}}); v.Kind != Allow {
		t.Fatalf("first turn rejected: %+v", v)
	}
	v := p.CheckSession(Usage{Session: ScopeUsage{Turns: 2}})
	if v.Kind != Stop || v.Limit != "maxTurns" || v.Scope != "session" {
		t.Fatalf("verdict = %+v", v)
	}
}

func TestCheckSessionRejectsOverTokenBudget(t *testing.T) {
	p := compileLimits(t, config.Limits{Session: config.SessionLimits{MaxOutputTokens: intp(10)}})
	v := p.CheckSession(Usage{Session: ScopeUsage{OutputTokens: 11}})
	if v.Kind != Stop || v.Limit != "maxOutputTokens" {
		t.Fatalf("verdict = %+v", v)
	}
}

func TestCheckModelResponseCountsStepsAndTokens(t *testing.T) {
	p := compileLimits(t, config.Limits{Turn: config.TurnLimits{MaxSteps: intp(2)}})
	resp := &model.LLMResponse{Content: genai.NewContentFromText("next", genai.RoleModel)}
	if v := p.CheckModelResponse(resp, Usage{Turn: ScopeUsage{Steps: 1}}); v.Kind != Allow {
		t.Fatalf("within budget rejected: %+v", v)
	}
	v := p.CheckModelResponse(resp, Usage{Turn: ScopeUsage{Steps: 2}})
	if v.Kind != Stop || v.Scope != "turn" || v.Limit != "maxSteps" {
		t.Fatalf("verdict = %+v", v)
	}
}

func TestCheckModelResponseUsesProviderMetadata(t *testing.T) {
	p := compileLimits(t, config.Limits{Session: config.SessionLimits{MaxOutputTokens: intp(10)}})
	resp := &model.LLMResponse{
		Content:       genai.NewContentFromText("next", genai.RoleModel),
		UsageMetadata: &genai.GenerateContentResponseUsageMetadata{CandidatesTokenCount: 4, ThoughtsTokenCount: 3},
	}
	v := p.CheckModelResponse(resp, Usage{Session: ScopeUsage{OutputTokens: 4}})
	if v.Kind != Stop || v.Limit != "maxOutputTokens" {
		t.Fatalf("verdict = %+v", v)
	}
}

func TestResponseUsageOneStepPerRoundTrip(t *testing.T) {
	cases := map[string]*genai.Content{
		"text":   {Role: genai.RoleModel, Parts: []*genai.Part{{Text: "reply"}}},
		"thinking": {Role: genai.RoleModel, Parts: []*genai.Part{{Text: "hmm", Thought: true}}},
		"call":   {Role: genai.RoleModel, Parts: []*genai.Part{callPart("1", "fs_read")}},
		"mixed": {Role: genai.RoleModel, Parts: []*genai.Part{
			{Text: "reply"}, {Text: "think", Thought: true}, callPart("1", "fs_read"), callPart("2", "exec"),
		}},
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			resp := &model.LLMResponse{
				Content:       content,
				UsageMetadata: &genai.GenerateContentResponseUsageMetadata{CandidatesTokenCount: 4, ThoughtsTokenCount: 3},
			}
			delta := ResponseUsage(resp)
			if delta.Steps != 1 {
				t.Fatalf("steps = %d, want 1", delta.Steps)
			}
			if delta.OutputTokens != 7 {
				t.Fatalf("output tokens = %d, want 7", delta.OutputTokens)
			}
		})
	}
	// A response with no content parts is still a round trip.
	for name, resp := range map[string]*model.LLMResponse{
		"nil content":   {},
		"empty content": {Content: &genai.Content{Role: genai.RoleModel}},
	} {
		if delta := ResponseUsage(resp); delta.Steps != 1 {
			t.Fatalf("%s: steps = %d, want 1", name, delta.Steps)
		}
	}
	// Partial responses contribute nothing.
	if delta := ResponseUsage(&model.LLMResponse{Partial: true}); delta.Steps != 0 || delta.OutputTokens != 0 {
		t.Fatalf("partial response counted: %+v", delta)
	}
	// A model response carries function calls, never function responses, so it
	// must not report completed call pairs; pending calls are counted
	// separately by CheckModelResponse.
	resp := &model.LLMResponse{Content: &genai.Content{Role: genai.RoleModel, Parts: []*genai.Part{
		callPart("1", "fs_read"), callPart("2", "exec"),
	}}}
	if delta := ResponseUsage(resp); delta.Calls != 0 || len(delta.ToolCalls) != 0 {
		t.Fatalf("pending calls reported as completed: %+v", delta)
	}
}

func TestCheckModelResponseIgnoresPartials(t *testing.T) {
	p := compileLimits(t, config.Limits{Session: config.SessionLimits{MaxTurns: intp(0)}})
	if v := p.CheckModelResponse(&model.LLMResponse{Partial: true}, Usage{Session: ScopeUsage{Turns: 100}}); v.Kind != Allow {
		t.Fatalf("partial response rejected: %+v", v)
	}
}

func TestCheckToolCallCountsPairsBeforeRunning(t *testing.T) {
	p := compileLimits(t, config.Limits{Turn: config.TurnLimits{MaxToolCalls: intp(1)}})
	if v := p.CheckToolLimits("exec", 1, Usage{Turn: ScopeUsage{ToolCalls: map[string]int{}}}); v.Kind != Allow {
		t.Fatalf("first call rejected: %+v", v)
	}
	v := p.CheckToolLimits("exec", 1, Usage{Turn: ScopeUsage{Calls: 1, ToolCalls: map[string]int{"exec": 1}}})
	if v.Kind != Deny || v.Limit != "maxToolCalls" {
		t.Fatalf("verdict = %+v", v)
	}
}

func TestCheckToolCallTurnLimitCountsDifferentTools(t *testing.T) {
	p := compileLimits(t, config.Limits{Turn: config.TurnLimits{MaxToolCalls: intp(2)}})
	u := Usage{Turn: ScopeUsage{Calls: 2, ToolCalls: map[string]int{"fs_list": 1, "exec": 1}}}
	v := p.CheckToolLimits("fs_read", 1, u)
	if v.Kind != Deny || v.Scope != "turn" || v.Limit != "maxToolCalls" {
		t.Fatalf("third call of a different tool was not denied by the turn limit: %+v", v)
	}
	u.Turn.Calls = 1
	if v := p.CheckToolLimits("fs_read", 1, u); v.Kind != Allow {
		t.Fatalf("second call rejected: %+v", v)
	}
}

func TestCheckModelResponseSessionToolCallBudget(t *testing.T) {
	p := compileLimits(t, config.Limits{Session: config.SessionLimits{MaxToolCalls: intp(1)}})
	resp := &model.LLMResponse{Content: &genai.Content{Role: genai.RoleModel, Parts: []*genai.Part{
		callPart("1", "fs_read"),
		callPart("2", "fs_read"),
	}}}
	v := p.CheckModelResponse(resp, Usage{Session: ScopeUsage{Calls: 1, ToolCalls: map[string]int{}}})
	if v.Kind != Stop || v.Scope != "session" || v.Limit != "maxToolCalls" {
		t.Fatalf("session call budget not enforced on a response with pending calls: %+v", v)
	}
	// One pending call fits under the same cap.
	single := &model.LLMResponse{Content: &genai.Content{Role: genai.RoleModel, Parts: []*genai.Part{callPart("1", "fs_read")}}}
	if v := p.CheckModelResponse(single, Usage{Session: ScopeUsage{Calls: 0, ToolCalls: map[string]int{}}}); v.Kind != Allow {
		t.Fatalf("unexpected stop: %+v", v)
	}
}

func TestCheckToolCallPerToolCount(t *testing.T) {
	p := compileLimits(t, config.Limits{Tools: config.ToolLimitConfig{Rules: map[string]config.ToolLimitRule{"exec": {MaxToolCalls: intp(1)}}}})
	if v := p.CheckToolLimits("exec", 1, Usage{Turn: ScopeUsage{ToolCalls: map[string]int{}}}); v.Kind != Allow {
		t.Fatalf("unexpected: %+v", v)
	}
	if v := p.CheckToolLimits("exec", 1, Usage{Turn: ScopeUsage{ToolCalls: map[string]int{"exec": 1}}}); v.Kind != Deny {
		t.Fatalf("per-tool limit not enforced: %+v", v)
	}
	// A different tool is unaffected.
	if v := p.CheckToolLimits("fs_read", 1, Usage{Turn: ScopeUsage{ToolCalls: map[string]int{"fs_read": 5}}}); v.Kind != Allow {
		t.Fatalf("unrelated tool denied: %+v", v)
	}
}

func TestCheckToolResultReportsTrim(t *testing.T) {
	p := compileLimits(t, config.Limits{Tools: config.ToolLimitConfig{Limits: config.UnitLimits{MaxOutputTokens: intp(2)}}})
	v := p.CheckToolResult(context.Background(), "exec", "one two three four five six seven eight nine ten")
	if v.Kind != Trim || v.Scope != "tools" || v.KeepUnit != "tokens" || v.Keep == 0 {
		t.Fatalf("verdict = %+v", v)
	}
	if v.Remaining != 2-v.Keep {
		t.Fatalf("remaining = %d, keep = %d", v.Remaining, v.Keep)
	}
	if v := p.CheckToolResult(context.Background(), "exec", "one two"); v.Kind != Allow {
		t.Fatalf("short result limited: %+v", v)
	}
}

func TestCheckToolResultLineTrim(t *testing.T) {
	p := compilePolicy(t, config.Policy{
		Limits: config.Limits{Tools: config.ToolLimitConfig{Limits: config.UnitLimits{MaxOutputTokens: intp(500)}}},
		Trim:   config.Trim{Tools: &config.TrimSpec{Unit: "lines", First: 2}},
	})
	out := strings.Join([]string{"a", "b", "c", "d", "e"}, "\n")
	v := p.CheckToolResult(context.Background(), "exec", out)
	if v.Keep != 2 || v.KeepUnit != "lines" || v.Remaining != 3 || v.Offset != 2 {
		t.Fatalf("verdict = %+v", v)
	}
	if trimmed := p.TrimText(context.Background(), "tools", out, intp(500)); trimmed != "a\nb\n" {
		t.Fatalf("trimmed = %q", trimmed)
	}
}

func TestTrimInheritsUpwardToSession(t *testing.T) {
	p := compilePolicy(t, config.Policy{
		Limits: config.Limits{Tools: config.ToolLimitConfig{Limits: config.UnitLimits{MaxOutputTokens: intp(500)}}},
		Trim:   config.Trim{Session: &config.TrimSpec{Unit: "lines", First: 50}},
	})
	for _, scope := range []string{"session", "turn", "step", "tools"} {
		spec, ok := p.TrimSpec(scope)
		if !ok || spec.Unit != "lines" || spec.First != 50 {
			t.Fatalf("scope %s trim = %+v, ok=%v", scope, spec, ok)
		}
	}
}

func TestZeroOutputTokensRetainsNothing(t *testing.T) {
	p := compileLimits(t, config.Limits{Tools: config.ToolLimitConfig{Limits: config.UnitLimits{MaxOutputTokens: intp(0)}}})
	got := p.LimitItemOutput(context.Background(), "exec", "some output")
	if got.Content != "" || got.Kept != 0 || got.Notice == "" {
		t.Fatalf("zero-limit result = %+v", got)
	}
}

func TestNilTokenizerBypassesOutputLimits(t *testing.T) {
	p, err := Compile(config.ResolvePolicy(config.Policy{}, &config.Policy{Limits: config.Limits{
		Tools: config.ToolLimitConfig{Limits: config.UnitLimits{MaxOutputTokens: intp(0)}},
	}}), nil)
	if err != nil {
		t.Fatal(err)
	}
	got := p.LimitItemOutput(context.Background(), "exec", "unmodified")
	if got.Content != "unmodified" || got.Notice != "" {
		t.Fatalf("nil-tokenizer result = %+v", got)
	}
	if v := p.CheckToolResult(context.Background(), "exec", "hello"); v.Kind != Allow {
		t.Fatalf("nil-tokenizer verdict = %+v", v)
	}
}

func TestStepGuidance(t *testing.T) {
	p := compilePolicy(t, config.Policy{
		Limits:   config.Limits{Step: config.StepLimits{MaxOutputTokens: intp(1)}},
		Guidance: config.Guidance{Step: config.StepGuidance{MaxOutputTokens: "step-specific"}},
	})
	got := p.LimitItemOutput(context.Background(), "exec", "a b c")
	_ = got
	limit := p.LimitText(context.Background(), "one two three four")
	if !strings.Contains(limit.Notice, "step-specific") {
		t.Fatalf("step guidance = %q", limit.Notice)
	}
}

func TestChecksArePureAndIdempotent(t *testing.T) {
	p := compileLimits(t, config.Limits{Session: config.SessionLimits{MaxTurns: intp(1)}})
	u := Usage{Session: ScopeUsage{Turns: 5}}
	before := u.Session.Turns
	first := p.CheckSession(u)
	second := p.CheckSession(u)
	if first != second {
		t.Fatalf("verdict changed between calls: %+v vs %+v", first, second)
	}
	if u.Session.Turns != before {
		t.Fatal("usage was mutated by a check")
	}
}
