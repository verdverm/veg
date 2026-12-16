package agents

import (
	"context"
	"strings"
	"testing"

	"google.golang.org/adk/v2/model"
	"google.golang.org/genai"

	"github.com/verdverm/veg/pkg/agent/config"
	"github.com/verdverm/veg/pkg/agent/policy"
)

// trimSpecPolicy compiles a policy whose tools trim keeps the first n tokens.
func trimSpecPolicy(t *testing.T, first int) *policy.Policy {
	t.Helper()
	pol, err := policy.Compile(config.Policy{
		Limits: config.Limits{Tools: config.ToolLimitConfig{Limits: config.UnitLimits{MaxOutputTokens: intp(500)}}},
		Trim:   config.Trim{Tools: &config.TrimSpec{First: first}},
	}, policy.Tokenizer())
	if err != nil {
		t.Fatal(err)
	}
	return pol
}

// The per-item aggregate budget must not let one field consume the budget and
// leave the next field untouched at full length.
func TestBoundItemAggregateCapsEveryField(t *testing.T) {
	ctx := context.Background()
	pol := trimSpecPolicy(t, 2)
	item := map[string]any{
		"stdout": strings.Repeat("aa ", 20),
		"stderr": strings.Repeat("bb ", 20),
	}
	changed := boundItemAggregate(ctx, pol, "exec", item)
	if !changed {
		t.Fatal("oversized item was not bounded")
	}
	for _, field := range []string{"stdout", "stderr"} {
		text, _ := item[field].(string)
		if n := pol.CountTokens(ctx, text); n > 2 && text == strings.Repeat("aa ", 20) {
			t.Fatalf("%s kept %d tokens, aggregate budget is 2: %q", field, n, text)
		}
	}
}

// An item whose fields are each under the per-field cap but whose aggregate is
// over must be trimmed, and the result map must not alias the caller's item.
func TestTrimToolResultAggregateItemDoesNotMutateCaller(t *testing.T) {
	ctx := context.Background()
	pol := trimSpecPolicy(t, 3)
	callerItem := map[string]any{
		"stdout": strings.Repeat("x ", 8),
		"stderr": strings.Repeat("y ", 8),
	}
	caller := map[string]any{"results": []any{callerItem}}
	trimmed := trimToolResult(ctx, pol, "exec", caller)
	if trimmed == nil {
		t.Fatal("aggregate over-budget item was not trimmed")
	}
	if callerItem["truncated"] == true {
		t.Fatal("caller item was mutated in place")
	}
	if callerItem["stdout"] != strings.Repeat("x ", 8) {
		t.Fatal("caller stdout was shortened")
	}
	items := trimmed["results"].([]any)
	if items[0].(map[string]any)["truncated"] != true {
		t.Fatalf("trimmed item lacks metadata: %#v", items[0])
	}
}

// A result with no results array goes down the flat JSON-text path and must be
// bounded there too, without mutating the caller's map.
func TestTrimToolResultFlatResultIsBounded(t *testing.T) {
	ctx := context.Background()
	pol := trimSpecPolicy(t, 2)
	result := map[string]any{"output": strings.Repeat("line ", 40)}
	trimmed := trimToolResult(ctx, pol, "some_mcp_tool", result)
	if trimmed == nil {
		t.Fatal("oversized flat result was not bounded")
	}
	if result["truncated"] == true {
		t.Fatal("caller flat result was mutated")
	}
}

func fourParallelCalls() *model.LLMResponse {
	parts := []*genai.Part{{Text: "thinking"}}
	for _, id := range []string{"1", "2", "3", "4"} {
		parts = append(parts, &genai.Part{FunctionCall: &genai.FunctionCall{ID: id, Name: "fs_read"}})
	}
	return &model.LLMResponse{Content: &genai.Content{Role: genai.RoleModel, Parts: parts}}
}

// trimResponseCalls must keep the calls it reports and report exactly how many
// were dropped, without mutating the input response.
func TestTrimResponseCallsKeepsAndReports(t *testing.T) {
	ctx := context.Background()
	pol, err := policy.Compile(config.Policy{Limits: config.Limits{Step: config.StepLimits{MaxToolCalls: intp(2)}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp := fourParallelCalls()
	out := trimResponseCalls(ctx, pol, resp, 2)
	if got := parallelCallCount(out); got != 2 {
		t.Fatalf("kept %d calls, want 2", got)
	}
	if got := parallelCallCount(resp); got != 4 {
		t.Fatalf("input response was mutated: %d calls", got)
	}
	var notice string
	for _, part := range out.Content.Parts {
		if part.Text != "" && part.Text != "thinking" {
			notice = part.Text
		}
	}
	if !strings.Contains(notice, "2 dropped") {
		t.Fatalf("notice does not report the dropped count: %q", notice)
	}
}
