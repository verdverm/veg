package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/model"
	"google.golang.org/adk/v2/platform"
	"google.golang.org/adk/v2/runner"
	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"

	"github.com/verdverm/veg/pkg/agent/agents"
	agentconfig "github.com/verdverm/veg/pkg/agent/config"
	"github.com/verdverm/veg/pkg/agent/runtime/handlers/common"
	vegsession "github.com/verdverm/veg/pkg/agent/services/session"
)

func (r *Runtime) executePrompt(parent context.Context, prompts []*vegsession.Prompt) error {
	prompt := prompts[0]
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
	var runErr error
	texts := make([]string, 0, len(prompts))
	for i, queued := range prompts {
		var next common.ChatPayload
		if err := json.Unmarshal(queued.Payload, &next); err != nil {
			runErr = errors.Join(runErr, err)
			break
		}
		if i == 0 {
			payload = next
		}
		texts = append(texts, next.Text)
	}
	payload.Text = strings.Join(texts, "\n\n")
	var invocations map[string]struct{}
	var partials []*session.Event
	if runErr == nil {
		payload.User = prompt.UserID
		payload.OnActivity = func(activity agents.Activity) {
			r.publishPrompt(prompt.SessionID, PromptUpdate{Prompt: prompt, Activity: &activity})
		}
		invocations, partials, runErr = r.executeAgent(runCtx, prompt, &payload)
	}

	if runCtx.Err() != nil {
		repairCtx := context.WithoutCancel(runCtx)
		if err := r.finalizeInterruptedPartials(repairCtx, prompt, partials); err != nil {
			runErr = errors.Join(runErr, fmt.Errorf("finalize interrupted partials: %w", err))
		}
		if err := r.finalizeInterruptedCalls(repairCtx, prompt, invocations); err != nil {
			runErr = errors.Join(runErr, fmt.Errorf("finalize interrupted calls: %w", err))
		}
		if runErr == nil || errors.Is(runErr, context.Canceled) {
			runErr = fmt.Errorf("prompt interrupted: %w", runCtx.Err())
		}
	}

	if runErr == nil {
		for _, queued := range prompts {
			if err := r.PromptQueue.CompletePrompt(context.WithoutCancel(parent), vegsession.CompletePromptRequest{AppName: queued.AppName, UserID: queued.UserID, SessionID: queued.SessionID, PromptID: queued.ID}); err != nil {
				runErr = errors.Join(runErr, err)
			} else {
				queued.Status = vegsession.PromptCompleted
			}
		}
	}
	if runErr != nil {
		for _, queued := range prompts {
			if queued.Status == vegsession.PromptCompleted {
				r.publishPrompt(queued.SessionID, PromptUpdate{Prompt: queued})
				continue
			}
			queued.Status = vegsession.PromptFailed
			queued.Error = runErr.Error()
			if err := r.PromptQueue.FailPrompt(context.WithoutCancel(parent), vegsession.FailPromptRequest{AppName: queued.AppName, UserID: queued.UserID, SessionID: queued.SessionID, PromptID: queued.ID, Error: runErr}); err != nil {
				runErr = errors.Join(runErr, err)
			}
			r.publishPrompt(queued.SessionID, PromptUpdate{Prompt: queued, Err: runErr})
		}
		return runErr
	}
	for _, queued := range prompts {
		r.publishPrompt(queued.SessionID, PromptUpdate{Prompt: queued})
	}
	return nil
}

