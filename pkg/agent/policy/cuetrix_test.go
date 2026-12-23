package policy

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"cuelang.org/go/cue"
	"cuelang.org/go/cue/cuecontext"
	"cuelang.org/go/cue/load"
	"google.golang.org/adk/v2/model"
	"google.golang.org/genai"

	"github.com/verdverm/veg/pkg/agent/config"
)

// The cuetrix driver runs the CUE-generated matrix in testdata/first.cue.
// Cases are written there as data (axes + comprehensions); this file only maps
// each case's op onto a policy method and compares the returned verdict.

// caseIn is one decoded entry from the CUE `tests` list.
type caseIn struct {
	Name   string        `json:"name"`
	Policy config.Policy `json:"policy"`
	Call   caseCall      `json:"call"`
	Expect caseExpect    `json:"expect"`
}

type caseCall struct {
	Op        string    `json:"op"`
	Tool      string    `json:"tool"`
	Resource  string    `json:"resource"`
	Resources []string  `json:"resources"`
	ArgsKind  string    `json:"argsKind"`
	Text      string    `json:"text"`
	N         int       `json:"n"`
	Calls     int       `json:"calls"`
	Cand      int       `json:"candidatesTokens"`
	Thought   int       `json:"thoughtTokens"`
	Usage     caseUsage `json:"usage"`
}

type caseUsage struct {
	Session caseScope `json:"session"`
	Turn    caseScope `json:"turn"`
}

type caseScope struct {
	Turns        int            `json:"turns"`
	Steps        int            `json:"steps"`
	Calls        int            `json:"calls"`
	OutputTokens int            `json:"outputTokens"`
	ToolCalls    map[string]int `json:"toolCalls"`
}

// caseExpect is a verdict expectation. Just like the CUE #V definition, an
// unset field is not asserted; Rule is a pointer so "" can assert "no pattern".
type caseExpect struct {
	Kind        string  `json:"kind"`
	Scope       string  `json:"scope"`
	Limit       string  `json:"limit"`
	Rule        *string `json:"rule"`
	Resource    string  `json:"resource"`
	BatchSize   *int    `json:"batchSize"`
	Keep        *int    `json:"keep"`
	Remaining   *int    `json:"remaining"`
	KeptCount   *int    `json:"keptCount"`
	DeniedCount *int    `json:"deniedCount"`
	DetailHas   string  `json:"detailHas"`
	NoticeHas   string  `json:"noticeHas"`
	NoticeNo    string  `json:"noticeNo"`
}

func (s caseScope) usage() ScopeUsage {
	calls := make(map[string]int, len(s.ToolCalls))
	for name, n := range s.ToolCalls {
		calls[name] = n
	}
	return ScopeUsage{Turns: s.Turns, Steps: s.Steps, Calls: s.Calls, OutputTokens: s.OutputTokens, ToolCalls: calls}
}

func (u caseUsage) usage() Usage {
	return Usage{Session: u.Session.usage(), Turn: u.Turn.usage()}
}

// loadCases evaluates testdata/first.cue and decodes its `tests` list.
func loadCases(t *testing.T) []caseIn {
	t.Helper()
	ctx := cuecontext.New()
	bi := load.Instances([]string{"testdata/first.cue"}, nil)[0]
	if bi.Err != nil {
		t.Fatalf("loading testdata/first.cue: %v", bi.Err)
	}
	val := ctx.BuildInstance(bi)
	if val.Err() != nil {
		t.Fatalf("building testdata/first.cue: %v", val.Err())
	}
	tests := val.LookupPath(cue.ParsePath("tests"))
	if tests.Err() != nil {
		t.Fatalf("no tests list: %v", tests.Err())
	}
	cases := []caseIn{}
	if err := tests.Decode(&cases); err != nil {
		t.Fatalf("decoding cases: %v", err)
	}
	if len(cases) == 0 {
		t.Fatal("testdata/first.cue produced no cases")
	}
	return cases
}

func TestCuetrixMatrix(t *testing.T) {
	cases := loadCases(t)
	seen := map[string]bool{}
	for _, tc := range cases {
		if seen[tc.Name] {
			t.Fatalf("duplicate case name %q", tc.Name)
		}
		seen[tc.Name] = true
		t.Run(tc.Name, func(t *testing.T) { runCase(t, tc) })
	}
}

// runCase compiles the case policy and dispatches its op. Every op returns a
// Verdict except batchSize, which returns an int.
func runCase(t *testing.T, tc caseIn) {
	t.Helper()
	p, err := Compile(config.ResolvePolicy(config.Policy{}, &tc.Policy), localTokens(t))
	if err != nil {
		t.Fatalf("compiling policy: %v", err)
	}
	u := tc.Call.Usage.usage()
	if tc.Call.Op == "batchSize" {
		got := p.BatchSize(tc.Call.Tool, tc.Call.N)
		if tc.Expect.BatchSize == nil || got != *tc.Expect.BatchSize {
			t.Fatalf("BatchSize = %d, want %v", got, tc.Expect.BatchSize)
		}
		return
	}
	v, plan := apply(t, p, tc.Call, u)
	checkVerdict(t, tc.Expect, v)
	if plan != nil {
		if tc.Expect.KeptCount != nil && len(plan.Kept) != *tc.Expect.KeptCount {
			t.Fatalf("plan kept = %v, want %d", plan.Kept, *tc.Expect.KeptCount)
		}
		if tc.Expect.DeniedCount != nil && len(plan.Denied) != *tc.Expect.DeniedCount {
			t.Fatalf("plan denied = %v, want %d", plan.Denied, *tc.Expect.DeniedCount)
		}
	}
}

