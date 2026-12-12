package messages

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// userBoxStyle boxes user prompts. The full border is what separates a
// request from the agent output that follows it.
var userBoxStyle = lipgloss.NewStyle().
	Border(lipgloss.RoundedBorder()).
	BorderForeground(lipgloss.Color("4")).
	Padding(0, 1)

// agentRailStyle marks agent output with a left rule only. A second full box
// would read as another request.
var agentRailStyle = lipgloss.NewStyle().
	Border(lipgloss.NormalBorder(), false, false, false, true).
	BorderForeground(lipgloss.Color("2")).
	Padding(0, 1)

// toolBoxStyle borders each tool call inside the agent rail.
var toolBoxStyle = lipgloss.NewStyle().
	Border(lipgloss.RoundedBorder()).
	BorderForeground(lipgloss.Color("3")).
	Padding(0, 1)

// Message is one event with content in the transcript: an info line plus the
// parts of its content. User prompts render as a bordered box; agent events
// render under a left rail with one block per part.
//
// It is the component the shell keeps per history block: SetEvent swaps in
// the (possibly updated) event data, Update forwards to the parts, and View
// composes info line + parts. Output is cached by Signature, so a stable
// event at a stable width costs nothing to redraw.
type Message struct {
	deps  Deps
	evt   *Event
	parts []Part

	width    int
	rendered string
	lines    []string
}

// NewMessage builds the message component for one event.
func NewMessage(deps Deps, evt *Event) *Message {
	m := &Message{deps: deps, width: 1}
	m.SetEvent(evt)
	return m
}

// Event returns the event the message currently renders.
func (m *Message) Event() *Event { return m.evt }

// SetDeps refreshes the shell state the message and its parts read. The
// functions in Deps close over live model state, so this must be called
// before every render (see Session.Render).
func (m *Message) SetDeps(deps Deps) {
	m.deps = deps
	for _, p := range m.parts {
		if s, ok := p.(interface{ SetDeps(Deps) }); ok {
			s.SetDeps(deps)
		}
	}
}

// SetEvent binds new event data. Parts are rebuilt when the part shape
// changes (count or kinds); otherwise each part is updated in place so it
// keeps its cache across streaming deltas that only grow text.
func (m *Message) SetEvent(evt *Event) {
	m.evt = evt
	m.rendered = ""
	m.lines = nil
	if evt == nil || evt.Content == nil {
		m.parts = nil
		return
	}

	items := indexParts(evt.Content.Parts)
	if len(m.parts) != len(items) {
		m.parts = make([]Part, len(items))
	}
	for i, item := range items {
		p := m.parts[i]
		if p == nil || !item.matches(p) {
			p = m.newPart(item)
			p.SetWidth(m.innerWidth())
			m.parts[i] = p
			continue
		}
		item.syncTo(p)
	}
}

// newPart builds the component for one content item.
func (m *Message) newPart(item partItem) Part {
	switch item.kind {
	case partItemThinking:
		return NewThinking(m.deps, m.deps.Styles, item.text)
	case partItemText:
		return NewText(m.deps, m.deps.Styles, item.text)
	default:
		return NewTool(m.deps, m.deps.Styles, item.call, item.response)
	}
}

// innerWidth is the width available to parts, inside the message frame.
func (m *Message) innerWidth() int {
	return max(1, m.width-m.frameWidth())
}

// frameWidth is the horizontal size of the message's own frame: border plus
// padding of the user box or the agent rail.
func (m *Message) frameWidth() int {
	if m.isUser() {
		return userBoxStyle.GetHorizontalFrameSize()
	}
	return agentRailStyle.GetHorizontalFrameSize()
}

// isUser reports whether the event is a user prompt.
func (m *Message) isUser() bool {
	return m.evt != nil && m.evt.Author == "user"
}

// SetWidth lays out the message and its parts for the given total width.
func (m *Message) SetWidth(w int) {
	m.width = w
	m.rendered = ""
	for _, p := range m.parts {
		p.SetWidth(m.innerWidth())
	}
}

