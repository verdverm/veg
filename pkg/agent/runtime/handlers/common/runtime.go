package common

import (
	"context"

	"google.golang.org/adk/v2/model"
	"google.golang.org/adk/v2/session"

	"github.com/verdverm/veg/pkg/agent/config"
)

type Session struct {
	Sid string

	EventChan chan *session.Event
	ErrorChan chan error
	StopFunc  context.CancelFunc

	Agentic config.Config

	Session *session.Session
}

type Runtime interface {
	GetAppName() string
	GetSessionService() session.Service
	GetAgenticConfig() *config.Config
	GetModels() map[string]model.LLM
	ReadEnvConfig() error
	SetSession(s *Session)
}
