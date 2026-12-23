package agents

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"google.golang.org/adk/v2/model"
	"google.golang.org/genai"

	"github.com/verdverm/veg/pkg/agent/config"
	"github.com/verdverm/veg/pkg/agent/consts"
	"github.com/verdverm/veg/pkg/agent/policy"
)

// trimSpecPolicy compiles a policy whose tools trim keeps the first n tokens.
func trimSpecPolicy(t *testing.T, first int) *policy.Policy {
	t.Helper()
	pol, err := policy.Compile(config.Policy{
		Limits: config.Limits{Tools: config.ToolLimitConfig{Limits: config.LimitSet{MaxOutputTokens: intp(500)}}},
		Trim:   config.Trim{Tools: &config.TrimSpec{First: first}},
	}, policy.Tokenizer())
	if err != nil {
		t.Fatal(err)
	}
	return pol
}

// markTruncatedAtLine must compute the resume point from startLine even when
// startLine arrives as a float64 (the JSON round-trip ADK does), and the note
// must tell the model where to resume.
func TestMarkTruncatedAtLineWithFloatStartLine(t *testing.T) {
	item := map[string]any{"startLine": float64(10), "note": "kept 3 of 20 lines"}
	markTruncatedAtLine(item, 3)
	if item["truncatedAtLine"] != 12 {
		t.Fatalf("truncatedAtLine = %v, want 12 (lines 10..12 kept, resume at 13)", item["truncatedAtLine"])
	}
	if note := item["note"].(string); !strings.Contains(note, "startLine 13") {
		t.Fatalf("note lacks resume hint: %q", note)
	}
}

// asInt must handle every JSON number shape that can arrive here.
func TestAsIntShapes(t *testing.T) {
	if v, ok := asInt(float64(7)); !ok || v != 7 {
		t.Fatalf("float64 not read: %v %v", v, ok)
	}
	if v, ok := asInt(7); !ok || v != 7 {
		t.Fatalf("int not read: %v %v", v, ok)
	}
	if _, ok := asInt("7"); ok {
		t.Fatal("string was read as an int")
	}
	if _, ok := asInt(nil); ok {
		t.Fatal("nil was read as an int")
	}
}

// markTruncatedAtLine must read startLine from a JSON-decoded item, where
// every number is a float64. Falling back to start 1 reports the wrong resume
// line for any continuation read.
func TestMarkTruncatedAtLineReadsJSONNumbers(t *testing.T) {
	item := map[string]any{}
	if err := json.Unmarshal([]byte(`{"startLine": 201, "content": "x"}`), &item); err != nil {
		t.Fatal(err)
	}
	markTruncatedAtLine(item, 200)
	if got := item["truncatedAtLine"]; got != 400 {
		t.Fatalf("truncatedAtLine = %v, want 400 (start 201 + kept 200 - 1)", got)
	}
}

// A token trim of a read's content still reports where the read resumes: the
// paging information is about lines kept, not about the trim unit.
func TestTrimToolResultMarksResumeLine(t *testing.T) {
	pol := trimSpecPolicy(t, 2)
	content := strings.Repeat("word ", 80)
	result := map[string]any{"results": []any{
		map[string]any{"index": 0, "path": "a.txt", "status": "ok", "startLine": 3, "content": content},
	}}
	trimmed := trimToolResult(t.Context(), pol, "fs_read", result)
	if trimmed == nil {
		t.Fatal("token trim did not fire")
	}
	item := trimmed["results"].([]any)[0].(map[string]any)
	kept, _ := item["content"].(string)
	want := 3 + lineCount(kept) - 1
	if got := item["truncatedAtLine"]; got != want {
		t.Fatalf("truncatedAtLine = %v, want %d (startLine 3 + %d lines kept - 1)", got, want, lineCount(kept))
	}
	note, _ := item["note"].(string)
	if !strings.Contains(note, "Resume with startLine") {
		t.Fatalf("note lacks resume hint: %q", note)
	}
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

// trimResponseCalls must keep the calls it reports and give each excess call
// its own refusal FunctionResponse, without mutating the input response.
func TestTrimResponseCallsKeepsAndReports(t *testing.T) {
	pol, err := policy.Compile(config.Policy{Limits: config.Limits{Step: config.StepLimits{MaxToolCalls: intp(2)}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp := fourParallelCalls()
	verdict := pol.CheckModelResponse(resp, policy.Usage{})
	out := trimResponseCalls(resp, verdict)
	if got := countFuncCalls(out); got != 2 {
		t.Fatalf("kept %d calls, want 2", got)
	}
	if got := countFuncCalls(resp); got != 4 {
		t.Fatalf("input response was mutated: %d calls", got)
	}
	refusals := 0
	for _, part := range out.Content.Parts {
		if part.FunctionResponse != nil {
			refusals++
			if part.FunctionResponse.ID == "" || part.FunctionResponse.Name != "fs_read" {
				t.Fatalf("refusal missing call identity: %+v", part.FunctionResponse)
			}
			if part.FunctionResponse.Response["status"] != consts.StatusLimited {
				t.Fatalf("refusal result = %#v", part.FunctionResponse.Response)
			}
			note, _ := part.FunctionResponse.Response["error"].(string)
			if !strings.Contains(note, "2 dropped") {
				t.Fatalf("notice does not report the dropped count: %q", note)
			}
		}
		if part.Text != "" && part.Text != "thinking" {
			t.Fatalf("unexpected model text part %q", part.Text)
		}
	}
	if refusals != 2 {
		t.Fatalf("got %d refusals, want 2", refusals)
	}
}

func countFuncCalls(r *model.LLMResponse) int {
	n := 0
	for _, p := range r.Content.Parts {
		if p.FunctionCall != nil {
			n++
		}
	}
	return n
}
