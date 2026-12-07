package core

import "charm.land/lipgloss/v2"

// StatusItem is a single status-bar contribution from a module.
type StatusItem struct {
	Text  string
	Style *lipgloss.Style // nil falls back to the theme status style
}

// Module is how a feature area contributes to the shell: pages, help
// content, and status items. Modules register once in the composition root;
// adding one later is a directory plus one registration line.
type Module interface {
	Name() string
	Routes(r *Router) error
	HelpSections() []HelpSection
	StatusItems() []StatusItem
}
