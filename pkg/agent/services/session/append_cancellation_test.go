package session

import (
	"context"
	"errors"
	"testing"
	"time"

	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"
)

func TestDatabaseServiceAppendEventAfterCallerCancellation(t *testing.T) {
	s := emptyService(t)
	created, err := s.Create(t.Context(), &session.CreateRequest{
		AppName: "app", UserID: "user", SessionID: "s1",
	})
	if err != nil {
		t.Fatal(err)
	}

	runCtx, cancelRun := context.WithCancel(t.Context())
	cancelRun()
	event := &session.Event{
		ID:           "detailed-response",
		InvocationID: "invocation-1",
		Author:       "agent",
		Timestamp:    time.Now().UTC(),
		Content: &genai.Content{Parts: []*genai.Part{{
			FunctionResponse: &genai.FunctionResponse{
				ID: "call-1", Name: "exec",
				Response: map[string]any{
					"status": "interrupted",
					"stdout": "completed output",
				},
			},
		}}},
	}
	if err := s.AppendEvent(runCtx, created.Session, event); err != nil {
		t.Fatalf("canceled execution rejected completed append: %v", err)
	}

	stored, err := s.Get(t.Context(), &session.GetRequest{
		AppName: "app", UserID: "user", SessionID: "s1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := stored.Session.Events().Len(); got != 1 {
		t.Fatalf("stored event count = %d, want 1", got)
	}
	response := stored.Session.Events().At(0).Content.Parts[0].FunctionResponse
	if response.ID != "call-1" || response.Response["status"] != "interrupted" || response.Response["stdout"] != "completed output" {
		t.Fatalf("stored response = %#v", response)
	}

	if _, err := s.Get(runCtx, &session.GetRequest{
		AppName: "app", UserID: "user", SessionID: "s1",
	}); !errors.Is(err, context.Canceled) {
		t.Fatalf("Get with canceled context error = %v, want context.Canceled", err)
	}
}

func TestDatabaseServiceAppendEventAfterCallerCancellationReturnsStorageErrors(t *testing.T) {
	s := emptyService(t)
	missing := &localSession{appName: "app", userID: "user", sessionID: "missing"}
	runCtx, cancelRun := context.WithCancel(t.Context())
	cancelRun()

	err := s.AppendEvent(runCtx, missing, &session.Event{
		ID: "event", Author: "agent", Timestamp: time.Now().UTC(),
	})
	if !errors.Is(err, session.ErrNotFound) {
		t.Fatalf("AppendEvent error = %v, want session.ErrNotFound", err)
	}
}
