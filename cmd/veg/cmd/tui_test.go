package cmd

import (
	"testing"

	"github.com/verdverm/veg/pkg/tui/core"
	"github.com/verdverm/veg/pkg/tui/modules/agent"
	"github.com/verdverm/veg/pkg/tui/modules/home"
	"github.com/verdverm/veg/pkg/tui/modules/info"
	"github.com/verdverm/veg/pkg/tui/modules/search"
)

func TestTuiInitialRoute(t *testing.T) {
	theme := core.NewTheme(true)
	modules := []core.Module{
		home.NewModule(theme),
		agent.NewModule(theme, core.MockSessions{}),
		search.NewModule(theme),
		info.NewModule(theme),
	}
	for _, test := range []struct {
		args []string
		path string
	}{
		{nil, "home"},
		{[]string{"agent/sessions"}, "agent/sessions"},
		{[]string{"agent/sessions/mock-1/chat"}, "agent/sessions/mock-1/chat"},
	} {
		path := "home"
		if len(test.args) > 0 {
			path = test.args[0]
		}
		shell, err := core.NewShell(theme, modules, path)
		if err != nil {
			t.Fatal(err)
		}
		if shell.Path() != test.path {
			t.Errorf("args %v: path = %q, want %q", test.args, shell.Path(), test.path)
		}
	}
}
