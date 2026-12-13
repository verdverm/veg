package views

import (
	"slices"

	tea "charm.land/bubbletea/v2"
	"github.com/verdverm/veg/pkg/agent/agents"
	"github.com/verdverm/veg/pkg/agent/cmd/tui/components/messages"
	"github.com/verdverm/veg/pkg/agent/runtime/handlers/common"
	vegsession "github.com/verdverm/veg/pkg/agent/services/session"
	"github.com/verdverm/veg/pkg/consts"
	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"
)

// sessionUpdatesMsg carries a frame's worth of agent updates onto the Bubble
// Tea UI thread. Database reconciliation is requested separately for terminal
// events, keeping partial SSE updates on the in-memory rendering path.
type sessionUpdatesMsg struct {
	sid        string
	events     []*session.Event
	activity   *agents.Activity
	errs       []error
	terminal   bool
	queueDirty bool
}

type sessionLoadedMsg struct {
	sid      string
	revision uint64
	session  session.Session
	err      error
}

type queueStateMsg struct {
	sid      string
	revision uint64
	prompts  []*vegsession.Prompt
	err      error
}

type sessionCreatedMsg struct {
	session session.Session
	err     error
}

type sessionDeletedMsg struct {
	sid string
	err error
}

type sessionListMsg struct {
	summaries []vegsession.SessionSummary
	err       error
}

type stateSavedMsg struct {
	key string
	err error
}

func (m *Model) requestSessionList() tea.Cmd {
	return func() tea.Msg {
		summaries, err := common.SessionListSummaries(m.R.Ctx, m.AR, consts.VEG_DEFAULT_USER)
		return sessionListMsg{summaries: summaries, err: err}
	}
}

func (m *Model) recordStreamEvent(sid string, event *session.Event) {
	if sid == "" || sid != m.currSid || event == nil || event.ID == "" {
		return
	}
	if !event.Partial {
		delete(m.streamingEvents, event.ID)
		if event.Interrupted && event.InvocationID != "" {
			interrupted := make(map[string]struct{})
			for id, partial := range m.streamingEvents {
				if partial.InvocationID == event.InvocationID {
					delete(m.streamingEvents, id)
					interrupted[id] = struct{}{}
				}
			}
			m.streamingOrder = slices.DeleteFunc(m.streamingOrder, func(id string) bool {
				_, ok := interrupted[id]
				return ok
			})
		}
		return
	}
	if m.streamingEvents == nil {
		m.streamingEvents = make(map[string]*session.Event)
	}
	if _, exists := m.streamingEvents[event.ID]; !exists {
		m.streamingOrder = append(m.streamingOrder, event.ID)
	}
	m.streamingEvents[event.ID] = mergeStreamEvent(m.streamingEvents[event.ID], event)
}

func mergeStreamEvent(previous, delta *session.Event) *session.Event {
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
	parts := slices.Clone(previousContentParts(previous))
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
		if part.FunctionCall != nil && part.FunctionCall.ID != "" {
			for i, existing := range parts {
				if existing != nil && existing.FunctionCall != nil && existing.FunctionCall.ID == part.FunctionCall.ID {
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

func previousContentParts(event *session.Event) []*genai.Part {
	if event == nil || event.Content == nil {
		return nil
	}
	return event.Content.Parts
}

func (m *Model) chatEvents() []*session.Event {
	if m.session == nil {
		return nil
	}
	events := slices.Collect(m.session.Events().All())
	for _, id := range m.streamingOrder {
		if event := m.streamingEvents[id]; event != nil {
			events = append(events, event)
		}
	}
	return events
}

// refreshSessionStats runs when persisted or streaming events change, keeping
// spinner and timer updates from rescanning session history.
func (m *Model) refreshSessionStats() {
	events := m.chatEvents()
	m.sessionLatestUsage = nil
	m.sessionTotalUsage = genai.GenerateContentResponseUsageMetadata{}
	m.sessionWorkDuration = 0
	m.sessionLastEvent = nil
	m.sessionEvents = len(events)
	m.sessionTurns = len(completedTurns(m, events))
	for i, evt := range events {
		m.sessionWorkDuration += messages.WorkDelta(events, i)
		if evt.UsageMetadata != nil {
			m.sessionLatestUsage = evt.UsageMetadata
			m.sessionTotalUsage.PromptTokenCount += evt.UsageMetadata.PromptTokenCount
			m.sessionTotalUsage.CachedContentTokenCount += evt.UsageMetadata.CachedContentTokenCount
			m.sessionTotalUsage.CandidatesTokenCount += evt.UsageMetadata.CandidatesTokenCount
		}
	}
	if len(events) > 0 {
		m.sessionLastEvent = events[len(events)-1]
	}
	// Costs and the context window are amounts, not render-time math: they
	// are recomputed here so every consumer reads settled values.
	m.computeSessionCosts(events)
}

func (m *Model) clearStreamEvents() {
	m.streamingEvents = nil
	m.streamingOrder = nil
}
