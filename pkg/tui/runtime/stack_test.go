package runtime

// Navigation is a stack, not a history: paths are pushed and Back pops. There
// is no forward.

import (
	"testing"

	"github.com/verdverm/veg/pkg/tui/core"
)

func TestConcretePathsAreDistinctInstances(t *testing.T) {
	mod := (&fakeModule{name: "m"}).
		addPage(pathHome, "home", nil).
		addPage(pathRecord1, "record", nil).
		addPage(pathRecord2, "record", nil)

	app := newTestApp(t, pathHome, mod)

	send(t, app, core.NavigateMsg{Path: pathRecord1})
	first := mod.page(t, pathRecord1)
	if got := app.ActivePath(); got != pathRecord1 {
		t.Fatalf("path = %q, want %q", got, pathRecord1)
	}

	send(t, app, core.NavigateMsg{Path: pathRecord2})
	second := mod.page(t, pathRecord2)
	if first == second {
		t.Fatal("two paths shared one page instance: draft state would leak between them")
	}

	// Back pops the stack and returns to the retained first instance.
	send(t, app, core.BackMsg{})
	if app.ActivePage() != core.Page(first) {
		t.Error("back did not restore the first instance")
	}
}

func TestBackPopsTheStackAndStopsAtTheFirstPath(t *testing.T) {
	mod := (&fakeModule{name: "m"}).
		addPage(pathHome, "home", nil).
		addPage(pathRecords, "records", nil)

	app := newTestApp(t, pathHome, mod)
	send(t, app, core.NavigateMsg{Path: pathRecords})

	for range 6 {
		send(t, app, keyBack(t))
	}
	if got := app.ActivePath(); got != pathHome {
		t.Fatalf("back stopped at %q, want %q", got, pathHome)
	}

	// A stack has no forward: nothing is pushed back onto it.
	for range 6 {
		send(t, app, keyFwd(t))
	}
	if got := app.ActivePath(); got != pathHome {
		t.Errorf("there is no forward history: landed on %q, want %q", got, pathHome)
	}
}

func TestArgsAreCopiedIntoThePage(t *testing.T) {
	var got map[string]string
	mod := (&fakeModule{name: "m"})
	mod.routes = map[string]func(core.PageCtx, map[string]string) core.Page{
		"": func(_ core.PageCtx, args map[string]string) core.Page {
			got = args
			return newFakePage(pathHome, "home")
		},
	}
	mod.prefix = "home"
	mod.built = map[string]*fakePage{}

	args := map[string]string{"view": "chat"}
	app, err := NewRuntime(Options{
		Modules:     []core.Module{mod},
		InitialPath: pathHome,
		InitialArgs: args,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got["view"] != "chat" {
		t.Fatalf("args not delivered to the module: %v", got)
	}
	if app.ActiveArgs()["view"] != "chat" {
		t.Fatalf("ActiveArgs = %v", app.ActiveArgs())
	}

	// Mutating the caller's map afterwards must not reach the frame.
	args["view"] = "mutated"
	if app.ActiveArgs()["view"] != "chat" {
		t.Fatal("args were not copied")
	}
}
