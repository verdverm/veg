package messages

import (
	"fmt"

	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"
)

// agentMessage is one run of agent events and their paired tool responses.
type agentMessage struct {
	events []eventRef
}

func (m agentMessage) user() bool { return false }

func (m agentMessage) render(ctx SessionContext) []string {
	parts := buildParts(m.events)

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
		for _, part := range parts[ref.event] {
			if tool, ok := part.(*ToolPart); ok && tool.Call() != nil && tool.Response() == nil {
				complete = false
			}
		}

		blocks := renderParts(ctx, ref, parts[ref.event])
		if len(blocks) == 0 {
			continue
		}
		flush()
		if info := AgentMessageInfo(ctx.Deps, ctx.Events, ref.index, complete); info != "" {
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
		rail := agentRailStyle(ctx.Deps.Theme).Width(inner + 3).Render(joinLines(lines))
		lines = splitLines(rail)
	}
	for _, ref := range m.events {
		if summary := ctx.Summaries[ref.index]; summary != "" {
			lines = append(lines, "  "+summary)
		}
	}
	return lines
}

func renderParts(ctx SessionContext, ref eventRef, parts []Part) []string {
	var blocks []string
	for _, part := range parts {
		part.SetContext(PartContext{
			Deps:        ctx.Deps,
			Width:       max(1, ctx.Width-3),
			Interrupted: ref.event.Interrupted,
			Streaming:   ref.event.Partial,
		})
		blocks = append(blocks, part.View())
	}
	return blocks
}

// buildParts turns each event's content into independently rendered parts,
// pairing every function call with its response by call ID.
func buildParts(events []eventRef) map[*session.Event][]Part {
	calls, responses := toolIndex(events)
	parts := make(map[*session.Event][]Part, len(events))
	for _, ref := range events {
		if ref.event == nil || ref.event.Content == nil {
			continue
		}
		ctx := PartContext{Width: 1, Interrupted: ref.event.Interrupted, Streaming: ref.event.Partial}
		for _, part := range ref.event.Content.Parts {
			if part == nil {
				continue
			}
			if part.Thought && part.Text != "" {
				parts[ref.event] = append(parts[ref.event], newThinkingPart(ctx, part.Text))
			} else if part.Text != "" {
				parts[ref.event] = append(parts[ref.event], newTextPart(ctx, part.Text))
			}
			if part.FunctionCall != nil {
				call := part.FunctionCall
				parts[ref.event] = append(parts[ref.event], newToolPart(ctx, call, responses[call.ID]))
			}
			if part.FunctionResponse != nil {
				response := part.FunctionResponse
				if response.ID == "" || calls[response.ID] == nil {
					parts[ref.event] = append(parts[ref.event], newToolPart(ctx, nil, response))
				}
			}
		}
	}
	return parts
}

func toolIndex(events []eventRef) (map[string]*genai.FunctionCall, map[string]*genai.FunctionResponse) {
	calls := make(map[string]*genai.FunctionCall)
	responses := make(map[string]*genai.FunctionResponse)
	for _, ref := range events {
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
