package agents

import (
	"context"

	"google.golang.org/adk/v2/session"

	"github.com/verdverm/veg/pkg/agent/config"
	"github.com/verdverm/veg/pkg/agent/services/environ"
	vegsession "github.com/verdverm/veg/pkg/agent/services/session"
)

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

	// Runtime-owned prompt execution state. These fields are guarded by the        runtime session mutex.
	LastPrompt    *vegsession.Prompt
	PromptRunning bool
	PromptPending bool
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
