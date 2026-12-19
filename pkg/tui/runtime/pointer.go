package runtime

import (
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/verdverm/veg/pkg/tui/core"
)

// mouseHandler translates root pointer coordinates through the compositor's
// hit test and returns a layer hit with coordinates relative to the hit layer.
// It is built from the compositor of the frame just assembled, so the hit test
// and the rendered geometry can never disagree.
func (r *Runtime) mouseHandler(comp *lipgloss.Compositor) func(tea.MouseMsg) tea.Cmd {
	return func(msg tea.MouseMsg) tea.Cmd {
		return func() tea.Msg {
			mouse := msg.Mouse()
			hit := comp.Hit(mouse.X, mouse.Y)
			if hit.ID() == "" {
				return nil
			}
			b := hit.Bounds()
			return core.LayerHitMsg{
				ID:    hit.ID(),
				Mouse: msg,
				RelX:  mouse.X - b.Min.X,
				RelY:  mouse.Y - b.Min.Y,
			}
		}
	}
}
