package messages

import (
	"fmt"
)

// Thought renders one thought block: its line count with a spinner while
// streaming, plus a preview or full body at higher verbosity.
func Thought(d Deps, text string, streaming bool) string {
	lines := LineCount(text)
	marker := IconCheck
	if streaming {
		marker = d.Spinner()
	}
	body := fmt.Sprintf("%s thinking... %d lines", marker, lines)
	if d.ThoughtVerbosity != ThoughtVerbosityLine && text != "" {
		visible := text
		if d.ThoughtVerbosity == ThoughtVerbosityPreview {
			visible = RecentLines(text, 10)
		}
		body += "\n" + visible
	}
	return thoughtStyle.Render(body) + "\n"
}
