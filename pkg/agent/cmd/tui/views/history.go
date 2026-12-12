package views

import (
	"fmt"
	"strings"

	"charm.land/glamour/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"

	"github.com/verdverm/veg/pkg/agent/cmd/tui/components/messages"
)

// History renders as components rather than one concatenated string.
// Each component owns its layout and width, so no caller has to hand-indent
// another component's output, and only components whose inputs changed
// re-render.
//
// Components mirror the shape of the session data. A user prompt event is one
// component. The agent output that answers it, plus the tool responses that
// complete it (which the ADK records with the user author), is the next.
// Components are retained across renders and keyed by signature, so the frame
// clock and every stream batch stop re-rendering settled history.

// userBorderStyle boxes user prompts. The full border is what separates a
// request from the agent output that follows it.
var userBorderStyle = lipgloss.NewStyle().
	Border(lipgloss.RoundedBorder()).
	BorderForeground(lipgloss.Color("4")).
	Padding(0, 1)

// agentRailStyle marks agent output with a left rule only. A second full box
// would read as another request.
var agentRailStyle = lipgloss.NewStyle().
	Border(lipgloss.NormalBorder(), false, false, false, true).
	BorderForeground(lipgloss.Color("2")).
	Padding(0, 1)

// toolCallStyle borders each tool call inside the agent rail. The rounded
// border separates one call (with its paired response) from the text and the
// next call without nesting another full-height frame inside the rail.
var toolCallStyle = lipgloss.NewStyle().
	Border(lipgloss.RoundedBorder()).
	BorderForeground(lipgloss.Color("3")).
	Padding(0, 1)

// agentBarStyle is the thin green rule in front of regular agent messages,
// mirroring the bar before tool call names.
var agentBarStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("2"))

// component is one rendered block of history: a user prompt, or a run of
// events answering it.
type component struct {
	kind   componentKind
	events []componentEvent

	// original holds the unstyled text of a user prompt event (plain source,
	// no markdown styling), captured at render time so clicks can copy it.
	original string

	// summary is the per-turn git/stats/cost line. It is session-level data
	// and is attached to the agent component it describes.
	summary string

	// signature condenses everything the output depends on. rendered records
	// the state the cached lines were built from.
	signature string
	rendered  string
	// processing records whether the session was mid-turn when the cached
	// lines were rendered. The settle transition (processing -> idle) changes
	// no event ID, index, or text length, so a signature-only comparison
	// would keep serving lines built while the turn was still open: the tool
	// call box vanishes once the response event lands in a later frame.
	processing bool
	width      int
	lines      []string
}

type componentKind int

const (
	componentUser componentKind = iota
	componentAgent
)

// componentEvent is an event with its index in the full session history.
// Message info walks prior events for the environment and turn counters, so
// the global index has to travel with the event.
type componentEvent struct {
	event *session.Event
	index int
}

// renderMessages returns viewport content lines for the current session.
// The full event slice is threaded through rendering because per-message info
// is computed against complete history, not a component's slice.
func renderMessages(m *Model) []string {
	events := m.chatEvents()
	components := groupComponents(m, events)
	m.components = components

	lines := make([]string, 0, len(events)*2+len(events))
	for i, c := range components {
		lines = append(lines, c.render(m, events)...)
		if i < len(components)-1 {
			lines = append(lines, "")
			if c.kind == componentUser {
				lines = append(lines, "")
			}
		}
	}
	return lines
}

