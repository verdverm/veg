package agents

import (
	"github.com/verdverm/veg/pkg/agent/config"
	"github.com/verdverm/veg/pkg/agent/tools/limits"
	"github.com/verdverm/veg/pkg/agent/tools/permissions"
	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/agent/llmagent"
	"google.golang.org/adk/v2/tool"
	"testing"
)

type namedTool string

func (n namedTool) Name() string      { return string(n) }
func (namedTool) Description() string { return "" }
func (namedTool) IsLongRunning() bool { return false }
func TestPermissionCallbacksPreserveFilteredResults(t *testing.T) {
	p, _ := permissions.Compile(config.Permissions{
		"fs_*":    {Patterns: []config.PermissionPattern{{Pattern: "**", Effect: config.PermissionAllow}}},
		"fs_read": {Patterns: []config.PermissionPattern{{Pattern: ".env*", Effect: config.PermissionDenyFilter}}},
	}, nil)
	c := &llmagent.Config{}
	limitPolicy, _ := limits.Compile(config.DefaultLimits(), config.Guidance{}, limits.Tokenizer())
	addCallbacks(&config.Config{}, config.Agent{}, nil, nil, p, limitPolicy, c)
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

var _ tool.Tool = namedTool("")
