package agents

import (
	"context"
	"fmt"
	"iter"
	"testing"
	"time"

	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/model"
	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"

	"github.com/verdverm/veg/pkg/agent/config"
	"github.com/verdverm/veg/pkg/agent/policy"
)

type contextTestSessionImpl struct{}

func (s *contextTestSessionImpl) ID() string      { return "session" }
func (s *contextTestSessionImpl) AppName() string { return "app" }
func (s *contextTestSessionImpl) UserID() string  { return "user" }
func (s *contextTestSessionImpl) State() session.State {
	return contextTestState{}
}

// Events panics: injection reads history from the assembled request, so it
// must never traverse a session object.
func (s *contextTestSessionImpl) Events() session.Events {
	panic("Events() must not be used for project context injection")
}

func (s *contextTestSessionImpl) LastUpdateTime() time.Time { return time.Time{} }

type contextTestState struct{}

func (contextTestState) Get(string) (any, error) { return nil, fmt.Errorf("not found") }
func (contextTestState) Set(string, any) error   { return nil }
func (contextTestState) All() iter.Seq2[string, any] {
	return func(func(string, any) bool) {}
}

type contextTestService struct {
	session.Service
	current session.Session
	events  []*session.Event
	got     int
}

func (s *contextTestService) Get(context.Context, *session.GetRequest) (*session.GetResponse, error) {
	s.got++
	return &session.GetResponse{Session: s.current}, nil
}

func (s *contextTestService) AppendEvent(_ context.Context, sess session.Session, event *session.Event) error {
	if sess != s.current {
		return fmt.Errorf("stale session")
	}
	s.events = append(s.events, event)
	return nil
}

// contextTestAgentContext mimics a callback context by embedding ContextMock,
// whose Session() returns nil, and overriding only the readonly identifiers a
// callback context does support.
//
// It must not override Session(): calling it is unsupported from callbacks.
type contextTestAgentContext struct {
	*agent.ContextMock
}

func (c *contextTestAgentContext) AppName() string      { return "app" }
func (c *contextTestAgentContext) UserID() string       { return "user" }
func (c *contextTestAgentContext) SessionID() string    { return "session" }
func (c *contextTestAgentContext) State() session.State { return contextTestState{} }
func (c *contextTestAgentContext) AgentName() string    { return "agent" }
func (c *contextTestAgentContext) InvocationID() string { return "invocation" }

func toolResponseContent(name, path string) *genai.Content {
	return &genai.Content{Role: genai.RoleUser, Parts: []*genai.Part{{
		FunctionResponse: &genai.FunctionResponse{
			Name: name,
			Response: map[string]any{
				"results": []any{map[string]any{"path": path, "status": "ok"}},
			},
		},
	}}}
}

func testAgent() config.Agent {
	return config.Agent{Project: config.ProjectConfig{ContextFiles: map[string]config.ContextFile{
		"docs/AGENTS.md": {},
	}}}
}

// testPolicy compiles an unrestricted policy for context injection tests.
func testPolicy(t *testing.T) *policy.Policy {
	t.Helper()
	pol, err := policy.Compile(config.Policy{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return pol
}

func TestInjectProjectContextReadsRequestContents(t *testing.T) {
	service := &contextTestService{current: &contextTestSessionImpl{}}
	ctx := &contextTestAgentContext{ContextMock: &agent.ContextMock{}}
	request := &model.LLMRequest{Contents: []*genai.Content{
		{Role: genai.RoleUser, Parts: []*genai.Part{{Text: "hi"}}},
		toolResponseContent("fs_read", "docs/guide.md"),
	}}
	sess := &Session{Service: service, CanonicalSession: &contextTestSessionImpl{}}

	if err := injectProjectContext(ctx, testPolicy(t), testAgent(), sess, request); err != nil {
		t.Fatalf("injectProjectContext failed: %v", err)
	}
	if service.got != 0 {
		t.Fatalf("service.Get calls = %d, want 0 (the kept handle is used)", service.got)
	}
	if len(service.events) != 2 {
		t.Fatalf("appended event count = %d, want 2", len(service.events))
	}
	for _, event := range service.events {
		if event.Timestamp.IsZero() {
			t.Fatal("project-context event has zero timestamp")
		}
	}
	if len(request.Contents) != 4 {
		t.Fatalf("request content count = %d, want 4", len(request.Contents))
	}
}

func TestInjectProjectContextSkipsServiceWithoutSelection(t *testing.T) {
	service := &contextTestService{current: &contextTestSessionImpl{}}
	ctx := &contextTestAgentContext{ContextMock: &agent.ContextMock{}}
	request := &model.LLMRequest{Contents: []*genai.Content{
		toolResponseContent("fs_read", "src/main.go"),
	}}
	sess := &Session{Service: service, CanonicalSession: &contextTestSessionImpl{}}

	if err := injectProjectContext(ctx, testPolicy(t), testAgent(), sess, request); err != nil {
		t.Fatalf("injectProjectContext failed: %v", err)
	}
	if service.got != 0 {
		t.Fatalf("service.Get calls = %d, want 0", service.got)
	}
	if len(service.events) != 0 {
		t.Fatalf("appended event count = %d, want 0", len(service.events))
	}
	if len(request.Contents) != 1 {
		t.Fatalf("request content count = %d, want 1", len(request.Contents))
	}
}
