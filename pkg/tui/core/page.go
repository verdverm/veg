package core

import (
	"charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// Page is the minimal contract a page satisfies. Additional capabilities are
// discovered by type assertion (layerContributor, mouseHandler,
// helpContributor, ...), never by widening this interface.
type Page interface {
	tea.Model // Init / Update / View (View returns a string)
	Route() string
	Title() string
}

// layerContributor lets a page supply its own layers instead of the shell
// wrapping its View() string in a single full-area layer.
type layerContributor interface {
	Layers(width, height int) []*lipgloss.Layer
}

// helpContributor lets a page contribute help sections.
type helpContributor interface {
	HelpSections() []HelpSection
}

// HelpSection is one titled group of key hints contributed by a page or
// module; the help dialog aggregates these.
type HelpSection struct {
	Title string
	Keys  [][2]string // {key, description} pairs
}