// apply invokes the policy method named by the case op.
func apply(t *testing.T, p *Policy, call caseCall, u Usage) (Verdict, *BatchPlan) {
	t.Helper()
	switch call.Op {
	case "authorize":
		return p.Authorize(call.Tool, call.Resource), nil
	case "checkBatch":
		return p.CheckBatch(call.Tool, call.N, u), nil
	case "checkSession":
		return p.CheckSession(u), nil
	case "checkModelResponse":
		return p.CheckModelResponse(response(call), u), nil
	case "checkToolLimits":
		return p.CheckToolLimits(call.Tool, call.N, u), nil
	case "checkToolCall":
		return p.CheckToolCall(call.Tool, batchArgs(call), u)
	case "checkToolResult":
		return p.CheckToolResult(context.Background(), call.Tool, call.Text), nil
	case "limitText":
		return p.OutputTokens(context.Background(), "step", "", call.Text), nil
	default:
		t.Fatalf("unknown op %q", call.Op)
		return Verdict{}, nil
	}
}

// response builds an LLMResponse with text, requested calls, and provider
// usage metadata when the case supplies them.
func response(call caseCall) *model.LLMResponse {
	parts := []*genai.Part{}
	if call.Text != "" {
		parts = append(parts, &genai.Part{Text: call.Text})
	}
	for i := 0; i < call.Calls; i++ {
		parts = append(parts, callPart(fmt.Sprintf("%d", i), "fs_read"))
	}
	resp := &model.LLMResponse{Content: &genai.Content{Role: genai.RoleModel, Parts: parts}}
	if call.Cand > 0 || call.Thought > 0 {
		resp.UsageMetadata = &genai.GenerateContentResponseUsageMetadata{
			CandidatesTokenCount: int32(call.Cand),
			ThoughtsTokenCount:   int32(call.Thought),
		}
	}
	return resp
}

// batchArgs builds the tool call arguments for one batch of resources.
func batchArgs(call caseCall) map[string]any {
	if call.ArgsKind == "notList" {
		return map[string]any{"requests": "x"}
	}
	field := "path"
	switch call.Tool {
	case "exec":
		field = "script"
	case "fs_glob":
		field = "glob"
	}
	reqs := make([]any, 0, len(call.Resources))
	for _, r := range call.Resources {
		reqs = append(reqs, map[string]any{field: r})
	}
	if call.ArgsKind == "badItem" && len(reqs) > 0 {
		reqs[0] = "not-an-object"
	}
	return map[string]any{"requests": reqs}
}

func checkVerdict(t *testing.T, exp caseExpect, v Verdict) {
	t.Helper()
	if v.Kind.String() != exp.Kind {
		t.Fatalf("kind = %s, want %s (verdict = %+v)", v.Kind, exp.Kind, v)
	}
	if exp.Scope != "" && v.Scope != exp.Scope {
		t.Fatalf("scope = %q, want %q (verdict = %+v)", v.Scope, exp.Scope, v)
	}
	if exp.Limit != "" && v.Limit != exp.Limit {
		t.Fatalf("limit = %q, want %q (verdict = %+v)", v.Limit, exp.Limit, v)
	}
	if exp.Rule != nil && v.Rule.Pattern != *exp.Rule {
		t.Fatalf("rule = %q, want %q (verdict = %+v)", v.Rule.Pattern, *exp.Rule, v)
	}
	if exp.Resource != "" && v.Resource != exp.Resource {
		t.Fatalf("resource = %q, want %q (verdict = %+v)", v.Resource, exp.Resource, v)
	}
	if exp.Keep != nil && v.Keep != *exp.Keep {
		t.Fatalf("keep = %d, want %d (verdict = %+v)", v.Keep, *exp.Keep, v)
	}
	if exp.Remaining != nil && v.Remaining != *exp.Remaining {
		t.Fatalf("remaining = %d, want %d (verdict = %+v)", v.Remaining, *exp.Remaining, v)
	}
	if exp.DetailHas != "" && !strings.Contains(v.Detail, exp.DetailHas) {
		t.Fatalf("detail = %q missing %q", v.Detail, exp.DetailHas)
	}
	if exp.NoticeHas != "" && !strings.Contains(v.Notice, exp.NoticeHas) {
		t.Fatalf("notice = %q missing %q", v.Notice, exp.NoticeHas)
	}
	if exp.NoticeNo != "" && strings.Contains(v.Notice, exp.NoticeNo) {
		t.Fatalf("notice = %q contains forbidden %q", v.Notice, exp.NoticeNo)
	}
}