// SetStyles applies a theme to the message and its parts.
func (m *Message) SetStyles(s Styles) {
	m.deps.Styles = s
	m.rendered = ""
	for _, p := range m.parts {
		p.SetStyles(s)
	}
}

// Init carries no startup work.
func (m *Message) Init() tea.Cmd { return nil }

// Update forwards to every part. Messages that change output without
// changing event data (StatusMsg, VerbosityMsg, ClockMsg) invalidate the
// render cache.
func (m *Message) Update(msg tea.Msg) (Part, tea.Cmd) {
	switch msg.(type) {
	case StatusMsg, VerbosityMsg, ClockMsg:
		m.rendered = ""
	}
	var cmds []tea.Cmd
	for i, p := range m.parts {
		next, cmd := p.Update(msg)
		m.parts[i] = next
		if cmd != nil {
			cmds = append(cmds, cmd)
		}
	}
	return m, tea.Batch(cmds...)
}

// Lines returns the message as viewport rows.
func (m *Message) Lines() []string {
	if m.rendered == "" {
		m.render()
	}
	return m.lines
}

// View renders the message, cached until an input changes.
func (m *Message) View() string {
	if m.rendered == "" {
		m.render()
	}
	return m.rendered
}

// Signature covers event data, width, and the parts' own signatures.
func (m *Message) Signature() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s|%v|%t|%t|%d|", m.evt.ID, m.evt.Timestamp, m.evt.Partial, m.evt.Interrupted, m.width)
	for _, p := range m.parts {
		fmt.Fprintf(&b, "%s;", p.Signature())
	}
	return b.String()
}

// UserText returns the original, unstyled text of a user prompt: every
// non-thought text part joined by newlines. It is what copy-on-click copies.
func (m *Message) UserText() string {
	if m.evt == nil || m.evt.Content == nil {
		return ""
	}
	var texts []string
	for _, part := range m.evt.Content.Parts {
		if part != nil && part.Text != "" && !part.Thought {
			texts = append(texts, part.Text)
		}
	}
	return strings.Join(texts, "\n")
}

// softWrapLines breaks each line of content at width when it exceeds it,
// keeping every character (see render). ANSI-aware via lipgloss.Width.
func softWrapLines(content string, width int) string {
	if width <= 0 {
		return content
	}
	var out []string
	for _, line := range strings.Split(content, "\n") {
		for lipgloss.Width(line) > width {
			cut := len(line)
			for cut > 0 && lipgloss.Width(line[:cut]) > width {
				cut--
			}
			out = append(out, line[:cut])
			line = line[cut:]
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}

// render composes the info line and the parts inside the message frame.
func (m *Message) render() {
	if m.evt == nil {
		m.rendered, m.lines = "", nil
		return
	}

	var blocks []string
	for _, p := range m.parts {
		view := p.View()
		if view == "" {
			continue
		}
		if _, isTool := p.(*ToolPart); isTool {
			// Subtract the box's own border and padding so the box never
			// re-wraps and eats its own edges. Content is soft-wrapped first:
			// lipgloss only breaks on spaces and drops an unbreakable token
			// (a long quoted script, a long path) whole.
			inner := max(1, m.innerWidth()-toolBoxStyle.GetHorizontalFrameSize())
			view = softWrapLines(view, inner)
			view = toolBoxStyle.Render(lipgloss.NewStyle().MaxWidth(inner).Render(view))
		}
		blocks = append(blocks, view)
	}

	if m.isUser() {
		// A user prompt is its own boxed component: plain text only, no info
		// line above it and no markdown or agent bar inside the box.
		box := userBoxStyle.Width(m.innerWidth() + 2).Render(m.UserText())
		m.rendered = box + "\n"
	} else {
		var body string
		if info := NewInfoLine(m.deps.InfoStyles).Render(m.deps, m.evt, !m.evt.Partial); info != "" {
			body += fmt.Sprintf("%-5d%s\n", m.evt.Position.Index, info)
		}
		body += strings.Join(blocks, "")
		rail := agentRailStyle.Width(m.innerWidth() + 3).Render(body)
		m.rendered = rail + "\n"
	}
	m.lines = strings.Split(strings.TrimSuffix(m.rendered, "\n"), "\n")
}
