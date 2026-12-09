package limits

import (
	"strings"
	"testing"

	"google.golang.org/adk/v2/model"
	"google.golang.org/genai"

	"github.com/verdverm/veg/pkg/agent/config"
)

func resetLimits(t *testing.T, l config.ToolLimits) {
	t.Helper()
	Configure(l)
	t.Cleanup(func() { Configure(config.ToolLimits{}) })
}

func TestConfigureDefaults(t *testing.T) {
	Configure(config.ToolLimits{})
	got := Get()
	if got.MaxToolCalls != 10 || got.MaxBatchRequests != 10 {
		t.Fatalf("defaults = %d/%d, want 10/10", got.MaxToolCalls, got.MaxBatchRequests)
	}
	if got.OutputLimits["fs_read"] != 120000 {
		t.Fatalf("fs_read output limit = %d, want 120000", got.OutputLimits["fs_read"])
	}
}

func TestConfigureOverride(t *testing.T) {
	resetLimits(t, config.ToolLimits{
		MaxToolCalls:     2,
		MaxBatchRequests: 2,
		OutputLimits:     map[string]int{"fs_read": 5},
		Guidance:         "be targeted",
	})

	if err := CheckBatch("fs_read", 3); err == nil {
		t.Fatal("batch of 3 with max 2: want error")
	}
	if err := CheckBatch("fs_read", 2); err != nil {
		t.Fatalf("batch of 2 with max 2: want ok, got %v", err)
	}

	err := CheckItemOutput("fs_read", "abcde"+"x")
	if err == nil {
		t.Fatal("output over per-tool limit: want error")
	}
	if !strings.Contains(err.Error(), "be targeted") {
		t.Fatalf("error missing configured guidance: %v", err)
	}
	// tools without an override fall back to maxOutputBytes
	if err := CheckItemOutput("exec", strings.Repeat("x", 120001)); err == nil {
		t.Fatal("exec output above its limit: want error")
	}
}

func TestNegativeDisables(t *testing.T) {
	resetLimits(t, config.ToolLimits{
		MaxBatchRequests: -1,
		MaxOutputBytes:   -1,
		OutputLimits:     map[string]int{"fs_read": -1},
	})

	if err := CheckBatch("fs_read", 1000); err != nil {
		t.Fatalf("negative max should disable the batch limit: %v", err)
	}
	if err := CheckItemOutput("fs_read", strings.Repeat("x", 1<<20)); err != nil {
		t.Fatalf("negative max should disable the output limit: %v", err)
	}
}

func TestPerInvocationCounters(t *testing.T) {
	resetLimits(t, config.ToolLimits{MaxTurnOutputBytes: 100, MaxReadsPerTurn: 1})

	if err := NoteFullRead("inv-a", "a.go"); err != nil {
		t.Fatalf("first read: want ok, got %v", err)
	}
	if err := NoteFullRead("inv-a", "b.go"); err == nil {
		t.Fatal("second read past maxReadsPerTurn: want error")
	}
	// a different invocation has its own budget
	if err := NoteFullRead("inv-b", "b.go"); err != nil {
		t.Fatalf("other invocation read: want ok, got %v", err)
	}

	if err := RecordOutput("inv-c", 60); err != nil {
		t.Fatalf("first output: want ok, got %v", err)
	}
	if err := RecordOutput("inv-c", 60); err == nil {
		t.Fatal("output past maxTurnOutputBytes: want error")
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

	limited := LimitToolCalls(resp)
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
}

func TestLimitToolCallsNoop(t *testing.T) {
	resetLimits(t, config.ToolLimits{MaxToolCalls: 3})

	if got := LimitToolCalls(nil); got != nil {
		t.Fatal("nil response should need no replacement")
	}

	ok := &model.LLMResponse{Content: &genai.Content{Parts: []*genai.Part{callPart("1"), callPart("2")}}}
	if got := LimitToolCalls(ok); got != nil {
		t.Fatal("under the limit should need no replacement")
	}

	streaming := &model.LLMResponse{Partial: true, Content: &genai.Content{Parts: []*genai.Part{
		callPart("1"), callPart("2"), callPart("3"), callPart("4"),
	}}}
	if got := LimitToolCalls(streaming); got != nil {
		t.Fatal("partial responses must pass through")
	}

	resetLimits(t, config.ToolLimits{MaxToolCalls: -1})
	if got := LimitToolCalls(&model.LLMResponse{Content: &genai.Content{Parts: []*genai.Part{
		callPart("1"), callPart("2"), callPart("3"), callPart("4"),
	}}}); got != nil {
		t.Fatal("negative maxToolCalls should disable the limit")
	}
}

func TestGuardCallbacks(t *testing.T) {
	resetLimits(t, config.ToolLimits{MaxBatchRequests: 1, MaxTurnOutputBytes: 10})

	args := map[string]any{"requests": []any{map[string]any{}, map[string]any{}}}
	guard := GuardBatchArgs("fs_read", args)
	if guard == nil {
		t.Fatal("oversized batch should be guarded before the tool runs")
	}
	if guard["status"] != "error" {
		t.Fatalf("guard status = %v, want error", guard["status"])
	}
	if got := GuardBatchArgs("fs_read", map[string]any{"path": "x"}); got != nil {
		t.Fatal("non-batch args should pass through")
	}

	big := map[string]any{"results": strings.Repeat("x", 200)}
	if got := GuardToolResult("inv-guard", big); got == nil {
		t.Fatal("result over the turn budget should be withheld")
	}
}
