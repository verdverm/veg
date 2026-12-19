// Package tui is the composition root for `veg tui`: it wires the mock
// services into the modules, registers the modules with the runtime, and runs
// the program. Only this package knows both modules and the runtime.
package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/verdverm/veg/pkg/tui/core"
	"github.com/verdverm/veg/pkg/tui/modules/agent"
	"github.com/verdverm/veg/pkg/tui/modules/home"
	"github.com/verdverm/veg/pkg/tui/modules/info"
	"github.com/verdverm/veg/pkg/tui/modules/search"
	"github.com/verdverm/veg/pkg/tui/runtime"
)

// (human): what even is this interface? This does not lend itself to being used from the outside
// why do we even have a public New if Run calls it every time and would require rewriting Run
// on the outisde if ever needed

// moduleDef is one registered feature area: the import path, for the
// import-direction tests, and its constructor. A constructor rather than a
// value because a module owns mutable state (the mock store, selections) and
// two compositions must not share it. The path prefix a module answers for is
// its own; the runtime reads it from the module.
type moduleDef struct {
	Path string
	New  func() core.Module
}

// modules is the registry: adding a feature area is one line here and one
// directory. It is the only list of modules; the import-direction test reads it
// rather than repeating the paths.
var modules = []moduleDef{
	{Path: "github.com/verdverm/veg/pkg/tui/modules/home", New: home.Module},
	{Path: "github.com/verdverm/veg/pkg/tui/modules/agent", New: func() core.Module { return agent.Module(agent.NewMockStore()) }},
	{Path: "github.com/verdverm/veg/pkg/tui/modules/search", New: search.Module},
	{Path: "github.com/verdverm/veg/pkg/tui/modules/info", New: info.Module},
}

// compose builds a fresh module list for one program.
func compose() []core.Module {
	mods := make([]core.Module, 0, len(modules))
	for _, m := range modules {
		mods = append(mods, m.New())
	}
	return mods
}

// Run builds the app and runs it to completion. initialPath is the path from
// the CLI args; empty means the runtime default.
func Run(initialPath string) error {
	app, err := runtime.NewRuntime(runtime.Options{
		InitialPath: initialPath,
		Modules:     compose(),
	})
	if err != nil {
		return err
	}

	p := tea.NewProgram(app, tea.WithFPS(60))
	_, err = p.Run()
	return err
}
