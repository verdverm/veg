package core_test

import (
	"strings"
	"testing"

	"charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/verdverm/veg/pkg/tui/core"
	"github.com/verdverm/veg/pkg/tui/modules/agent"
	"github.com/verdverm/veg/pkg/tui/modules/home"
	"github.com/verdverm/veg/pkg/tui/modules/info"
	"github.com/verdverm/veg/pkg/tui/modules/search"
)

func TestModuleNavigationWorkflow(t *testing.T) {
	theme := core.NewTheme(true)
	s, err := core.NewShell(theme, []core.Module{
		home.NewModule(theme),
		agent.NewModule(theme, core.MockSessions{}),

		search.NewModule(theme),
		info.NewModule(theme),
	}, "home")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = s.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	_, _ = s.Update(core.NavigateMsg{Path: "agent/sessions"})
	_, cmd := s.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("session enter did not return a command")
	}
	_, _ = s.Update(cmd())
	if s.Path() != "agent/sessions/mock-1/chat" {
		t.Fatalf("chat path = %q", s.Path())
	}
	if !strings.Contains(s.View().Content, "Chat mock-1") {
		t.Fatal("chat content not rendered")
	}

	chat := s.ActivePage()
	_, _ = s.Update(tea.KeyPressMsg{Code: 'x', Text: "x"})
	_, _ = s.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	if s.Path() != "agent/sessions" {
		t.Fatalf("back path = %q", s.Path())
	}
	_, _ = s.Update(tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModAlt})
	if s.Path() != "agent/sessions/mock-1/chat" || s.ActivePage() != chat {
		t.Fatalf("forward did not restore retained chat")
	}
	if !strings.Contains(ansi.Strip(s.View().Content), "input (not submitted): x") {
		t.Fatal("chat draft was not retained")
	}
}
