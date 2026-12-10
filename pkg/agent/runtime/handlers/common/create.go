package common

import (
	"context"
	"fmt"
	"maps"

	"github.com/verdverm/veg/pkg/agent/agents"
	"github.com/verdverm/veg/pkg/agent/config"
	"github.com/verdverm/veg/pkg/agent/services/environ"
	"google.golang.org/adk/v2/session"
)

type CreatePayload struct {
	User string `json:"user,omitempty"`

	Title   string `json:"title,omitempty"`
	Agent   string `json:"agent,omitempty"`
	Model   string `json:"model,omitempty"`
	EnvName string `json:"envName,omitempty"`

	Environ *environ.EnvironCreateOptions `json:"environ,omitempty"`
}

func SessionCreate(ctx context.Context, ar Runtime, payload CreatePayload) (session.Session, error) {
	cfg := ar.GetAgenticConfig()
	agentName := payload.Agent
	if agentName == "" {
		agentName = cfg.Defaults.Agent
	}
	agt, err := agents.LoadAgent(cfg, agentName)
	if err != nil {
		return nil, fmt.Errorf("in 'session.create' while loading agent: %w", err)
	}

	modelName := payload.Model
	if modelName == "" {
		modelName = cfg.Defaults.Model
	}
	if modelName == "" {
		modelName = agt.Model
	}
	envName := payload.EnvName
	if envName == "" {
		envName = cfg.Defaults.Environ
	}
	if envName == "" {
		envName = agt.Environ
	}

	initialState := map[string]any{
		"agent":   agentName,
		"model":   modelName,
		"envName": envName,
	}
	if payload.Title != "" {
		initialState["title"] = payload.Title
	}

	pe := payload.Environ
	if pe == nil {
		pe = new(environ.EnvironCreateOptions)
	}
	if pe.FromUri != "" || pe.SrcUri != "" || envName != "" {
		initialState["srcUri"] = pe.SrcUri
		pe.Name = envName

	}

	projectContents := make(map[string]string)
	// Project context files are loaded when the pending environment is created.
	agt.Project = config.ProjectConfig{ContextFiles: make(map[string]config.ContextFile, len(projectContents))}
	for name, content := range projectContents {
		agt.Project.ContextFiles[name] = config.ContextFile{
			Path:     name,
			Content:  content,
			Metadata: make(map[string]any),
		}
	}

	envCfg := cfg.Environs[envName]
	if envCfg.Name == "" {
		envCfg.Name = envName
	}
	systemPrompt, err := agents.RenderSystemPrompt(cfg, agt, envCfg)
	if err != nil {
		return nil, fmt.Errorf("in 'session.create' while rendering system prompt: %w", err)
	}
	initialState["systemPrompt"] = systemPrompt

	resp, err := ar.GetSessionService().Create(ctx, &session.CreateRequest{
		AppName: ar.GetAppName(),
		UserID:  payload.User,
		State:   initialState,
	})
	if err != nil {
		return nil, fmt.Errorf("Error creating session: %w", err)
	}

	sessionConfig := *cfg
	sessionConfig.Agents = maps.Clone(cfg.Agents)
	sessionConfig.Agents[agentName] = agt
	ar.SetSession(&Session{
		Sid:                  resp.Session.ID(),
		Agentic:              sessionConfig,
		Service:              ar.GetSessionService(),
		PendingEnv:           pe,
		InjectedContextFiles: make(map[string]bool),
	})
	return resp.Session, nil
}
