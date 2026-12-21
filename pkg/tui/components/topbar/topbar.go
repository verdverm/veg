// Package topbar is the one-row header the runtime places above the active page:
// a bordered single line showing where the user is. It is domain-free - it is
// fed a path string and renders it with the theme.
//
// A topbar is a component in the Charm sense: it holds the theme and the text
// and hands its layer up. It never renders a compositor; the runtime's root
// View owns the single compositor for the whole frame.
package topbar

import (
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/verdverm/veg/pkg/tui/core"
)

// LayerID is the topbar's layer ID, stable for the lifetime of the frame. It is
// what makes the bar hittable and what keeps it out of the pointer path when a
// modal is open: frame assembly clears every non-overlay ID while a dialog owns
// the screen.
const LayerID = "topbar"

// Model is the topbar: the current destination's path rendered as one bordered
// line. It has no input of its own, so Update has nothing to consume.
type Model struct {
	theme core.Theme

	// path is the active destination's concrete path, e.g. "agent/list/chat".
	path string

	width int
}

// New builds the topbar for a theme and an initial path.
func New(theme core.Theme, path string) *Model {
	return &Model{theme: theme, path: path}
}

// SetTheme implements core.ThemeReceiver: the bar is derived from the theme on
// every render, so swapping the value is the whole update.
func (m *Model) SetTheme(t core.Theme) { m.theme = t }

// SetPath records the destination currently shown. Navigation is the runtime's
// business; the bar only displays what it is given.
func (m *Model) SetPath(path string) { m.path = path }

// SetWidth records the frame width the bar is laid out in.
func (m *Model) SetWidth(w int) { m.width = w }

// breadcrumb renders the path as segments separated by a chevron, which is how
// a concrete path reads as a statement of place rather than a filesystem path.
func (m *Model) breadcrumb() string {
	segs := strings.Split(m.path, "/")
	for i, s := range segs {
		if s == "" {
			continue
		}
		segs[i] = m.theme.Heading().Render(s)
	}
	return strings.Join(segs, m.theme.Dim().Render(" ▸ "))
}

// View renders the bar as one bordered line. Content is derived per call rather
// than cached, so View stays repeatable and never mutates the model.
func (m *Model) View() string {
	content := m.breadcrumb()
	style := m.theme.Border()
	if m.width > 0 {
		// The border takes two cells; the inner width is what is left. Width is
		// set on the style so the right border lands at the frame edge rather
		// than hugging the text.
		style = style.Width(max(1, m.width-2))
	}
	return style.Render(content)
}

// Layer returns the bar as the layer the root flex column arranges. The root
// owns the layer's position; the bar only supplies content and identity.
func (m *Model) Layer() *lipgloss.Layer {
	return lipgloss.NewLayer(m.View()).ID(LayerID)
}
