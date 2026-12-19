package core

// Messages shared between modules and the runtime. They live here so a module
// never imports the runtime package: the dependency direction is
// modules → components → core, and only the composition root knows modules.

import tea "charm.land/bubbletea/v2"

// SetStatusMsg sets the runtime's transient status line. Modules emit it after an
// action so the chrome exercises the same path a real service will.
type SetStatusMsg struct{ Text string }

// SetStatus returns a command that reports text to the status line.
func SetStatus(text string) tea.Cmd {
	return func() tea.Msg { return SetStatusMsg{Text: text} }
}

// ErrMsg surfaces a failure in the runtime's error slot, which the status bar
// renders. Modules emit it instead of holding errors that nothing displays.
type ErrMsg struct{ Err error }

func (e ErrMsg) Error() string { return e.Err.Error() }
