package core

import (
	"strings"
	"testing"

	"charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestDialogToggle(t *testing.T) {
	s := newTestShell(t, "home")
	key := tea.KeyPressMsg{Code: '?', Mod: tea.ModCtrl}

	// open
	_, _ = s.Update(key)
	if s.OpenDialogID() != "help" {
		t.Fatalf("open: dialog = %q", s.OpenDialogID())
	}

	// same-key re-press closes (toggle gap fix)
	_, _ = s.Update(key)
	if s.OpenDialogID() != "" {
		t.Fatalf("toggle: dialog still open = %q", s.OpenDialogID())
	}

	// re-open, then esc closes
	_, _ = s.Update(key)
	_, _ = s.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	if s.OpenDialogID() != "" {
		t.Errorf("esc: dialog still open")
	}
}

// TestDialogToggleRealEncodings covers how terminals actually report ctrl+?:
// decoders vary between Code '?' with ctrl, and '/' with ShiftedCode '?' and
// ctrl+shift.
func TestDialogToggleRealEncodings(t *testing.T) {
	variants := []tea.KeyPressMsg{
		{Code: '?', Mod: tea.ModCtrl},
		{Code: '/', ShiftedCode: '?', Mod: tea.ModCtrl | tea.ModShift},
		{Code: '/', Text: "?", Mod: tea.ModCtrl | tea.ModShift},
	}
	for _, key := range variants {
		s := newTestShell(t, "home")
		_, _ = s.Update(key)
		if s.OpenDialogID() != "help" {
			t.Fatalf("open (%q): dialog = %q", key.String(), s.OpenDialogID())
		}
		_, _ = s.Update(key)
		if s.OpenDialogID() != "" {
			t.Fatalf("toggle (%q): dialog still open", key.String())
		}
	}
}

// TestBareQuestionMarkNotHelp: plain ? is typing, not help.
func TestBareQuestionMarkNotHelp(t *testing.T) {
	s := newTestShell(t, "home")
	_, _ = s.Update(tea.KeyPressMsg{Code: '/', Text: "?", ShiftedCode: '?', Mod: tea.ModShift})
	if s.OpenDialogID() != "" {
		t.Errorf("bare ? opened dialog %q", s.OpenDialogID())
	}
}

func TestDialogConsumeAll(t *testing.T) {
	s, page := newMouseShell(t)
	s.OpenDialog("help")

	// keys go to the dialog, not the page, while it is open
	_, _ = s.Update(tea.KeyPressMsg{Code: 'x'})

	// mouse outside the dialog layer is dropped while open
	hit := LayerHitMsg{ID: "chrome.header"}
	_, _ = s.Update(hit)
	if len(page.hits) != 0 {
		t.Fatalf("page received mouse while dialog open: %v", page.hits)
	}

	// esc closes the dialog and restores focus
	_, _ = s.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	if s.OpenDialogID() != "" {
		t.Fatal("dialog did not close on esc")
	}
	if s.Path() != "stub/x" {
		t.Errorf("path changed while dialog open: %q", s.Path())
	}

	// after closing, the same mouse event reaches the page
	_, _ = s.Update(hit)
	if len(page.hits) != 1 {
		t.Errorf("page did not receive mouse after dialog closed: %v", page.hits)
	}
}

func TestDialogFocusRestore(t *testing.T) {
	s, page := newMouseShell(t)
	before := Page(page)

	_, _ = s.Update(tea.KeyPressMsg{Code: '?', Mod: tea.ModCtrl})
	if s.OpenDialogID() != "help" {
		t.Fatal("dialog not open")
	}
	_, _ = s.Update(tea.KeyPressMsg{Code: tea.KeyEsc})

	if s.ActivePage() != before {
		t.Errorf("focus not restored: active = %#v", s.ActivePage())
	}
}

func TestHelpDialogOverlay(t *testing.T) {
	s := newTestShell(t, "home")
	_, _ = s.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	_, _ = s.Update(tea.KeyPressMsg{Code: '?', Mod: tea.ModCtrl})

	v := s.View()
	content := ansi.Strip(v.Content)
	if !strings.Contains(content, "Help") {
		t.Errorf("help overlay not in frame:\n%s", content)
	}
	if !strings.Contains(content, "home") {
		t.Errorf("module help section missing:\n%s", content)
	}
}

func TestDialogKeyRegistration(t *testing.T) {
	s := newTestShell(t, "home")
	var help *DialogSpec
	for i := range s.DialogSpecs() {
		if s.DialogSpecs()[i].ID == "help" {
			help = &s.DialogSpecs()[i]
		}
	}
	if help == nil {
		t.Fatal("help spec missing")
	}
	if help.Key != "ctrl+?" {
		t.Errorf("key = %q", help.Key)
	}
}
