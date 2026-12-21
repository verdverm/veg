// Package tui is the composition root for `veg tui`: it constructs the core
// veg runtime, wires the modules into it, registers the modules with the TUI
// runtime, and runs the program. Only this package knows both modules and both
// runtimes.
package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/verdverm/veg/cmd/veg/flags"
	"github.com/verdverm/veg/pkg/cuetils"
	"github.com/verdverm/veg/pkg/runtime"
	"github.com/verdverm/veg/pkg/tui/core"
	"github.com/verdverm/veg/pkg/tui/modules/agent"
	"github.com/verdverm/veg/pkg/tui/modules/home"
	"github.com/verdverm/veg/pkg/tui/modules/info"
	"github.com/verdverm/veg/pkg/tui/modules/search"
	tuiruntime "github.com/verdverm/veg/pkg/tui/runtime"
)

// (human): what even is this interface? This does not lend itself to being used from the outside
// why do we even have a public New if Run calls it every time and would require rewriting Run
// on the outisde if ever needed

type moduleDef struct {
	Path string
	New  func(R *runtime.Runtime) core.Module
}

// modules is the registry: adding a feature area is one line here and one
// directory. Every module is handed the core runtime at construction, the same
// way the CLI commands receive it.
var modules = []moduleDef{
	{Path: "/home", New: home.Module},
	{Path: "/agent", New: func(R *runtime.Runtime) core.Module { return agent.Module(R, agent.NewMockStore()) }},
	{Path: "/search", New: search.Module},
	{Path: "/info", New: info.Module},
}

// compose builds a fresh module list for one program over the core runtime.
func compose(R *runtime.Runtime) []core.Module {
	mods := make([]core.Module, 0, len(modules))
	for _, m := range modules {
		mods = append(mods, m.New(R))
	}
	return mods
}

// prepRuntime constructs and initializes the core runtime the way the agent
// command does: create it, load the CUE, open services. The TUI does not need
// the agent runtime or a common start.
func prepRuntime(args []string, rflags flags.RootPflagpole) (*runtime.Runtime, error) {
	R, err := runtime.New(args, rflags)
	if err != nil {
		return nil, err
	}

	err = R.Load()
	if err != nil {
		return nil, cuetils.ExpandCueError(err)
	}

	err = R.InitServices()
	if err != nil {
		return nil, err
	}

	return R, nil
}

// Run builds the core runtime, the app, and runs the program to completion.
// Route arguments come before a bare `%`; CUE entrypoints come after it, the
// same split every other command uses.
func Run(args []string, rflags flags.RootPflagpole) error {
	route, entrypoints := cuetils.PercentSplitArgs(args)

	R, err := prepRuntime(entrypoints, rflags)
	if err != nil {
		return err
	}

	return run(R, joinRoute(route), nil)
}

// joinRoute turns positional CLI arguments into a route path, the way the
// command used to: `veg tui agent chat` is the route `agent/chat`.
func joinRoute(args []string) string {
	return strings.Join(args, "/")
}

// run builds the app over an already initialized core runtime and runs it.
func run(R *runtime.Runtime, initialPath string, initialArgs map[string]string) error {
	app, err := tuiruntime.NewRuntime(tuiruntime.Options{
		Runtime:     R,
		InitialPath: initialPath,
		InitialArgs: initialArgs,
		Modules:     compose(R),
	})
	if err != nil {
		return err
	}

	p := tea.NewProgram(app, tea.WithFPS(60))
	_, err = p.Run()
	return err
}
