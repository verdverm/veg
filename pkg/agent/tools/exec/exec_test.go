package exec

import (
	"context"
	"fmt"
	"github.com/verdverm/veg/pkg/agent/config"
	"github.com/verdverm/veg/pkg/agent/services/environ"
	"github.com/verdverm/veg/pkg/agent/tools/permissions"
	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/session"
	"google.golang.org/adk/v2/tool/functiontool"
	"iter"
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
	state *testState
}

func (c *testCtx) State() session.State        { return c.state }
func (c *testCtx) FunctionCallID() string      { return "call" }
func (c *testCtx) Deadline() (time.Time, bool) { return time.Time{}, false }
func (c *testCtx) Done() <-chan struct{}       { return nil }
func (c *testCtx) Err() error                  { return nil }
func (c *testCtx) Value(key any) any           { return nil }
func testPolicy(t *testing.T, effect config.PermissionEffect) *permissions.Policy {
	t.Helper()
	p, e := permissions.Compile(config.Permissions{
		"fs_*": {Patterns: []config.PermissionPattern{
			{Pattern: "**", Effect: config.PermissionAllow},
			{Pattern: "**/.env*", Effect: effect},
		}},
	}, nil)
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
	built, e := execWithRunner("exec", "", testPolicy(t, config.PermissionDenyStrict), nil, run)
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
func TestAllowedExecPublishes(t *testing.T) {
	state := &testState{map[string]any{"currEnv": "v0"}}
	run := func(context.Context, string, []string, func(int, string)) (environ.ExecBatchResponse, error) {
		return environ.ExecBatchResponse{NextUri: "v1", ChangedPaths: []string{"/ok"}, Results: []environ.ExecResponse{{Status: "ok"}}}, nil
	}
	built, _ := execWithRunner("exec", "", testPolicy(t, config.PermissionDenyStrict), nil, run)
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
	got, err := execFiltered(&testCtx{ContextMock: &agent.ContextMock{}, state: state}, "exec", "v0", []string{"ok", "bad", "later"}, testPolicy(t, config.PermissionDenyFilter), nil, run)
	if err != nil {
		t.Fatal(err)
	}
	if len(inputs) != 2 || inputs[0] != "v0:ok" || inputs[1] != "v0x:bad" {
		t.Fatalf("execution = %v", inputs)
	}
	if state.values["currEnv"] != "v0x" {
		t.Fatalf("published = %v", state.values["currEnv"])
	}
	if got.Results[2].Status != environ.StatusNotRun || !strings.Contains(got.Results[1].Error, "not published") {
		t.Fatalf("results = %+v", got)
	}
}

var _ = functiontool.Config{}
