package messages

import (
	"strings"

	"google.golang.org/adk/v2/session"
)

// UserMessage extracts a user prompt's visible text: every non-thought part
// joined by newlines. The shell owns the bordered box around it; this is the
// one transcript piece that reads the event rather than call/response data.
func UserMessage(evt *session.Event) string {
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
