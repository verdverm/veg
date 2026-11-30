package agents

import (
	"context"

	"google.golang.org/adk/v2/session"

	"github.com/verdverm/veg/pkg/agent/config"
)

// Session owns the runtime state for one agent session.
type Session struct {
	Sid string

	EventChan chan *session.Event
	ErrorChan chan error
	StopFunc  context.CancelFunc

	Agentic              config.Config
	Service              session.Service
	InjectedContextFiles map[string]bool

	Session *session.Session
}
