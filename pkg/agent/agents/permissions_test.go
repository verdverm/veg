package agents

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/agent/llmagent"
	"google.golang.org/adk/v2/model"
	"google.golang.org/adk/v2/session"
	"google.golang.org/adk/v2/tool"
	"google.golang.org/genai"

	"github.com/verdverm/veg/pkg/agent/config"
	"github.com/verdverm/veg/pkg/agent/policy"
)

type namedTool string

func (n namedTool) Name() string      { return string(n) }
func (namedTool) Description() string { return "" }
func (namedTool) IsLongRunning() bool { return false }

func TestPermissionCallbacksPreserveFilteredResults(t *testing.T) {
	pol, err := policy.Compile(config.Policy{Permissions: config.Permissions{
		"fs_*":    {Patterns: []config.PermissionPattern{{Pattern: "**", Effect: config.PermissionAllow}}},
		"fs_read": {Patterns: []config.PermissionPattern{{Pattern: ".env*", Effect: config.PermissionDenyFilter}}},
	}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	c := &llmagent.Config{}
	addCallbacks(&config.Config{}, config.Agent{}, nil, nil, pol, c)
	args := map[string]any{"requests": []any{map[string]any{"path": ".env"}, map[string]any{"path": "ok"}}}
	before, err := c.BeforeToolCallbacks[0](&contextTestAgentContext{ContextMock: &agent.ContextMock{}}, namedTool("fs_read"), args)
	if err != nil || before != nil {
		t.Fatalf("before = %v %v", before, err)
	}
	if len(args["requests"].([]any)) != 1 {
		t.Fatal("preflight did not filter")
	}
	result := map[string]any{"results": []any{map[string]any{"path": "ok", "status": "ok"}}}
	after, err := c.AfterToolCallbacks[0](&contextTestAgentContext{ContextMock: &agent.ContextMock{}}, namedTool("fs_read"), args, result, nil)
	if err != nil {
		t.Fatal(err)
	}
	if after == nil {
		after = result
	}
	items := after["results"].([]any)
	if items[1].(map[string]any)["index"] != 1 {
		t.Fatalf("original index lost: %#v", items[0])
	}
	if len(items) != 2 {
		t.Fatalf("results = %#v", after)
	}
	if after["permission"] != "filtered" || after["deniedCount"] != 1 {
		t.Fatalf("metadata = %#v", after)
	}
}

// When every batch element is filtered out, the refusal must still reach the
// model. BeforeTool has no result map yet, so it has to return one itself
// instead of letting the tool run an empty batch.
func TestBeforeToolCallbackReportsAllFilteredBatch(t *testing.T) {
	pol, err := policy.Compile(config.Policy{Permissions: config.Permissions{
		"fs_*":    {Patterns: []config.PermissionPattern{{Pattern: "**", Effect: config.PermissionAllow}}},
		"fs_read": {Patterns: []config.PermissionPattern{{Pattern: ".env*", Effect: config.PermissionDenyFilter}}},
	}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	c := &llmagent.Config{}
	addCallbacks(&config.Config{}, config.Agent{}, nil, nil, pol, c)
	args := map[string]any{"requests": []any{map[string]any{"path": ".env"}, map[string]any{"path": ".env.local"}}}
	before, err := c.BeforeToolCallbacks[0](&contextTestAgentContext{ContextMock: &agent.ContextMock{}}, namedTool("fs_read"), args)
	if err != nil {
		t.Fatal(err)
	}
	if before == nil {
		t.Fatal("all-filtered batch ran with an empty request list")
	}
	if before["permission"] != "filtered" || before["deniedCount"] != 2 || before["allowedCount"] != 0 {
		t.Fatalf("result = %#v", before)
	}
	items, ok := before["results"].([]any)
	if !ok || len(items) != 2 {
		t.Fatalf("denied results missing: %#v", before)
	}
	first := items[0].(map[string]any)
	if !strings.Contains(first["error"].(string), "permission denied") {
		t.Fatalf("denial reason missing: %#v", first)
	}
}

func TestBeforeToolCallbackDeniesBatchOverLimit(t *testing.T) {
	one := 1
	pol, err := policy.Compile(config.ResolvePolicy(config.Policy{}, &config.Policy{Limits: config.Limits{
		Tools: config.ToolLimitConfig{Limits: config.UnitLimits{MaxBatchSize: &one}},
	}}), nil)
	if err != nil {
		t.Fatal(err)
	}
	c := &llmagent.Config{}
	addCallbacks(&config.Config{}, config.Agent{}, nil, nil, pol, c)
	args := map[string]any{"requests": []any{map[string]any{"path": "a"}, map[string]any{"path": "b"}}}
	before, err := c.BeforeToolCallbacks[0](&contextTestAgentContext{ContextMock: &agent.ContextMock{}}, namedTool("fs_read"), args)
	if err != nil {
		t.Fatal(err)
	}
	if before == nil || before["status"] != "limited" || before["limit"] != "maxBatchSize" {
		t.Fatalf("before = %#v", before)
	}
}

// usageStub is a canonical session handle that reports a fixed usage snapshot.
type usageStub struct{ usage policy.Usage }

func (u *usageStub) Usage() policy.Usage       { return u.usage }
func (u *usageStub) ID() string                { return "session" }
func (u *usageStub) AppName() string           { return "app" }
func (u *usageStub) UserID() string            { return "user" }
func (u *usageStub) Events() session.Events    { return nil }
func (u *usageStub) LastUpdateTime() time.Time { return time.Time{} }
func (u *usageStub) State() session.State      { return nil }

func TestAfterModelCallbackStopsOnStepLimit(t *testing.T) {
	one := 1
	pol, err := policy.Compile(config.ResolvePolicy(config.Policy{}, &config.Policy{Limits: config.Limits{
		Turn: config.TurnLimits{MaxSteps: &one},
	}}), nil)
	if err != nil {
		t.Fatal(err)
	}
	c := &llmagent.Config{}
	// The session reports one turn step already used, so the next response
	// crosses the cap and the turn ends with a notice.
	sess := &Session{CanonicalSession: &usageStub{usage: policy.Usage{
		Turn: policy.ScopeUsage{Steps: 1, ToolCalls: map[string]int{}},
	}}}
	addCallbacks(&config.Config{}, config.Agent{}, nil, sess, pol, c)
	resp := &model.LLMResponse{Content: genai.NewContentFromText("next", genai.RoleModel)}
	out, err := c.AfterModelCallbacks[0](&contextTestAgentContext{ContextMock: &agent.ContextMock{}}, resp, nil)
	if err != nil {
		t.Fatal(err)
	}
	if out == nil || !out.TurnComplete {
		t.Fatalf("out = %#v", out)
	}
}

func TestAfterModelCallbackDropsExtraToolCalls(t *testing.T) {
	one := 1
	pol, err := policy.Compile(config.ResolvePolicy(config.Policy{}, &config.Policy{Limits: config.Limits{
		Step: config.StepLimits{MaxToolCalls: &one},
	}}), nil)
	if err != nil {
		t.Fatal(err)
	}
	c := &llmagent.Config{}
	addCallbacks(&config.Config{}, config.Agent{}, nil, nil, pol, c)
	resp := &model.LLMResponse{Content: &genai.Content{Role: genai.RoleModel, Parts: []*genai.Part{
		{FunctionCall: &genai.FunctionCall{ID: "1", Name: "fs_read"}},
		{FunctionCall: &genai.FunctionCall{ID: "2", Name: "fs_read"}},
	}}}
	out, err := c.AfterModelCallbacks[0](&contextTestAgentContext{ContextMock: &agent.ContextMock{}}, resp, nil)
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	for _, part := range out.Content.Parts {
		if part.FunctionCall != nil {
			calls++
		}
	}
	if calls != 1 {
		t.Fatalf("calls = %d, want 1", calls)
	}
	if len(resp.Content.Parts) != 2 {
		t.Fatal("original response was mutated")
	}
}

// A lines trim must fire on the real AfterTool input: a result map whose
// items carry multi-line text. The aggregate JSON encoding is one line, so the
// line count has to be taken from the item text, not from the blob.
func TestAfterToolTrimLineUnitThroughCallback(t *testing.T) {
	pol, err := policy.Compile(config.ResolvePolicy(config.Policy{}, &config.Policy{
		Limits: config.Limits{Tools: config.ToolLimitConfig{Limits: config.UnitLimits{MaxOutputTokens: intp(500)}}},
		Trim:   config.Trim{Tools: &config.TrimSpec{Unit: "lines", First: 2}},
	}), policy.Tokenizer())
	if err != nil {
		t.Fatal(err)
	}
	c := &llmagent.Config{}
	addCallbacks(&config.Config{}, config.Agent{}, nil, nil, pol, c)
	content := strings.Join([]string{"a", "b", "c", "d", "e"}, "\n")
	result := map[string]any{"results": []any{
		map[string]any{"index": 0, "path": "a.txt", "status": "ok", "content": content},
	}}
	args := map[string]any{"requests": []any{map[string]any{"path": "a.txt"}}}
	after, err := c.AfterToolCallbacks[0](&contextTestAgentContext{ContextMock: &agent.ContextMock{}}, namedTool("fs_read"), args, result, nil)
	if err != nil {
		t.Fatal(err)
	}
	if after == nil {
		t.Fatal("line trim did not fire on the real AfterTool input")
	}
	item := after["results"].([]any)[0].(map[string]any)
	if item["content"] != "a\nb\n" {
		t.Fatalf("content = %q, want first two lines", item["content"])
	}
	if item["truncated"] != true || item["note"] == "" {
		t.Fatalf("trim metadata = %#v", item)
	}
}

// A Trim verdict is decision data, not just a notice: Remaining says how much
// was discarded and Offset where the next page starts. The model must see
// both, or a trimmed read cannot be resumed in one follow-up call.
func TestTrimToolResultReportsResumePoint(t *testing.T) {
	pol, err := policy.Compile(config.ResolvePolicy(config.Policy{}, &config.Policy{
		Limits: config.Limits{Tools: config.ToolLimitConfig{Limits: config.UnitLimits{MaxOutputTokens: intp(500)}}},
		Trim:   config.Trim{Tools: &config.TrimSpec{Unit: "lines", First: 2}},
	}), policy.Tokenizer())
	if err != nil {
		t.Fatal(err)
	}
	content := strings.Join([]string{"a", "b", "c", "d", "e"}, "\n")
	result := map[string]any{"results": []any{
		map[string]any{"index": 0, "path": "a.txt", "status": "ok", "startLine": 3, "content": content},
	}}
	trimmed := trimToolResult(t.Context(), pol, "fs_read", result)
	if trimmed == nil {
		t.Fatal("line trim did not fire")
	}
	item := trimmed["results"].([]any)[0].(map[string]any)
	if item["truncated"] != true {
		t.Fatalf("item = %#v", item)
	}
	note, _ := item["note"].(string)
	// 5 lines in, 2 kept, 3 discarded; the next read resumes at line 5
	// (startLine 3 + 2 kept) and 3 lines remain.
	if !strings.Contains(note, "3 lines remaining") {
		t.Fatalf("notice does not report what remains: %q", note)
	}
	if !strings.Contains(note, "Resume with startLine 5") {
		t.Fatalf("notice does not report the resume point: %q", note)
	}
}

// A dropped parallel tool call is a Trim on the step scope. The notice must
// tell the model how many calls were dropped and that it can re-request them.
func TestTrimResponseCallsReportsDroppedCount(t *testing.T) {
	pol := trimPolicy(t, 500)
	resp := &model.LLMResponse{Content: &genai.Content{Role: genai.RoleModel, Parts: []*genai.Part{
		{FunctionCall: &genai.FunctionCall{ID: "1", Name: "fs_read"}},
		{FunctionCall: &genai.FunctionCall{ID: "2", Name: "fs_read"}},
		{FunctionCall: &genai.FunctionCall{ID: "3", Name: "fs_read"}},
	}}}
	out := trimResponseCalls(t.Context(), pol, resp, 1)
	var note string
	for _, part := range out.Content.Parts {
		if part.FunctionCall == nil {
			note = part.Text
		}
	}
	if !strings.Contains(note, "kept 1 of 3") {
		t.Fatalf("notice does not report how many calls were dropped: %q", note)
	}
}

var _ tool.Tool = namedTool("")

// A results item with two string fields each under the tool cap must still be
// bounded as a whole: per-field checks alone let N fields hold N times the cap.
func TestTrimToolResultBoundsItemAggregate(t *testing.T) {
	pol, err := policy.Compile(config.ResolvePolicy(config.Policy{}, &config.Policy{
		Limits: config.Limits{Tools: config.ToolLimitConfig{Limits: config.UnitLimits{MaxOutputTokens: intp(20)}}},
	}), policy.Tokenizer())
	if err != nil {
		t.Fatal(err)
	}
	big := strings.Repeat("word ", 12) // under the cap on its own, twice the cap together
	result := map[string]any{"results": []any{
		map[string]any{"index": 0, "content": big, "output": big},
	}}
	trimmed := trimToolResult(t.Context(), pol, "fs_read", result)
	if trimmed == nil {
		t.Fatal("item aggregate over the cap was not trimmed")
	}
	item := trimmed["results"].([]any)[0].(map[string]any)
	total := item["content"].(string) + "\n" + item["output"].(string)
	count, err := policy.Tokenizer().CountTokens(t.Context(), total)
	if err != nil {
		t.Fatal(err)
	}
	if count > 20 {
		t.Fatalf("item fields still %d tokens after aggregate trim: %q", count, total)
	}
	if item["truncated"] != true || item["note"] == nil {
		t.Fatalf("trim metadata missing: %#v", item)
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
