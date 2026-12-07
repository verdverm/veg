package core

import (
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// Layer IDs owned by the shell. Page layers are named by the pages themselves.
const (
	LayerHeader  = "chrome.header"
	LayerStatus  = "chrome.status"
	LayerOverlay = "overlay"
)

// Dialog is a self-contained modal. Implementations own their components and
// keymaps and talk to the application through ordinary messages, returned as
// commands from Update.
type Dialog interface {
	Update(tea.Msg) tea.Cmd
	View() string
	SetSize(width, height int)
}

// DialogSpec is a dialog registration: an ID, the binding that opens it, and a
// factory. Factories receive the current Theme and must not do I/O.
type DialogSpec struct {
	ID      string
	Binding key.Binding
	New     func(t Theme) Dialog
}

// OpenDialogMsg asks the shell to open a registered dialog by ID. Palette
// entries use it so dialogs stay reachable from one place.
type OpenDialogMsg struct{ ID string }

// CloseDialogMsg closes whatever dialog is open, restoring focus.
type CloseDialogMsg struct{}

// CloseDialog returns a command that closes the open dialog.
func CloseDialog() tea.Cmd {
	return func() tea.Msg { return CloseDialogMsg{} }
}

// DialogManager tracks the one open dialog. Only one at a time; nesting is an
// explicit non-goal for this phase.
type DialogManager struct {
	spec         *DialogSpec
	active       Dialog
	restoreFocus func()

	// overlay position, recorded while centering, so a dialog-declared cursor
	// can be offset without re-deriving geometry.
	overlayX, overlayY int
}

func (d *DialogManager) Open(spec DialogSpec, t Theme, restoreFocus func()) {
	if d.active != nil {
		return
	}
	specCopy := spec
	d.spec = &specCopy
	d.active = spec.New(t)
	d.restoreFocus = restoreFocus
}

func (d *DialogManager) Close() {
	if d.active == nil {
		return
	}
	d.active = nil
	d.spec = nil
	d.overlayX, d.overlayY = 0, 0
	if d.restoreFocus != nil {
		d.restoreFocus()
	}
	d.restoreFocus = nil
}

func (d *DialogManager) IsOpen() bool { return d.active != nil }

func (d *DialogManager) ID() string {
	if d.spec == nil {
		return ""
	}
	return d.spec.ID
}

// Update forwards input to the open dialog. Mouse messages and layer hits are
// consumed and dropped: while a dialog is open, pointer routing goes to the
// overlay layer only (the consume-all rule in frame assembly).
func (d *DialogManager) Update(msg tea.Msg) tea.Cmd {
	if d.active == nil {
		return nil
	}
	switch msg.(type) {
	case tea.MouseMsg, LayerHitMsg:
		return nil
	}
	return d.active.Update(msg)
}

// Layer returns the centered dialog layer, or nil when nothing is open. The
// overlay always has an ID so it is hittable, which is what lets the shell
// clear every other layer's ID while a dialog is open.
func (d *DialogManager) Layer(width, height int) *lipgloss.Layer {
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
	d.overlayX, d.overlayY = x, y
	return lipgloss.NewLayer(content).ID(LayerOverlay).X(x).Y(y).Z(1)
}

// Cursor returns the open dialog's cursor in absolute screen coordinates, or
// nil. The dialog reports a position relative to its own rendered content; the
// centered overlay offset is added here because only the shell knows it.
func (d *DialogManager) Cursor() *tea.Cursor {
	if d.active == nil {
		return nil
	}
	provider, ok := d.active.(DialogCursor)
	if !ok {
		return nil
	}
	cursor := provider.DialogCursor()
	if cursor == nil {
		return nil
	}
	// Copy, for the same reason as the page cursor: the dialog owns the value
	// it reports and the offset is frame geometry, not dialog state.
	frame := *cursor
	frame.X += d.overlayX
	frame.Y += d.overlayY
	return &frame
}

// DialogCursor is an optional dialog capability: a cursor positioned relative
// to the dialog's own rendered content.
type DialogCursor interface {
	DialogCursor() *tea.Cursor
}

// SpecForID finds a contributed spec by ID, used by palette entries.
func SpecForID(specs []DialogSpec, id string) *DialogSpec {
	for _, s := range specs {
		if s.ID == id {
			copy := s
			return &copy
		}
	}
	return nil
}
