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
		Tools: config.ToolLimitConfig{Limits: config.LimitSet{MaxBatchSize: intp(1)}},
	})
	if v := p.CheckBatch("fs_read", 2, Usage{}); v.Allowed() {
		t.Fatal("tool batch limit should apply")
	}
	p = compileLimits(t, config.Limits{Tools: config.ToolLimitConfig{Limits: config.LimitSet{MaxBatchSize: intp(-1)}}})
	if v := p.CheckBatch("fs_read", 10000, Usage{}); !v.Allowed() {
		t.Fatalf("-1 must disable limit: %+v", v)
	}
}

func TestToolSelectorPrecedence(t *testing.T) {
	p := compileLimits(t, config.Limits{Tools: config.ToolLimitConfig{
		Limits: config.LimitSet{MaxBatchSize: intp(100)},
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
	p := compileLimits(t, config.Limits{Tools: config.ToolLimitConfig{Limits: config.LimitSet{MaxOutputTokens: intp(2)}}})
	got := p.CheckToolResult(context.Background(), "exec", "one two three four five six seven eight nine ten eleven twelve thirteen fourteen fifteen sixteen")
	if got.Notice == "" || got.Text == "" || got.Remaining <= got.Keep {
		t.Fatalf("truncation result = %+v", got)
	}
	want := fmt.Sprintf("kept %d of %d tokens", got.Keep, got.Keep+got.Remaining)
	if !strings.Contains(got.Notice, want) {
		t.Fatalf("notice = %q, want %q", got.Notice, want)
	}
}

func TestPerToolGuidance(t *testing.T) {
	p := compilePolicy(t, config.Policy{
		Limits: config.Limits{Tools: config.ToolLimitConfig{Limits: config.LimitSet{MaxOutputTokens: intp(2)}}},
		Guidance: config.Guidance{Tools: config.ToolGuidanceConfig{
			Guidance: config.GuidanceSet{MaxOutputTokens: "generic"},
			Rules:    map[string]config.ToolGuidanceRule{"exec": {MaxOutputTokens: "exec-specific"}},
		}},
	})
	got := p.CheckToolResult(context.Background(), "exec", "one two three four five six seven eight")
	if !strings.Contains(got.Notice, "exec-specific") || strings.Contains(got.Notice, "generic") {
		t.Fatalf("notice = %q", got.Notice)
	}
}

func callPart(id, name string) *genai.Part {
	return &genai.Part{FunctionCall: &genai.FunctionCall{ID: id, Name: name}}
}

func TestParallelToolCallsStepLimit(t *testing.T) {
	p := compileLimits(t, config.Limits{Step: config.StepLimits{MaxToolCalls: intp(2)}})
	v := parallelVerdict(p, 4)
	if v.Kind != Trim || v.Keep != 2 || v.Scope != "step" || v.Limit != "maxToolCalls" {
		t.Fatalf("verdict = %+v", v)
	}
	if allowed := parallelVerdict(p, 2); allowed.Kind != Allow {
		t.Fatalf("at-limit verdict = %+v", allowed)
	}
}

// parallelVerdict runs the response check on a bare response that requests
// exactly n calls, the step-scope row of CheckModelResponse.
func parallelVerdict(p *Policy, n int) Verdict {
	parts := make([]*genai.Part, 0, n)
	for i := 0; i < n; i++ {
		parts = append(parts, callPart(fmt.Sprintf("%d", i), "fs_read"))
	}
	return p.CheckModelResponse(&model.LLMResponse{Content: &genai.Content{Role: genai.RoleModel, Parts: parts}}, Usage{})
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
	// The paging guidance only makes sense for limits the model can answer by
	// changing what it requests. A spent turn budget cannot be paged around.
	if strings.Contains(v.Notice, "startLine") {
		t.Fatalf("maxTurns notice carries paging guidance: %q", v.Notice)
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
		"text":     {Role: genai.RoleModel, Parts: []*genai.Part{{Text: "reply"}}},
		"thinking": {Role: genai.RoleModel, Parts: []*genai.Part{{Text: "hmm", Thought: true}}},
		"call":     {Role: genai.RoleModel, Parts: []*genai.Part{callPart("1", "fs_read")}},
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

// Per-tool and per-turn call caps count completed call/response pairs, so a
// single model response requesting N parallel calls of one tool can overshoot
// the cap by up to N-1. This is a deliberate decision, not an accident: the
// step scope (step.maxToolCalls) bounds how many calls one response may
// request, and that is what stops a parallel burst.
func TestParallelCallsOvershootPerToolCapByDesign(t *testing.T) {
	p := compileLimits(t, config.Limits{
		Step:  config.StepLimits{MaxToolCalls: intp(10)},
		Tools: config.ToolLimitConfig{Rules: map[string]config.ToolLimitRule{"fs_read": {MaxToolCalls: intp(1)}}},
	})
	u := Usage{Turn: ScopeUsage{ToolCalls: map[string]int{}}}
	// The first call passes the per-tool cap.
	if v := p.CheckToolLimits("fs_read", 1, u); v.Kind != Allow {
		t.Fatalf("first call rejected: %+v", v)
	}
	// A second parallel call sees the same snapshot: the cap only moves when
	// the function response arrives.
	if v := p.CheckToolLimits("fs_read", 1, u); v.Kind != Allow {
		t.Fatalf("parallel call rejected against a stale snapshot: %+v", v)
	}
	// Once the pair is counted, the cap applies.
	u.Turn.ToolCalls["fs_read"] = 1
	if v := p.CheckToolLimits("fs_read", 1, u); v.Kind != Deny {
		t.Fatalf("cap not enforced after the pair completed: %+v", v)
	}
}

func TestCheckToolResultReportsTrim(t *testing.T) {
	p := compileLimits(t, config.Limits{Tools: config.ToolLimitConfig{Limits: config.LimitSet{MaxOutputTokens: intp(2)}}})
	v := p.CheckToolResult(context.Background(), "exec", "one two three four five six seven eight nine ten")
	if v.Kind != Trim || v.Scope != "tools" || v.Keep == 0 {
		t.Fatalf("verdict = %+v", v)
	}
	if v.Remaining != 10-2 {
		t.Fatalf("remaining = %d, want 8 discarded", v.Remaining)
	}
	if v := p.CheckToolResult(context.Background(), "exec", "one two"); v.Kind != Allow {
		t.Fatalf("short result limited: %+v", v)
	}
}

func TestCheckToolResultTrimSpecApplies(t *testing.T) {
	// Trim is token-only: the spec caps the kept prefix in tokens.
	p := compilePolicy(t, config.Policy{
		Limits: config.Limits{Tools: config.ToolLimitConfig{Limits: config.LimitSet{MaxOutputTokens: intp(500)}}},
		Trim:   config.Trim{Tools: &config.TrimSpec{First: 2}},
	})
	out := "one two three four five six seven eight nine ten"
	v := p.CheckToolResult(context.Background(), "exec", out)
	if v.Kind != Trim || v.Keep == 0 || v.Offset != v.Keep {
		t.Fatalf("verdict = %+v, want a token trim from the spec", v)
	}
	if v.Remaining <= 0 {
		t.Fatalf("remaining = %d, want the discarded token count", v.Remaining)
	}
}

// Remaining means one thing everywhere: how many tokens of the result were
// dropped beyond the kept prefix. Keep is the retained prefix and Offset is
// where the next page starts, in tokens.
func TestCheckToolResultRemainingIsDiscardedTokens(t *testing.T) {
	tokens := compileLimits(t, config.Limits{Tools: config.ToolLimitConfig{Limits: config.LimitSet{MaxOutputTokens: intp(2)}}})
	tv := tokens.CheckToolResult(context.Background(), "exec", "one two three four five six seven eight nine ten")
	if tv.Keep == 0 {
		t.Fatalf("token verdict = %+v", tv)
	}
	// The token branch reports discarded units too, not budget left under the
	// cap: the original size is measured by the same truncator.
	_, kept, original, err := localTokens(t).Truncate(context.Background(), "one two three four five six seven eight nine ten", 2)
	if err != nil {
		t.Fatal(err)
	}
	if tv.Remaining != original-kept {
		t.Fatalf("tokens remaining = %d, want %d discarded (kept %d of %d)", tv.Remaining, original-kept, kept, original)
	}
}

// When a trim spec and a token cap are both armed, the more aggressive keep
// wins: both are tokens, so the smaller prefix satisfies both caps.
func TestCheckToolResultTrimSpecAndCapTakeSmallerKeep(t *testing.T) {
	p := compilePolicy(t, config.Policy{
		Limits: config.Limits{Tools: config.ToolLimitConfig{Limits: config.LimitSet{MaxOutputTokens: intp(2)}}},
		Trim:   config.Trim{Tools: &config.TrimSpec{First: 50}},
	})
	out := strings.Join(strings.Split(strings.Repeat("word ", 60), " "), "\n")
	v := p.CheckToolResult(context.Background(), "exec", out)
	if v.Keep > 2 {
		t.Fatalf("keep = %d, want the smaller keep to win: %+v", v.Keep, v)
	}
}

func TestCheckParallelCallsAllowHasNoNegativeRemaining(t *testing.T) {
	p := compileLimits(t, config.Limits{Step: config.StepLimits{MaxToolCalls: intp(-1)}})
	if v := parallelVerdict(p, 3); v.Remaining != -1 {
		t.Fatalf("unlimited remaining = %d, want the -1 sentinel", v.Remaining)
	}
}

func TestTrimInheritsUpwardToSession(t *testing.T) {
	p := compilePolicy(t, config.Policy{
		Limits: config.Limits{Tools: config.ToolLimitConfig{Limits: config.LimitSet{MaxOutputTokens: intp(500)}}},
		Trim:   config.Trim{Session: &config.TrimSpec{First: 50}},
	})
	for _, scope := range []string{"session", "turn", "step", "tools"} {
		spec, ok := p.TrimSpec(scope)
		if !ok || spec.First != 50 {
			t.Fatalf("scope %s trim = %+v, ok=%v", scope, spec, ok)
		}
	}
}

func TestZeroOutputTokensRetainsNothing(t *testing.T) {
	p := compileLimits(t, config.Limits{Tools: config.ToolLimitConfig{Limits: config.LimitSet{MaxOutputTokens: intp(0)}}})
	got := p.CheckToolResult(context.Background(), "exec", "some output")
	if got.Text != "" || got.Keep != 0 || got.Notice == "" {
		t.Fatalf("zero-limit result = %+v", got)
	}
}

func TestNilTokenizerBypassesOutputLimits(t *testing.T) {
	p, err := Compile(config.ResolvePolicy(config.Policy{}, &config.Policy{Limits: config.Limits{
		Tools: config.ToolLimitConfig{Limits: config.LimitSet{MaxOutputTokens: intp(0)}},
	}}), nil)
	if err != nil {
		t.Fatal(err)
	}
	got := p.CheckToolResult(context.Background(), "exec", "unmodified")
	if got.Text != "" || got.Notice != "" {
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
	got := p.CheckToolResult(context.Background(), "exec", "a b c")
	_ = got
	limit := p.OutputTokens(context.Background(), "step", "", "one two three four")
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

// Every limit verdict names the observed value and the configured cap so the
// model can tell what went over and by how much.
func TestLimitVerdictsCarryObservedAndMax(t *testing.T) {
	cases := []struct {
		name   string
		limits config.Limits
		usage  Usage
		want   []string
	}{
		{
			name:   "session steps admission",
			limits: config.Limits{Session: config.SessionLimits{MaxSteps: intp(2)}},
			usage:  Usage{Session: ScopeUsage{Steps: 3}},
			want:   []string{"3 steps", "max is 2", "invocation admission"},
		},
		{
			name:   "session output tokens",
			limits: config.Limits{Session: config.SessionLimits{MaxOutputTokens: intp(10)}},
			usage:  Usage{Session: ScopeUsage{OutputTokens: 12}},
			want:   []string{"12 output tokens", "max is 10"},
		},
		{
			name:   "turn output tokens",
			limits: config.Limits{Turn: config.TurnLimits{MaxOutputTokens: intp(10)}},
			usage:  Usage{Turn: ScopeUsage{OutputTokens: 5}},
			want:   []string{"turn output would reach 11 tokens", "max is 10", "step added 6"},
		},
		{
			name:   "per-tool call limit",
			limits: config.Limits{Tools: config.ToolLimitConfig{Rules: map[string]config.ToolLimitRule{"exec": {MaxToolCalls: intp(2)}}}},
			usage:  Usage{Turn: ScopeUsage{ToolCalls: map[string]int{"exec": 2}}},
			want:   []string{"exec call 3", "2 per-tool limit", "2 completed"},
		},
		{
			name:   "per-turn call limit",
			limits: config.Limits{Turn: config.TurnLimits{MaxToolCalls: intp(1)}},
			usage:  Usage{Turn: ScopeUsage{Calls: 1, ToolCalls: map[string]int{"exec": 1}}},
			want:   []string{"exec call/response pair 2", "1 per-turn limit", "1 completed pairs"},
		},
		{
			name:   "session tool call budget",
			limits: config.Limits{Session: config.SessionLimits{MaxToolCalls: intp(1)}},
			usage:  Usage{Session: ScopeUsage{Calls: 1, ToolCalls: map[string]int{}}},
			want:   []string{"1 completed tool call/response pairs", "2 pending", "max is 1"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := compileLimits(t, tc.limits)
			var v Verdict
			switch tc.name {
			case "session steps admission", "session output tokens":
				v = p.CheckSession(tc.usage)
			case "turn output tokens", "session tool call budget":
				resp := &model.LLMResponse{
					Content:       genai.NewContentFromText("next", genai.RoleModel),
					UsageMetadata: &genai.GenerateContentResponseUsageMetadata{CandidatesTokenCount: 6},
				}
				if tc.name == "session tool call budget" {
					resp.Content = &genai.Content{Role: genai.RoleModel, Parts: []*genai.Part{
						callPart("1", "fs_read"), callPart("2", "exec"),
					}}
				}
				v = p.CheckModelResponse(resp, tc.usage)
			default:
				v = p.CheckToolLimits("exec", 1, tc.usage)
			}
			if v.Kind != Stop && v.Kind != Deny {
				t.Fatalf("verdict = %+v", v)
			}
			for _, want := range tc.want {
				if !strings.Contains(v.Detail, want) {
					t.Errorf("detail %q missing %q", v.Detail, want)
				}
				if !strings.Contains(v.Notice, want) {
					t.Errorf("notice %q missing %q", v.Notice, want)
				}
			}
		})
	}
}

// A trim verdict names which cap applied and its configured value.
func TestToolResultTrimNamesTheCap(t *testing.T) {
	p := compileLimits(t, config.Limits{Tools: config.ToolLimitConfig{Limits: config.LimitSet{MaxOutputTokens: intp(2)}}})
	v := p.CheckToolResult(context.Background(), "exec", "one two three four five six seven eight nine ten")
	if v.Kind != Trim || !strings.Contains(v.Detail, "maxOutputTokens=2") {
		t.Fatalf("trim detail does not name the cap: %+v", v)
	}
	if !strings.Contains(v.Detail, "tokens remaining") {
		t.Fatalf("trim detail lost the remaining count: %+v", v)
	}
}

func TestToolResultTrimNamesTheTrimSpec(t *testing.T) {
	p := compilePolicy(t, config.Policy{
		Limits: config.Limits{Tools: config.ToolLimitConfig{Limits: config.LimitSet{MaxOutputTokens: intp(500)}}},
		Trim:   config.Trim{Tools: &config.TrimSpec{First: 2}},
	})
	v := p.CheckToolResult(context.Background(), "exec", "one two three four five six seven eight nine ten")
	if v.Kind != Trim || !strings.Contains(v.Detail, "trim.first=2") {
		t.Fatalf("trim detail does not name the trim spec: %+v", v)
	}
}
