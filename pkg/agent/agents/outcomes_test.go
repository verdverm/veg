package agents

import (
	"strings"
	"testing"

	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/agent/llmagent"
	"google.golang.org/adk/v2/model"
	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"

	"github.com/verdverm/veg/pkg/agent/config"
	"github.com/verdverm/veg/pkg/agent/policy"
)

// trimPolicy builds a policy whose tools output cap is small enough to trim a
// realistic tool result.
func trimPolicy(t *testing.T, maxTokens int) *policy.Policy {
	t.Helper()
	pol, err := policy.Compile(config.ResolvePolicy(config.Policy{}, &config.Policy{Limits: config.Limits{
		Tools: config.ToolLimitConfig{Limits: config.UnitLimits{MaxOutputTokens: &maxTokens}},
	}}), policy.Tokenizer())
	if err != nil {
		t.Fatal(err)
	}
	return pol
}

func TestAfterToolCallbackTrimsOversizedResult(t *testing.T) {
	pol := trimPolicy(t, 2)
	c := &llmagent.Config{}
	addCallbacks(&config.Config{}, config.Agent{}, nil, nil, pol, c)
	content := strings.Repeat("word ", 80)
	result := map[string]any{"results": []any{map[string]any{"index": 0, "status": "ok", "content": content}}}
	args := map[string]any{"requests": []any{map[string]any{"path": "a"}}}
	after, err := c.AfterToolCallbacks[0](&contextTestAgentContext{ContextMock: &agent.ContextMock{}}, namedTool("fs_read"), args, result, nil)
	if err != nil {
		t.Fatal(err)
	}
	if after == nil {
		t.Fatal("oversized result was not trimmed")
	}
	if after["truncated"] != true || after["note"] == "" {
		t.Fatalf("trim metadata = %#v", after)
	}
	// The original result map must not be mutated.
	if result["truncated"] == true {
		t.Fatal("caller result was mutated")
	}
	if before, _ := result["results"].([]any); len(before) != 1 {
		t.Fatalf("caller results changed: %#v", result)
	}
}

func TestAfterToolCallbackLeavesSmallResultAlone(t *testing.T) {
	pol := trimPolicy(t, 500)
	c := &llmagent.Config{}
	addCallbacks(&config.Config{}, config.Agent{}, nil, nil, pol, c)
	result := map[string]any{"results": []any{map[string]any{"index": 0, "status": "ok", "content": "short"}}}
	args := map[string]any{"requests": []any{map[string]any{"path": "a"}}}
	after, err := c.AfterToolCallbacks[0](&contextTestAgentContext{ContextMock: &agent.ContextMock{}}, namedTool("fs_read"), args, result, nil)
	if err != nil {
		t.Fatal(err)
	}
	if after != nil {
		t.Fatalf("small result was rewritten: %#v", after)
	}
}

func TestApplyResultTrimKeepsFirstLineWhenLineUnit(t *testing.T) {
	pol := trimPolicy(t, 500)
	out := strings.Join([]string{"a", "b", "c", "d"}, "\n")
	v := policy.Verdict{Kind: policy.Trim, Keep: 2, KeepUnit: "lines", Notice: "trimmed"}
	got := applyResultTrim(t.Context(), pol, "exec", map[string]any{"content": out}, v, out)
	if got["content"] != "a\nb\n" {
		t.Fatalf("content = %q", got["content"])
	}
	if got["truncated"] != true || got["note"] != "trimmed" {
		t.Fatalf("metadata = %#v", got)
	}
}

func TestVerdictResultStatusVocabulary(t *testing.T) {
	denied := verdictResult(policy.Verdict{Kind: policy.Deny, Scope: "permission", Tool: "fs_read", Resource: ".env", Notice: "no"})
	if denied["status"] != "denied" || denied["permission"] != "denied" {
		t.Fatalf("denial = %#v", denied)
	}
	limited := verdictResult(policy.Verdict{Kind: policy.Deny, Scope: "tools", Limit: "maxBatchSize", Tool: "fs_read", Notice: "too many"})
	if limited["status"] != "limited" || limited["limit"] != "maxBatchSize" {
		t.Fatalf("limit = %#v", limited)
	}
}

func TestTrimResponseCallsKeepsOrderAndAddsNotice(t *testing.T) {
	pol := trimPolicy(t, 500)
	resp := &model.LLMResponse{Content: &genai.Content{Role: genai.RoleModel, Parts: []*genai.Part{
		{Text: "thinking"},
		{FunctionCall: &genai.FunctionCall{ID: "1", Name: "fs_read"}},
		{FunctionCall: &genai.FunctionCall{ID: "2", Name: "fs_read"}},
		{FunctionCall: &genai.FunctionCall{ID: "3", Name: "fs_read"}},
	}}}
	out := trimResponseCalls(t.Context(), pol, resp, 1)
	if out == resp {
		t.Fatal("response not copied")
	}
	calls := 0
	hasNotice := false
	for _, part := range out.Content.Parts {
		if part.FunctionCall != nil {
			calls++
		} else if part.Text != "" && part.Text != "thinking" {
			hasNotice = true
		}
	}
	if calls != 1 || !hasNotice {
		t.Fatalf("calls=%d notice=%v parts=%#v", calls, hasNotice, out.Content.Parts)
	}
	if len(resp.Content.Parts) != 4 {
		t.Fatal("original response mutated")
	}
}

func TestParallelCallCount(t *testing.T) {
	if got := parallelCallCount(nil); got != 0 {
		t.Fatalf("nil response count = %d", got)
	}
	resp := &model.LLMResponse{Content: &genai.Content{Parts: []*genai.Part{
		{Text: "x"},
		{FunctionCall: &genai.FunctionCall{Name: "a"}},
		{FunctionCall: &genai.FunctionCall{Name: "b"}},
	}}}
	if got := parallelCallCount(resp); got != 2 {
		t.Fatalf("count = %d, want 2", got)
	}
}

var _ session.Session = (*usageStub)(nil)
