package messages

import (
	"fmt"

	tea "charm.land/bubbletea/v2"
)

// Thinking is the Part for one thought block: its line count with a spinner
// while streaming, plus a preview or full body at higher verbosity. It owns
// the verbosity choice; the Message only forwards messages.
type Thinking struct {
	deps   Deps
	styles Styles

	text      string
	streaming bool

	width    int
	rendered string
}

// NewThinking builds a thinking part for a thought's text.
func NewThinking(deps Deps, styles Styles, text string) *Thinking {
	return &Thinking{deps: deps, styles: styles, text: text, width: 1}
}

// SetContent updates the (possibly grown) thought text during streaming.
func (t *Thinking) SetContent(text string) {
	t.text = text
	t.rendered = ""
}

// SetStreaming marks the block as still arriving.
func (t *Thinking) SetStreaming(b bool) {
	t.streaming = b
	t.rendered = ""
}

// SetWidth lays the part out for the given width.
func (t *Thinking) SetWidth(w int) {
	t.width = w
	t.rendered = ""
}

// SetStyles applies a theme.
func (t *Thinking) SetStyles(s Styles) {
	t.styles = s
	t.rendered = ""
}

// SetDeps refreshes the shell state the part reads.
func (t *Thinking) SetDeps(d Deps) {
	t.deps = d
	t.rendered = ""
}

// Init carries no startup work.
func (t *Thinking) Init() tea.Cmd { return nil }

// Update refreshes the deps the part reads and invalidates on the messages
// that change its output.
func (t *Thinking) Update(msg tea.Msg) (Part, tea.Cmd) {
	switch msg.(type) {
	case StatusMsg, VerbosityMsg, ClockMsg:
		// The shell pushes fresh closures through SetDeps; only invalidate.
		t.rendered = ""
	}
	return t, nil
}

// Signature covers the inputs the view depends on.
func (t *Thinking) Signature() string {
	return fmt.Sprintf("thinking|%d|%d|%t", len(t.text), t.deps.ThoughtVerbosity, t.streaming)
}

// View renders the block, cached until an input changes.
func (t *Thinking) View() string {
	if t.rendered == "" {
		t.rendered = t.render()
	}
	return t.rendered
}

func (t *Thinking) render() string {
	marker := IconCheck
	if t.streaming {
		marker = t.deps.Spinner()
	}
	body := fmt.Sprintf("%s thinking... %d lines", marker, LineCount(t.text))
	if t.deps.ThoughtVerbosity != ThoughtVerbosityLine && t.text != "" {
		visible := t.text
		if t.deps.ThoughtVerbosity == ThoughtVerbosityPreview {
			visible = RecentLines(t.text, 10)
		}
		body += "\n" + visible
	}
	return t.styles.Thought.Render(body) + "\n"
}
