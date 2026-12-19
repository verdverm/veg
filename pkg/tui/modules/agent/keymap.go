package agent

import (
	"charm.land/bubbles/v2/key"
)

// navBindings are the keys the sessions table owns. Declaring them is what keeps
// `j`/`k`/`enter` out of the runtime's way.
var navBindings = []key.Binding{
	keyDown,
	keyUp,
	keyEnter,
	keyRefresh,
	keyDelete,
}

var selectionBindings = []key.Binding{
	keyAgents,
	keyModels,
	keyEnvs,
}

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
	keyAgents = key.NewBinding(
		key.WithKeys("a"),
		key.WithHelp("a", "agents"),
	)
	keyModels = key.NewBinding(
		key.WithKeys("m"),
		key.WithHelp("m", "models"),
	)
	keyEnvs = key.NewBinding(
		key.WithKeys("e"),
		key.WithHelp("e", "environ"),
	)
	keyInfo = key.NewBinding(
		key.WithKeys("i"),
		key.WithHelp("i", "info"),
	)
	keyBack = key.NewBinding(
		key.WithKeys("esc"),
		key.WithHelp("esc", "back"),
	)
	keyNextTab = key.NewBinding(
		key.WithKeys("right", "l"),
		key.WithHelp("→/l", "next tab"),
	)
	keyPrevTab = key.NewBinding(
		key.WithKeys("left", "h"),
		key.WithHelp("←/h", "previous tab"),
	)
)
