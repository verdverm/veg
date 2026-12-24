package exec

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"google.golang.org/adk/v2/agent"

	"github.com/verdverm/veg/pkg/agent/config"
	"github.com/verdverm/veg/pkg/agent/consts"
	"github.com/verdverm/veg/pkg/agent/policy"
	"github.com/verdverm/veg/pkg/agent/services/environ"
)

func TestExecPerStepEnvRefreshAndPreExecDenial(t *testing.T) {
	pol, err := policy.Compile(config.Policy{Permissions: config.Permissions{
		"exec": {
			Features: config.ExecFeatures{AllowExpansions: true},
			Patterns: []config.PermissionPattern{
				{Pattern: `.*`, Effect: config.PermissionAllow},
				{Pattern: `^touch`, Effect: config.PermissionDenyStrict},
			},
		},
	}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	state := &testState{map[string]any{"currEnv": "v0"}}
	var seenURIs []string
	var ranScripts []string
	lookup := func(_ context.Context, uri string) ([]string, error) {
		seenURIs = append(seenURIs, uri)
		if uri == "v1" {
			return []string{"CMD=touch"}, nil
		}
		return []string{"CMD=echo"}, nil
	}
	run := func(_ context.Context, _ string, scripts []string, _ func(int, string)) (environ.ExecBatchResponse, error) {
		ranScripts = append(ranScripts, scripts[0])
		next := "v1"
		if scripts[0] != "echo a" {
			next = "v2"
		}
		return environ.ExecBatchResponse{NextUri: next, Results: []environ.ExecResponse{{Status: consts.StatusOK, NextUri: next}}}, nil
	}
	built, err := execWithRunnerAndEnv("exec", "", pol, nil, nil, run, lookup)
	if err != nil {
		t.Fatal(err)
	}
	got, err := invoke(t, built.(interface {
		Run(agent.Context, any) (map[string]any, error)
	}), &testCtx{ContextMock: &agent.ContextMock{}, state: state}, ExecArgs{Requests: []ExecRequest{{Script: "echo a"}, {Script: "$CMD marker"}, {Script: "echo c"}}})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(seenURIs, []string{"v0", "v1"}) {
		t.Fatalf("env lookups = %v, want [v0 v1]", seenURIs)
	}
	if !reflect.DeepEqual(ranScripts, []string{"echo a"}) {
		t.Fatalf("executed scripts = %v, want only first script", ranScripts)
	}
	if got["status"] != consts.StatusDenied || state.values["currEnv"] != "v1" {
		t.Fatalf("status=%v currEnv=%v, want denied and v1", got["status"], state.values["currEnv"])
	}
	item1 := got["results"].([]any)[1].(map[string]any)
	trMap, _ := item1["trace"].(map[string]any)
	if trMap == nil || trMap["stage"] != "expanded_pattern" {
		t.Fatalf("trace map = %#v, full item=%#v", trMap, item1)
	}
	errText := got["error"].(string)
	if !strings.Contains(errText, "trace:") || !strings.Contains(errText, "request 2/3 (1 prior script(s) ran and published)") {
		t.Fatalf("denial message missing rich trace summary: %q", errText)
	}
}
