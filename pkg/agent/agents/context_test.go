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
)

type contextTestSession struct {
	events []*session.Event
}

func (s *contextTestSession) ID() string      { return "session" }
func (s *contextTestSession) AppName() string { return "app" }
func (s *contextTestSession) UserID() string  { return "user" }
func (s *contextTestSession) State() session.State {
	return contextTestState{}
}
func (s *contextTestSession) Events() session.Events {
	return contextTestEvents(s.events)
}
func (s *contextTestSession) LastUpdateTime() time.Time { return time.Time{} }

type contextTestState struct{}

func (contextTestState) Get(string) (any, error) { return nil, fmt.Errorf("not found") }
func (contextTestState) Set(string, any) error   { return nil }
func (contextTestState) All() iter.Seq2[string, any] {
	return func(func(string, any) bool) {}
}

type contextTestEvents []*session.Event

func (e contextTestEvents) All() iter.Seq[*session.Event] {
	return func(yield func(*session.Event) bool) {
		for _, event := range e {
			if !yield(event) {
				return
			}
		}
	}
}
func (e contextTestEvents) Len() int { return len(e) }
func (e contextTestEvents) At(i int) *session.Event {
	if i < 0 || i >= len(e) {
		return nil
	}
	return e[i]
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

type contextTestAgentContext struct {
	*agent.ContextMock
	sess session.Session
}

func (c *contextTestAgentContext) Session() session.Session { return c.sess }
func (c *contextTestAgentContext) State() session.State {
	if c.sess == nil {
		return contextTestState{}
	}
	return c.sess.State()
}
func (c *contextTestAgentContext) AgentName() string    { return "agent" }
func (c *contextTestAgentContext) InvocationID() string { return "invocation" }

func TestInjectProjectContextUsesInvocationSession(t *testing.T) {
	current := &contextTestSession{events: []*session.Event{{
		LLMResponse: model.LLMResponse{Content: &genai.Content{Parts: []*genai.Part{{
			FunctionResponse: &genai.FunctionResponse{
				Name: "fs_read",
				Response: map[string]any{
					"results": []any{map[string]any{"path": "docs/guide.md", "status": "ok"}},
				},
			},
		}}}},
	}}}
	service := &contextTestService{current: current}
	ctx := &contextTestAgentContext{ContextMock: &agent.ContextMock{}, sess: current}
	request := &model.LLMRequest{}
	agt := config.Agent{Project: config.ProjectConfig{ContextFiles: map[string]config.ContextFile{
		"docs/AGENTS.md": {},
	}}}

	if err := injectProjectContext(ctx, agt, &Session{Service: service}, request); err != nil {
		t.Fatalf("injectProjectContext failed: %v", err)
	}
	if service.got != 0 {
		t.Fatalf("service.Get calls = %d, want 0", service.got)
	}
	if len(service.events) != 2 {
		t.Fatalf("appended event count = %d, want 2", len(service.events))
	}
	for _, event := range service.events {
		if event.Timestamp.IsZero() {
			t.Fatal("project-context event has zero timestamp")
		}
	}
	if len(request.Contents) != 2 {
		t.Fatalf("request content count = %d, want 2", len(request.Contents))
	}
}

// A before-model callback receives a callback context whose Session() is nil,
// so injectProjectContext must re-fetch the session from the service.
func TestInjectProjectContextFetchesSessionForCallbackContext(t *testing.T) {
	current := &contextTestSession{events: []*session.Event{{
		LLMResponse: model.LLMResponse{Content: &genai.Content{Parts: []*genai.Part{{
			FunctionResponse: &genai.FunctionResponse{
				Name: "fs_read",
				Response: map[string]any{
					"results": []any{map[string]any{"path": "docs/guide.md", "status": "ok"}},
				},
			},
		}}}},
	}}}
	service := &contextTestService{current: current}
	ctx := &contextTestAgentContext{ContextMock: &agent.ContextMock{}}
	request := &model.LLMRequest{}
	agt := config.Agent{Project: config.ProjectConfig{ContextFiles: map[string]config.ContextFile{
		"docs/AGENTS.md": {},
	}}}

	if err := injectProjectContext(ctx, agt, &Session{Service: service}, request); err != nil {
		t.Fatalf("injectProjectContext failed: %v", err)
	}
	if service.got != 1 {
		t.Fatalf("service.Get calls = %d, want 1", service.got)
	}
	if len(service.events) != 2 {
		t.Fatalf("appended event count = %d, want 2", len(service.events))
	}
	if len(request.Contents) != 2 {
		t.Fatalf("request content count = %d, want 2", len(request.Contents))
	}
}
