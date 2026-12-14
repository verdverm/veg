package agents

import (
	"context"
	"testing"
	"time"

	"github.com/verdverm/veg/pkg/agent/config"
	"github.com/verdverm/veg/pkg/agent/tools/limits"
	"github.com/verdverm/veg/pkg/agent/tools/permissions"
	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/agent/llmagent"
	"google.golang.org/adk/v2/session"
	"google.golang.org/adk/v2/tool"
	"google.golang.org/genai"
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
	limitPolicy, _ := limits.Compile(config.DefaultLimits(), config.Guidance{}, limits.Tokenizer(), nil)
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

func TestCompileLimitsProvidesSessionFetcher(t *testing.T) {
	cfg := &config.Config{}
	cfg.Limits.Session.Limits.MaxTurns = intPtr(0)
	svc := session.InMemoryService()
	ctx := context.Background()
	created, err := svc.Create(ctx, &session.CreateRequest{AppName: "app", UserID: "user", SessionID: "session"})
	if err != nil {
		t.Fatal(err)
	}
	event := session.NewEvent(ctx, "previous")
	event.Author = "user"
	event.Content = genai.NewContentFromText("hello", genai.RoleUser)
	if err := svc.AppendEvent(ctx, created.Session, event); err != nil {
		t.Fatal(err)
	}
	policy, err := compileLimits(cfg, config.Agent{}, &Session{Service: svc})
	if err != nil {
		t.Fatal(err)
	}
	// A callback context hides the session, and its AppName/UserID/SessionID
	// come from the invocation's session. With the fetcher the stored turn is
	// still visible, so maxTurns=0 rejects it.
	inv := &sessionInvocationContext{sessionTestContext: &sessionTestContext{}, sess: created.Session}
	wrapped := agent.NewCallbackContextWithArtifactTracking(inv, nil)
	if wrapped.Session() != nil {
		t.Fatal("callback context unexpectedly exposes the session")
	}
	if err := policy.CheckSession(wrapped); err == nil {
		t.Fatal("limits policy did not see history through the session service")
	}

	// Without a session there is no service to ask, and the policy must not fail.
	noSession, err := compileLimits(cfg, config.Agent{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	bare := agent.NewCallbackContextWithArtifactTracking(&sessionInvocationContext{sessionTestContext: &sessionTestContext{}}, nil)
	if err := noSession.CheckSession(bare); err != nil {
		t.Fatalf("nil session should mean no history: %v", err)
	}
}

// sessionTestContext supplies the context.Context methods ContextMock panics on.
type sessionTestContext struct{ agent.ContextMock }

func (c *sessionTestContext) Deadline() (time.Time, bool) { return time.Time{}, false }
func (c *sessionTestContext) Done() <-chan struct{}       { return nil }
func (c *sessionTestContext) Err() error                  { return nil }
func (c *sessionTestContext) Value(any) any               { return nil }

// sessionInvocationContext is the invocation context behind a callback wrapper:
// it is what AppName/UserID/SessionID resolve through, and it carries the session
// the wrapper hides.
type sessionInvocationContext struct {
	*sessionTestContext
	sess session.Session
}

func (c *sessionInvocationContext) Session() session.Session { return c.sess }
func (c *sessionInvocationContext) InvocationID() string     { return "next" }
func (c *sessionInvocationContext) AgentName() string        { return "agent" }

func intPtr(v int) *int { return &v }

var _ tool.Tool = namedTool("")
