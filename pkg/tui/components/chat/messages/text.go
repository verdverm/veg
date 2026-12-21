package messages

import (
	"strings"
	"sync"

	"charm.land/glamour/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/verdverm/veg/pkg/tui/core"
)

// TextPart renders a regular text part as markdown under the agent bar.
type TextPart struct {
	theme core.Theme
	text  string
	width int
}

func newTextPart(ctx PartContext, text string) Part {
	return &TextPart{theme: ctx.Deps.Theme, text: text, width: ctx.Width}
}

// SetContext updates the available rendering width and theme.
func (p *TextPart) SetContext(ctx PartContext) {
	p.theme = ctx.Deps.Theme
	p.width = ctx.Width
}

func (p *TextPart) View() string {
	renderer, err := markdownRenderer(p.width)
	rendered := p.text
	if err == nil {
		if markdown, renderErr := renderer.Render(p.text); renderErr == nil {
			rendered = markdown
		}
	}
	return agentBarBlock(agentBarStyle(p.theme), rendered, p.width)
}

const agentBarPrefix = "┃ "

func agentBarBlock(bar lipgloss.Style, rendered string, width int) string {
	prefix := bar.Render(agentBarPrefix)
	barWidth := max(1, lipgloss.Width(agentBarPrefix))
	content := strings.TrimSuffix(strings.TrimPrefix(rendered, "\n"), "\n\n")
	lines := strings.Split(content, "\n")
	out := make([]string, 0, len(lines)+2)
	out = append(out, prefix)
	for _, line := range lines {
		if available := width - barWidth; available > 0 && lipgloss.Width(line) > available {
			line = ansi.Truncate(line, available, "")
		}
		out = append(out, prefix+line)
	}
	out = append(out, prefix)
	return strings.Join(out, "\n")
}

type markdownRendererEntry struct {
	renderer *glamour.TermRenderer
	err      error
}

// markdownRenderers caches a renderer per width. Glamour's term renderer is
// pure, so the cache is an allocation saver, not render state: the cache key
// is the whole input that matters (width), and the renderer never mutates.
var markdownRenderers sync.Map

func markdownRenderer(width int) (*glamour.TermRenderer, error) {
	if cached, ok := markdownRenderers.Load(width); ok {
		entry := cached.(markdownRendererEntry)
		return entry.renderer, entry.err
	}
	renderer, err := glamour.NewTermRenderer(glamour.WithStylePath("dark"), glamour.WithWordWrap(width))
	entry := markdownRendererEntry{renderer: renderer, err: err}
	cached, _ := markdownRenderers.LoadOrStore(width, entry)
	entry = cached.(markdownRendererEntry)
	return entry.renderer, entry.err
}
