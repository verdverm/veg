package core

import (
	"strings"
	"testing"

	"charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestPaletteFilterAndNavigate(t *testing.T) {
	s := newTestShell(t, "home")
	_, _ = s.Update(tea.KeyPressMsg{Code: ' ', Mod: tea.ModCtrl})
	if s.OpenDialogID() != "palette" {
		t.Fatalf("palette not open: %q", s.OpenDialogID())
	}

	for _, r := range "stub/m" {
		_, _ = s.Update(tea.KeyPressMsg{Code: r})
	}
	pal := s.openDialog.(*PaletteDialog)
	if len(pal.matches) == 0 {
		t.Fatal("no matches for 'stub'")
	}
	for _, idx := range pal.matches {
		if !strings.Contains(strings.ToLower(pal.items[idx].Text()), "stub") {
			t.Errorf("match does not contain filter: %q", pal.items[idx].Text())
		}
	}

	_, cmd := s.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("enter did not produce a navigation command")
	}
	if _, ok := cmd().(NavigateMsg); !ok {
		t.Fatalf("command returned %T, want NavigateMsg", cmd())
	}
	_, _ = s.Update(NavigateMsg{Path: "stub/mock-1"})
	if s.OpenDialogID() != "" || s.Path() != "stub/mock-1" {
		t.Errorf("dialog/path = %q/%q", s.OpenDialogID(), s.Path())
	}
}

func TestPaletteToggle(t *testing.T) {
	s := newTestShell(t, "home")
	key := tea.KeyPressMsg{Code: ' ', Mod: tea.ModCtrl}
	_, _ = s.Update(key)
	_, _ = s.Update(key)
	if s.OpenDialogID() != "" {
		t.Errorf("ctrl+space did not close palette")
	}
}

func TestPaletteNoMatches(t *testing.T) {
	s := newTestShell(t, "home")
	_, _ = s.Update(tea.KeyPressMsg{Code: ' ', Mod: tea.ModCtrl})
	for _, r := range "zzzz" {
		_, _ = s.Update(tea.KeyPressMsg{Code: r})
	}
	pal := s.openDialog.(*PaletteDialog)
	if len(pal.matches) != 0 {
		t.Fatalf("matches = %d, want 0", len(pal.matches))
	}
	if !strings.Contains(ansi.Strip(pal.View().Content), "no matches") {
		t.Error("no-matches hint missing")
	}
}

func TestPaletteNavigation(t *testing.T) {
	s := newTestShell(t, "home")
	_, _ = s.Update(tea.KeyPressMsg{Code: ' ', Mod: tea.ModCtrl})
	pal := s.openDialog.(*PaletteDialog)
	before := pal.sel
	_, _ = s.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	if pal.sel != before+1 {
		t.Errorf("sel = %d, want %d", pal.sel, before+1)
	}
	_, _ = s.Update(tea.KeyPressMsg{Code: tea.KeyUp})
	if pal.sel != before {
		t.Errorf("sel = %d, want %d", pal.sel, before)
	}
}

func TestFuzzyMatch(t *testing.T) {
	for _, test := range []struct {
		target, query string
		want          bool
	}{
		{"Home Navigation (home)", "hom", true},
		{"Stub Mock-1 (stub/mock-1)", "smk", true},
		{"home", "hx", false},
		{"héllo", "é", true},
		{"héllo", "hé", true},
		{"héllo", "éh", false},
		{"", "x", false},
		{"", "", true},
	} {
		if got := fuzzyMatch(test.target, test.query); got != test.want {
			t.Errorf("fuzzyMatch(%q, %q) = %v, want %v", test.target, test.query, got, test.want)
		}
	}
}
