package limits

import (
	"context"
	"math"
	"strings"
	"testing"

	"google.golang.org/adk/v2/model"
	"google.golang.org/genai"

	"github.com/verdverm/veg/pkg/agent/config"
)

type testTokenizer struct{}

func (testTokenizer) CountTokens(_ context.Context, text string) (int, error) {
	return len(text), nil
}

func resetLimits(t *testing.T, l config.ToolLimits) {
	t.Helper()
	Configure(l)
	SetTokenizer(testTokenizer{})
	t.Cleanup(func() {
		Configure(config.ToolLimits{})
		SetTokenizer(nil)
	})
}

func TestConfigureDefaults(t *testing.T) {
	Configure(config.ToolLimits{})
	got := Get()
	if got.MaxToolCalls != 10 || got.MaxBatchRequests != 10 {
		t.Fatalf("defaults = %d/%d, want 10/10", got.MaxToolCalls, got.MaxBatchRequests)
	}
	if got.Tools["fs_read"].MaxOutputTokens != 30000 {
		t.Fatalf("fs_read output limit = %d, want 30000", got.Tools["fs_read"].MaxOutputTokens)
	}
}

func TestConfigureOverride(t *testing.T) {
	resetLimits(t, config.ToolLimits{
		MaxToolCalls:     2,
		MaxBatchRequests: 2,
		Tools: map[string]config.ToolLimits{
			"fs_read": {MaxBatchRequests: 2, MaxOutputTokens: 5},
		},
	})

	args := map[string]any{"requests": []any{map[string]any{}, map[string]any{}, map[string]any{}}}
	if got := GuardBatchArgs("fs_read", args); got == nil {
		t.Fatal("batch of 3 with max 2: want guard")
	}
	if got := GuardBatchArgs("fs_read", map[string]any{"path": "x"}); got != nil {
		t.Fatal("non-batch args should pass through")
	}
	if got := GuardBatchArgs("fs_read", map[string]any{"requests": []map[string]any{{}, {}, {}}}); got != nil {
		t.Fatalf("typed request slices should pass through the generic guard: %v", got)
	}
	args["requests"] = args["requests"].([]any)[:2]
	if got := GuardBatchArgs("fs_read", args); got != nil {
		t.Fatalf("batch of 2 with max 2: want ok, got %v", got)
	}

	err := CheckItemOutput(context.Background(), "fs_read", "abcde"+"x")
	if err == nil {
		t.Fatal("output over per-tool limit: want error")
	}
	if !strings.Contains(err.Error(), "adjust arguments or approach") {
		t.Fatalf("error missing specific guidance: %v", err)
	}
	// tools without an override fall back to maxOutputTokens
	if err := CheckItemOutput(context.Background(), "exec", strings.Repeat("x", 120001)); err == nil {
		t.Fatal("exec output above its limit: want error")
	}
}

func TestNegativeDisables(t *testing.T) {
	resetLimits(t, config.ToolLimits{
		MaxBatchRequests: -1,
		MaxOutputTokens:  -1,
		MaxTokensPerTurn: -1,
		Tools: map[string]config.ToolLimits{
			"fs_read": {MaxToolCalls: -1, MaxOutputTokens: -1},
		},
	})

	if got := GuardBatchArgs("fs_read", map[string]any{"requests": make([]any, 1000)}); got != nil {
		t.Fatalf("negative max should disable the batch limit: %v", got)
	}
	if err := CheckItemOutput(context.Background(), "fs_read", strings.Repeat("x", 1<<20)); err != nil {
		t.Fatalf("negative max should disable the output limit: %v", err)
	}
	if err := CheckToolCall("unlimited", "fs_read"); err != nil {
		t.Fatalf("negative max should disable the per-tool call limit: %v", err)
	}
	if err := RecordUsage("unlimited", usageResponse(1<<20)); err != nil {
		t.Fatalf("negative max should disable the token limit: %v", err)
	}
}

func usageResponse(tokens int32) *model.LLMResponse {
	return &model.LLMResponse{UsageMetadata: &genai.GenerateContentResponseUsageMetadata{
		TotalTokenCount: tokens,
	}}
}

func TestPerInvocationTokenBudget(t *testing.T) {
	resetLimits(t, config.ToolLimits{MaxTokensPerTurn: 100})

	if err := RecordUsage("inv-a", usageResponse(60)); err != nil {
		t.Fatalf("first response: want ok, got %v", err)
	}
	if err := RecordUsage("inv-a", usageResponse(60)); err == nil {
		t.Fatal("cumulative tokens past maxTokensPerTurn: want error")
	}
	if err := RecordUsage("inv-b", usageResponse(60)); err != nil {
		t.Fatalf("other invocation: want ok, got %v", err)
	}
}

func callPart(id string) *genai.Part {
	return &genai.Part{FunctionCall: &genai.FunctionCall{ID: id, Name: "fs_read"}}
}

