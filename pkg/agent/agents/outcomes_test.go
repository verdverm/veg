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
		Tools: config.ToolLimitConfig{Limits: config.LimitSet{MaxOutputTokens: &maxTokens}},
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
	items, ok := after["results"].([]any)
	if !ok || len(items) != 1 {
		t.Fatalf("result shape lost: %#v", after)
	}
	item := items[0].(map[string]any)
	if item["truncated"] != true || item["note"] == "" {
		t.Fatalf("trim metadata = %#v", item)
	}
	// The original result map must not be mutated.
	if result["truncated"] == true {
		t.Fatal("caller result was mutated")
	}
	original := result["results"].([]any)[0].(map[string]any)
	if original["truncated"] == true || original["content"] != content {
		t.Fatalf("caller result item was mutated: %#v", original)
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

// The aggregate trim must keep the tool's result shape: a trimmed fs_read
// response still decodes into {results: [...]} with the same number of items,
// each carrying its own truncated/note metadata.
func TestAfterToolTrimKeepsResultShape(t *testing.T) {
	pol := trimPolicy(t, 2)
	c := &llmagent.Config{}
	addCallbacks(&config.Config{}, config.Agent{}, nil, nil, pol, c)
	content := strings.Repeat("word ", 80)
	result := map[string]any{"results": []any{
		map[string]any{"index": 0, "path": "a.txt", "status": "ok", "content": content},
		map[string]any{"index": 1, "path": "b.txt", "status": "ok", "content": "short"},
	}}
	args := map[string]any{"requests": []any{map[string]any{"path": "a.txt"}, map[string]any{"path": "b.txt"}}}
	after, err := c.AfterToolCallbacks[0](&contextTestAgentContext{ContextMock: &agent.ContextMock{}}, namedTool("fs_read"), args, result, nil)
	if err != nil {
		t.Fatal(err)
	}
	if after == nil {
		t.Fatal("oversized result was not trimmed")
	}
	results, ok := after["results"].([]any)
	if !ok || len(results) != 2 {
		t.Fatalf("result shape lost: %#v", after)
	}
	first, ok := results[0].(map[string]any)
	if !ok {
		t.Fatalf("item shape lost: %#v", results[0])
	}
	if first["path"] != "a.txt" || first["status"] != "ok" {
		t.Fatalf("item metadata lost: %#v", first)
	}
	if first["truncated"] != true || first["note"] == "" {
		t.Fatalf("item trim metadata = %#v", first)
	}
	if trimmed, _ := first["content"].(string); len(trimmed) >= len(content) {
		t.Fatalf("item content not trimmed: %d of %d bytes", len(trimmed), len(content))
	}
	// The small item is left alone.
	second := results[1].(map[string]any)
	if second["content"] != "short" || second["truncated"] == true {
		t.Fatalf("small item changed: %#v", second)
	}
}

// applyResultTrim shortens a flat result with no results array on the token
// path, keeping whatever of the JSON still decodes and recording the notice.
func TestApplyResultTrimShortensFlatResult(t *testing.T) {
	pol := trimPolicy(t, 500)
	out := strings.Repeat("word ", 80)
	v := policy.Verdict{Kind: policy.Trim, Keep: 2, Text: "word", Notice: "trimmed"}
	got := applyResultTrim(t.Context(), pol, "exec", map[string]any{"output": out}, v, out)
	if got["truncated"] != true || got["note"] != "trimmed" {
		t.Fatalf("metadata = %#v", got)
	}
	trimmed, _ := got["content"].(string)
	if len(trimmed) >= len(out) {
		t.Fatalf("flat content not shortened: %q", got)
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
	resp := &model.LLMResponse{Content: &genai.Content{Role: genai.RoleModel, Parts: []*genai.Part{
		{Text: "thinking"},
		{FunctionCall: &genai.FunctionCall{ID: "1", Name: "fs_read"}},
		{FunctionCall: &genai.FunctionCall{ID: "2", Name: "fs_read"}},
		{FunctionCall: &genai.FunctionCall{ID: "3", Name: "fs_read"}},
	}}}
	v := policy.Verdict{Kind: policy.Trim, Scope: "step", Limit: "maxToolCalls", Keep: 1, Remaining: 2, Notice: "kept 1 of 3 tool calls"}
	out := trimResponseCalls(resp, v)
	if out == resp {
		t.Fatal("response not copied")
	}
	calls, refusals := 0, 0
	for _, part := range out.Content.Parts {
		if part.FunctionCall != nil {
			calls++
		}
		if part.FunctionResponse != nil {
			refusals++
			if part.FunctionResponse.Response["error"] != "kept 1 of 3 tool calls" {
				t.Fatalf("refusal = %#v", part.FunctionResponse.Response)
			}
		}
	}
	if calls != 1 || refusals != 2 {
		t.Fatalf("calls=%d refusals=%d parts=%#v", calls, refusals, out.Content.Parts)
	}
	if len(resp.Content.Parts) != 4 {
		t.Fatal("original response mutated")
	}
}

func TestParallelCallCount(t *testing.T) {
	count := func(resp *model.LLMResponse) int {
		if resp == nil || resp.Content == nil {
			return 0
		}
		n := 0
		for _, part := range resp.Content.Parts {
			if part != nil && part.FunctionCall != nil {
				n++
			}
		}
		return n
	}
	if got := count(nil); got != 0 {
		t.Fatalf("nil response count = %d", got)
	}
	resp := &model.LLMResponse{Content: &genai.Content{Parts: []*genai.Part{
		{Text: "x"},
		{FunctionCall: &genai.FunctionCall{Name: "a"}},
		{FunctionCall: &genai.FunctionCall{Name: "b"}},
	}}}
	if got := count(resp); got != 2 {
		t.Fatalf("count = %d, want 2", got)
	}
}

func intp(v int) *int { return &v }

// step.maxOutputTokens bounds one response part. AfterModel is the last place a
// response can be bounded before it reaches the session and the next request,
// so an oversized part must come out shortened, with a notice saying so.
func TestAfterModelCallbackTrimsOversizedResponsePart(t *testing.T) {
	pol, err := policy.Compile(config.ResolvePolicy(config.Policy{}, &config.Policy{Limits: config.Limits{
		Step: config.StepLimits{MaxOutputTokens: intp(2)},
	}}), policy.Tokenizer())
	if err != nil {
		t.Fatal(err)
	}
	c := &llmagent.Config{}
	addCallbacks(&config.Config{}, config.Agent{}, nil, nil, pol, c)
	long := strings.Repeat("word ", 80)
	resp := &model.LLMResponse{Content: &genai.Content{Role: genai.RoleModel, Parts: []*genai.Part{
		{Text: long},
	}}}
	out, err := c.AfterModelCallbacks[0](&contextTestAgentContext{ContextMock: &agent.ContextMock{}}, resp, nil)
	if err != nil {
		t.Fatal(err)
	}
	if out == nil {
		t.Fatal("oversized response part was not trimmed")
	}
	shortened, hasNotice := false, false
	for _, part := range out.Content.Parts {
		if strings.Contains(part.Text, "maxOutputTokens") {
			hasNotice = true
			continue
		}
		if part.Text != "" && len(part.Text) < len(long) {
			shortened = true
		}
	}
	if !shortened {
		t.Fatalf("no part was shortened: %#v", out.Content.Parts)
	}
	if !hasNotice {
		t.Fatalf("no notice for the trimmed part: %#v", out.Content.Parts)
	}
	if len(resp.Content.Parts) != 1 || resp.Content.Parts[0].Text != long {
		t.Fatal("original response was mutated")
	}
}

var _ session.Session = (*usageStub)(nil)
