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
	"testing"
	"time"

	"google.golang.org/adk/v2/session"
)

// Two service callers use the same stored session like the runner and
// mid-turn project-context injection do.
//
// This is a regression test for the stale-session failure described in
// docs/working/branch-review-fix-session-zero-timestamp.md §2: the injection
// appends must advance the one canonical updatedAt rather than leaving the
// runner's reference stale.
func Test_databaseService_AppendEvent_TwoWritersShareCanonicalSession(t *testing.T) {
	s := emptyService(t)
	ctx := t.Context()

	created, err := s.Create(ctx, &session.CreateRequest{
		AppName: "app", UserID: "user", SessionID: "s1",
	})
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	runnerSession := created.Session

	base := time.Now().UTC().Truncate(time.Microsecond)
	event := func(at time.Time, id string) *session.Event {
		return &session.Event{ID: id, Author: "agent", Timestamp: at}
	}

	// The runner appends through its own session value.
	if err := s.AppendEvent(ctx, runnerSession, event(base, "runner-1")); err != nil {
		t.Fatalf("runner append 1: %v", err)
	}

	// Mid-turn injection fetches its own session value and appends twice.
	got, err := s.Get(ctx, &session.GetRequest{
		AppName: "app", UserID: "user", SessionID: "s1",
	})
	if err != nil {
		t.Fatalf("Get (injection) failed: %v", err)
	}
	injectionSession := got.Session
	if injectionSession != runnerSession {
		t.Fatal("Get returned a duplicate mutable session instead of the canonical session")
	}
	for i, id := range []string{"inject-1", "inject-2"} {
		if err := s.AppendEvent(ctx, injectionSession, event(base.Add(time.Duration(i+1)*time.Millisecond), id)); err != nil {
			t.Fatalf("injection append %s: %v", id, err)
		}
	}

	// The runner's next append through its still-held session value.
	err = s.AppendEvent(ctx, runnerSession, event(base.Add(3*time.Millisecond), "runner-2"))
	if err != nil {
		t.Fatalf("runner append 2 poisoned by out-of-band appends: %v", err)
	}
	if got := runnerSession.Events().Len(); got != 4 {
		t.Fatalf("canonical history has %d events, want 4", got)
	}
}