func TestLimitToolCalls(t *testing.T) {
	resetLimits(t, config.ToolLimits{MaxToolCalls: 2})

	resp := &model.LLMResponse{Content: &genai.Content{Role: genai.RoleModel, Parts: []*genai.Part{
		{Text: "thinking"},
		callPart("1"), callPart("2"), callPart("3"), callPart("4"),
	}}}

	limited := LimitToolCalls("inv-calls", resp)
	if limited == nil {
		t.Fatal("want replacement response")
	}
	calls := 0
	var text string
	for _, part := range limited.Content.Parts {
		if part.FunctionCall != nil {
			calls++
		}
		if part.Text != "" {
			text = part.Text
		}
	}
	if calls != 2 {
		t.Fatalf("kept calls = %d, want 2", calls)
	}
	if !strings.Contains(text, "maxToolCalls") || !strings.Contains(text, "2 were dropped") {
		t.Fatalf("guidance text = %q", text)
	}
	// the original response is left untouched
	if len(resp.Content.Parts) != 5 {
		t.Fatalf("original parts = %d, want 5", len(resp.Content.Parts))
	}

	// The limit is per invocation, not per model response.
	limited = LimitToolCalls("inv-calls", &model.LLMResponse{Content: &genai.Content{
		Parts: []*genai.Part{callPart("5")},
	}})
	if limited == nil || limited.Content.Parts[0].FunctionCall != nil {
		t.Fatal("calls after the invocation budget should be dropped")
	}
	if got := LimitToolCalls("inv-other", &model.LLMResponse{Content: &genai.Content{
		Parts: []*genai.Part{callPart("1"), callPart("2")},
	}}); got != nil {
		t.Fatal("a different invocation has its own budget")
	}
}

func TestLimitToolCallsNoop(t *testing.T) {
	resetLimits(t, config.ToolLimits{MaxToolCalls: 3})

	if got := LimitToolCalls("inv", nil); got != nil {
		t.Fatal("nil response should need no replacement")
	}

	ok := &model.LLMResponse{Content: &genai.Content{Parts: []*genai.Part{callPart("1"), callPart("2")}}}
	if got := LimitToolCalls("inv", ok); got != nil {
		t.Fatal("under the limit should need no replacement")
	}

	streaming := &model.LLMResponse{Partial: true, Content: &genai.Content{Parts: []*genai.Part{
		callPart("1"), callPart("2"), callPart("3"), callPart("4"),
	}}}
	if got := LimitToolCalls("stream", streaming); got != nil {
		t.Fatal("partial responses must pass through")
	}

	resetLimits(t, config.ToolLimits{MaxToolCalls: -1})
	if got := LimitToolCalls("unlimited", &model.LLMResponse{Content: &genai.Content{Parts: []*genai.Part{
		callPart("1"), callPart("2"), callPart("3"), callPart("4"),
	}}}); got != nil {
		t.Fatal("negative maxToolCalls should disable the limit")
	}
}

func TestPerToolLimits(t *testing.T) {
	resetLimits(t, config.ToolLimits{
		MaxToolCalls:     10,
		MaxBatchRequests: 10,
		MaxOutputTokens:  100,
		Tools: map[string]config.ToolLimits{
			"fs_read": {MaxToolCalls: 1, MaxBatchRequests: 1, MaxOutputTokens: 5},
		},
	})

	if err := CheckToolCall("tool-a", "fs_read"); err != nil {
		t.Fatalf("first fs_read call: %v", err)
	}
	if err := CheckToolCall("tool-a", "fs_read"); err == nil {
		t.Fatal("second fs_read call should exceed its override")
	}
	if err := CheckToolCall("tool-a", "exec"); err != nil {
		t.Fatalf("exec should retain the global call limit: %v", err)
	}
	if err := CheckToolCall("tool-b", "fs_read"); err != nil {
		t.Fatalf("another invocation should have its own fs_read budget: %v", err)
	}
	if got := GuardBatchArgs("fs_read", map[string]any{"requests": []any{1, 2}}); got == nil {
		t.Fatal("fs_read should use its batch override")
	}
	if got := GuardBatchArgs("exec", map[string]any{"requests": []any{1, 2}}); got != nil {
		t.Fatalf("exec should retain the global batch limit: %v", got)
	}
	if err := CheckItemOutput(context.Background(), "fs_read", "123456"); err == nil {
		t.Fatal("fs_read should use its output override")
	}
	if err := CheckItemOutput(context.Background(), "exec", "123456"); err != nil {
		t.Fatalf("exec should retain the global output limit: %v", err)
	}
}

func TestGuardToolResult(t *testing.T) {
	resetLimits(t, config.ToolLimits{
		Tools: map[string]config.ToolLimits{"fs_read": {MaxOutputTokens: 10}},
	})

	if got := GuardToolResult(context.Background(), "fs_read", map[string]any{"results": strings.Repeat("x", 20)}); got == nil {
		t.Fatal("oversized result should be withheld")
	}
	unmeasurable := map[string]any{"value": math.Inf(1)}
	if got := GuardToolResult(context.Background(), "fs_read", unmeasurable); got != nil {
		t.Fatal("measurement failure should pass the real result through")
	}
}
