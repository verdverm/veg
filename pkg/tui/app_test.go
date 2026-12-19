package tui

import (
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/verdverm/veg/pkg/tui/core"
)

// TestSmoke drives the whole composition headlessly: every registered route,
// a resize, and the keys a user is likely to hit first. It exists because a
// first-navigation panic in the router made `veg tui` unusable and nothing in
// the tree caught it.
func TestSmoke(t *testing.T) {
	app, err := newApp("")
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
		"agent/sessions", "agent/sessions/mock-1/chat", "agent/sessions/mock-1/info",
	} {
		send(core.NavigateMsg{Path: path})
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

	// back pops the stack without going out of range
	for range 8 {
		send(core.BackMsg{})
	}

	// dialogs and pages at a size where components clamp
	send(tea.WindowSizeMsg{Width: 24, Height: 8})
	send(core.OpenDialogMsg{ID: "commands"})
	send(core.OpenDialogMsg{ID: "help"})
	send(core.CloseDialogMsg{})
}
