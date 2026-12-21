package messages

import "fmt"

// ThinkingPart renders a thought's streaming state and selected detail.
type ThinkingPart struct {
	deps      Deps
	text      string
	streaming bool
}

func newThinkingPart(ctx PartContext, text string) Part {
	return &ThinkingPart{deps: ctx.Deps, text: text, streaming: ctx.Streaming}
}

// SetContext updates streaming presentation state.
func (p *ThinkingPart) SetContext(ctx PartContext) {
	p.deps = ctx.Deps
	p.streaming = ctx.Streaming
}

func (p *ThinkingPart) View() string {
	marker := IconCheck
	if p.streaming {
		marker = pendingMarker(p.deps)
	}
	body := fmt.Sprintf("%s thinking... %d lines", marker, LineCount(p.text))
	if p.deps.ThoughtVerbosity != ThoughtVerbosityLine && p.text != "" {
		visible := p.text
		if p.deps.ThoughtVerbosity == ThoughtVerbosityPreview {
			visible = RecentLines(p.text, 10)
		}
		body += "\n" + visible
	}
	return thoughtStyle(p.deps.Theme).Render(body) + "\n"
}
