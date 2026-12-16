package session

import (
	"testing"
	"time"

	"google.golang.org/adk/v2/model"
	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"

	"github.com/verdverm/veg/pkg/agent/policy"
)

func userTextEvent(t *testing.T, id, invocation, text string) *session.Event {
	t.Helper()
	event := session.NewEvent(t.Context(), invocation)
	event.ID = id
	event.Author = "user"
	event.Content = genai.NewContentFromText(text, genai.RoleUser)
	return event
}

func modelTextEvent(t *testing.T, id, invocation, text string) *session.Event {
	t.Helper()
	event := session.NewEvent(t.Context(), invocation)
	event.ID = id
	event.Author = "agent"
	event.Content = genai.NewContentFromText(text, genai.RoleModel)
	return event
}

func TestAppendEventAccount(t *testing.T) {
	s := emptyService(t)
	created, err := s.Create(t.Context(), &session.CreateRequest{
		AppName: "app", UserID: "user", SessionID: "s1",
	})
	if err != nil {
		t.Fatal(err)
	}
	local, ok := created.Session.(*localSession)
	if !ok {
		t.Fatalf("unexpected session type %T", created.Session)
	}

	// A new session starts at zero usage.
	if got := local.Usage(); got.Session.Turns != 0 || got.Session.Steps != 0 {
		t.Fatalf("new session usage = %+v", got.Session)
	}

	// A user text event is a turn but not a step.
	if err := s.AppendEvent(t.Context(), created.Session, userTextEvent(t, "u1", "inv1", "hello")); err != nil {
		t.Fatal(err)
	}
	got := local.Usage()
	if got.Session.Turns != 1 || got.Session.Steps != 0 || got.Turn.Turns != 1 {
		t.Fatalf("after user text: session=%+v turn=%+v", got.Session, got.Turn)
	}

	// A model round trip is one step; provider usage metadata drives tokens.
	modelEvent := modelTextEvent(t, "m1", "inv1", "reply")
	modelEvent.UsageMetadata = &genai.GenerateContentResponseUsageMetadata{CandidatesTokenCount: 8, ThoughtsTokenCount: 3}
	if err := s.AppendEvent(t.Context(), created.Session, modelEvent); err != nil {
		t.Fatal(err)
	}
	got = local.Usage()
	if got.Session.Steps != 1 || got.Turn.Steps != 1 || got.Session.OutputTokens != 11 || got.Turn.OutputTokens != 11 {
		t.Fatalf("after model response: session=%+v turn=%+v", got.Session, got.Turn)
	}

	// A function response completes a call/response pair and adds no step.
	responseEvent := session.NewEvent(t.Context(), "inv1")
	responseEvent.ID = "r1"
	responseEvent.Author = "user"
	responseEvent.Content = &genai.Content{Role: genai.RoleUser, Parts: []*genai.Part{
		{FunctionResponse: &genai.FunctionResponse{Name: "fs_read"}},
	}}
	if err := s.AppendEvent(t.Context(), created.Session, responseEvent); err != nil {
		t.Fatal(err)
	}
	got = local.Usage()
	if got.Session.Calls != 1 || got.Session.ToolCalls["fs_read"] != 1 {
		t.Fatalf("after function response: session=%+v", got.Session)
	}
	if got.Session.Steps != 1 {
		t.Fatalf("a function response must not add a step: %d", got.Session.Steps)
	}

	// A partial event is not counted until finalized.
	partial := session.NewEvent(t.Context(), "inv1")
	partial.ID = "p1"
	partial.Author = "agent"
	partial.Partial = true
	partial.Content = genai.NewContentFromText("partial", genai.RoleModel)
	if err := s.AppendEvent(t.Context(), created.Session, partial); err != nil {
		t.Fatal(err)
	}
	if got := local.Usage(); got.Session.Steps != 1 {
		t.Fatalf("partial event counted: %+v", got.Session)
	}
}

func TestAppendEventAccountResetsTurnOnNewInvocation(t *testing.T) {
	s := emptyService(t)
	created, err := s.Create(t.Context(), &session.CreateRequest{
		AppName: "app", UserID: "user", SessionID: "s1",
	})
	if err != nil {
		t.Fatal(err)
	}
	local := created.Session.(*localSession)
	if err := s.AppendEvent(t.Context(), created.Session, userTextEvent(t, "u1", "inv1", "first")); err != nil {
		t.Fatal(err)
	}
	if err := s.AppendEvent(t.Context(), created.Session, modelTextEvent(t, "m1", "inv1", "one")); err != nil {
		t.Fatal(err)
	}
	if err := s.AppendEvent(t.Context(), created.Session, userTextEvent(t, "u2", "inv2", "second")); err != nil {
		t.Fatal(err)
	}
	got := local.Usage()
	if got.Session.Turns != 2 || got.Session.Steps != 1 {
		t.Fatalf("session usage = %+v", got.Session)
	}
	if got.Turn.Turns != 1 || got.Turn.Steps != 0 {
		t.Fatalf("turn usage = %+v", got.Turn)
	}
}

