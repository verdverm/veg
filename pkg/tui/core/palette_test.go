package core

import (
	"strings"
	"testing"

	"charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestPaletteFilterAndNavigate(t *testing.T) {
	s := newTestShell(t, "home")

	// open the palette
	_, _ = s.Update(tea.KeyPressMsg{Code: ' ', Mod: tea.ModCtrl})
	if s.OpenDialogID() != "palette" {
		t.Fatalf("palette not open: %q", s.OpenDialogID())
	}

	// type a filter that matches "stub" but not "home"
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

	// enter accepts -> pendingNavigate set
	_, _ = s.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if s.pendingNavigate == nil {
		t.Fatal("enter did not select an item")
	}

	// esc closes the dialog and executes the navigation
	_, _ = s.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	if s.OpenDialogID() != "" {
		t.Fatal("palette did not close")
	}
	if s.Path() != "stub/mock-1" {
		t.Errorf("navigate after accept: path = %q", s.Path())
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
	v := pal.View()
	if !strings.Contains(ansi.Strip(v.Content), "no matches") {
		t.Error("no-matches hint missing")
	}
}

func TestPaletteNavigation(t *testing.T) {
	s := newTestShell(t, "home")
	_, _ = s.Update(tea.KeyPressMsg{Code: ' ', Mod: tea.ModCtrl})
	pal := s.openDialog.(*PaletteDialog)

	// down arrow moves selection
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
	if !fuzzyMatch("Home Navigation (home)", "hom") {
		t.Error("subsequence match failed")
	}
	if !fuzzyMatch("Stub Mock-1 (stub/mock-1)", "smk") {
		t.Error("interleaved match failed")
	}
	if fuzzyMatch("home", "hx") {
		t.Error("non-matching query accepted")
	}
}
