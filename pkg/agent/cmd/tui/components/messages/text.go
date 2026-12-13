package messages

import (
	"strings"
	"sync"

	"charm.land/glamour/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// TextPart renders a regular text part as markdown under the agent bar.
type TextPart struct {
	text  string
	width int
}

func newTextPart(ctx PartContext, text string) Part {
	return &TextPart{text: text, width: ctx.Width}
}

// SetContext updates the available rendering width.
func (p *TextPart) SetContext(ctx PartContext) { p.width = ctx.Width }

func (p *TextPart) View() string {
	renderer, err := markdownRenderer(p.width)
	rendered := p.text
	if err == nil {
		if markdown, renderErr := renderer.Render(p.text); renderErr == nil {
			rendered = markdown
		}
	}
	return agentBarBlock(rendered, p.width)
}

var agentBarStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("2"))

const agentBarPrefix = "┃ "

func agentBarBlock(rendered string, width int) string {
	bar := agentBarStyle.Render(agentBarPrefix)
	barWidth := max(1, lipgloss.Width(agentBarPrefix))
	content := strings.TrimSuffix(strings.TrimPrefix(rendered, "\n"), "\n\n")
	lines := strings.Split(content, "\n")
	out := make([]string, 0, len(lines)+2)
	out = append(out, bar)
	for _, line := range lines {
		if available := width - barWidth; available > 0 && lipgloss.Width(line) > available {
			line = ansi.Truncate(line, available, "")
		}
		out = append(out, bar+line)
	}
	out = append(out, bar)
	return strings.Join(out, "\n")
}

type markdownRendererEntry struct {
	renderer *glamour.TermRenderer
	err      error
}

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