// groupComponents segments history into user and agent components, reusing
// the previous render's components when their events match, and attaches turn
// summaries.
func groupComponents(m *Model, events []*session.Event) []*component {
	// Reuse is keyed by event identity only (kind + each event's index/key),
	// not the full signature: the signature includes model-level rendering
	// inputs like width and verbosity that change without the events changing,
	// and a miss there would rebuild and discard every cached component.
	previous := make(map[string]*component, len(m.components))
	for _, c := range m.components {
		previous[c.identity()] = c
	}

	components := make([]*component, 0, len(events))
	// add builds a component over events [from, to], reusing a cached one when
	// its events match. A zero-length range renders nothing.
	add := func(kind componentKind, from, to int) {
		if from > to {
			return
		}
		c := &component{kind: kind}
		for i := from; i <= to && i < len(events); i++ {
			c.events = append(c.events, componentEvent{event: events[i], index: i})
		}
		if len(c.events) == 0 {
			return
		}
		id := c.identity()
		c.signature = c.sign(m)
		if cached, ok := previous[id]; ok {
			// Streaming replaces events wholesale (merged deltas are new
			// pointers under the same ID), so adopt the fresh event slice too.
			cached.events = c.events
			cached.signature = c.signature
			c = cached
		}
		components = append(components, c)
	}

	start := 0
	for i, evt := range events {
		if !messages.IsPromptEvent(evt) {
			continue
		}
		add(componentAgent, start, i-1)
		add(componentUser, i, i)
		start = i + 1
	}
	add(componentAgent, start, len(events)-1)

	// A turn summary describes the agent output, so it lands on the agent
	// component containing the turn's last agent event.
	for _, tr := range completedTurns(m, events) {
		line := m.turnInfoLine(events, tr)
		cost, hasCost := m.turnCost(eventID(events, tr.lastAgentIdx))
		if line == "" && !hasCost {
			continue
		}
		target := agentComponentFor(components, tr.lastAgentIdx)
		if target == nil {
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
		if target.summary == line {
			continue
		}
		// Attaching the summary changes the output, so the cached lines behind
		// the old signature no longer describe this component.
		target.summary = line
		target.signature = target.sign(m)
	}
	return components
}

// agentComponentFor returns the agent component containing the given event.
func agentComponentFor(components []*component, index int) *component {
	for _, c := range components {
		if c.kind != componentAgent || len(c.events) == 0 {
			continue
		}
		if index >= c.events[0].index && index <= c.events[len(c.events)-1].index {
			return c
		}
	}
	return nil
}

// identity describes the component's event membership: kind plus each event's
// stable key and index. It changes only when the underlying history changes,
// never because of width, verbosity, or processing state.
func (c *component) identity() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%d", c.kind)
	for _, ce := range c.events {
		fmt.Fprintf(&b, ":%s@%d", eventKey(ce.event), ce.index)
	}
	return b.String()
}

// sign folds everything the output depends on into one comparable string.
// Verbosity and processing state are model-level and change output without
// changing events, so they belong in it. Content length per event matters too:
// streaming merges deltas into the same event, so its text grows while its
// part count stays fixed.
func (c *component) sign(m *Model) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%d|%d|%d|%d|", c.kind, m.toolVerbosity, m.thoughtVerbosity, m.subwidth)
	if m.sessionProcessing() {
		b.WriteString("p|")
	}
	for _, ce := range c.events {
		parts := 0
		partial := false
		textLen := 0
		if ce.event != nil {
			partial = ce.event.Partial
			if ce.event.Content != nil {
				parts = len(ce.event.Content.Parts)
				for _, p := range ce.event.Content.Parts {
					if p != nil {
						textLen += len(p.Text)
					}
				}
			}
		}
		fmt.Fprintf(&b, "%s:%d:%d:%t:%d|", eventKey(ce.event), ce.index, parts, partial, textLen)
	}
	return b.String()
}

// eventKey prefers the event ID, which is stable across stream batches.
func eventKey(evt *session.Event) string {
	if evt == nil {
		return "nil"
	}
	if evt.ID != "" {
		return evt.ID
	}
	return fmt.Sprintf("%d", evt.Timestamp.UnixNano())
}

// render returns the component's lines, re-rendering only when its inputs
// changed. While a turn is processing the cache is bypassed entirely:
// spinners and elapsed durations advance every tick, and settled components
// would otherwise freeze mid-turn like the pre-component renderer never did.
// When the session settles, lines built mid-turn must be rebuilt too: the
// settle transition adds the completed response parts to the turn's agent
// component without changing any event ID or part count, so the signature
// alone can keep serving stale lines with the tool call missing.
func (c *component) render(m *Model, events []*session.Event) []string {
	width := m.subwidth
	if width <= 0 {
		return nil
	}
	if !m.sessionProcessing() && c.lines != nil && c.width == width &&
		c.rendered == c.signature && c.processing == m.sessionProcessing() {
		return c.lines
	}

	var lines []string
	switch c.kind {
	case componentUser:
		c.original = promptText(c.events[0].event)
		lines = renderUserTurn(c, width)
	default:
		lines = renderAgentTurn(m, c, events, width)
	}
	if c.summary != "" {
		lines = append(lines, "  "+c.summary)
	}
	c.width = width
	c.rendered = c.signature
	c.processing = m.sessionProcessing()
	c.lines = lines
	return lines
}

