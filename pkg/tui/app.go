// Package tui is the composition root for `veg tui`: it wires the mock
// services into the modules, registers the modules with the shell, and runs the
// program. Only this package knows both modules and the shell.
package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/verdverm/veg/pkg/tui/core"
	"github.com/verdverm/veg/pkg/tui/modules/agent"
	"github.com/verdverm/veg/pkg/tui/modules/home"
	"github.com/verdverm/veg/pkg/tui/modules/info"
	"github.com/verdverm/veg/pkg/tui/modules/search"
	"github.com/verdverm/veg/pkg/tui/shell"
)

// Run builds the app and runs it to completion. initialRoute is the path from
// the CLI args; empty means the shell default.
func Run(initialRoute string) error {
	app, err := New(initialRoute)
	if err != nil {
		return err
	}

	p := tea.NewProgram(app, tea.WithFPS(60))
	_, err = p.Run()
	return err
}

// New builds the shell. Exposed so tests can drive the entire composition
// without a terminal.
func New(initialRoute string) (*shell.App, error) {
	return shell.New(shell.Options{
		Modules:     Modules(),
		InitialPath: initialRoute,
	})
}

// Modules is the registration list: adding a feature area is one line here and
// one directory. The mock store is the only service, wired at the agent module's
// narrow interface.
func Modules() []core.Module {
	return []core.Module{
		home.Module(),
		agent.Module(agent.NewMockStore()),
		search.Module(),
		info.Module(),
	}
}
