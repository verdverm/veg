package list

import "charm.land/bubbles/v2/key"

// navBindings are the keys the sessions table owns. Declaring them is what keeps
// `j`/`k`/`enter` out of the runtime's way.
var navBindings = []key.Binding{
	keyDown,
	keyUp,
	keyEnter,
	keyRefresh,
	keyDelete,
}

// NavBindings is the sessions table's key set, for the module's help section.
func NavBindings() []key.Binding { return navBindings }

var (
	keyDown = key.NewBinding(
		key.WithKeys("down", "j"),
		key.WithHelp("↓/j", "next session"),
	)
	keyUp = key.NewBinding(
		key.WithKeys("up", "k"),
		key.WithHelp("↑/k", "previous session"),
	)
	keyEnter = key.NewBinding(
		key.WithKeys("enter", "c"),
		key.WithHelp("enter", "open chat"),
	)
	keyRefresh = key.NewBinding(
		key.WithKeys("r"),
		key.WithHelp("r", "refresh"),
	)
	keyDelete = key.NewBinding(
		key.WithKeys("D"),
		key.WithHelp("D", "delete session"),
	)
	keyInfo = key.NewBinding(
		key.WithKeys("i"),
		key.WithHelp("i", "info"),
	)
)
