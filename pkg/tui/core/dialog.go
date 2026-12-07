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

// DialogSpec is a dialog registration: an ID, the binding that opens it, a
// factory, and the owner's handler for a chosen value.
type DialogSpec struct {
	ID      string
	Binding key.Binding
	New     func(t Theme) Dialog

	// Select handles a value the dialog reports as chosen, and runs inside the
	// shell's Update — not inside a command. That placement is the whole point:
	// a module mutating its own state from a command would be writing to it
	// outside the ordered update loop. Returning a command here (typically
	// SetStatus) is how the handler reports back.
	//
	// Closing after a choice is the shell's job, so a handler that fails can
	// leave the dialog open rather than half-apply a selection.
	Select func(value string) tea.Cmd
}

// ChooseDialogMsg reports the value a dialog picked. It is addressed to the
// dialog's owner, which is why the ID travels with it: one module registers
// several list dialogs and has to tell them apart.
type ChooseDialogMsg struct {
	Dialog string
	Value  string
}

// ThemeReceiver is an optional capability on a page or a dialog: the shell
// pushes a re-derived theme when the terminal reports its background.
//
// A push, not a re-construction, is required because pages are retained and a
// dialog can be open across the flip. Rebuilding them at construction time
// would throw away the draft a user is typing, and leaving them alone renders
// them with the startup theme forever.
type ThemeReceiver interface {
	SetTheme(t Theme)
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

	// layout is the frame the overlay was last measured against. It is
	// recomputed lazily and only when the frame changes, so View stays read-only
	// (see Layer). 0 means "not measured yet".
	layoutW, layoutH int
}

func (d *DialogManager) Open(spec DialogSpec, t Theme, restoreFocus func()) {
	if d.active != nil {
		return
	}
	specCopy := spec
	d.spec = &specCopy
	d.active = spec.New(t)
	d.restoreFocus = restoreFocus
	d.layoutW, d.layoutH = 0, 0
}

func (d *DialogManager) Close() {
	if d.active == nil {
		return
	}
	d.active = nil
	d.spec = nil
	d.layoutW, d.layoutH = 0, 0
	restore := d.restoreFocus
	d.restoreFocus = nil
	if restore != nil {
		restore()
	}
}

func (d *DialogManager) IsOpen() bool { return d.active != nil }

func (d *DialogManager) ID() string {
	if d.spec == nil {
		return ""
	}
	return d.spec.ID
}

// SetTheme pushes a theme to the open dialog, if it accepts one. Called from
// the shell's Update on a background-color report, so an already-open dialog
// re-derives its styles instead of keeping the theme it was built with.
func (d *DialogManager) SetTheme(t Theme) {
	if d.active == nil {
		return
	}
	if r, ok := d.active.(ThemeReceiver); ok {
		r.SetTheme(t)
		// Styles changed, so so does the content: force a re-measure.
		d.layoutW, d.layoutH = 0, 0
	}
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
//
// It is called from View, so it does not touch model state. The exception is
// the dialog's own sizing, which is cached on a frame change and skipped
// otherwise: a dialog rebuilds its content when sized, and sizing it on every
// frame would make rendering a mutation.
func (d *DialogManager) Layer(width, height int) *lipgloss.Layer {
	if d.active == nil {
		return nil
	}
	if width != d.layoutW || height != d.layoutH {
		d.active.SetSize(width, height)
		d.layoutW, d.layoutH = width, height
	}

	content := d.active.View()
	if content == "" {
		return nil
	}
	// Centering is frame geometry, computed here and returned as the layer's
	// position. Cursor reads it back from the layer rather than from a field
	// View had to write, so a repeated View cannot drift a cursor off-screen.
	x := max(0, (width-lipgloss.Width(content))/2)
	y := max(0, (height-lipgloss.Height(content))/2)
	return lipgloss.NewLayer(content).ID(LayerOverlay).X(x).Y(y).Z(1)
}

// Cursor returns the open dialog's cursor in absolute screen coordinates, or
// nil. The dialog reports a position relative to its own rendered content; the
// centered overlay offset is added here because only the shell knows it.
//
// The offset comes from the overlay layer, so Cursor has to be called after
// Layer — which is how App.View orders them.
func (d *DialogManager) Cursor(overlay *lipgloss.Layer) *tea.Cursor {
	if d.active == nil || overlay == nil {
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
	frame.X += overlay.GetX()
	frame.Y += overlay.GetY()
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
