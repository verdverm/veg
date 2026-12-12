package messages

import (
	"time"

	"google.golang.org/adk/v2/session"
)

// Event math over ADK session events: pure helpers the shell uses to
// project a session into the component tree's Events. They live here so
// both the shell and the components agree on what a turn and work time are.

// IsPromptEvent reports whether the event is a user chat prompt (text, not a
// state-delta or function-response event).
func IsPromptEvent(evt *session.Event) bool {
	if evt == nil || evt.Author != "user" || evt.Content == nil {
		return false
	}
	hasText := false
	for _, p := range evt.Content.Parts {
		if p == nil {
			continue
		}
		if p.FunctionResponse != nil {
			return false
		}
		if p.Text != "" && !p.Thought {
			hasText = true
		}
	}
	return hasText
}

// MessageEnv returns the environment in effect at index: the most recent
// currEnv state delta up to and including it, falling back to current.
func MessageEnv(events []*session.Event, index int, current string) string {
	currEnv := current
	for i := 0; i <= index && i < len(events); i++ {
		if env, ok := events[i].Actions.StateDelta["currEnv"].(string); ok {
			currEnv = env
		}
	}
	return currEnv
}

// WorkDuration is the time the event at index spent working: summed over its
// invocation's gaps up to and including it.
func WorkDuration(events []*session.Event, index int) time.Duration {
	if index < 0 || index >= len(events) {
		return 0
	}
	invocationID := events[index].InvocationID
	var elapsed time.Duration
	for i := 1; i <= index; i++ {
		if events[i].InvocationID == invocationID {
			elapsed += WorkDelta(events, i)
		}
	}
	return elapsed
}

// WorkDelta is the gap to the previous event of the same invocation.
func WorkDelta(events []*session.Event, index int) time.Duration {
	if index <= 0 || index >= len(events) {
		return 0
	}
	evt, prev := events[index], events[index-1]
	if evt.InvocationID != prev.InvocationID {
		return 0
	}
	if d := evt.Timestamp.Sub(prev.Timestamp); d > 0 {
		return d
	}
	return 0
}
