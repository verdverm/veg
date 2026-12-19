package core

import (
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/lipgloss/v2"
)

// HelpSection is a titled group of bindings (preferred) or prose (fallback).
// Help text lives with the contributor; the runtime only folds and renders.
type HelpSection struct {
	Title    string
	Bindings []key.Binding
	Text     string
}

// BindingsSection is the common case: a title plus keybindings.
func BindingsSection(title string, bindings ...key.Binding) HelpSection {
	return HelpSection{Title: title, Bindings: bindings}
}

// ProseSection renders literal text under a title.
func ProseSection(title, text string) HelpSection {
	return HelpSection{Title: title, Text: text}
}

// RenderHelpSections renders sections into a block suitable for a viewport.
func RenderHelpSections(sections []HelpSection, t Theme, width int) string {
	var blocks []string
	for _, s := range sections {
		if s.Title == "" && len(s.Bindings) == 0 && strings.TrimSpace(s.Text) == "" {
			continue
		}
		var lines []string
		if s.Title != "" {
			lines = append(lines, t.Heading().Render(s.Title))
		}
		for _, b := range s.Bindings {
			if !b.Enabled() {
				continue
			}
			h := b.Help()
			if h.Key == "" {
				continue
			}
			desc := ""
			if h.Desc != "" {
				desc = "  " + t.Dim().Render(h.Desc)
			}
			lines = append(lines, "  "+t.Accent().Render(h.Key)+desc)
		}
		if s.Text != "" {
			for _, line := range strings.Split(s.Text, "\n") {
				lines = append(lines, "  "+line)
			}
		}
		if len(lines) == 0 {
			continue
		}
		blocks = append(blocks, strings.Join(lines, "\n"))
	}
	if len(blocks) == 0 {
		return ""
	}
	joined := strings.Join(blocks, "\n\n")
	if width > 0 {
		joined = lipgloss.NewStyle().Width(width).Render(joined)
	}
	return joined
}

// FoldHelpSections concatenates sections from several contributors, dropping
// duplicate titles first-wins so a page's section beats a module's of the same
// name.
func FoldHelpSections(groups ...[]HelpSection) []HelpSection {
	var out []HelpSection
	seen := make(map[string]bool)
	for _, group := range groups {
		for _, s := range group {
			if s.Title != "" {
				if seen[s.Title] {
					continue
				}
				seen[s.Title] = true
			}
			out = append(out, s)
		}
	}
	return out
}