// executeAgent owns session/environment preparation and ADK execution. Queue
// scheduling remains in runPrompts; both operate on Runtime-owned session state.
func (r *Runtime) executeAgent(ctx context.Context, prompt *vegsession.Prompt, payload *common.ChatPayload) (map[string]struct{}, []*session.Event, error) {
	prepared, err := common.PreparePrompt(ctx, r, payload)
	if err != nil {
		return nil, nil, err
	}
	prepared.Session.OnActivity = payload.OnActivity
	a, err := agents.BuildAgentWithSystemPrompt(prepared.Config, prepared.AgentName, prepared.ModelName, r.Models, nil, prepared.SystemPrompt, prepared.Session)
	if err != nil {
		return nil, nil, fmt.Errorf("build agent %q: %w", prepared.AgentName, err)
	}
	adkRunner, err := runner.New(runner.Config{AppName: r.AppName, Agent: a, SessionService: r.S})
	if err != nil {
		return nil, nil, fmt.Errorf("initialize runner for %q: %w", a.Name(), err)
	}

	invocations := make(map[string]struct{})
	partials := make([]*session.Event, 0)
	partialIndexes := make(map[string]int)
	finalizedPartials := make(map[string]struct{})
	var runErr error
	userMessage := genai.NewContentFromText(payload.Text, genai.RoleUser)
	parallel := payload.ParallelToolCalls
	if !parallel {
		agt := prepared.Config.Agents[prepared.AgentName]
		parallel = agentconfig.ResolvePolicy(prepared.Config.Policy, agt.Policy).ParallelEnabled()
	}
	if !parallel {
		ctx = platform.WithTaskRunner(ctx, func(ctx context.Context, tasks []func(context.Context)) {
			for _, task := range tasks {
				task(ctx)
			}
		})
	}
	for event, iterErr := range adkRunner.Run(ctx, payload.User, payload.Sid, userMessage, agent.RunConfig{StreamingMode: agent.StreamingModeSSE}, runner.WithYieldUserMessage()) {
		if iterErr != nil {
			// Runner-level errors are terminal for the invocation. Stop pulling
			// immediately so ADK unwinds the workflow instead of hanging on it.
			runErr = errors.Join(runErr, iterErr)
			break
		}
		if event == nil {
			continue
		}
		if event.InvocationID != "" {
			invocations[event.InvocationID] = struct{}{}
		}
		if event.Partial {
			if index, ok := partialIndexes[event.ID]; ok {
				partials[index] = mergePartialEvent(partials[index], event)
			} else {
				partialIndexes[event.ID] = len(partials)
				partials = append(partials, mergePartialEvent(nil, event))
			}
		} else {
			finalizedPartials[event.ID] = struct{}{}
		}
		r.publishPrompt(prompt.SessionID, PromptUpdate{Prompt: prompt, Event: event})
	}

	partials = slices.DeleteFunc(partials, func(partial *session.Event) bool {
		_, finalized := finalizedPartials[partial.ID]
		return finalized
	})

	return invocations, partials, runErr
}

// finalizeInterruptedPartials stores the accumulated stream before the
// terminal interrupted event finalizes it. Normal successful turns continue
// to persist only their final responses.
func (r *Runtime) finalizeInterruptedPartials(ctx context.Context, prompt *vegsession.Prompt, partials []*session.Event) error {
	if len(partials) == 0 {
		return nil
	}
	resp, err := r.S.Get(ctx, &session.GetRequest{AppName: prompt.AppName, UserID: prompt.UserID, SessionID: prompt.SessionID})
	if err != nil {
		return err
	}
	for _, partial := range partials {
		event := *partial
		event.Partial = true
		event.Interrupted = false
		event.TurnComplete = false
		event.Timestamp = time.Now().UTC()
		if err := r.S.AppendEvent(ctx, resp.Session, &event); err != nil {
			return err
		}
	}
	return nil
}