// renderUserTurn renders a user prompt as a bordered box.
func renderUserTurn(c *component, width int) []string {
	// border (2) + horizontal padding (2)
	inner := max(1, width-4)

	styled := lipgloss.NewStyle().
		Foreground(lipgloss.Color("4")).
		MaxWidth(inner).
		Render(promptText(c.events[0].event))

	box := userBorderStyle.Width(inner + 2).Render(styled)
	return strings.Split(box, "\n")
}

// renderAgentTurn renders a run of events under one left rail. Each event is
// its own block with spacing around it, and tool calls (with their paired
// responses) are bordered boxes inside the rail so they read as discrete units.
func renderAgentTurn(m *Model, c *component, events []*session.Event, width int) []string {
	// rail (1) + horizontal padding (2)
	inner := max(1, width-3)

	calls, responses := toolIndex(c)
	glam, err := glamour.NewTermRenderer(
		glamour.WithStylePath("dark"),
		glamour.WithWordWrap(inner),
	)
	if err != nil {
		glam = nil
	}

	var lines []string
	pending := ""
	flush := func() {
		if pending == "" {
			return
		}
		if len(lines) > 0 {
			lines = append(lines, "")
		}
		lines = append(lines, splitBlock(pending)...)
		pending = ""
	}

	for _, ce := range c.events {
		evt := ce.event
		if evt == nil || evt.Content == nil {
			continue
		}
		complete := !evt.Partial

		// Flush across event boundaries too. A single-block event (info line
		// only, or one part) never hits the i > 0 flush below, and overwriting
		// pending without flushing dropped every block but the component's
		// last one: completed tool calls sit mid-component and vanished,
		// while interrupted calls survived only because they ended the turn.
		flush()

		blocks := renderBlocks(m, glam, inner, ce, &complete, calls, responses)
		if len(blocks) == 0 {
			continue
		}

		// Full history, not the component's slice: the env and turn counters
		// scan every event before this one.
		if info := messages.AgentMessage(m.msgDeps(), m.msgInfoStyles(), events, ce.index, complete); info != "" {
			blocks = append([]string{fmt.Sprintf("%-5d%s", ce.index, info)}, blocks...)
		}
		for i, b := range blocks {
			if i > 0 {
				flush()
			}
			pending = b
		}
	}
	flush()

	if len(lines) == 0 {
		return nil
	}

	rail := agentRailStyle.Width(inner + 3).Render(strings.Join(lines, "\n"))
	return strings.Split(rail, "\n")
}

// renderBlocks renders one event's parts into separate blocks: text and
// thoughts flow as content, each tool call becomes its own bordered box.
func renderBlocks(m *Model, glam *glamour.TermRenderer, inner int, ce componentEvent, complete *bool, calls map[string]*genai.FunctionCall, responses map[string]*genai.FunctionResponse) []string {
	evt := ce.event
	var blocks []string

	for _, part := range evt.Content.Parts {
		if part == nil {
			continue
		}
		if part.Thought && part.Text != "" {
			blocks = append(blocks, messages.Thought(m.msgDeps(), part.Text, evt.Partial))
		} else if part.Text != "" {
			// Prefix each rendered line with a thin green bar, matching the bar
			// in front of tool call names.
			blocks = append(blocks, agentBarBlock(renderMarkdown(glam, part.Text), inner))
		}
		if part.FunctionCall != nil {
			call := part.FunctionCall
			response := responses[call.ID]
			if response == nil {
				*complete = false
			}
			// Subtract the box's own border (2) and padding (2) from the
			// available inner width before wrapping: rendering the content at
			// the full inner width makes the box 4 columns wider than the rail
			// can hold, and the rail's wrap truncates the top edge.
			blocks = append(blocks, borderedBlock(toolCallStyle, inner-4, messages.ToolCall(m.msgDeps(), funcStyle, call, response, evt.Interrupted)))
		}
		if part.FunctionResponse != nil {
			resp := part.FunctionResponse
			if resp.ID != "" && calls[resp.ID] != nil {
				continue
			}
			blocks = append(blocks, messages.StandaloneToolResponse(m.msgDeps(), funcStyle, resp))
		}
	}
	return blocks
}

