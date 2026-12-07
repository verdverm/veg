package core

import (
	"context"
	"time"
)

// SessionSummary is the DTO shape shared by mock fixtures now and real
// adapters in later phases (swap-the-implementation, not a page rewrite).
type SessionSummary struct {
	ID    string
	Title string
	Model string
	Cost  float64
	Turns int
}

// SessionSnapshot is the detail view of one session.
type SessionSnapshot struct {
	Summary SessionSummary
	History []string
}

// SessionsService is the narrow seam the agent module consumes.
type SessionsService interface {
	List(ctx context.Context) ([]SessionSummary, error)
	Get(ctx context.Context, sid string) (SessionSnapshot, error)
}

// MockSessions is a lorem-data implementation of SessionsService.
type MockSessions struct{}

func (MockSessions) List(_ context.Context) ([]SessionSummary, error) {
	return []SessionSummary{
		{ID: "mock-1", Title: "Refactor the CUE datamodel", Model: "mock-large", Cost: 1.24, Turns: 42},
		{ID: "mock-2", Title: "Debug Dagger pipeline", Model: "mock-small", Cost: 0.31, Turns: 11},
		{ID: "mock-3", Title: "Write golden tests", Model: "mock-large", Cost: 2.05, Turns: 77},
	}, nil
}

func (MockSessions) Get(_ context.Context, sid string) (SessionSnapshot, error) {
	sums, _ := MockSessions{}.List(context.Background())
	for _, s := range sums {
		if s.ID == sid {
			return SessionSnapshot{
				Summary: s,
				History: []string{
					"user: " + lorem,
					"assistant: lorem ipsum dolor sit amet, consectetur adipiscing elit.",
					"user: show me the golden tests",
					"assistant: sed do eiusmod tempor incididunt ut labore et dolore.",
				},
			}, nil
		}
	}
	return SessionSnapshot{}, nil
}

const lorem = "lorem ipsum dolor sit amet, consectetur adipiscing elit, sed do " +
	"eiusmod tempor incididunt ut labore et dolore magna aliqua"

// Lorem returns the shared lorem fixture text.
func Lorem() string { return lorem }

// ActivityEvent is a fake background-work event; real streams replace it in
// later phases. Revision tags let Update drop stale results.
type ActivityEvent struct {
	Rev  int
	Text string
	At   time.Time
}
