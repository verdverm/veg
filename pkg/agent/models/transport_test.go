package models

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"
)

type testSession struct{}

func (testSession) ID() string                    { return "session-1" }
func (testSession) AppName() string               { return "app" }
func (testSession) UserID() string                { return "user" }
func (testSession) State() session.State          { return nil }
func (testSession) Events() session.Events        { return nil }
func (testSession) LastUpdateTime() (t time.Time) { return }

type testInvocation struct {
	context.Context
}

func (testInvocation) Agent() agent.Agent              { return nil }
func (testInvocation) Artifacts() agent.Artifacts      { return nil }
func (testInvocation) Memory() agent.Memory            { return nil }
func (testInvocation) Session() session.Session        { return testSession{} }
func (testInvocation) InvocationID() string            { return "invocation-1" }
func (testInvocation) Branch() string                  { return "" }
func (testInvocation) IsolationScope() string          { return "" }
func (testInvocation) UserContent() *genai.Content     { return nil }
func (testInvocation) RunConfig() *agent.RunConfig     { return nil }
func (testInvocation) EndInvocation()                  {}
func (testInvocation) Ended() bool                     { return false }
func (testInvocation) ResumedInput(string) (any, bool) { return nil, false }
func (i testInvocation) WithContext(ctx context.Context) agent.InvocationContext {
	i.Context = ctx
	return i
}
func (i testInvocation) WithICDelta(*agent.InvocationContextDelta) agent.InvocationContext {
	return i
}

func TestHeaderTransport(t *testing.T) {
	t.Setenv("TEST_PROVIDER_KEY", "secret")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("X-API-Key"); got != "Bearer secret" {
			t.Errorf("auth header = %q", got)
		}
		if got := r.Header.Get("X-Conversation"); got != "session-1" {
			t.Errorf("session header = %q", got)
		}
	}))
	defer server.Close()

	ctx := agent.NewContext(testInvocation{Context: context.Background()})
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Transport: middlewareTransport{base: http.DefaultTransport, config: HeaderConfig{
		AuthHeader:    "X-API-Key",
		AuthEnvVar:    "TEST_PROVIDER_KEY",
		AuthPrefix:    "Bearer ",
		SessionHeader: "X-Conversation",
	}}}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
}

// TestHeaderTransportNoAuth checks a provider without auth config sends
// nothing: no auth header even when unrelated keys exist in the environment.
func TestHeaderTransportNoAuth(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "stranger")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "" {
			t.Errorf("auth header = %q, want none", got)
		}
	}))
	defer server.Close()

	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, server.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := (&http.Client{Transport: middlewareTransport{base: http.DefaultTransport, config: HeaderConfig{SessionHeader: "X-Session-ID"}}}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
}
