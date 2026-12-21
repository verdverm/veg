// Package dialogs holds the runtime-level dialogs: aggregated help, and the
// single-select list dialog the modules reuse for mock agent/model/environment
// pickers.
package dialogs

import (
	"charm.land/bubbles/v2/key"

	"github.com/verdverm/veg/pkg/tui/core"
)

// IDs of the dialogs the runtime registers itself.
const (
	HelpID = "help"
)

// HelpSpec registers the aggregated help dialog. Sections are pulled through a
// provider at open time, so the content is always the current folded set
// (including the page that was active when help opened) rather than a stale
// snapshot.
func HelpSpec(sections func() []core.HelpSection) core.DialogSpec {
	return core.DialogSpec{
		ID:      HelpID,
		Binding: key.NewBinding(key.WithKeys("ctrl+/"), key.WithHelp("ctrl+?", "help")),
		New: func(t core.Theme) core.Dialog {
			return NewHelp(sections(), t)
		},
	}
}
