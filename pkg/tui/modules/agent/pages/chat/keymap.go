package chat

import "charm.land/bubbles/v2/key"

var (
	keyBack = key.NewBinding(
		key.WithKeys("esc"),
		key.WithHelp("esc", "back"),
	)
	keySendDraft = key.NewBinding(
		key.WithKeys("alt+enter"),
		key.WithHelp("alt+enter", "submit draft (mock)"),
	)
)
