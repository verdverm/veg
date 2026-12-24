package exec

import (
	"context"
	"fmt"
	"github.com/verdverm/veg/pkg/agent/config"
	"github.com/verdverm/veg/pkg/agent/consts"
	"github.com/verdverm/veg/pkg/agent/policy"
	"github.com/verdverm/veg/pkg/agent/services/environ"
	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/session"
	"google.golang.org/adk/v2/tool/functiontool"
	"iter"
	"slices"
	"strings"
	"testing"
	"time"
)

type testState struct{ values map[string]any }

func (s *testState) Get(k string) (any, error) {
	v, ok := s.values[k]
	if !ok {
		return nil, fmt.Errorf("missing")
	}
	return v, nil
}
func (s *testState) Set(k string, v any) error { s.values[k] = v; return nil }
func (s *testState) All() iter.Seq2[string, any] {
	return func(yield func(string, any) bool) {
		for k, v := range s.values {
			if !yield(k, v) {
				return
			}
		}
	}
}

type testCtx struct {
	*agent.ContextMock
	state        *testState
	ctx          context.Context
	invocationID string
}

func (c *testCtx) InvocationID() string {
	if c.invocationID != "" {
		return c.invocationID
	}
	return "test-invocation"
}
func (c *testCtx) State() session.State   { return c.state }
func (c *testCtx) FunctionCallID() string { return "call" }
func (c *testCtx) Deadline() (time.Time, bool) {
	if c.ctx != nil {
		return c.ctx.Deadline()
	}
	return time.Time{}, false
}
func (c *testCtx) Done() <-chan struct{} {
	if c.ctx != nil {
		return c.ctx.Done()
	}
	return nil
}
func (c *testCtx) Err() error {
	if c.ctx != nil {
		return c.ctx.Err()
	}
	return nil
}
func (c *testCtx) Value(key any) any {
	if c.ctx != nil {
		return c.ctx.Value(key)
	}
	return nil
}
func testPolicy(t *testing.T, effect config.PermissionEffect) *policy.Policy {
	t.Helper()
	p, e := policy.Compile(config.Policy{Permissions: config.Permissions{
		"fs_*": {Patterns: []config.PermissionPattern{
			{Pattern: "**", Effect: config.PermissionAllow},
			{Pattern: "**/.env*", Effect: effect},
		}},
	}}, nil)
	if e != nil {
		t.Fatal(e)
	}
	return p
}
func invoke(t *testing.T, tool interface {
	Run(agent.Context, any) (map[string]any, error)
}, ctx agent.Context, args ExecArgs) (map[string]any, error) {
	t.Helper()
	return tool.Run(ctx, map[string]any{"requests": args.Requests, "timeoutSeconds": args.TimeoutSeconds})
}
func TestStrictExecDoesNotPublish(t *testing.T) {
	state := &testState{map[string]any{"currEnv": "v0"}}
	run := func(context.Context, string, []string, func(int, string)) (environ.ExecBatchResponse, error) {
		return environ.ExecBatchResponse{NextUri: "v2", ChangedPaths: []string{"/ok", "/.env"}, Results: []environ.ExecResponse{{Status: "ok", NextUri: "v1"}, {Status: "ok", NextUri: "v2"}}}, nil
	}
	built, e := execWithRunner("exec", "", testPolicy(t, config.PermissionDenyStrict), nil, nil, run)
	if e != nil {
		t.Fatal(e)
	}
	got, err := invoke(t, built.(interface {
		Run(agent.Context, any) (map[string]any, error)
	}), &testCtx{ContextMock: &agent.ContextMock{}, state: state}, ExecArgs{Requests: []ExecRequest{{Script: "a"}, {Script: "b"}}})
	if err != nil {
		t.Fatal(err)
	}
	if state.values["currEnv"] != "v0" {
		t.Fatalf("environment = %v", state.values["currEnv"])
	}
	if !strings.Contains(got["error"].(string), "not published") {
		t.Fatalf("result = %+v", got)
	}
}

