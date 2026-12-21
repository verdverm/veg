package core

import tea "charm.land/bubbletea/v2"

// IsUserInput reports whether a message was produced by the human at the
// terminal, as opposed to by a command, a timer, or the program itself.
//
// The distinction is the modal rule the runtime applies while a dialog is open:
// user input belongs to the dialog alone, and everything else still reaches the
// page that owns it. Paste is in this set for the same reason keys are —
// terminals deliver a bracketed paste as a message rather than as keys, so a
// runtime that only routed KeyPressMsg would let a paste through to a background
// textarea. A bracketed paste is the full PasteStart/Paste/PasteEnd triple and
// key releases are the same shape of terminal-originated input, so both are in
// the set too: a Start or a release that fell through to a background page
// would be half the contract, not a missing case.
func IsUserInput(msg tea.Msg) bool {
	switch msg.(type) {
	case tea.KeyPressMsg, tea.KeyReleaseMsg,
		tea.PasteMsg, tea.PasteStartMsg, tea.PasteEndMsg,
		tea.MouseMsg, LayerHitMsg:
		return true
	}
	return false
}
