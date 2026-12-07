// Copyright 2025 Google LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package session

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"google.golang.org/adk/v2/session"
)

func Test_databaseService_CanonicalSessionInvariant(t *testing.T) {
	s := emptyService(t)
	ctx := t.Context()
	created, err := s.Create(ctx, &session.CreateRequest{
		AppName: "app", UserID: "user", SessionID: "shared",
	})
	if err != nil {
		t.Fatal(err)
	}
	canonical := created.Session.(*localSession)
	request := &session.GetRequest{AppName: "app", UserID: "user", SessionID: "shared"}
	got, err := s.Get(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	if got.Session != canonical {
		t.Fatal("Get did not return the canonical session")
	}

	base := time.Now().UTC().Truncate(time.Microsecond)
	for i, id := range []string{"one", "two", "three"} {
		if err := s.AppendEvent(ctx, canonical, &session.Event{
			ID: id, Author: "agent", Timestamp: base.Add(time.Duration(i) * time.Millisecond),
			Actions: session.EventActions{StateDelta: map[string]any{id: true}},
		}); err != nil {
			t.Fatal(err)
		}
	}
	if got.Session.LastUpdateTime() != canonical.LastUpdateTime() {
		t.Fatal("references disagree about the canonical update time")
	}
	if got.Session.Events().Len() != 3 {
		t.Fatal("references disagree about the canonical history")
	}
	if value, err := got.Session.State().Get("two"); err != nil || value != true {
		t.Fatalf("shared state = %v, %v", value, err)
	}

	filtered, err := s.Get(ctx, &session.GetRequest{
		AppName: "app", UserID: "user", SessionID: "shared",
		After: base, NumRecentEvents: 2,
	})
	if err != nil {
		t.Fatal(err)
	}
	view := filtered.Session.(*sessionView)
	if view.core != canonical || filtered.Session.Events().Len() != 2 {
		t.Fatal("filtered Get forked the canonical core or returned the wrong history")
	}
	if canonical.Events().Len() != 3 {
		t.Fatal("filtered Get truncated canonical history")
	}
	if err := s.AppendEvent(ctx, filtered.Session, &session.Event{
		ID: "four", Author: "agent", Timestamp: base.Add(3 * time.Millisecond),
	}); err != nil {
		t.Fatal(err)
	}
	if canonical.Events().Len() != 4 || filtered.Session.Events().Len() != 2 {
		t.Fatal("filtered view did not observe the canonical append")
	}

	listed, err := s.List(ctx, &session.ListRequest{AppName: "app", UserID: "user"})
	if err != nil || len(listed.Sessions) != 1 || listed.Sessions[0] != canonical {
		t.Fatalf("List did not return the canonical session: %v, %v", listed, err)
	}
	summaries, err := s.ListSessionSummaries(ctx, &session.ListRequest{AppName: "app", UserID: "user"})
	if err != nil || len(summaries) != 1 || summaries[0].Session != canonical {
		t.Fatalf("summaries did not return the canonical session: %v, %v", summaries, err)
	}
	spliced, err := s.Splice(ctx, filtered.Session, 0, 0, nil)
	if err != nil || spliced != canonical {
		t.Fatalf("Splice did not return the canonical session: %v", err)
	}
	cloned, err := s.Clone(ctx, canonical)
	if err != nil {
		t.Fatal(err)
	}
	if cloned == canonical || cloned.ID() == canonical.ID() {
		t.Fatal("Clone did not create a distinct session identity")
	}
	clonedGet, err := s.Get(ctx, &session.GetRequest{AppName: "app", UserID: "user", SessionID: cloned.ID()})
	if err != nil || clonedGet.Session != cloned {
		t.Fatal("Clone was not registered as the canonical session for its new key")
	}

	if err := s.Delete(ctx, &session.DeleteRequest{AppName: "app", UserID: "user", SessionID: "shared"}); err != nil {
		t.Fatal(err)
	}
	recreated, err := s.Create(ctx, &session.CreateRequest{AppName: "app", UserID: "user", SessionID: "shared"})
	if err != nil || recreated.Session == canonical {
		t.Fatal("delete/recreate resurrected the deleted canonical object")
	}
}

func Test_databaseService_CanonicalSessionCompositeKey(t *testing.T) {
	s := emptyService(t)
	ctx := t.Context()
	for _, key := range []sessionKey{
		{appName: "app", userID: "one", sessionID: "same"},
		{appName: "app", userID: "two", sessionID: "same"},
		{appName: "other", userID: "one", sessionID: "same"},
	} {
		if _, err := s.Create(ctx, &session.CreateRequest{AppName: key.appName, UserID: key.userID, SessionID: key.sessionID}); err != nil {
			t.Fatal(err)
		}
	}
	seen := make(map[*localSession]bool)
	for _, key := range []sessionKey{
		{appName: "app", userID: "one", sessionID: "same"},
		{appName: "app", userID: "two", sessionID: "same"},
		{appName: "other", userID: "one", sessionID: "same"},
	} {
		got, err := s.Get(ctx, &session.GetRequest{AppName: key.appName, UserID: key.userID, SessionID: key.sessionID})
		if err != nil {
			t.Fatal(err)
		}
		seen[got.Session.(*localSession)] = true
	}
	if len(seen) != 3 {
		t.Fatalf("composite keys produced %d canonical objects, want 3", len(seen))
	}
}

func Test_databaseService_CanonicalSessionConcurrentWriters(t *testing.T) {
	s := emptyService(t)
	ctx := t.Context()
	created, err := s.Create(ctx, &session.CreateRequest{AppName: "app", UserID: "user", SessionID: "shared"})
	if err != nil {
		t.Fatal(err)
	}
	request := &session.GetRequest{AppName: "app", UserID: "user", SessionID: "shared"}
	other, err := s.Get(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	errs := make(chan error, 2)
	var wg sync.WaitGroup
	for writer, sess := range []session.Session{created.Session, other.Session} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			for i := range 25 {
				if err := s.AppendEvent(ctx, sess, &session.Event{
					ID: fmt.Sprintf("%d-%d", writer, i), Author: "agent",
					Timestamp: time.Now().UTC(),
				}); err != nil {
					errs <- err
					return
				}
			}
		}()
	}
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	if got := created.Session.Events().Len(); got != 50 {
		t.Fatalf("canonical history has %d events, want 50", got)
	}
	var count int64
	if err := s.db.Model(&storageEvent{}).Where("app_name = ? AND user_id = ? AND session_id = ?", "app", "user", "shared").Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 50 {
		t.Fatalf("database has %d events, want 50", count)
	}
}
