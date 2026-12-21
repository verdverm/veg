package messages

import (
	"strings"
)

// userMessage is a single user prompt: its non-thought text, in a themed box.
type userMessage struct {
	events []eventRef
}

func (m userMessage) user() bool { return true }

func (m userMessage) original() string {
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

func (m userMessage) render(ctx SessionContext) []string {
	inner := max(1, ctx.Width-4)
	styled := userTextStyle(ctx.Deps.Theme).Width(inner).Render(m.original())
	box := userBorderStyle(ctx.Deps.Theme).Width(inner + 2).Render(styled)
	return splitLines(box)
}

func splitLines(s string) []string { return strings.Split(s, "\n") }

func joinLines(lines []string) string { return strings.Join(lines, "\n") }

func splitBlock(block string) []string {
	return strings.Split(strings.TrimSuffix(block, "\n"), "\n")
}
