package common

import (
	"google.golang.org/adk/v2/model"
	"google.golang.org/adk/v2/session"

	"github.com/verdverm/veg/pkg/agent/agents"
	"github.com/verdverm/veg/pkg/agent/config"
	vegsession "github.com/verdverm/veg/pkg/agent/services/session"
)

type Session = agents.Session

type Runtime interface {
	GetAppName() string
	GetSessionService() session.Service
	GetAgenticConfig() *config.Config
	GetModels() map[string]model.LLM
	ReadEnvConfig() error
	GetSession(sid string) (*Session, bool)
	SetSession(s *Session)
}

type ChatRuntime interface {
	Runtime
	GetPromptQueue() vegsession.PromptQueue
	NotifyPrompt(sessionID string)
}
