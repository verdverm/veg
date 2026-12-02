package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/model"
	"google.golang.org/adk/v2/runner"
	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"

	"github.com/verdverm/veg/pkg/agent/agents"
	"github.com/verdverm/veg/pkg/agent/runtime/handlers/common"
	vegsession "github.com/verdverm/veg/pkg/agent/services/session"
)

func (r *Runtime) executePrompt(parent context.Context, prompt *vegsession.Prompt) {
	runCtx, cancel := context.WithCancel(parent)
	r.sessionsMx.Lock()
	if s := r.sessions[prompt.SessionID]; s != nil {
		s.StopFunc = cancel
	}
	r.sessionsMx.Unlock()
	defer func() {
		cancel()
		r.sessionsMx.Lock()
		if s := r.sessions[prompt.SessionID]; s != nil {
			s.StopFunc = nil
		}
		r.sessionsMx.Unlock()
	}()

	var payload common.ChatPayload
	runErr := json.Unmarshal(prompt.Payload, &payload)
	var invocations map[string]struct{}
	if runErr == nil {
		payload.User = prompt.UserID
		payload.OnActivity = func(activity agents.Activity) {
			r.publishPrompt(prompt.SessionID, PromptUpdate{Prompt: prompt, Activity: &activity})
		}
		invocations, runErr = r.executeAgent(runCtx, prompt, &payload)
	}

	if runCtx.Err() != nil {
		repairCtx := context.WithoutCancel(runCtx)
		if err := r.finalizeInterruptedCalls(repairCtx, prompt, invocations); err != nil {
			runErr = errors.Join(runErr, fmt.Errorf("finalize interrupted calls: %w", err))
		}
		if runErr == nil || errors.Is(runErr, context.Canceled) {
			runErr = fmt.Errorf("prompt interrupted: %w", runCtx.Err())
		}
	}

	if runErr == nil {
		if err := r.PromptQueue.CompletePrompt(context.WithoutCancel(parent), vegsession.CompletePromptRequest{AppName: prompt.AppName, UserID: prompt.UserID, SessionID: prompt.SessionID, PromptID: prompt.ID}); err != nil {
			runErr = err
		} else {
			prompt.Status = vegsession.PromptCompleted
		}
	}
	if runErr != nil {
		prompt.Status = vegsession.PromptFailed
		prompt.Error = runErr.Error()
		if err := r.PromptQueue.FailPrompt(context.WithoutCancel(parent), vegsession.FailPromptRequest{AppName: prompt.AppName, UserID: prompt.UserID, SessionID: prompt.SessionID, PromptID: prompt.ID, Error: runErr}); err != nil {
			runErr = errors.Join(runErr, err)
		}
		r.publishPrompt(prompt.SessionID, PromptUpdate{Prompt: prompt, Err: runErr})
		return
	}
	r.publishPrompt(prompt.SessionID, PromptUpdate{Prompt: prompt})
}

// executeAgent owns session/environment preparation and ADK execution. Queue
// scheduling remains in runPrompts; both operate on Runtime-owned session state.
func (r *Runtime) executeAgent(ctx context.Context, prompt *vegsession.Prompt, payload *common.ChatPayload) (map[string]struct{}, error) {
	prepared, err := common.PreparePrompt(ctx, r, payload)
	if err != nil {
		return nil, err
	}
	a, err := agents.BuildAgentWithSystemPrompt(prepared.Config, prepared.AgentName, prepared.ModelName, r.Models, nil, prepared.SystemPrompt, prepared.Session)
	if err != nil {
		return nil, fmt.Errorf("build agent %q: %w", prepared.AgentName, err)
	}
	adkRunner, err := runner.New(runner.Config{AppName: r.AppName, Agent: a, SessionService: r.S})
	if err != nil {
		return nil, fmt.Errorf("initialize runner for %q: %w", a.Name(), err)
	}

	invocations := make(map[string]struct{})
	var runErr error
	userMessage := genai.NewContentFromText(payload.Text, genai.RoleUser)
	for event, iterErr := range adkRunner.Run(ctx, payload.User, payload.Sid, userMessage, agent.RunConfig{StreamingMode: agent.StreamingModeNone}, runner.WithYieldUserMessage()) {
		if iterErr != nil {
			runErr = errors.Join(runErr, iterErr)
			r.publishPrompt(prompt.SessionID, PromptUpdate{Prompt: prompt, Err: iterErr})
			continue
		}
		if event == nil {
			continue
		}
		if event.InvocationID != "" {
			invocations[event.InvocationID] = struct{}{}
		}
		r.publishPrompt(prompt.SessionID, PromptUpdate{Prompt: prompt, Event: event})
	}
	return invocations, runErr
}

