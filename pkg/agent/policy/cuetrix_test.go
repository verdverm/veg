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

// cuetrix is the CUE-driven matrix driver: the case list lives in
// testdata/first.cue and is enumerated there, so adding a CUE value to a sweep
// adds cases without touching this file. The loader is used directly, without
// the veg runtime.

// testCase is one CUE test entry, decoded into the real policy config plus
// extra fields describing the check to run and what to expect.
type testCall struct {
	Op       string    `json:"op"`
	Tool     string    `json:"tool,omitempty"`
	Resource string    `json:"resource,omitempty"`
	Text     string    `json:"text,omitempty"`
	N        int       `json:"n"`
	Calls    int       `json:"calls"`
	Cand     int       `json:"candidatesTokens"`
	Thought  int       `json:"thoughtTokens"`
	Usage    testUsage `json:"usage"`
}

type testUsage struct {
	Session testScopeUsage `json:"session"`
	Turn    testScopeUsage `json:"turn"`
}

type testScopeUsage struct {
	Turns        int `json:"turns"`
	Steps        int `json:"steps"`
	Calls        int `json:"calls"`
	OutputTokens int `json:"outputTokens"`
}

func (u testScopeUsage) usage() ScopeUsage {
	return ScopeUsage{
		Turns:        u.Turns,
		Steps:        u.Steps,
		Calls:        u.Calls,
		OutputTokens: u.OutputTokens,
		ToolCalls:    map[string]int{},
	}
}

// expectations: empty strings and false mean "not asserted". rule: "" on a
// permission case means no configured rule should be matched.
type testExpect struct {
	Kind      string `json:"kind,omitempty"`
	Scope     string `json:"scope,omitempty"`
	Limit     string `json:"limit,omitempty"`
	Rule      string `json:"rule,omitempty"`
	Resource  string `json:"resource,omitempty"`
	BatchSize *int   `json:"batchSize"`
	Err       bool   `json:"err"`
	DetailHas string `json:"detailHas,omitempty"`
	NoticeHas string `json:"noticeHas,omitempty"`
	NoticeNo  string `json:"noticeNo,omitempty"`
	Keep      *int   `json:"keep"`
	Remaining *int   `json:"remaining"`
}

type testCase struct {
	Name   string        `json:"name"`
	Policy config.Policy `json:"policy"`
	Call   testCall      `json:"call"`
	Expect testExpect    `json:"expect"`
}

// loadCueMatrix decodes the `tests` list straight from the CUE source.
func loadCueMatrix(t *testing.T) []testCase {
	t.Helper()
	ctx := cuecontext.New()
	bis := load.Instances([]string{"testdata/first.cue"}, &load.Config{})
	if len(bis) != 1 {
		t.Fatalf("expected one build instance, got %d", len(bis))
	}
	bi := bis[0]
	if bi.Err != nil {
		t.Fatalf("loading testdata/first.cue: %v", bi.Err)
	}
	val := ctx.BuildInstance(bi)
	if val.Err() != nil {
		t.Fatalf("building testdata/first.cue: %v", val.Err())
	}
	tests := val.LookupPath(cue.ParsePath("tests"))
	if tests.Err() != nil {
		t.Fatalf("no tests list in testdata/first.cue: %v", tests.Err())
	}
	cases := []testCase{}
	if err := tests.Decode(&cases); err != nil {
		t.Fatalf("decoding test cases: %v", err)
	}
	if len(cases) == 0 {
		t.Fatal("no test cases decoded from testdata/first.cue")
	}
	return cases
}

// compileCase compiles the case's policy with defaults merged underneath, like
// compileLimits and compilePerms do for the hand-written tests.
func compileCase(t *testing.T, c config.Policy) *Policy {
	t.Helper()
	p, err := Compile(config.ResolvePolicy(config.Policy{}, &c), localTokens(t))
	if err != nil {
		t.Fatalf("compiling policy: %v", err)
	}
	return p
}

func TestCuetrixMatrix(t *testing.T) {
	cases := loadCueMatrix(t)
	seen := map[string]bool{}
	for _, tc := range cases {
		t.Run(tc.Name, func(t *testing.T) {
			if seen[tc.Name] {
				t.Fatalf("duplicate case name %q", tc.Name)
			}
			seen[tc.Name] = true
			runCase(t, tc)
		})
	}
}

