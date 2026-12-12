package messages

import (
	"fmt"
	"strings"

	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"
)

// AgentMessage is one run of agent events and their paired tool responses.
type AgentMessage struct {
	messageState
	parts []eventParts
}

type eventParts struct {
	event *session.Event
	parts []Part
}

func newAgentMessage(events []eventRef) *AgentMessage {
	m := &AgentMessage{messageState: messageState{events: events}}
	m.rebuildParts()
	return m
}

func (m *AgentMessage) identity() string { return messageIdentity(m.events, false) }
func (m *AgentMessage) user() bool       { return false }
func (m *AgentMessage) original() string { return "" }
func (m *AgentMessage) lines() []string  { return m.messageState.lines }

func (m *AgentMessage) setEvents(events []eventRef) {
	m.events = events
	m.rebuildParts()
}

func (m *AgentMessage) rebuildParts() {
	calls, responses := m.toolIndex()
	m.parts = m.parts[:0]
	for _, ref := range m.events {
		if ref.event == nil || ref.event.Content == nil {
			continue
		}
		event := eventParts{event: ref.event}
		for _, part := range ref.event.Content.Parts {
			if part == nil {
				continue
			}
			ctx := PartContext{Width: 1, Interrupted: ref.event.Interrupted, Streaming: ref.event.Partial}
			if part.Thought && part.Text != "" {
				event.parts = append(event.parts, newThinkingPart(ctx, part.Text))
			} else if part.Text != "" {
				event.parts = append(event.parts, newTextPart(ctx, part.Text))
			}
			if part.FunctionCall != nil {
				call := part.FunctionCall
				event.parts = append(event.parts, newToolPart(ctx, call, responses[call.ID]))
			}
			if part.FunctionResponse != nil {
				response := part.FunctionResponse
				if response.ID == "" || calls[response.ID] == nil {
					event.parts = append(event.parts, newToolPart(ctx, nil, response))
				}
			}
		}
		m.parts = append(m.parts, event)
	}
}

func (m *AgentMessage) render(ctx SessionContext) []string {
	signature := messageSignature(ctx, m.events, false)
	if !ctx.Processing && m.messageState.lines != nil && m.width == ctx.Width && m.rendered == signature && m.processing == ctx.Processing {
		return m.messageState.lines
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

	for _, ref := range m.events {
		if ref.event == nil || ref.event.Content == nil {
			continue
		}
		complete := !ref.event.Partial
		for _, event := range m.parts {
			if event.event != ref.event {
				continue
			}
			for _, part := range event.parts {
				if tool, ok := part.(*ToolPart); ok && tool.Call() != nil && tool.Response() == nil {
					complete = false
				}
			}
		}
		flush()
		blocks := m.renderParts(ctx, ref.event)
		if len(blocks) == 0 {
			continue
		}
		if info := AgentMessageInfo(ctx.Deps, ctx.InfoStyles, ctx.Events, ref.index, complete); info != "" {
			blocks = append([]string{fmt.Sprintf("%-5d%s", ref.index, info)}, blocks...)
		}
		for i, block := range blocks {
			if i > 0 {
				flush()
			}
			pending = block
		}
	}
	flush()

	inner := max(1, ctx.Width-3)
	if len(lines) > 0 {
		rail := agentRailStyle.Width(inner + 3).Render(strings.Join(lines, "\n"))
		lines = strings.Split(rail, "\n")
	}
	for _, ref := range m.events {
		if summary := ctx.Summaries[ref.index]; summary != "" {
			lines = append(lines, "  "+summary)
		}
	}
	m.signature, m.rendered = signature, signature
	m.processing, m.width = ctx.Processing, ctx.Width
	m.messageState.lines = lines
	return lines
}

func (m *AgentMessage) renderParts(ctx SessionContext, event *session.Event) []string {
	var blocks []string
	for _, group := range m.parts {
		if group.event != event {
			continue
		}
		for _, part := range group.parts {
			part.SetContext(PartContext{
				Deps: ctx.Deps, Width: max(1, ctx.Width-3), Interrupted: event.Interrupted, Streaming: event.Partial,
			})
			blocks = append(blocks, part.View())
		}
	}
	return blocks
}

func (m *AgentMessage) toolIndex() (map[string]*genai.FunctionCall, map[string]*genai.FunctionResponse) {
	calls := make(map[string]*genai.FunctionCall)
	responses := make(map[string]*genai.FunctionResponse)
	for _, ref := range m.events {
		if ref.event == nil || ref.event.Content == nil {
			continue
		}
		for _, part := range ref.event.Content.Parts {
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

func splitBlock(block string) []string {
	return strings.Split(strings.TrimSuffix(block, "\n"), "\n")
}