// A post-exec permission refusal is a denial, not a generic error: the item
// and the batch carry status "denied" so the model sees the same shape as a
// hook-caught denial.
func TestExecDenialCarriesDeniedStatus(t *testing.T) {
	state := &testState{map[string]any{"currEnv": "v0"}}
	run := func(context.Context, string, []string, func(int, string)) (environ.ExecBatchResponse, error) {
		return environ.ExecBatchResponse{NextUri: "v1", ChangedPaths: []string{"/.env"}, Results: []environ.ExecResponse{{Status: "ok"}}}, nil
	}
	built, e := execWithRunner("exec", "", testPolicy(t, config.PermissionDenyStrict), nil, nil, run)
	if e != nil {
		t.Fatal(e)
	}
	got, err := invoke(t, built.(interface {
		Run(agent.Context, any) (map[string]any, error)
	}), &testCtx{ContextMock: &agent.ContextMock{}, state: state}, ExecArgs{Requests: []ExecRequest{{Script: "a"}}})
	if err != nil {
		t.Fatal(err)
	}
	if got["status"] != consts.StatusDenied {
		t.Fatalf("batch status = %v, want denied: %#v", got["status"], got)
	}
	items, _ := got["results"].([]any)
	if len(items) == 0 {
		t.Fatalf("results missing: %#v", got)
	}
	if item := items[0].(map[string]any); item["status"] != consts.StatusDenied {
		t.Fatalf("item status = %v, want denied: %#v", item["status"], item)
	}
}

func TestAllowedExecPublishes(t *testing.T) {
	state := &testState{map[string]any{"currEnv": "v0"}}
	run := func(context.Context, string, []string, func(int, string)) (environ.ExecBatchResponse, error) {
		return environ.ExecBatchResponse{NextUri: "v1", ChangedPaths: []string{"/ok"}, Results: []environ.ExecResponse{{Status: "ok"}}}, nil
	}
	built, _ := execWithRunner("exec", "", testPolicy(t, config.PermissionDenyStrict), nil, nil, run)
	_, err := invoke(t, built.(interface {
		Run(agent.Context, any) (map[string]any, error)
	}), &testCtx{ContextMock: &agent.ContextMock{}, state: state}, ExecArgs{Requests: []ExecRequest{{Script: "ok"}}})
	if err != nil {
		t.Fatal(err)
	}
	if state.values["currEnv"] != "v1" {
		t.Fatalf("environment = %v", state.values["currEnv"])
	}
}
func TestFilteredExecStopsAndPublishesOnlyAllowed(t *testing.T) {
	state := &testState{map[string]any{"currEnv": "v0"}}
	var inputs []string
	run := func(_ context.Context, env string, scripts []string, _ func(int, string)) (environ.ExecBatchResponse, error) {
		inputs = append(inputs, env+":"+scripts[0])
		r := environ.ExecResponse{Status: "ok", NextUri: env + "x"}
		if scripts[0] == "bad" {
			r.ChangedPaths = []string{"/.env"}
		}
		return environ.ExecBatchResponse{NextUri: r.NextUri, ChangedPaths: r.ChangedPaths, Results: []environ.ExecResponse{r}}, nil
	}
	got, err := execFiltered(&testCtx{ContextMock: &agent.ContextMock{}, state: state}, "exec", "v0", []string{"ok", "bad", "later"}, 1, testPolicy(t, config.PermissionDenyFilter), nil, run)
	if err != nil {
		t.Fatal(err)
	}
	if len(inputs) != 2 || inputs[0] != "v0:ok" || inputs[1] != "v0x:bad" {
		t.Fatalf("execution = %v", inputs)
	}
	if state.values["currEnv"] != "v0x" {
		t.Fatalf("published = %v", state.values["currEnv"])
	}
	if got.Results[2].Status != consts.StatusNotRun || !strings.Contains(got.Results[1].Error, "not published") {
		t.Fatalf("results = %+v", got)
	}
}

var _ = functiontool.Config{}

func TestFilteredExecProgressAndEmptyResponse(t *testing.T) {
	state := &testState{map[string]any{"currEnv": "v0"}}
	var events []string
	progress := func(_ string, index, _ int, status string) {
		events = append(events, fmt.Sprintf("%d:%s", index, status))
	}
	run := func(_ context.Context, _ string, _ []string, _ func(int, string)) (environ.ExecBatchResponse, error) {
		return environ.ExecBatchResponse{NextUri: "v1", ChangedPaths: []string{"/.env"}, Results: []environ.ExecResponse{{Status: "ok"}}}, nil
	}
	got, err := execFiltered(&testCtx{ContextMock: &agent.ContextMock{}, state: state}, "exec", "v0", []string{"bad", "later"}, 1, testPolicy(t, config.PermissionDenyFilter), progress, run)
	if err != nil {
		t.Fatal(err)
	}
	if got.Results[0].Status != consts.StatusDenied || got.Results[1].Status != consts.StatusNotRun {
		t.Fatalf("results = %+v", got)
	}
	if !slices.Contains(events, "0:denied") || state.values["currEnv"] != "v0" {
		t.Fatalf("events = %v, state = %v", events, state.values)
	}

	run = func(context.Context, string, []string, func(int, string)) (environ.ExecBatchResponse, error) {
		return environ.ExecBatchResponse{NextUri: "v1"}, nil
	}
	_, err = execFiltered(&testCtx{ContextMock: &agent.ContextMock{}, state: state}, "exec", "v0", []string{"ok"}, 1, testPolicy(t, config.PermissionDenyFilter), nil, run)
	if err == nil || !strings.Contains(err.Error(), "0 results") || state.values["currEnv"] != "v0" {
		t.Fatalf("empty response error = %v, state = %v", err, state.values)
	}
}

