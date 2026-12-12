package messages

import (
	"strings"

	"charm.land/lipgloss/v2"
)

// UserMessage is a single user-prompt message with independently rendered
// text and thinking parts.
type UserMessage struct {
	messageState
}

func newUserMessage(events []eventRef) *UserMessage {
	return &UserMessage{messageState: messageState{events: events}}
}

func (m *UserMessage) identity() string { return messageIdentity(m.events, true) }
func (m *UserMessage) user() bool       { return true }
func (m *UserMessage) lines() []string  { return m.messageState.lines }

func (m *UserMessage) original() string {
	if len(m.events) == 0 || m.events[0].event == nil || m.events[0].event.Content == nil {
		return ""
	}
	var text []string
	for _, part := range m.events[0].event.Content.Parts {
		if part != nil && part.Text != "" && !part.Thought {
			text = append(text, part.Text)
		}
	}
	return strings.Join(text, "\n")
}

func (m *UserMessage) setEvents(events []eventRef) { m.events = events }

func (m *UserMessage) render(ctx SessionContext) []string {
	signature := messageSignature(ctx, m.events, true)
	if !ctx.Processing && m.messageState.lines != nil && m.width == ctx.Width && m.rendered == signature && m.processing == ctx.Processing {
		return m.messageState.lines
	}
	inner := max(1, ctx.Width-4)
	styled := lipgloss.NewStyle().Foreground(lipgloss.Color("4")).MaxWidth(inner).Render(m.original())
	box := userBorderStyle.Width(inner + 2).Render(styled)
	lines := strings.Split(box, "\n")
	m.signature, m.rendered = signature, signature
	m.processing, m.width = ctx.Processing, ctx.Width
	m.messageState.lines = lines
	return lines
}

var userBorderStyle = lipgloss.NewStyle().
	Border(lipgloss.RoundedBorder()).
	BorderForeground(lipgloss.Color("4")).
	Padding(0, 1)
