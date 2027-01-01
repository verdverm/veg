package runtime

import (
	"context"
	"fmt"
	"sync"

	"google.golang.org/adk/v2/session"

	"github.com/verdverm/veg/pkg/agent/agents"
	"github.com/verdverm/veg/pkg/agent/runtime/handlers/common"
	vegsession "github.com/verdverm/veg/pkg/agent/services/session"
)

// PromptUpdate is delivered to independent, buffered session subscribers.
type PromptUpdate struct {
	Prompt   *vegsession.Prompt
	Event    *session.Event
	Activity *agents.Activity
	Err      error
}

type PromptSubscription struct {
	Updates chan PromptUpdate
	done    chan struct{}
	once    sync.Once
}

func (s *PromptSubscription) Close()                { s.once.Do(func() { close(s.done) }) }
func (s *PromptSubscription) Done() <-chan struct{} { return s.done }

// NotifyPrompt wakes execution for a session. Runtime session state tracks
// whether its queue is already being drained, including a notification that
// arrives while the last database claim is in flight.
func (r *Runtime) NotifyPrompt(sessionID string) {
	if sessionID == "" {
		return
	}
	r.sessionsMx.Lock()
	s := r.sessions[sessionID]
	if s == nil {
		s = &common.Session{Sid: sessionID, Service: r.S}
		r.sessions[sessionID] = s
	}
	if s.PromptRunning {
		s.PromptPending = true
		r.sessionsMx.Unlock()
		return
	}
	s.PromptRunning = true
	r.sessionsMx.Unlock()
	go r.runPrompts(r.Ctx, sessionID)
}

func (r *Runtime) runPrompts(ctx context.Context, sessionID string) {
	for {
		prompts, err := r.PromptQueue.ClaimNextPrompts(ctx, vegsession.ClaimPromptRequest{AppName: r.AppName, SessionID: sessionID})
		if err != nil {
			if ctx.Err() == nil {
				r.publishPrompt(sessionID, PromptUpdate{Err: err})
			}
			r.finishPrompts(sessionID, false)
			return
		}
		if len(prompts) == 0 {
			r.sessionsMx.Lock()
			s := r.sessions[sessionID]
			if s != nil && s.PromptPending {
				s.PromptPending = false
				r.sessionsMx.Unlock()
				continue
			}
			if s != nil {
				s.PromptRunning = false
			}
			r.sessionsMx.Unlock()
			return
		}
		for _, prompt := range prompts {
			r.publishPrompt(sessionID, PromptUpdate{Prompt: prompt})
		}
		if err := r.executePrompt(ctx, prompts); err != nil {
			// Failure (not user cancellation) stops the failed batch. Only new
			// work notified during it is restarted, never older queued rows.
			if ctx.Err() == nil {
				r.haltSessionQueue(sessionID)
				return
			}
		}
		if ctx.Err() != nil {
			r.finishPrompts(sessionID, true)
			return
		}
	}
}

// haltSessionQueue stops a failed drain inline, restarting only prompts
// notified while it was running. Older durable rows are not re-executed.
func (r *Runtime) haltSessionQueue(sessionID string) {
	r.sessionsMx.Lock()
	s := r.sessions[sessionID]
	pending := s != nil && s.PromptPending
	if s != nil {
		s.PromptPending = false
	}
	r.sessionsMx.Unlock()
	if pending {
		r.runPrompts(r.Ctx, sessionID)
		return
	}
	r.finishPrompts(sessionID, false)
}

// finishPrompts clears the drain state and optionally restarts a pending
// notification. restartPending is false on context cancellation, when no new
// work should be scheduled; execution failures use haltSessionQueue instead.
func (r *Runtime) finishPrompts(sessionID string, restartPending bool) {
	r.sessionsMx.Lock()
	pending := restartPending
	if s := r.sessions[sessionID]; s != nil {
		pending = pending && s.PromptPending
		s.PromptRunning = false
		s.PromptPending = false
		s.StopFunc = nil
	}
	r.sessionsMx.Unlock()
	if pending {
		r.NotifyPrompt(sessionID)
	}
}

// InterruptPrompt cancels only the selected session's active execution. Its
// durable queued prompts are untouched and run after interruption cleanup.
func (r *Runtime) InterruptPrompt(sessionID string) error {
	r.sessionsMx.RLock()
	s := r.sessions[sessionID]
	var cancel context.CancelFunc
	if s != nil {
		cancel = s.StopFunc
	}
	r.sessionsMx.RUnlock()
	if cancel == nil {
		return fmt.Errorf("no active prompt for session %q", sessionID)
	}
	cancel()
	return nil
}

func (r *Runtime) SubscribeSession(sessionID string) *PromptSubscription {
	sub := &PromptSubscription{Updates: make(chan PromptUpdate, 256), done: make(chan struct{})}
	r.promptSubsMx.Lock()
	if r.promptSubs[sessionID] == nil {
		r.promptSubs[sessionID] = make(map[*PromptSubscription]struct{})
	}
	r.promptSubs[sessionID][sub] = struct{}{}
	r.promptSubsMx.Unlock()
	go func() {
		<-sub.done
		r.promptSubsMx.Lock()
		delete(r.promptSubs[sessionID], sub)
		if len(r.promptSubs[sessionID]) == 0 {
			delete(r.promptSubs, sessionID)
		}
		r.promptSubsMx.Unlock()
	}()
	return sub
}

func (r *Runtime) publishPrompt(sessionID string, update PromptUpdate) {
	r.promptSubsMx.Lock()
	subs := make([]*PromptSubscription, 0, len(r.promptSubs[sessionID]))
	for sub := range r.promptSubs[sessionID] {
		subs = append(subs, sub)
	}
	r.promptSubsMx.Unlock()
	for _, sub := range subs {
		select {
		case sub.Updates <- update:
		default:
			// Event history is durable. Slow clients can reload rather than
			// preventing interruption cleanup or later prompt execution.
		}
	}
}

// RecoverPrompts finalizes rows left running by a previous server process.
// Automatic re-execution is avoided because tool side effects cannot be undone.
func (r *Runtime) RecoverPrompts(ctx context.Context) error {
	recovered, err := r.PromptQueue.RecoverRunningPrompts(ctx, vegsession.RecoverPromptsRequest{AppName: r.AppName})
	if err != nil {
		return err
	}
	for _, prompt := range recovered {
		if err := r.finalizeInterruptedCalls(context.WithoutCancel(ctx), prompt, nil); err != nil {
			r.publishPrompt(prompt.SessionID, PromptUpdate{Prompt: prompt, Err: err})
		}
		r.publishPrompt(prompt.SessionID, PromptUpdate{Prompt: prompt})
	}
	return nil
}

// ResumeSessionQueue explicitly resumes one session's queued prompts on a
// user action; startup never calls this automatically.
func (r *Runtime) ResumeSessionQueue(sessionID string) {
	if sessionID != "" {
		r.NotifyPrompt(sessionID)
	}
}
