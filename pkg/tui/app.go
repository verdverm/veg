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

// (human): what even is this interface? This does not lend itself to being used from the outside
// why do we even have a public New if Run calls it every time and would require rewriting Run
// on the outisde if ever needed

// Run builds the app and runs it to completion. initialRoute is the path from
// the CLI args; empty means the shell default.
func Run(initialRoute string) error {
	modules := []core.Module{
		home.Module(),
		agent.Module(agent.NewMockStore()),
		search.Module(),
		info.Module(),
	}

	app, err := shell.New(shell.Options{
		InitialPath: initialRoute,
		Modules:     modules,
	})
	if err != nil {
		return err
	}

	p := tea.NewProgram(app, tea.WithFPS(60))
	_, err = p.Run()
	return err
}
