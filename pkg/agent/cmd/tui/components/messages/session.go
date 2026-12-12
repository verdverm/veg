package messages

import (
	"strings"

	tea "charm.land/bubbletea/v2"
)

// Session is the top of the transcript hierarchy: it owns the Messages of
// one chat and reconciles them against the event stream.
//
// The shell feeds it Events (SetEvents) and the live Deps (SetDeps), forwards
// tea messages to it (Update), and reads viewport rows from Lines(). Messages
// are retained across renders and matched by event ID, so settled history
// keeps its rendered cache while streaming events update in place.
//
// Pairing across events: ADK records a tool response in a later event than
// its call (with the user author). Session pairs them by call ID so each
// ToolPart owns both, rather than the shell threading maps through renders.
type Session struct {
	deps  Deps
	width int

	events   []*Event
	messages []*Message

	// summaries are per-turn lines the shell attaches below a message.
	summaries map[string]string

	lines []string
}

// NewSession builds an empty transcript.
func NewSession(deps Deps) *Session {
	return &Session{deps: deps, width: 1, summaries: make(map[string]string)}
}

// SetDeps refreshes the shell state every message reads. The functions in
// Deps close over live model state; call before each render.
func (s *Session) SetDeps(deps Deps) {
	s.deps = deps
	for _, m := range s.messages {
		m.SetDeps(deps)
	}
	s.lines = nil
}

// SetWidth lays every message out for the given total width.
func (s *Session) SetWidth(w int) {
	if w == s.width {
		return
	}
	s.width = w
	s.lines = nil
	for _, m := range s.messages {
		m.SetWidth(w)
	}
}

// SetStyles applies a theme to every message.
func (s *Session) SetStyles(styles Styles, info InfoStyles) {
	s.deps.Styles = styles
	s.deps.InfoStyles = info
	for _, m := range s.messages {
		m.SetStyles(styles)
	}
	s.lines = nil
}

// eventKey is the identity a Message is matched by across renders: the
// event ID when present, otherwise author plus timestamp (events without
// IDs, e.g. raw fixtures, still need a stable per-event key).
func eventKey(evt *Event) string {
	if evt.ID != "" {
		return evt.ID
	}
	return evt.Author + "|" + evt.Timestamp.String()
}

// SetEvents reconciles the message list against the current events.
// Messages are matched by event identity and updated in place; new events
// append; events that vanished (an interrupted partial replaced by its final
// form) are dropped. Tool responses are paired to their calls by ID.
func (s *Session) SetEvents(events []*Event) {
	previous := make(map[string]*Message, len(s.messages))
	for _, m := range s.messages {
		previous[eventKey(m.Event())] = m
	}

	messages := make([]*Message, 0, len(events))
	for _, evt := range events {
		if evt == nil || evt.Content == nil {
			continue
		}
		m := previous[eventKey(evt)]
		if m == nil || m.Event().Author != evt.Author {
			m = NewMessage(s.deps, evt)
			m.SetWidth(s.width)
		} else {
			m.SetEvent(evt)
		}
		messages = append(messages, m)
	}

	// Pair tool responses to the calls they answer, wherever the two land.
	calls := make(map[string]*ToolPart)
	for _, m := range messages {
		for _, p := range m.parts {
			if t, ok := p.(*ToolPart); ok && t.call != nil && t.call.ID != "" {
				calls[t.call.ID] = t
			}
		}
	}
	for _, m := range messages {
		for _, p := range m.parts {
			t, ok := p.(*ToolPart)
			if !ok || t.call != nil || t.response == nil || t.response.ID == "" {
				continue
			}
			if target := calls[t.response.ID]; target != nil && target != t {
				target.SetResponse(t.response)
				// The response now lives on the call's part; the orphan
				// renders nothing so it is not shown twice.
				t.SetResponse(nil)
			}
		}
	}

	s.events = events
	s.messages = messages
	s.lines = nil
}

// SetSummary attaches a per-turn summary line below the message with the
// given event ID. An empty line clears it.
func (s *Session) SetSummary(eventID, line string) {
	if s.summaries[eventID] == line {
		return
	}
	s.summaries[eventID] = line
	s.lines = nil
}

// Update forwards a tea message to every message.
func (s *Session) Update(msg tea.Msg) {
	for _, m := range s.messages {
		_, _ = m.Update(msg)
	}
	s.lines = nil
}

// Invalidate drops the rendered-line cache so the next Lines re-renders.
func (s *Session) Invalidate() {
	s.lines = nil
}

// Width returns the layout width of the transcript.
func (s *Session) Width() int { return s.width }

// Messages returns the retained message components, in order.
func (s *Session) Messages() []*Message { return s.messages }

// Lines renders the whole transcript as viewport rows: each message, a blank
// line between messages, and an extra one after a user prompt (the same
// separators the pre-component renderer used). User prompts are boxed and
// carry no info line; the blank line keeps the box visually separate.
func (s *Session) Lines() []string {
	if s.lines != nil {
		return s.lines
	}
	lines := make([]string, 0, len(s.messages)*2)
	for i, m := range s.messages {
		lines = append(lines, m.Lines()...)
		if summary := s.summaries[m.Event().ID]; summary != "" {
			lines = append(lines, "  "+summary)
		}
		if i < len(s.messages)-1 {
			lines = append(lines, "")
			if m.Event().Author == "user" {
				lines = append(lines, "")
			}
		}
	}
	s.lines = lines
	return lines
}

// String renders the transcript as one block.
func (s *Session) String() string {
	return strings.Join(s.Lines(), "\n")
}

// MessageAt returns the message whose rendered rows cover the given
// content row, and the row's offset inside it, or nil.
func (s *Session) MessageAt(row int) (*Message, int) {
	start := 0
	for _, m := range s.messages {
		n := len(m.Lines())
		if summary := s.summaries[m.Event().ID]; summary != "" {
			n++
		}
		if row >= start && row < start+n {
			return m, row - start
		}
		start += n
		// renderMessages inserts blank separators between components: one line
		// after an agent component, two lines after a user component.
		if m.Event().Author == "user" {
			start += 2
		} else {
			start += 1
		}
	}
	return nil, 0
}

// UserTextAt returns the original text of the user prompt covering the
// content row, or "". The shell uses it for copy-on-double-click.
func (s *Session) UserTextAt(row int) string {
	m, _ := s.MessageAt(row)
	if m == nil || m.Event().Author != "user" {
		return ""
	}
	return m.UserText()
}