// borderedBlock renders content inside a full single-line border at the
// given inner width. Content is pre-wrapped (soft-breaking long tokens,
// since lipgloss Wrap drops unbreakable words whole) so the box never
// re-wraps and eats its own edges. Trailing newlines are trimmed first:
// tool entries end with one, which otherwise rendered as a blank line
// inside the box.
func borderedBlock(style lipgloss.Style, inner int, content string) string {
	content = strings.TrimRight(content, "\n")
	wrapped := lipgloss.NewStyle().MaxWidth(inner).Render(softWrapLines(content, inner))
	return style.Render(wrapped)
}

// softWrapLines breaks each line of content at width when it exceeds it.
// lipgloss Wrap only breaks on spaces, so an unbreakable token (a quoted
// shell script, a long path) gets dropped whole instead of wrapped: the text
// simply vanished. Cutting at the width keeps every character.
func softWrapLines(content string, width int) string {
	if width <= 0 {
		return content
	}
	var out []string
	for _, line := range strings.Split(content, "\n") {
		for lipgloss.Width(line) > width {
			cut := width
			for lipgloss.Width(line[:cut]) > width {
				cut--
			}
			out = append(out, line[:cut])
			line = line[cut:]
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}

// renderMarkdown renders one text part, falling back to the raw text.
func renderMarkdown(glam *glamour.TermRenderer, text string) string {
	if glam == nil {
		return text
	}
	out, err := glam.Render(text)
	if err != nil {
		return text
	}
	return out
}

// agentBarPrefix is the two-column rule in front of regular agent messages.
const agentBarPrefix = "┃ "

// agentBarBlock prefixes each line of a rendered markdown block with a thin
// green bar, and adds exactly one bar'd blank line above and below the block.
// Glamour's output is deterministic: it starts with "\n" and ends with
// "\n\n". Those structural newlines are sliced off by position, never by
// checking whether a line looks empty. No string inspection, no filtering.
func agentBarBlock(rendered string, inner int) string {
	bar := agentBarStyle.Render(agentBarPrefix)
	width := max(1, lipgloss.Width(agentBarPrefix))

	// Glamour always emits "\n" + content + "\n\n". Slice off the structural
	// leading and trailing newlines by position.
	content := strings.TrimSuffix(strings.TrimPrefix(rendered, "\n"), "\n\n")
	lines := strings.Split(content, "\n")

	out := make([]string, 0, len(lines)+2)
	out = append(out, bar)
	for _, line := range lines {
		if avail := inner - width; avail > 0 && lipgloss.Width(line) > avail {
			line = ansi.Truncate(line, avail, "")
		}
		out = append(out, bar+line)
	}
	out = append(out, bar)
	return strings.Join(out, "\n")
}

// promptText returns the visible text of a prompt event.
func promptText(evt *session.Event) string {
	if evt == nil || evt.Content == nil {
		return ""
	}
	var texts []string
	for _, part := range evt.Content.Parts {
		if part != nil && part.Text != "" && !part.Thought {
			texts = append(texts, part.Text)
		}
	}
	return strings.Join(texts, "\n")
}

// toolIndex maps call and response IDs across a component, so a call renders
// against its own response wherever the two land in the event sequence.
func toolIndex(c *component) (calls map[string]*genai.FunctionCall, responses map[string]*genai.FunctionResponse) {
	calls = make(map[string]*genai.FunctionCall)
	responses = make(map[string]*genai.FunctionResponse)
	for _, ce := range c.events {
		if ce.event == nil || ce.event.Content == nil {
			continue
		}
		for _, part := range ce.event.Content.Parts {
			if part == nil {
				continue
			}
			if part.FunctionCall != nil && part.FunctionCall.ID != "" {
				calls[part.FunctionCall.ID] = part.FunctionCall
			}
			if part.FunctionResponse != nil && part.FunctionResponse.ID != "" {
				responses[part.FunctionResponse.ID] = part.FunctionResponse
			}
		}
	}
	return calls, responses
}

// splitBlock turns a rendered block into lines, dropping its trailing newline.
func splitBlock(s string) []string {
	return strings.Split(strings.TrimSuffix(s, "\n"), "\n")
}
