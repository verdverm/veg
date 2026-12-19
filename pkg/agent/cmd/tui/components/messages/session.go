package messages

import (
	"fmt"
	"strings"

	"google.golang.org/adk/v2/session"
)

// SessionContext contains the runtime state needed to render the chat history.
type SessionContext struct {
	Events     []*session.Event
	Deps       Deps
	InfoStyles InfoStyles
	Width      int
	Processing bool
	Summaries  map[int]string
}

// Session is the root chat history component. It retains Message children by
// event identity and composes their rendered lines.
type Session struct {
	messages []Message
}

// Message is a child of Session and a parent of independently rendered parts.
type Message interface {
	identity() string
	render(SessionContext) []string
	lines() []string
	user() bool
	original() string
	setEvents([]eventRef)
}

type eventRef struct {
	event *session.Event
	index int
}

type messageState struct {
	events     []eventRef
	signature  string
	rendered   string
	processing bool
	width      int
	lines      []string
}

// NewSession constructs an empty chat history component.
func NewSession() *Session { return &Session{} }

// Reset releases retained messages when the active session changes.
func (s *Session) Reset() { s.messages = nil }

// View renders the Session > Message > Part component tree.
func (s *Session) View(ctx SessionContext) []string {
	if ctx.Width <= 0 {
		return nil
	}
	s.updateMessages(ctx)
	var lines []string
	for i, message := range s.messages {
		lines = append(lines, message.render(ctx)...)
		if i < len(s.messages)-1 {
			lines = append(lines, "")
			if message.user() {
				lines = append(lines, "")
			}
		}
	}
	return lines
}

// UserPromptTextAt resolves a chat history row to its source user prompt.
func (s *Session) UserPromptTextAt(row int) string {
	start := 0
	for _, message := range s.messages {
		if message.user() && row >= start && row < start+len(message.lines()) {
			return message.original()
		}
		start += len(message.lines()) + 1
		if message.user() {
			start++
		}
	}
	return ""
}

func (s *Session) updateMessages(ctx SessionContext) {
	previous := make(map[string]Message, len(s.messages))
	for _, message := range s.messages {
		previous[message.identity()] = message
	}

	var next []Message
	add := func(events []eventRef, isUser bool) {
		if len(events) == 0 {
			return
		}
		var message Message
		if isUser {
			message = newUserMessage(events)
		} else {
			message = newAgentMessage(events)
		}
		if cached, ok := previous[message.identity()]; ok {
			cached.setEvents(events)
			message = cached
		}
		next = append(next, message)
	}

	start := 0
	for i, event := range ctx.Events {
		if !IsPromptEvent(event) {
			continue
		}
		add(eventRange(ctx.Events, start, i-1), false)
		add(eventRange(ctx.Events, i, i), true)
		start = i + 1
	}
	add(eventRange(ctx.Events, start, len(ctx.Events)-1), false)
	s.messages = next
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

func messageIdentity(events []eventRef, user bool) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%t", user)
	for _, ref := range events {
		fmt.Fprintf(&b, ":%s@%d", eventKey(ref.event), ref.index)
	}
	return b.String()
}

func messageSignature(ctx SessionContext, events []eventRef, user bool) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%t|%d|%d|%d|%q|", user, ctx.Deps.ToolVerbosity, ctx.Deps.ThoughtVerbosity, ctx.Width, ctx.Deps.CurrEnv)
	for _, ref := range events {
		parts, textLen := 0, 0
		partial := false
		if ref.event != nil {
			partial = ref.event.Partial
			if ref.event.Content != nil {
				parts = len(ref.event.Content.Parts)
				for _, part := range ref.event.Content.Parts {
					if part != nil {
						textLen += len(part.Text)
					}
				}
			}
		}
		fmt.Fprintf(&b, "%s:%d:%d:%t:%d:%s|", eventKey(ref.event), ref.index, parts, partial, textLen, ctx.Summaries[ref.index])
	}
	return b.String()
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
