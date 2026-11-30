package common

import (
	"context"
	"fmt"
	"maps"
	"time"

	"github.com/google/uuid"
	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/runner"
	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"

	"github.com/verdverm/veg/pkg/agent/agents"
	"github.com/verdverm/veg/pkg/agent/config"
	"github.com/verdverm/veg/pkg/agent/services/environ"
	"github.com/verdverm/veg/pkg/runtime"
)

type ChatPayload struct {
	User    string `json:"user"`
	Text    string `json:"text"`
	Sid     string `json:"sid"`
	Agent   string `json:"agent"`
	Model   string `json:"model"`
	Environ string `json:"environ"`

	// OnActivity receives lazy session initialization updates synchronously.
	// Callers must subscribe before SessionChat starts creating the environ.
	OnActivity func(agents.Activity) `json:"-"`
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

	s, found := ar.GetSession(p.Sid)
	if !found {
		s = &Session{Sid: p.Sid}
	}
	s.Agentic = *cfg
	s.Service = ar.GetSessionService()
	s.InjectedContextFiles = injectedContextFiles
	s.Session = &sess

	// lazy environ setup: the env was not created during session.create to
	// avoid an eager (slow) Dagger build before the user sees any feedback.
	// The first message is the trigger, it pays the env cost now.
	state := maps.Collect(sess.State().All())
	if _, hasEnv := state["currEnv"]; !hasEnv && s.PendingEnv != nil {
		pending := s.PendingEnv
		envName, err := sessionString(sess, "envName")
		if err != nil {
			return nil, fmt.Errorf("common.SessionChat.environ: %w", err)
		}
		if envName != "" {
			pending.Name = envName
		}
		s.ActivityChan = make(chan agents.Activity, 16)
		emit := func(stage, msg string, done bool, err error) {
			activity := agents.Activity{Stage: stage, Message: msg, Done: done, Err: err}
			if p.OnActivity != nil {
				p.OnActivity(activity)
			}
			s.Emit(activity)
		}
		envUri, newPrompt, err := ensureEnviron(r.Ctx, cfg, sess, pending, emit)
		if err != nil {
			emit("environ", "environ setup failed", true, err)
			return nil, err
		}
		prompt = newPrompt
		err = ar.GetSessionService().AppendEvent(r.Ctx, sess, &session.Event{
			Author:       "user",
			ID:           uuid.NewString(),
			InvocationID: uuid.NewString(),
			Timestamp:    time.Now().UTC(),
			Actions: session.EventActions{
				StateDelta: map[string]any{
					"origEnv":      envUri,
					"currEnv":      envUri,
					"systemPrompt": prompt,
				},
			},
		})
		if err != nil {
			return nil, fmt.Errorf("common.SessionChat.setEnvState: %w", err)
		}
		s.PendingEnv = nil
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

// ensureEnviron lazily creates the runtime session's pending environment,
// loads project context files, and renders the corresponding system prompt.
func ensureEnviron(
	ctx context.Context,
	cfg *config.Config,
	sess session.Session,
	pe *environ.EnvironCreateOptions,
	emit func(stage, msg string, done bool, err error),
) (string, string, error) {
	if pe.FromUri == "" && pe.Name != "" {
		configured, ok := cfg.Environs[pe.Name]
		if !ok {
			return "", "", fmt.Errorf("common.ensureEnviron: unknown environment %q", pe.Name)
		}
		if configured.SpecValue.Exists() {
			pe.EnvValue = configured.SpecValue
		} else if configured.Spec.From != "" {
			pe.FromUri = "oci://" + configured.Spec.From
		}
	}

	emit("environ", "creating environ", false, nil)
	envUri, err := environ.Client().Create(pe)
	if err != nil {
		emit("environ", "creating environ", true, err)
		return "", "", fmt.Errorf("in 'session.chat' while creating env: %w", err)
	}
	emit("environ", "creating environ", true, nil)

	emit("context", "loading project instructions", false, nil)
	projectContents, err := environ.Client().FindAgentFiles(envUri)
	if err != nil {
		emit("context", "loading project instructions", true, err)
		return "", "", fmt.Errorf("in 'session.chat' while loading project instructions: %w", err)
	}
	emit("context", fmt.Sprintf("loading project instructions (%d files)", len(projectContents)), true, nil)

	agentName, err := sessionString(sess, "agent")
	if err != nil {
		return "", "", fmt.Errorf("common.ensureEnviron.agent: %w", err)
	}
	agt, err := agents.LoadAgent(cfg, agentName)
	if err != nil {
		return "", "", fmt.Errorf("common.ensureEnviron while loading agent: %w", err)
	}
	agt.Project = config.ProjectConfig{ContextFiles: make(map[string]config.ContextFile, len(projectContents))}
	for name, content := range projectContents {
		agt.Project.ContextFiles[name] = config.ContextFile{
			Path:     name,
			Content:  content,
			Metadata: make(map[string]any),
		}
	}

	emit("prompt", "rendering system prompt", false, nil)
	prompt, err := agents.RenderSystemPrompt(cfg, agt)
	if err != nil {
		emit("prompt", "rendering system prompt", true, err)
		return "", "", fmt.Errorf("common.ensureEnviron while rendering system prompt: %w", err)
	}
	emit("prompt", "rendering system prompt", true, nil)

	return string(envUri), prompt, nil
}