func runCase(t *testing.T, tc testCase) {
	p := compileCase(t, tc.Policy)
	ctx := context.Background()
	call, exp := tc.Call, tc.Expect

	var v Verdict
	switch call.Op {
	case "authorize":
		v = p.Authorize(call.Tool, call.Resource)
	case "checkBatch":
		bv := p.CheckBatch(call.Tool, call.N)
		if bv.Allowed() == exp.Err {
			t.Fatalf("CheckBatch verdict = %+v, want err=%v", bv, exp.Err)
		}
		if !bv.Allowed() {
			checkStrings(t, exp, bv.Notice, bv.Notice)
		}
		return
	case "batchSize":
		got := p.BatchSize(call.Tool, call.N)
		if exp.BatchSize != nil && got != *exp.BatchSize {
			t.Fatalf("BatchSize = %d, want %d", got, *exp.BatchSize)
		}
		return
	case "checkParallelCalls":
		v = checkParallelCallsFor(p, call.N)
	case "checkSession":
		v = p.CheckSession(Usage{Session: call.Usage.Session.usage(), Turn: call.Usage.Turn.usage()})
	case "checkModelResponse":
		v = p.CheckModelResponse(makeResponse(call), Usage{Session: call.Usage.Session.usage(), Turn: call.Usage.Turn.usage()})
	case "checkToolResult":
		v = p.CheckToolResult(ctx, call.Tool, call.Text)
	case "limitItemOutput":
		v = p.CheckToolResult(ctx, call.Tool, call.Text)
		checkStrings(t, exp, v.Notice, v.Notice)
		return
	case "limitText":
		v = p.OutputTokens(ctx, "step", "", call.Text)
		checkStrings(t, exp, v.Notice, v.Notice)
		return
	default:
		t.Fatalf("unknown op %q", call.Op)
	}

	checkVerdict(t, exp, v)
}

// checkParallelCallsFor runs the step-scope row of the response check on a
// bare response that requests exactly n calls.
func checkParallelCallsFor(p *Policy, n int) Verdict {
	parts := make([]*genai.Part, 0, n)
	for i := 0; i < n; i++ {
		parts = append(parts, &genai.Part{FunctionCall: &genai.FunctionCall{ID: fmt.Sprintf("%d", i), Name: "fs_read"}})
	}
	resp := &model.LLMResponse{Content: &genai.Content{Role: genai.RoleModel, Parts: parts}}
	return p.CheckModelResponse(resp, Usage{})
}

// makeResponse builds a complete LLMResponse: text parts plus any function
// calls, with provider usage metadata when the case supplies counts.
func makeResponse(call testCall) *model.LLMResponse {
	parts := []*genai.Part{}
	if call.Text != "" && call.Text != "calls" {
		parts = append(parts, &genai.Part{Text: call.Text})
	}
	for i := 0; i < call.Calls; i++ {
		parts = append(parts, &genai.Part{FunctionCall: &genai.FunctionCall{ID: fmt.Sprintf("%d", i), Name: "fs_read"}})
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

func checkVerdict(t *testing.T, exp testExpect, v Verdict) {
	t.Helper()
	if exp.Kind != "" && v.Kind.String() != exp.Kind {
		t.Fatalf("kind = %s, want %s (verdict = %+v)", v.Kind, exp.Kind, v)
	}
	if exp.Scope != "" && v.Scope != exp.Scope {
		t.Fatalf("scope = %q, want %q", v.Scope, exp.Scope)
	}
	if exp.Limit != "" && v.Limit != exp.Limit {
		t.Fatalf("limit = %q, want %q", v.Limit, exp.Limit)
	}
	// On permission cases rule "" means no configured rule matched; limit
	// cases carry no rule at all.
	if v.Rule.Pattern != exp.Rule {
		t.Fatalf("rule = %q, want %q (verdict = %+v)", v.Rule.Pattern, exp.Rule, v)
	}
	if exp.Resource != "" && v.Resource != exp.Resource {
		t.Fatalf("resource = %q, want %q", v.Resource, exp.Resource)
	}
	if exp.Keep != nil && v.Keep != *exp.Keep {
		t.Fatalf("keep = %d, want %d", v.Keep, *exp.Keep)
	}
	if exp.Remaining != nil && v.Remaining != *exp.Remaining {
		t.Fatalf("remaining = %d, want %d", v.Remaining, *exp.Remaining)
	}
	checkStrings(t, exp, v.Detail, v.Notice)
}

func checkStrings(t *testing.T, exp testExpect, detail, notice string) {
	t.Helper()
	if exp.DetailHas != "" && !strings.Contains(detail, exp.DetailHas) {
		t.Fatalf("detail = %q missing %q (notice = %q)", detail, exp.DetailHas, notice)
	}
	if exp.NoticeHas != "" && !strings.Contains(notice, exp.NoticeHas) {
		t.Fatalf("notice = %q missing %q", notice, exp.NoticeHas)
	}
	if exp.NoticeNo != "" && strings.Contains(notice, exp.NoticeNo) {
		t.Fatalf("notice = %q contains forbidden %q", notice, exp.NoticeNo)
	}
}
