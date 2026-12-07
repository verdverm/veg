package core

import (
	"strings"
	"testing"

	"charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// TestRouterHistory covers back/forward including branch-overwrite semantics.
func TestRouterHistory(t *testing.T) {
	s := newTestShell(t, "home")

	_, _ = s.Update(NavigateMsg{Path: "stub/1"})
	_, _ = s.Update(NavigateMsg{Path: "stub/2"})
	if s.Path() != "stub/2" {
		t.Fatalf("path = %q", s.Path())
	}

	if !s.Back() || s.Path() != "stub/1" {
		t.Errorf("back: path = %q", s.Path())
	}
	if !s.Back() || s.Path() != "home" {
		t.Errorf("back to home: path = %q", s.Path())
	}
	// back at the end is a no-op
	if s.Back() {
		t.Error("back past the start succeeded")
	}

	if !s.Forward() || s.Path() != "stub/1" {
		t.Errorf("forward: path = %q", s.Path())
	}

	// forward again, then navigate: future is discarded
	if !s.Forward() || s.Path() != "stub/2" {
		t.Errorf("forward to stub/2: path = %q", s.Path())
	}
	_, _ = s.Update(NavigateMsg{Path: "stub/3"})
	if s.Forward() {
		t.Error("forward after branching should fail")
	}
	if s.Path() != "stub/3" {
		t.Errorf("branch: path = %q", s.Path())
	}
}

// TestAltHistoryKeys exercises alt+left / alt+right through the shell.
func TestAltHistoryKeys(t *testing.T) {
	s := newTestShell(t, "home")
	_, _ = s.Update(NavigateMsg{Path: "stub/1"})

	_, _ = s.Update(tea.KeyPressMsg{Code: tea.KeyLeft, Mod: tea.ModAlt})
	if s.Path() != "home" {
		t.Errorf("alt+left: path = %q", s.Path())
	}
	_, _ = s.Update(tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModAlt})
	if s.Path() != "stub/1" {
		t.Errorf("alt+right: path = %q", s.Path())
	}
}

// TestStatusItemsFold verifies module status contributions render in the bar.
func TestStatusItemsFold(t *testing.T) {
	s := newTestShell(t, "home")
	_, _ = s.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	v := s.View()
	content := ansi.Strip(v.Content)
	if !strings.Contains(content, "mock-status") {
		t.Error("module status item missing from status bar")
	}
	if strings.Count(content, "mock-status") != 1 {
		t.Errorf("status item rendered more than once")
	}
}

// TestEscUsesHistory: esc now walks history back instead of hardcoding home.
func TestEscUsesHistory(t *testing.T) {
	s := newTestShell(t, "home")
	_, _ = s.Update(NavigateMsg{Path: "stub/1"})
	_, _ = s.Update(NavigateMsg{Path: "stub/2"})

	_, _ = s.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	if s.Path() != "stub/1" {
		t.Errorf("esc: path = %q, want stub/1 (previous history entry)", s.Path())
	}
}
