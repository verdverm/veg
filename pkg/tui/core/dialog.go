package core

import (
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// Layer IDs owned by the runtime. Page layers are named by the pages themselves.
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
	// runtime's Update — not inside a command. That placement is the whole point:
	// a module mutating its own state from a command would be writing to it
	// outside the ordered update loop. Returning a command here (typically
	// SetStatus) is how the handler reports back.
	//
	// Closing after a choice is the runtime's job, so a handler that fails can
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

// ThemeReceiver is an optional capability on a page or a dialog: the runtime
// pushes a re-derived theme when the terminal reports its background.
//
// A push, not a re-construction, is required because pages are retained and a
// dialog can be open across the flip. Rebuilding them at construction time
// would throw away the draft a user is typing, and leaving them alone renders
// them with the startup theme forever.
type ThemeReceiver interface {
	SetTheme(t Theme)
}

// OpenDialogMsg asks the runtime to open a registered dialog by ID. Command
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

	// width and height are the frame the overlay is laid out in. They are set
	// from the WindowSizeMsg path, never from View: sizing a dialog rebuilds its
	// content, so doing it during render would make View a mutation. 0 means no
	// frame is known yet.
	width, height int
}

func (d *DialogManager) Open(spec DialogSpec, t Theme, restoreFocus func()) {
	if d.active != nil {
		return
	}
	specCopy := spec
	d.spec = &specCopy
	d.active = spec.New(t)
	if d.width > 0 || d.height > 0 {
		d.active.SetSize(d.width, d.height)
	}
	d.restoreFocus = restoreFocus
}

func (d *DialogManager) Close() {
	if d.active == nil {
		return
	}
	d.active = nil
	d.spec = nil
	restore := d.restoreFocus
	d.restoreFocus = nil
	if restore != nil {
		restore()
	}
}

// SetSize records the frame and sizes the open dialog, so resizing a terminal
// with a dialog up reaches it through Update rather than through the next View.
func (d *DialogManager) SetSize(width, height int) {
	d.width, d.height = width, height
	if d.active != nil {
		d.active.SetSize(width, height)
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
// the runtime's Update on a background-color report, so an already-open dialog
// re-derives its styles instead of keeping the theme it was built with. The
// dialog re-lays itself out from the size it was already given.
func (d *DialogManager) SetTheme(t Theme) {
	if d.active == nil {
		return
	}
	if r, ok := d.active.(ThemeReceiver); ok {
		r.SetTheme(t)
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
// overlay always has an ID so it is hittable, which is what lets the runtime
// clear every other layer's ID while a dialog is open.
//
// It is called from View, so it is strictly read-only: sizing happens on the
// WindowSizeMsg and Open paths (SetSize), and this only measures what the
// dialog renders at the size it already holds.
func (d *DialogManager) Layer(width, height int) *lipgloss.Layer {
	if d.active == nil {
		return nil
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
// centered overlay offset is added here because only the runtime knows it.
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

// SpecForID finds a contributed spec by ID, used by command entries.
func SpecForID(specs []DialogSpec, id string) *DialogSpec {
	for _, s := range specs {
		if s.ID == id {
			copy := s
			return &copy
		}
	}
	return nil
}
