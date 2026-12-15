package agents

import (
	"context"

	"google.golang.org/adk/v2/session"

	"github.com/verdverm/veg/pkg/agent/config"
	"github.com/verdverm/veg/pkg/agent/policy"
	"github.com/verdverm/veg/pkg/agent/services/environ"
	vegsession "github.com/verdverm/veg/pkg/agent/services/session"
)

// UsageReader is implemented by the canonical session handle: it exposes the
// usage the session service owns. Callbacks read accounting through it.
type UsageReader interface {
	Usage() policy.Usage
}

// Session owns the runtime state for one agent session.
type Session struct {
	Sid string

	StopFunc context.CancelFunc

	// ActivityChan carries session activity updates (env creation, context
	// loading, tool setup, ...). This is separate from EventChan, which
	// streams LLM chat events. The TUI and websocket clients render these
	// as a status line showing what the session is currently doing.
	ActivityChan chan Activity
	OnActivity   func(Activity)

	Agentic              config.Config
	Service              session.Service
	PendingEnv           *environ.EnvironCreateOptions
	InjectedContextFiles map[string]bool

	// CanonicalSession is the session handle resolved by PreparePrompt, the
	// same object ADK's invocation context carries and the service appends to.
	// Callbacks close over this Session, so they read accounting from the kept
	// handle instead of re-fetching it by identity.
	CanonicalSession session.Session

	// Runtime-owned prompt execution state. These fields are guarded by the        runtime session mutex.
	LastPrompt    *vegsession.Prompt
	PromptRunning bool
	PromptPending bool
}

// Usage reads accounting from the kept canonical session handle when it
// exposes one, falling back to zero usage.
func (s *Session) Usage() policy.Usage {
	if s == nil {
		return policy.Usage{Session: policy.ScopeUsage{ToolCalls: map[string]int{}}, Turn: policy.ScopeUsage{ToolCalls: map[string]int{}}}
	}
	if reader, ok := s.CanonicalSession.(UsageReader); ok {
		return reader.Usage()
	}
	return policy.Usage{Session: policy.ScopeUsage{ToolCalls: map[string]int{}}, Turn: policy.ScopeUsage{ToolCalls: map[string]int{}}}
}

// Activity stage names. The TUI recognizes these to route activity updates
// (exec progress vs. status line).
const (
	StageExec    = "exec"
	StageEnviron = "environ"
)

// Per-script status vocabulary for exec batches and environ creation. The
// exec-batch states live in pkg/agent/services/environ; they are aliased here
// so the exec tool and TUI reference a single source.
const (
	StatusOK          = environ.StatusOK
	StatusError       = environ.StatusError
	StatusNotRun      = environ.StatusNotRun
	StatusRunning     = environ.StatusRunning
	StatusInterrupted = environ.StatusInterrupted
)

// StatusCreate marks an environment being created (environ stage activity).
const StatusCreate = "creating"

// Activity is a session-level status update, distinct from LLM chat events.
type Activity struct {
	Stage   string // machine name, e.g. "environ", "context", "prompt"
	Message string // human readable, e.g. "creating environ veg-agent"
	Done    bool   // the stage finished
	Err     error  // non-nil if the stage failed

	CallID string
	Index  int
	Status string
}

// Emit sends an activity update, never blocking. A nil ActivityChan (session
// without a listener) or a full buffer drops the update. OnActivity, when
// set, runs synchronously on the caller's goroutine before the buffered
// channel send.
func (s *Session) Emit(a Activity) {
	if s.OnActivity != nil {
		s.OnActivity(a)
	}
	if s.ActivityChan == nil {
		return
	}
	select {
	case s.ActivityChan <- a:
	default:
	}
}
