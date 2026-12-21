package messages

import (
	"fmt"

	"google.golang.org/adk/v2/session"
)

// SessionContext is everything a render pass needs: the events, the presentation
// state, the width, and the optional per-event summaries. Every field is data,
// so a render is a pure function of the context.
type SessionContext struct {
	Events     []*session.Event
	Deps       Deps
	Width      int
	Processing bool
	Summaries  map[int]string
}

// Session renders a chat history. It is a read-only component: View returns the
// lines for the events it is handed and retains nothing between calls, so there
// is no cache to invalidate when a theme, width, or verbosity changes.
type Session struct{}

// Message is one rendered message: a user prompt or one run of agent events.
type Message interface {
	render(SessionContext) []string
	user() bool
}

// NewSession constructs a chat history renderer.
func NewSession() *Session { return &Session{} }

// View renders the events as lines. Grouping is by prompt: everything between
// one user prompt and the next is a single agent message.
func (s *Session) View(ctx SessionContext) []string {
	if ctx.Width <= 0 {
		return nil
	}
	messages := buildMessages(ctx.Events)

	var lines []string
	for i, message := range messages {
		lines = append(lines, message.render(ctx)...)
		if i < len(messages)-1 {
			lines = append(lines, "")
			if message.user() {
				lines = append(lines, "")
			}
		}
	}
	return lines
}

// buildMessages splits events into user prompts and the agent runs between them.
func buildMessages(events []*session.Event) []Message {
	var messages []Message
	start := 0
	add := func(refs []eventRef, isUser bool) {
		if len(refs) == 0 {
			return
		}
		if isUser {
			messages = append(messages, userMessage{events: refs})
			return
		}
		messages = append(messages, agentMessage{events: refs})
	}
	for i, event := range events {
		if !IsPromptEvent(event) {
			continue
		}
		add(eventRange(events, start, i-1), false)
		add(eventRange(events, i, i), true)
		start = i + 1
	}
	add(eventRange(events, start, len(events)-1), false)
	return messages
}

func eventRange(events []*session.Event, from, to int) []eventRef {
	if from > to {
		return nil
	}
	refs := make([]eventRef, 0, to-from+1)
	for i := from; i <= to && i < len(events); i++ {
		refs = append(refs, eventRef{event: events[i], index: i})
	}
	return refs
}

type eventRef struct {
	event *session.Event
	index int
}

func eventKey(event *session.Event) string {
	if event == nil {
		return "nil"
	}
	if event.ID != "" {
		return event.ID
	}
	return fmt.Sprintf("%d", event.Timestamp.UnixNano())
}