func TestUsageRebuiltAfterReload(t *testing.T) {
	s := emptyService(t)
	created, err := s.Create(t.Context(), &session.CreateRequest{
		AppName: "app", UserID: "user", SessionID: "s1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AppendEvent(t.Context(), created.Session, userTextEvent(t, "u1", "inv1", "hello")); err != nil {
		t.Fatal(err)
	}
	if err := s.AppendEvent(t.Context(), created.Session, modelTextEvent(t, "m1", "inv1", "reply")); err != nil {
		t.Fatal(err)
	}

	// Reload from storage: the account is rebuilt from the persisted events.
	loaded, err := s.Get(t.Context(), &session.GetRequest{
		AppName: "app", UserID: "user", SessionID: "s1",
	})
	if err != nil {
		t.Fatal(err)
	}
	local, ok := loaded.Session.(*localSession)
	if !ok {
		t.Fatalf("unexpected session type %T", loaded.Session)
	}
	got := local.Usage()
	if got.Session.Turns != 1 || got.Session.Steps != 1 {
		t.Fatalf("reloaded usage = %+v", got.Session)
	}

	// A failed append is not counted.
	zeroTimestamp := &session.Event{ID: "bad", Author: "agent"}
	if err := s.AppendEvent(t.Context(), loaded.Session, zeroTimestamp); err == nil {
		t.Fatal("append with zero timestamp succeeded")
	}
	if got := local.Usage(); got.Session.Steps != 1 {
		t.Fatalf("failed append counted: %+v", got.Session)
	}
}

func TestUsageRebuiltAfterSplice(t *testing.T) {
	s := emptyService(t)
	created, err := s.Create(t.Context(), &session.CreateRequest{
		AppName: "app", UserID: "user", SessionID: "s1",
	})
	if err != nil {
		t.Fatal(err)
	}
	for i, text := range []string{"one", "two"} {
		event := modelTextEvent(t, "m"+string(rune('1'+i)), "inv1", text)
		event.Timestamp = time.Now().UTC().Add(time.Duration(i) * time.Millisecond)
		if err := s.AppendEvent(t.Context(), created.Session, event); err != nil {
			t.Fatal(err)
		}
	}
	local := created.Session.(*localSession)
	if got := local.Usage(); got.Session.Steps != 2 {
		t.Fatalf("steps = %d, want 2", got.Session.Steps)
	}

	spliced, err := s.Splice(t.Context(), created.Session, 0, 1, nil)
	if err != nil {
		t.Fatal(err)
	}
	local = spliced.(*localSession)
	if got := local.Usage(); got.Session.Steps != 1 {
		t.Fatalf("steps after splice = %d, want 1", got.Session.Steps)
	}
}

// Injected project context must still be excluded from usage after the
// session is reloaded from storage: the tag travels in CustomMetadata, which
// survives the JSON round trip. A lost tag would bill veg's own context reads
// as model steps and tool calls again.
func TestUsageRebuiltAfterReloadSkipsInjectedContext(t *testing.T) {
	s := emptyService(t)
	created, err := s.Create(t.Context(), &session.CreateRequest{
		AppName: "app", UserID: "user", SessionID: "s1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AppendEvent(t.Context(), created.Session, userTextEvent(t, "u1", "inv1", "hello")); err != nil {
		t.Fatal(err)
	}
	if err := s.AppendEvent(t.Context(), created.Session, modelTextEvent(t, "m1", "inv1", "reply")); err != nil {
		t.Fatal(err)
	}

	call := modelTextEvent(t, "c1", "inv1", "context")
	call.CustomMetadata = map[string]any{policy.InjectedContextKey: true}
	if err := s.AppendEvent(t.Context(), created.Session, call); err != nil {
		t.Fatal(err)
	}
	response := session.NewEvent(t.Context(), "inv1")
	response.ID = "r1"
	response.Author = "user"
	response.Content = &genai.Content{Role: genai.RoleUser, Parts: []*genai.Part{
		{FunctionResponse: &genai.FunctionResponse{Name: "fs_read"}},
	}}
	response.CustomMetadata = map[string]any{policy.InjectedContextKey: true}
	if err := s.AppendEvent(t.Context(), created.Session, response); err != nil {
		t.Fatal(err)
	}
	local := created.Session.(*localSession)
	if got := local.Usage(); got.Session.Steps != 1 || got.Session.Calls != 0 {
		t.Fatalf("before reload: session=%+v", got.Session)
	}

	loaded, err := s.Get(t.Context(), &session.GetRequest{
		AppName: "app", UserID: "user", SessionID: "s1",
	})
	if err != nil {
		t.Fatal(err)
	}
	reloaded, ok := loaded.Session.(*localSession)
	if !ok {
		t.Fatalf("unexpected session type %T", loaded.Session)
	}
	got := reloaded.Usage()
	if got.Session.Turns != 1 || got.Session.Steps != 1 || got.Session.Calls != 0 {
		t.Fatalf("reloaded usage = %+v; the injected context tag was lost", got.Session)
	}
	if got.Session.ToolCalls["fs_read"] != 0 {
		t.Fatalf("injected read billed as a tool call: %+v", got.Session.ToolCalls)
	}
}

// A windowed Get returns a sessionView. Accounting must still be readable
// through it; otherwise every limit reads zero usage.
func TestSessionViewReportsUsage(t *testing.T) {
	s := emptyService(t)
	created, err := s.Create(t.Context(), &session.CreateRequest{
		AppName: "app", UserID: "user", SessionID: "s1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AppendEvent(t.Context(), created.Session, userTextEvent(t, "u1", "inv1", "hello")); err != nil {
		t.Fatal(err)
	}
	if err := s.AppendEvent(t.Context(), created.Session, modelTextEvent(t, "m1", "inv1", "reply")); err != nil {
		t.Fatal(err)
	}

	windowed, err := s.Get(t.Context(), &session.GetRequest{
		AppName: "app", UserID: "user", SessionID: "s1", NumRecentEvents: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := windowed.Session.(*sessionView); !ok {
		t.Fatalf("windowed Get returned %T, want *sessionView", windowed.Session)
	}
	reader, ok := windowed.Session.(interface{ Usage() policy.Usage })
	if !ok {
		t.Fatal("sessionView does not expose Usage()")
	}
	got := reader.Usage()
	if got.Session.Turns != 1 || got.Session.Steps != 1 {
		t.Fatalf("windowed usage = %+v", got.Session)
	}
}

// A handle produced by List has not loaded events. Its usage must not claim to
// be a truthful zero: accounting for a handle that was never hydrated is
// unknown, not zero.
func TestListHandleUsageIsNotSilentlyZero(t *testing.T) {
	s := emptyService(t)
	created, err := s.Create(t.Context(), &session.CreateRequest{
		AppName: "app", UserID: "user", SessionID: "s1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AppendEvent(t.Context(), created.Session, userTextEvent(t, "u1", "inv1", "hello")); err != nil {
		t.Fatal(err)
	}

	listed, err := s.List(t.Context(), &session.ListRequest{AppName: "app", UserID: "user"})
	if err != nil {
		t.Fatal(err)
	}
	if len(listed.Sessions) != 1 {
		t.Fatalf("listed %d sessions", len(listed.Sessions))
	}
	local, ok := listed.Sessions[0].(*localSession)
	if !ok {
		t.Fatalf("unexpected session type %T", listed.Sessions[0])
	}
	// The canonical handle already carries the account from the appends, so a
	// List call must not wipe it with a rebuild over nil events.
	if got := local.Usage(); got.Session.Turns != 1 {
		t.Fatalf("usage after List = %+v, want the 1 turn already recorded", got.Session)
	}
}

// Usage() must not race the first append on a fresh session handle.
func TestUsageReadRacesFirstAppend(t *testing.T) {
	s := emptyService(t)
	created, err := s.Create(t.Context(), &session.CreateRequest{
		AppName: "app", UserID: "user", SessionID: "s1",
	})
	if err != nil {
		t.Fatal(err)
	}
	local := created.Session.(*localSession)
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			default:
				_ = local.Usage()
			}
		}
	}()
	if err := s.AppendEvent(t.Context(), created.Session, userTextEvent(t, "u1", "inv1", "hello")); err != nil {
		t.Fatal(err)
	}
	close(stop)
	<-done
	if got := local.Usage(); got.Session.Turns != 1 {
		t.Fatalf("usage = %+v", got.Session)
	}
}

var _ = model.LLMResponse{}
