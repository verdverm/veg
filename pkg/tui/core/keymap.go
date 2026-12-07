package core

import (
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
)

// GlobalBindings are the shell's own keys.
type GlobalBindings struct {
	Palette key.Binding
	Help    key.Binding
	Back    key.Binding
	Forward key.Binding
	Quit    key.Binding
}

// DefaultGlobalBindings builds the shell keymap.
//
// Editor-owned keys are why global bindings cannot blindly come first: bubbles'
// textarea claims ctrl+k (delete-to-end) and ctrl+d (delete-forward), so the
// ctrl+k palette alias and the ctrl+d quit alias are gated on "no focused
// editor". ctrl+space and ctrl+c are claimed by nothing, so they work
// everywhere. History navigation is alt+left/right only: bare arrows belong to
// whatever page scrolls, so there is no alias to fight over.
func DefaultGlobalBindings() GlobalBindings {
	return GlobalBindings{
		Palette: key.NewBinding(
			key.WithKeys("ctrl+space", "ctrl+k"),
			key.WithHelp("ctrl+space", "commands"),
		),
		Help: key.NewBinding(
			key.WithKeys("ctrl+/"),
			key.WithHelp("ctrl+?", "help"),
		),
		Back: key.NewBinding(
			key.WithKeys("alt+left"),
			key.WithHelp("alt+left", "back"),
		),
		Forward: key.NewBinding(
			key.WithKeys("alt+right"),
			key.WithHelp("alt+right", "forward"),
		),
		Quit: key.NewBinding(
			key.WithKeys("ctrl+c", "ctrl+d", "q"),
			key.WithHelp("q", "quit"),
		),
	}
}

// ShortHelp is the status-bar hint strip, folded from the globals.
func (g GlobalBindings) ShortHelp() []key.Binding {
	return []key.Binding{g.Palette, g.Help, g.Back, g.Forward, g.Quit}
}

// EditorClaimed reports whether a focused text editor would consume this
// message before the shell may: ctrl+d, ctrl+k, and plain q.
func EditorClaimed(msg tea.KeyPressMsg, b key.Binding) bool {
	if !key.Matches(msg, b) {
		return false
	}
	switch msg.Key().Code {
	case 'd', 'k', 'q':
		return true
	}
	return false
}

// HelpKeyMatches handles ctrl+?, which terminals actually deliver as ctrl+/.
// Explicit on purpose: matching "?" across terminals is unreliable.
func HelpKeyMatches(msg tea.KeyPressMsg, b key.Binding) bool {
	if key.Matches(msg, b) {
		return true
	}
	k := msg.Key()
	if k.Mod&tea.ModCtrl == 0 {
		return false
	}
	return k.Code == '?' || k.ShiftedCode == '?' ||
		(k.Code == '/' && k.Mod&tea.ModShift != 0)
}

// SpecForKey finds the contributed dialog whose binding matches, including the
// ctrl+? spelling of help.
func SpecForKey(specs []DialogSpec, msg tea.KeyPressMsg) *DialogSpec {
	for _, s := range specs {
		if s.ID == "help" {
			if HelpKeyMatches(msg, s.Binding) {
				return SpecForID(specs, s.ID)
			}
			continue
		}
		if key.Matches(msg, s.Binding) {
			return SpecForID(specs, s.ID)
		}
	}
	return nil
}
