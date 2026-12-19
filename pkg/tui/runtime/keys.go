package runtime

import (
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/verdverm/veg/pkg/tui/components/dialogs"
	"github.com/verdverm/veg/pkg/tui/core"
)

// updateKey resolves input in a fixed order:
//
//  1. an open dialog consumes everything (esc closes; the opening key toggles)
//  2. global bindings no editor claims: ctrl+space, ctrl+?, ctrl+c, alt+left
//  3. a focused editor owns the keyboard outright
//  4. keys the page declares as its own
//  5. global bindings an editor would claim: q, ctrl+d, ctrl+k
//  6. otherwise the page still sees the message, so component input works
//
// ctrl+c quits at every scope, which is the escape hatch when a dialog or page
// swallows everything else.
func (r *Runtime) updateKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if r.dialogs.IsOpen() {
		switch msg.String() {
		case "esc":
			r.dialogs.Close()
			return r, nil
		case "ctrl+c":
			return r, tea.Quit
		}
		if spec := core.SpecForKey(r.pageDialogSpecs(), msg); spec != nil && spec.ID == r.dialogs.ID() {
			// re-pressing the opening key toggles the dialog closed
			r.dialogs.Close()
			return r, nil
		}
		return r, r.dialogs.Update(msg)
	}

	// 2. editor-safe globals
	if core.HelpKeyMatches(msg, r.globals.Help) {
		if spec := core.SpecForID(r.pageDialogSpecs(), dialogs.HelpID); spec != nil {
			r.openDialog(*spec)
		}
		return r, nil
	}
	if key.Matches(msg, r.globals.Commands) && !core.EditorClaimed(msg, r.globals.Commands) {
		return r, r.toggleCommands()
	}
	if key.Matches(msg, r.globals.Quit) && msg.String() == "ctrl+c" {
		return r, tea.Quit
	}
	if key.Matches(msg, r.globals.Back) {
		return r, func() tea.Msg { return core.BackMsg{} }
	}

	// 3. focused editor owns the keyboard
	if r.pageHasFocusedEditor() {
		return r, r.forward(msg)
	}

	// 4. page-declared bindings win over runtime aliases like q / ctrl+k
	if pageMatchesBinding(r.ActivePage(), msg) {
		return r, r.forward(msg)
	}

	// 5. editor-claimed globals
	switch {
	case key.Matches(msg, r.globals.Quit):
		return r, tea.Quit
	case key.Matches(msg, r.globals.Commands):
		return r, r.toggleCommands()
	}

	// contributed dialogs bind whatever is left
	if spec := core.SpecForKey(r.pageDialogSpecs(), msg); spec != nil {
		r.openDialog(*spec)
		return r, nil
	}

	// 6. let the page see it (viewport scrolling, component input)
	return r, r.forward(msg)
}