func mergePartialEvent(previous, delta *session.Event) *session.Event {
	if previous == nil {
		clone := *delta
		if delta.Content != nil {
			clone.Content = &genai.Content{Role: delta.Content.Role, Parts: slices.Clone(delta.Content.Parts)}
		}
		return &clone
	}

	merged := *delta
	if delta.Content == nil {
		merged.Content = previous.Content
		return &merged
	}
	parts := slices.Clone(previous.Content.Parts)
	for _, part := range delta.Content.Parts {
		if part == nil {
			continue
		}
		if part.Text != "" && len(parts) > 0 {
			last := parts[len(parts)-1]
			if last != nil && last.Text != "" && last.Thought == part.Thought && last.FunctionCall == nil && last.FunctionResponse == nil {
				combined := *last
				combined.Text += part.Text
				parts[len(parts)-1] = &combined
				continue
			}
		}
		replaced := false
		if part.FunctionCall != nil {
			// A call without an ID is matched by name: it cannot be matched to
			// a response, so appending a second copy per streaming delta would
			// leave the model with two calls and one response.
			for i, existing := range parts {
				if existing == nil || existing.FunctionCall == nil {
					continue
				}
				if part.FunctionCall.ID != "" {
					if existing.FunctionCall.ID == part.FunctionCall.ID {
						parts[i] = part
						replaced = true
						break
					}
					continue
				}
				if existing.FunctionCall.ID == "" && existing.FunctionCall.Name == part.FunctionCall.Name {
					parts[i] = part
					replaced = true
					break
				}
			}
		}
		if !replaced {
			parts = append(parts, part)
		}
	}
	merged.Content = &genai.Content{Role: delta.Content.Role, Parts: parts}
	return &merged
}

type interruptedCallGroupKey struct {
	invocationID   string
	author         string
	branch         string
	isolationScope string
}

type toolResponseKey struct {
	invocationID string
	callID       string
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
	groups := make(map[interruptedCallGroupKey]*interruptedCallGroup)
	groupFor := func(event *session.Event) *interruptedCallGroup {
		key := interruptedCallGroupKey{
			invocationID:   event.InvocationID,
			author:         event.Author,
			branch:         event.Branch,
			isolationScope: event.IsolationScope,
		}
		if groups[key] == nil {
			groups[key] = &interruptedCallGroup{invocationID: event.InvocationID, event: event}
		}
		return groups[key]
	}
	responses := make(map[toolResponseKey]struct{})
	for _, event := range events {
		if event.Content == nil {
			continue
		}
		for _, part := range event.Content.Parts {
			if part == nil || part.FunctionResponse == nil || part.FunctionResponse.ID == "" {
				continue
			}
			responses[toolResponseKey{invocationID: event.InvocationID, callID: part.FunctionResponse.ID}] = struct{}{}
			// An answered call in this canceled run still needs a terminal
			// interruption marker. Recovery with nil invocations is excluded.
			if len(invocations) > 0 && hasInvocation(invocations, event.InvocationID) {
				groupFor(event)
			}
		}
	}
	// A partial response also needs a terminal interrupted event when no tool
	// call is pending. The event finalizes its persisted partial in place.
	for _, event := range events {
		if !event.Partial || (len(invocations) > 0 && !hasInvocation(invocations, event.InvocationID)) {
			continue
		}
		groupFor(event)
	}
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
			if _, ok := responses[toolResponseKey{invocationID: event.InvocationID, callID: call.ID}]; ok {
				continue
			}
			group := groupFor(event)
			group.parts = append(group.parts, &genai.Part{FunctionResponse: &genai.FunctionResponse{ID: call.ID, Name: call.Name, Response: map[string]any{"status": "interrupted", "error": "No tool result recorded: the run stopped or the server restarted before the response was persisted. This is synthetic cleanup, not a user interruption or permission denial; tool outcome is unknown, so verify state before retrying."}}})
			responses[toolResponseKey{invocationID: event.InvocationID, callID: call.ID}] = struct{}{}
		}
	}
	for _, group := range groups {
		event := &session.Event{
			ID: uuid.NewString(), InvocationID: group.invocationID, Author: group.event.Author,
			Branch: group.event.Branch, IsolationScope: group.event.IsolationScope, Timestamp: time.Now().UTC(),
			LLMResponse: model.LLMResponse{
				Content:      &genai.Content{Role: genai.RoleModel, Parts: group.parts},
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
