package messages

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/glamour/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// Text is the Part for one non-thought agent text block: markdown rendered
// through Glamour, every line prefixed with a thin bar. The renderer is
// cached per width (glamour construction is not free); the output is cached
// until text or width changes.
//
// agentBarPrefix is the two-column rule in front of agent text.
const agentBarPrefix = "┃ "

// NewText builds a text part for a markdown block.
func NewText(deps Deps, styles Styles, text string) *Text {
	return &Text{deps: deps, styles: styles, text: text, width: 1}
}

// Text is a markdown text block under the agent bar.
type Text struct {
	deps   Deps
	styles Styles

	text string

	width    int
	glam     *glamour.TermRenderer
	rendered string
}

// SetContent updates the (possibly grown) text during streaming.
func (t *Text) SetContent(text string) {
	t.text = text
	t.rendered = ""
}

// SetWidth lays the part out for the given width and rebuilds the markdown
// renderer for it.
func (t *Text) SetWidth(w int) {
	if w == t.width {
		return
	}
	t.width = w
	t.rendered = ""
	glam, err := glamour.NewTermRenderer(
		glamour.WithStylePath("dark"),
		glamour.WithWordWrap(max(1, w)),
	)
	if err != nil {
		glam = nil
	}
	t.glam = glam
}

// SetStyles applies a theme.
func (t *Text) SetStyles(s Styles) {
	t.styles = s
	t.rendered = ""
}

// SetDeps refreshes the shell state the part reads.
func (t *Text) SetDeps(d Deps) {
	t.deps = d
	t.rendered = ""
}

// Init carries no startup work.
func (t *Text) Init() tea.Cmd { return nil }

// Update invalidates on the messages that change the output.
func (t *Text) Update(msg tea.Msg) (Part, tea.Cmd) {
	switch msg.(type) {
	case StatusMsg, VerbosityMsg, ClockMsg:
		// The shell pushes fresh closures through SetDeps; only invalidate.
		t.rendered = ""
	}
	return t, nil
}

// Signature covers the inputs the view depends on.
func (t *Text) Signature() string {
	return fmt.Sprintf("text|%d|%d", len(t.text), t.width)
}

// View renders the block, cached until an input changes.
func (t *Text) View() string {
	if t.rendered == "" {
		t.rendered = t.render()
	}
	return t.rendered
}

// render runs the markdown through the (width-cached) Glamour renderer and
// prefixes each line with the bar. Glamour's output is deterministic: it
// starts with "\n" and ends with "\n\n", sliced off by position.
func (t *Text) render() string {
	out := t.text
	if t.glam != nil {
		if rendered, err := t.glam.Render(t.text); err == nil {
			out = rendered
		}
	}

	bar := t.styles.ToolName.Render(agentBarPrefix)
	width := max(1, lipgloss.Width(agentBarPrefix))

	content := strings.TrimSuffix(strings.TrimPrefix(out, "\n"), "\n\n")
	lines := strings.Split(content, "\n")

	var b strings.Builder
	b.WriteString(bar)
	b.WriteByte('\n')
	for _, line := range lines {
		if avail := t.width - width; avail > 0 && lipgloss.Width(line) > t.width-width {
			line = ansi.Truncate(line, avail, "")
		}
		b.WriteString(bar + line)
		b.WriteByte('\n')
	}
	b.WriteString(bar)
	return b.String()
}
