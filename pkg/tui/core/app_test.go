package core

import (
	"strings"
	"testing"

	"charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func newTestShell(t *testing.T, initial string) *Shell {
	t.Helper()
	m := mockModule{}
	s, err := NewShell(NewTheme(true), []Module{m}, initial)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// mockModule is a test double implementing Module.
type mockModule struct{}

func (mockModule) Name() string { return "mock" }
func (mockModule) Routes(r *Router) error {
	if err := r.Register("home", func(_ map[string]string) Page { return &stubPage{route: "home"} }); err != nil {
		return err
	}
	return r.Register("stub/:id", func(p map[string]string) Page { return &stubPage{route: "stub", params: p} })
}
func (mockModule) HelpSections() []HelpSection { return nil }
func (mockModule) StatusItems() []StatusItem {
	return []StatusItem{{Text: "mock-status"}}
}

func TestShellNavigation(t *testing.T) {
	s := newTestShell(t, "home")
	if s.Path() != "home" || s.ActivePage().Route() != "home" {
		t.Fatalf("initial: path=%q route=%q", s.Path(), s.ActivePage().Route())
	}

	_, _ = s.Update(NavigateMsg{Path: "stub/mock-9"})
	if s.Path() != "stub/mock-9" || s.ActivePage().Route() != "stub" {
		t.Errorf("navigate: path=%q route=%q", s.Path(), s.ActivePage().Route())
	}
}

func TestShellViewLayout(t *testing.T) {
	s := newTestShell(t, "home")
	_, _ = s.Update(tea.WindowSizeMsg{Width: 80, Height: 24})

	v := s.View()
	content := ansi.Strip(v.Content)
	lines := strings.Split(content, "\n")

	if len(lines) < 24 {
		t.Fatalf("frame shorter than 24 lines: %d", len(lines))
	}
	if !strings.Contains(lines[0], "veg") {
		t.Errorf("header missing at line 0: %q", lines[0])
	}
	// The status bar renders inside a padded/styled bar; the compositor may
	// trim trailing whitespace, so search the last line rather than assuming.
	last := lines[len(lines)-1]
	if !strings.Contains(content, "mock-status") {
		t.Errorf("status missing from frame:\n%q", content)
	} else if !strings.Contains(last, "q") {
		t.Errorf("key hints missing from last line: %q", last)
	}
}

func TestShellKeyScope(t *testing.T) {
	s := newTestShell(t, "home")

	// esc on home stays
	_, _ = s.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	if s.Path() != "home" {
		t.Errorf("esc on home moved: %q", s.Path())
	}

	// esc off home goes back
	_, _ = s.Update(NavigateMsg{Path: "stub/1"})
	_, _ = s.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	if s.Path() != "home" {
		t.Errorf("esc off home did not go back: %q", s.Path())
	}
}

func TestShellRetainsPagesAndForwardsCommands(t *testing.T) {
	s := newTestShell(t, "stub/1")
	first := s.ActivePage()
	_, cmd := s.Update(tea.KeyPressMsg{Code: 'x'})
	if cmd == nil {
		t.Fatal("page command was not forwarded")
	}
	_, _ = s.Update(NavigateMsg{Path: "home"})
	_, _ = s.Update(NavigateMsg{Path: "stub/1"})
	if s.ActivePage() != first {
		t.Fatal("page instance was not retained")
	}
}

func TestThemeIsValue(t *testing.T) {
	a := NewTheme(true)
	b := NewTheme(false)
	if a.Dark == b.Dark {
		t.Error("distinct themes report the same mode")
	}
}
