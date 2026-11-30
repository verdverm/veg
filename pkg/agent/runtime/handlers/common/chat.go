package common

import (
	"context"
	"fmt"

	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/runner"
	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"

	"github.com/verdverm/veg/pkg/agent/agents"
	"github.com/verdverm/veg/pkg/runtime"
)

type ChatPayload struct {
	User    string `json:"user"`
	Text    string `json:"text"`
	Sid     string `json:"sid"`
	Agent   string `json:"agent"`
	Model   string `json:"model"`
	Environ string `json:"environ"`
}

// TODO, how do we emit events to the TUI and Websocket?
// TODO, how do we tie this to a particular client or user (want more info than username, pass in struct, or lookup based on ID, also authnz eventually)
func SessionChat(r *runtime.Runtime, ar Runtime, p *ChatPayload) (*Session, error) {
	resp, err := ar.GetSessionService().Get(r.Ctx, &session.GetRequest{
		AppName:   ar.GetAppName(),
		UserID:    p.User,
		SessionID: p.Sid,
	})
	if err != nil {
		return nil, fmt.Errorf("common.SessionChat.getSession: %w", err)
	}
	sess := resp.Session
	cfg := ar.GetAgenticConfig()
	injectedContextFiles := make(map[string]bool)
	if active, found := ar.GetSession(p.Sid); found {
		if active.Agentic.Agents != nil {
			cfg = &active.Agentic
		}
		if active.InjectedContextFiles != nil {
			injectedContextFiles = active.InjectedContextFiles
		}
	}

	agentName, err := sessionString(sess, "agent")
	if err != nil {
		return nil, fmt.Errorf("common.SessionChat.agent: %w", err)
	}
	modelName, err := sessionString(sess, "model")
	if err != nil {
		return nil, fmt.Errorf("common.SessionChat.model: %w", err)
	}
	prompt, err := sessionString(sess, "systemPrompt")
	if err != nil {
		return nil, fmt.Errorf("common.SessionChat.systemPrompt: %w", err)
	}

	// --- This is how you serialize a typed response ---
	userMsg := genai.NewContentFromText(p.Text, genai.RoleUser)

	// log.Println("userMsg", userMsg)

	// TODO, attach this to the session or client

	s := &Session{
		Sid:                  p.Sid,
		Agentic:              *cfg,
		Service:              ar.GetSessionService(),
		InjectedContextFiles: injectedContextFiles,
		Session:              &sess,
	}

	// Reuse the prompt captured during session initialization. Rebuilding the
	// runner for a user turn must not rebuild the system instructions.
	a, err := agents.BuildAgentWithSystemPrompt(cfg, agentName, modelName, ar.GetModels(), nil, prompt, s)
	if err != nil {
		return nil, fmt.Errorf("while building agent %q: %w", agentName, err)
	}

	R, err := runner.New(runner.Config{
		AppName:        ar.GetAppName(),
		Agent:          a,
		SessionService: s.Service,
	})
	if err != nil {
		return nil, fmt.Errorf("while initializing runner for %q: %w", a.Name(), err)
	}

	// setup session chans
	evtChan := make(chan *session.Event, 32)
	errChan := make(chan error, 4)
	chatCtx, chatStop := context.WithCancel(r.Ctx)

	s.EventChan = evtChan
	s.ErrorChan = errChan
	s.StopFunc = chatStop
	ar.SetSession(s)

	go func() {
		// streamingMode := agent.StreamingModeSSE
		streamingMode := agent.StreamingModeNone
		for event, err := range R.Run(chatCtx, p.User, p.Sid, userMsg, agent.RunConfig{
			StreamingMode: streamingMode,
		}, runner.WithYieldUserMessage()) {
			if err == nil {
				evtChan <- event
			} else {
				errChan <- err
			}
		}
	}()

	return s, nil
}

func sessionString(sess session.Session, key string) (string, error) {
	value, err := sess.State().Get(key)
	if err != nil {
		return "", err
	}
	text, ok := value.(string)
	if !ok || text == "" {
		return "", fmt.Errorf("session state %q is not a non-empty string", key)
	}
	return text, nil
}
