package core

import (
	"testing"

	"charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/golden"
)

// TestHeadlessNavigationWorkflow drives a real program: navigate, then back.
func TestHeadlessNavigationWorkflow(t *testing.T) {
	m := mockModule{}
	s, err := NewShell(NewTheme(true), []Module{m}, "home")
	if err != nil {
		t.Fatal(err)
	}

	final, _ := runHeadless(t, s, defaultHeadless(), func(p *tea.Program) {
		p.Send(NavigateMsg{Path: "stub/mock-1"})
		p.Send(tea.KeyPressMsg{Code: tea.KeyLeft, Mod: tea.ModAlt})
		p.Send(tea.Quit())
	})

	// final model assertions: shell state after the real loop
	if final.Path() != "home" {
		t.Errorf("final path = %q", final.Path())
	}
}

// TestHeadlessDialogWorkflow opens the help dialog and closes it with esc.
func TestHeadlessDialogWorkflow(t *testing.T) {
	m := mockModule{}
	s, err := NewShell(NewTheme(true), []Module{m}, "home")
	if err != nil {
		t.Fatal(err)
	}

	ctrlQ := tea.KeyPressMsg{Code: '?', Mod: tea.ModCtrl}
	final, _ := runHeadless(t, s, defaultHeadless(), sendSequence(
		ctrlQ, // open help
	))
	if final.OpenDialogID() != "help" {
		t.Errorf("dialog = %q, want help", final.OpenDialogID())
	}

	final, _ = runHeadless(t, s, defaultHeadless(), sendSequence(
		ctrlQ,                             // open
		tea.KeyPressMsg{Code: tea.KeyEsc}, // close
	))
	if final.OpenDialogID() != "" {
		t.Errorf("dialog still open after esc")
	}
}

// TestHeadlessPaletteNavigate: ctrl+space, filter, enter -> navigated.
func TestHeadlessPaletteNavigate(t *testing.T) {
	m := mockModule{}
	s, err := NewShell(NewTheme(true), []Module{m}, "home")
	if err != nil {
		t.Fatal(err)
	}

	final, _ := runHeadless(t, s, defaultHeadless(), sendSequence(
		tea.KeyPressMsg{Code: ' ', Mod: tea.ModCtrl}, // palette
		tea.KeyPressMsg{Code: 's'},
		tea.KeyPressMsg{Code: 't'},
		tea.KeyPressMsg{Code: tea.KeyEnter},
	))

	if final.OpenDialogID() != "" {
		t.Errorf("palette still open: %q", final.OpenDialogID())
	}
	if final.Path() != "stub/mock-1" {
		t.Errorf("path = %q, want stub/mock-1", final.Path())
	}
}

// TestHeadlessGoldenHome is a content golden for the home frame at 80x24.
func TestHeadlessGoldenHome(t *testing.T) {
	m := mockModule{}
	s, err := NewShell(NewTheme(true), []Module{m}, "home")
	if err != nil {
		t.Fatal(err)
	}

	final, _ := runHeadless(t, s, defaultHeadless(), sendSequence())
	// Note: byte-level terminal output is renderer-version-sensitive; this
	// golden pins the final rendered frame content via the model instead.
	requireGolden(t, final.View().Content)
}

// TestHeadlessGoldenHelp pins the help overlay frame.
func TestHeadlessGoldenHelp(t *testing.T) {
	m := mockModule{}
	s, err := NewShell(NewTheme(true), []Module{m}, "home")
	if err != nil {
		t.Fatal(err)
	}

	ctrlQ := tea.KeyPressMsg{Code: '?', Mod: tea.ModCtrl}
	final, _ := runHeadless(t, s, defaultHeadless(), sendSequence(ctrlQ))
	requireGolden(t, final.View().Content)
}

// requireGolden compares stripped, normalized content against testdata.
func requireGolden(t *testing.T, content string) {
	t.Helper()
	golden.RequireEqual(t, []byte(stripView(content)))
}
