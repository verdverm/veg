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

// mouseHandler lets a page receive pointer events addressed to one of its
// layers. RelX/RelY are layer-relative coordinates computed from the hit
// bounds (absolute screen coords) minus the event position.
type mouseHandler interface {
	HandleMouse(id string, msg tea.MouseMsg, relX, relY int) tea.Cmd
}

// cursorProvider lets a page declare a terminal cursor relative to one of its
// layers. The shell resolves the absolute position from the layer's hit
// bounds, never from GetLayer's parent-relative X/Y.
type cursorProvider interface {
	Cursor() (layerID string, cursor *tea.Cursor)
}

// LayerHitMsg is produced by the shell's View.OnMouse closure after a
// compositor hit test. It is addressed by semantic layer ID with
// layer-relative coordinates.
type LayerHitMsg struct {
	ID    string
	Mouse tea.MouseMsg
	RelX  int
	RelY  int
}

// focusSuspender lets a modal dialog temporarily suspend page focus.
type focusSuspender interface {
	SuspendFocus() (restore func())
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
