package dialogs

import (
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

type Manager struct {
	active       Dialog
	id           string
	restoreFocus func()
}

// LayerID is the compositor layer ID of an open dialog.
const LayerID = "dialog"

func (d *Manager) Open(spec *Spec, ctx DialogContext, restoreFocus func()) {
	if d.active != nil {
		return
	}
	d.id = spec.ID
	d.active = spec.New(ctx)
	d.restoreFocus = restoreFocus
}

func (d *Manager) Close() {
	if d.active == nil {
		return
	}
	d.active = nil
	d.id = ""
	if d.restoreFocus != nil {
		d.restoreFocus()
	}
	d.restoreFocus = nil
}

// Active reports whether a dialog is currently open.
func (d *Manager) Active() bool { return d.active != nil }

func (d *Manager) Update(msg tea.Msg) tea.Cmd {
	if d.active == nil {
		return nil
	}
	switch msg.(type) {
	case tea.MouseClickMsg, tea.MouseReleaseMsg, tea.MouseWheelMsg, tea.MouseMotionMsg:
		// consume-only while a dialog is open
		return nil
	}
	return d.active.Update(msg)
}

// Layer returns the centered dialog layer, or nil when no dialog is open.
func (d *Manager) Layer(width, height int) *lipgloss.Layer {
	if d.active == nil {
		return nil
	}

	d.active.SetSize(width, height)
	content := d.active.View()
	if content == "" {
		return nil
	}

	x := max(0, (width-lipgloss.Width(content))/2)
	y := max(0, (height-lipgloss.Height(content))/2)
	return lipgloss.NewLayer(content).ID(LayerID).X(x).Y(y).Z(1)
}

// FocusOwner is implemented by pages that can suspend keyboard focus while
// a dialog is open and restore it afterwards.
type FocusOwner interface {
	SuspendFocus() func()
}
