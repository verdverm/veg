package agent

import "charm.land/bubbles/v2/key"

// The picker dialog keys. Each dialog's binding is what opens it, so the module
// declares them once and hands them to the dialog registrations.
var (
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
)

var selectionBindings = []key.Binding{keyAgents, keyModels, keyEnvs}