type interruptedCallGroup struct {
	invocationID string
	event        *session.Event
	parts        []*genai.Part
}

// finalizeInterruptedCalls appends terminal responses without modifying the
// original call events. Existing responses make the operation idempotent.
func (r *Runtime) finalizeInterruptedCalls(ctx context.Context, prompt *vegsession.Prompt, invocations map[string]struct{}) error {
	resp, err := r.S.Get(ctx, &session.GetRequest{AppName: prompt.AppName, UserID: prompt.UserID, SessionID: prompt.SessionID})
	if err != nil {
		return err
	}
	events := slices.Collect(resp.Session.Events().All())
	responses := make(map[string]struct{})
	for _, event := range events {
		if event.Content == nil {
			continue
		}
		for _, part := range event.Content.Parts {
			if part != nil && part.FunctionResponse != nil && part.FunctionResponse.ID != "" {
				responses[event.InvocationID+"\x00"+part.FunctionResponse.ID] = struct{}{}
			}
		}
	}
	groups := make(map[string]*interruptedCallGroup)
	for _, event := range events {
		if event.Content == nil || (len(invocations) > 0 && !hasInvocation(invocations, event.InvocationID)) {
			continue
		}
		longRunning := make(map[string]struct{}, len(event.LongRunningToolIDs))
		for _, id := range event.LongRunningToolIDs {
			longRunning[id] = struct{}{}
		}
		for _, part := range event.Content.Parts {
			if part == nil || part.FunctionCall == nil || part.FunctionCall.ID == "" {
				continue
			}
			call := part.FunctionCall
			if _, ok := longRunning[call.ID]; ok {
				continue
			}
			if _, ok := responses[event.InvocationID+"\x00"+call.ID]; ok {
				continue
			}
			key := event.InvocationID + "\x00" + event.Author + "\x00" + event.Branch + "\x00" + event.IsolationScope
			group := groups[key]
			if group == nil {
				group = &interruptedCallGroup{invocationID: event.InvocationID, event: event}
				groups[key] = group
			}
			group.parts = append(group.parts, &genai.Part{FunctionResponse: &genai.FunctionResponse{ID: call.ID, Name: call.Name, Response: map[string]any{"status": "interrupted", "error": "Tool execution was interrupted by the user"}}})
			responses[event.InvocationID+"\x00"+call.ID] = struct{}{}
		}
	}
	for _, group := range groups {
		event := &session.Event{
			ID: uuid.NewString(), InvocationID: group.invocationID, Author: group.event.Author,
			Branch: group.event.Branch, IsolationScope: group.event.IsolationScope, Timestamp: time.Now().UTC(),
			LLMResponse: model.LLMResponse{
				Content:      &genai.Content{Role: genai.RoleUser, Parts: group.parts},
				Interrupted:  true,
				TurnComplete: true,
			},
		}
		if err := r.S.AppendEvent(ctx, resp.Session, event); err != nil {
			return err
		}
		r.publishPrompt(prompt.SessionID, PromptUpdate{Prompt: prompt, Event: event})
	}
	return nil
}

func hasInvocation(invocations map[string]struct{}, id string) bool {
	_, ok := invocations[id]
	return ok
}
