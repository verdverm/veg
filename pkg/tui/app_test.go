package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/verdverm/veg/pkg/tui/core"
	"github.com/verdverm/veg/pkg/tui/internal/goldentest"
	"github.com/verdverm/veg/pkg/tui/modules/agent"
)

// TestSmoke drives the whole composition headlessly: every registered route,
// a resize, and the keys a user is likely to hit first. It exists because a
// first-navigation panic in the router made `veg tui` unusable and nothing in
// the tree caught it.
func TestSmoke(t *testing.T) {
	app, err := newApp("", nil)
	if err != nil {
		t.Fatal(err)
	}

	send := func(msgs ...tea.Msg) {
		t.Helper()
		for _, m := range msgs {
			_, cmd := app.Update(m)
			if cmd != nil {
				if out := cmd(); out != nil {
					app.Update(out)
				}
			}
			// View is where layout math lives, so every step renders.
			app.View()
		}
	}

	send(tea.WindowSizeMsg{Width: 80, Height: 24})

	for _, path := range []string{
		"home", "info", "search/history", "search/mock",
		"agent/list", "agent/chat",
	} {
		send(core.NavigateMsg{Path: path, Args: agent.PathChat(agent.SeedSessionIDs[0]).Args})
		if got := app.ActivePage().Route(); got != path {
			t.Errorf("path %q resolved to page %q", path, got)
		}
	}

	// a bad CLI argument must land on the not-found page, not crash
	send(core.NavigateMsg{Path: "bogus/route/here"})
	if got := app.ActivePath(); got != "bogus/route/here" {
		t.Errorf("bad path: got %q", got)
	}
	if got := app.ActivePage().Title(); got != "not found" {
		t.Errorf("bad path page title = %q, want not found", got)
	}

	// dialogs and pages at a size where components clamp
	send(tea.WindowSizeMsg{Width: 24, Height: 8})
	send(core.NavigateMsg{Path: "home"})
	send(core.OpenDialogMsg{ID: "commands"})
	if lines := strings.Split(goldentest.Normalize(app.View().Content), "\n"); len(lines) < 2 || !strings.Contains(lines[1], "─") {
		t.Errorf("topbar absent under an open dialog: %q", lines)
	}
	send(core.OpenDialogMsg{ID: "help"})
	send(core.CloseDialogMsg{})
}
