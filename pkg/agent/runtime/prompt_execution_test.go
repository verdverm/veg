package runtime

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"

	vegsession "github.com/verdverm/veg/pkg/agent/services/session"
)

func TestFinalizeInterruptedCalls(t *testing.T) {
	for _, tt := range []struct {
		name           string
		withResponse   bool
		invocations    map[string]struct{}
		wantEvents     int
		wantResponses  int
		wantFallbacks  int
		wantInterruped int
	}{
		{name: "answered active call gets terminal marker", withResponse: true, invocations: map[string]struct{}{"invocation-1": {}}, wantEvents: 3, wantResponses: 1, wantInterruped: 1},
		{name: "unanswered active call gets fallback", invocations: map[string]struct{}{"invocation-1": {}}, wantEvents: 2, wantResponses: 1, wantFallbacks: 1, wantInterruped: 1},
		{name: "answered historical call is unchanged during recovery", withResponse: true, wantEvents: 2, wantResponses: 1},
		{name: "unanswered historical call gets recovery fallback", wantEvents: 2, wantResponses: 1, wantFallbacks: 1, wantInterruped: 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r, prompt := newInterruptedCallsTestRuntime(t)
			created, err := r.S.Create(t.Context(), &session.CreateRequest{
				AppName: prompt.AppName, UserID: prompt.UserID, SessionID: prompt.SessionID,
			})
			if err != nil {
				t.Fatal(err)
			}
			base := time.Now().UTC().Truncate(time.Microsecond)
			call := &session.Event{
				ID: "call", InvocationID: "invocation-1", Author: "agent", Timestamp: base,
				Content: &genai.Content{Parts: []*genai.Part{{
					FunctionCall: &genai.FunctionCall{ID: "call-1", Name: "exec"},
				}}},
			}
			if err := r.S.AppendEvent(t.Context(), created.Session, call); err != nil {
				t.Fatal(err)
			}
			if tt.withResponse {
				response := &session.Event{
					ID: "response", InvocationID: "invocation-1", Author: "agent", Timestamp: base.Add(time.Millisecond),
					Content: &genai.Content{Parts: []*genai.Part{{
						FunctionResponse: &genai.FunctionResponse{ID: "call-1", Name: "exec", Response: map[string]any{"status": "interrupted", "stdout": "completed output"}},
					}}},
				}
				if err := r.S.AppendEvent(t.Context(), created.Session, response); err != nil {
					t.Fatal(err)
				}
			}

			if err := r.finalizeInterruptedCalls(t.Context(), prompt, tt.invocations); err != nil {
				t.Fatal(err)
			}
			stored, err := r.S.Get(t.Context(), &session.GetRequest{
				AppName: prompt.AppName, UserID: prompt.UserID, SessionID: prompt.SessionID,
			})
			if err != nil {
				t.Fatal(err)
			}
			var responses, fallbacks, interrupted int
			for event := range stored.Session.Events().All() {
				if event.Interrupted && event.TurnComplete {
					interrupted++
				}
				if event.Content == nil {
					continue
				}
				for _, part := range event.Content.Parts {
					if part.FunctionResponse == nil || part.FunctionResponse.ID != "call-1" {
						continue
					}
					responses++
					if part.FunctionResponse.Response["status"] == "interrupted" && part.FunctionResponse.Response["error"] != nil {
						fallbacks++
					}
					if tt.withResponse && part.FunctionResponse.Response["stdout"] != "completed output" {
						t.Fatalf("detailed response changed: %#v", part.FunctionResponse.Response)
					}
				}
			}
			if got := stored.Session.Events().Len(); got != tt.wantEvents {
				t.Errorf("stored events = %d, want %d", got, tt.wantEvents)
			}
			if responses != tt.wantResponses || fallbacks != tt.wantFallbacks || interrupted != tt.wantInterruped {
				t.Errorf("responses/fallbacks/interrupted = %d/%d/%d, want %d/%d/%d", responses, fallbacks, interrupted, tt.wantResponses, tt.wantFallbacks, tt.wantInterruped)
			}
		})
	}
}

func newInterruptedCallsTestRuntime(t *testing.T) (*Runtime, *vegsession.Prompt) {
	t.Helper()
	service, err := vegsession.NewSessionService(sqlite.Open(filepath.Join(t.TempDir(), "test.db")))
	if err != nil {
		t.Fatal(err)
	}
	if err := vegsession.AutoMigrate(service); err != nil {
		t.Fatal(err)
	}
	prompt := &vegsession.Prompt{AppName: "app", UserID: "user", SessionID: "s1"}
	return &Runtime{S: service}, prompt
}
