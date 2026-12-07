package dialogs

import (
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/verdverm/veg/pkg/tui/core"
)

// ListSpec registers a single-select list dialog. items is a provider rather
// than a slice so the dialog always shows the current list, and choose returns
// the command run when an item is picked.
func ListSpec(
	id string,
	title string,
	binding key.Binding,
	items func() []string,
	choose func(item string) tea.Cmd,
) core.DialogSpec {
	return core.DialogSpec{
		ID:      id,
		Binding: binding,
		New: func(t core.Theme) core.Dialog {
			return NewList(title, items(), func(item string) tea.Msg {
				if choose == nil {
					return core.CloseDialogMsg{}
				}
				return choose(item)
			}, t)
		},
	}
}
