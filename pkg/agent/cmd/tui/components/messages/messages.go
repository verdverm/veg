package messages

import (
	"time"

	"google.golang.org/genai"
)

// The component tree is fed data, never reads the model. These are the
// messages the shell sends down the tree; each component handles the ones it
// understands and ignores the rest, so the parent forwards everything.

// StatusMsg reports the session-level processing state: whether a turn is
// in flight, and the live spinner glyph to show while it is. Sent by the
// shell on every tick while processing.
type StatusMsg struct {
	Processing bool
	Spinner    string
}

// VerbosityMsg sets tool and thought verbosity for the whole tree.
type VerbosityMsg struct {
	Tool    ToolVerbosity
	Thought ThoughtVerbosity
}

// ProgressMsg reports live per-entry progress of a running tool call, keyed
// by call ID and batch entry index. Only execComponent consumes it today;
// the tool frame routes it by ID so the right component picks it up.
type ProgressMsg struct {
	CallID string
	Index  int
	Status string
}

// ThemeMsg carries a fresh Styles for the tree (light/dark flip).
type ThemeMsg struct {
	Styles Styles
}

// SetContentMsg carries the initial or updated data of a message: the event
// it renders. Sending it again with a new pointer re-renders the message.
type SetContentMsg struct {
	Event *Event
}

// Event is the renderable projection of one session event: its content
// parts plus the flags the transcript cares about. The shell converts ADK
// events into this so the component tree never imports the session package.
// All fields are comparable / stable so a tree can cache on it.
type Event struct {
	ID           string
	InvocationID string
	Timestamp    time.Time
	Author       string
	Partial      bool
	Interrupted  bool
	Content      *genai.Content
	Usage        *genai.GenerateContentResponseUsageMetadata

	// Env is the environment in effect for this message, resolved by the shell
	// from the state deltas up to and including this event.
	Env string

	// Position carries the message's index in the whole session and the
	// turn/event counters the info line shows. The shell computes them once
	// per render; the component only formats them.
	Position Position

	// Elapsed is the work time attributed to this message, computed by the
	// shell over the invocation's prior events. Zero hides the duration.
	Elapsed time.Duration

	// Cost is the priced cost of this message's usage, "" when unpriced.
	Cost string
}

// Position is where a message sits in the session, as the info line shows it.
type Position struct {
	Index       int // 0-based index in the session's event list
	Turn        int // 1-based turn number this message belongs to
	TurnsEvents string
}

// ClockMsg drives the elapsed-time counter of an in-flight message. It is
// sent on every tick while processing so the info line stays live without
// the tree caching a frozen duration.
type ClockMsg time.Time
