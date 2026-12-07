package core

import (
	"charm.land/bubbletea/v2"
)

// Run builds the shell from modules and runs the program. This is the
// composition root entrypoint used by `veg tui`.
func Run(modules []Module, initialPath string, opts ...tea.ProgramOption) error {
	shell, err := NewShell(NewTheme(true), modules, initialPath)
	if err != nil {
		return err
	}
	p := tea.NewProgram(shell, opts...)
	_, err = p.Run()
	return err
}