func TestFilteredExecTimeoutAndCancellation(t *testing.T) {
	for _, tc := range []struct {
		name    string
		timeout int
		cancel  bool
	}{{"explicit timeout", 1, false}, {"cancellation", 0, true}} {
		t.Run(tc.name, func(t *testing.T) {
			state := &testState{map[string]any{"currEnv": "v0"}}
			parent, cancel := context.WithCancel(context.Background())
			defer cancel()
			ctx := &testCtx{ctx: parent, state: state}
			var events []string
			run := func(ctx context.Context, _ string, _ []string, _ func(int, string)) (environ.ExecBatchResponse, error) {
				if tc.cancel {
					cancel()
					<-ctx.Done()
				} else {
					select {
					case <-ctx.Done():
					case <-time.After(2 * time.Second):
						t.Fatal("runner did not receive timeout context")
					}
				}
				return environ.ExecBatchResponse{NextUri: "v1", ChangedPaths: []string{"/.env"}, Results: []environ.ExecResponse{{Status: consts.StatusRunning}}}, ctx.Err()
			}
			got, err := execFiltered(ctx, "exec", "v0", []string{"wait", "later"}, tc.timeout, testPolicy(t, config.PermissionDenyFilter), func(_ string, index, _ int, status string) {
				events = append(events, fmt.Sprintf("%d:%s", index, status))
			}, run)
			if err != nil {
				t.Fatal(err)
			}
			if got.Status != consts.StatusInterrupted || got.Results[0].Status != consts.StatusInterrupted || got.Results[1].Status != consts.StatusNotRun || state.values["currEnv"] != "v0" {
				t.Fatalf("results = %+v, state = %v", got, state.values)
			}
			if !slices.Contains(events, "0:interrupted") {
				t.Fatalf("events = %v", events)
			}
		})
	}
}

func TestFilteredExecDefaultTimeout(t *testing.T) {
	state := &testState{map[string]any{"currEnv": "v0"}}
	run := func(ctx context.Context, _ string, _ []string, _ func(int, string)) (environ.ExecBatchResponse, error) {
		deadline, ok := ctx.Deadline()
		if !ok {
			t.Fatal("default deadline missing")
		}
		if remaining := time.Until(deadline); remaining <= 0 || remaining > defaultTimeout {
			t.Fatalf("remaining default timeout = %v", remaining)
		}
		return environ.ExecBatchResponse{NextUri: "v0", Results: []environ.ExecResponse{{Status: "ok"}}}, nil
	}
	if _, err := execFiltered(&testCtx{ContextMock: &agent.ContextMock{}, state: state}, "exec", "v0", []string{"ok"}, 0, testPolicy(t, config.PermissionDenyFilter), nil, run); err != nil {
		t.Fatal(err)
	}
}

// Tool results are not trimmed here: the AfterTool hook owns the decision.
// The tool must return the original streams, status, and error so callers
// higher up can see what there is before limiting it.
func TestExecResultsKeepOriginalStreams(t *testing.T) {
	resp := environ.ExecBatchResponse{Results: []environ.ExecResponse{{
		Status:   "error",
		ExitCode: 2,
		Stdout:   "one two three four five six seven eight nine ten",
		Stderr:   "eleven twelve thirteen fourteen fifteen sixteen",
	}}}
	item := execResultsFromResponse(resp).Results[0]
	if item.Stdout != "one two three four five six seven eight nine ten" {
		t.Fatalf("stdout changed: %q", item.Stdout)
	}
	if item.Stderr != "eleven twelve thirteen fourteen fifteen sixteen" {
		t.Fatalf("stderr dropped or changed: %q", item.Stderr)
	}
	if item.Status != "error" || item.ExitCode != 2 {
		t.Fatalf("status lost: %+v", item)
	}
	if item.Truncated || item.Note != "" {
		t.Fatalf("tool truncated its own output: %+v", item)
	}
}
