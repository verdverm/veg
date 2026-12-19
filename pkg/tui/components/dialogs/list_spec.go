package dialogs

import (
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/verdverm/veg/pkg/tui/core"
)

// ListSpec registers a single-select list dialog. items is a provider rather
// than a slice so the dialog always shows the current list.
//
// selectFor is the owner's handler for a chosen item, and it is called from the
// runtime's Update — not from a command. A module that assigned its own state from
// the closure a tea.Cmd wraps would be writing outside the ordered update loop,
// which is exactly what an Elm-shaped runtime is not supposed to do.
func ListSpec(
	id string,
	title string,
	binding key.Binding,
	items func() []string,
	selectFor func(item string) tea.Cmd,
) core.DialogSpec {
	return core.DialogSpec{
		ID:      id,
		Binding: binding,
		New: func(t core.Theme) core.Dialog {
			return NewList(id, title, items(), t)
		},
		Select: selectFor,
	}
}
