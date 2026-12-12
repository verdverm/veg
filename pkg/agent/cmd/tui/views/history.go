package views

import (
	"fmt"

	"github.com/verdverm/veg/pkg/agent/cmd/tui/components/messages"
	"google.golang.org/adk/v2/session"
)

// The transcript is a component tree owned by components/messages:
//
//	messages.Session  (one per chat, retained across renders)
//	  └─ messages.Message  (one per event with content)
//	       └─ messages.Part  (text | thinking | tool call/resp)
//
// This file is the shell's adapter: it converts ADK session events into the
// component tree's Event projection, drives the retained Session, attaches
// per-turn summary lines, and hands viewport rows to the chat view. No
// rendering decisions live here.

// renderMessages returns viewport content lines for the current session,
// reconciling the retained transcript component against the event stream.
func renderMessages(m *Model) []string {
	m.syncTranscript()
	return m.transcript.Lines()
}

// syncTranscript pushes the current events, shell state, width, and turn
// summaries into the retained transcript component.
func (m *Model) syncTranscript() {
	events := m.chatEvents()
	m.transcript = m.transcriptComponent(events)

	m.transcript.SetDeps(m.msgDeps())
	m.transcript.SetWidth(m.subwidth)
	if m.transcript.Width() != m.subwidth {
		// SetWidth above already laid out at the current width; this guard is
		// for a zero/initial width only.
		m.transcript.SetWidth(max(1, m.subwidth))
	}
	m.transcript.SetStyles(messages.DefaultStyles(m.isDark), m.msgInfoStyles())

	// A turn summary describes the agent output, so it lands on the agent
	// message containing the turn's last agent event.
	for _, tr := range completedTurns(m, events) {
		anchor := eventID(events, tr.lastAgentIdx)
		if anchor == "" {
			continue
		}
		line := m.turnInfoLine(events, tr)
		cost, hasCost := m.turnCost(anchor)
		if line == "" && !hasCost {
			m.transcript.SetSummary(anchor, "")
			continue
		}
		if line == "" {
			line = infoCostStyle.Render("$" + cost)
		} else {
			line = infoTurnStatsStyle.Render(line)
			if hasCost {
				line += " · " + infoCostStyle.Render("$"+cost)
			}
		}
		m.transcript.SetSummary(anchor, line)
	}
}

// transcriptComponent returns the retained transcript, rebuilding its event
// list from the current session. Messages are matched by event ID inside the
// component, so settled history keeps its render cache.
func (m *Model) transcriptComponent(events []*session.Event) *messages.Session {
	if m.transcript == nil {
		m.transcript = messages.NewSession(m.msgDeps())
	}
	m.transcript.SetEvents(transcriptEvents(m, events))
	return m.transcript
}

// transcriptEvents projects ADK events into the component tree's Event
// values, computing the per-message facts the info line shows (env, turn
// counters, elapsed work, cost) once per render.
func transcriptEvents(m *Model, events []*session.Event) []*messages.Event {
	turns := 0
	out := make([]*messages.Event, 0, len(events))
	for i, evt := range events {
		if evt == nil || evt.Content == nil {
			continue
		}
		if messages.IsPromptEvent(evt) {
			turns++
		}
		cost, _ := m.eventCost(evt.ID)
		out = append(out, &messages.Event{
			ID:           evt.ID,
			InvocationID: evt.InvocationID,
			Timestamp:    evt.Timestamp,
			Author:       evt.Author,
			Partial:      evt.Partial,
			Interrupted:  evt.Interrupted,
			Content:      evt.Content,
			Usage:        evt.UsageMetadata,
			Env:          messages.MessageEnv(events, i, m.currEnv),
			Position: messages.Position{
				Index:       i,
				Turn:        turns,
				TurnsEvents: fmt.Sprintf("%d-%d", turns, i+1),
			},
			Elapsed: messages.WorkDuration(events, i),
			Cost:    cost,
		})
	}
	return out
}
