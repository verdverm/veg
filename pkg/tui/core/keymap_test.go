package core

import (
	"testing"

	"charm.land/bubbletea/v2"
)

// editorPage reports a focused editor.
type editorPage struct {
	stubPage
	got []string
}

func (e *editorPage) HasFocusedEditor() bool { return true }
func (e *editorPage) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if k, ok := msg.(tea.KeyPressMsg); ok {
		e.got = append(e.got, k.String())
	}
	return e, nil
}

// keyFor constructs a KeyPressMsg from a key string like "ctrl+a",
// "enter", or "q".
func keyFor(s string) tea.KeyPressMsg {
	switch s {
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	case "backspace":
		return tea.KeyPressMsg{Code: tea.KeyBackspace}
	case "up":
		return tea.KeyPressMsg{Code: tea.KeyUp}
	case "esc":
		return tea.KeyPressMsg{Code: tea.KeyEsc}
	case "space":
		return tea.KeyPressMsg{Code: ' '}
	}
	if len(s) > 5 && s[:5] == "ctrl+" {
		return tea.KeyPressMsg{Code: rune(s[5]), Mod: tea.ModCtrl}
	}
	return tea.KeyPressMsg{Code: rune(s[0])}
}

func newEditorShell(t *testing.T) (*Shell, *editorPage) {
	t.Helper()
	page := &editorPage{stubPage: stubPage{route: "stub"}}
	s, err := NewShell(NewTheme(true), []Module{mockModule{}}, "stub/x")
	if err != nil {
		t.Fatal(err)
	}
	s.pages["stub/x"] = page
	s.active = page
	_, _ = s.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	return s, page
}

// TestEditorKeyConflicts is the table from the plan: textarea-owned keys
// must reach the page (not trigger global bindings) while an editor is
// focused. ctrl+d is the live global binding that would conflict.
func TestEditorKeyConflicts(t *testing.T) {
	textareaKeys := []string{
		"ctrl+a", "ctrl+e", "ctrl+k", "ctrl+p", "ctrl+t", "ctrl+m",
		"ctrl+d", "ctrl+b", "ctrl+f", "ctrl+h", "ctrl+n", "ctrl+u", "ctrl+w",
	}

	s, page := newEditorShell(t)

	for _, k := range textareaKeys {
		msg := keyFor(k)
		_, _ = s.Update(msg)
		if s.Path() != "stub/x" {
			t.Errorf("%s: shell intercepted the key (path=%q)", k, s.Path())
		}
	}
	// every key must have been delivered to the page
	if len(page.got) != len(textareaKeys) {
		t.Errorf("page got %d keys, want %d", len(page.got), len(textareaKeys))
	}
}

// TestCtrlDWithoutEditor: with no focused editor, ctrl+d is quit scope.
func TestCtrlDWithoutEditor(t *testing.T) {
	s := newTestShell(t, "stub")
	if got := s.keyScope(tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl}); got != scopeQuit {
		t.Errorf("ctrl+d scope = %v, want scopeQuit", got)
	}

	se, _ := newEditorShell(t)
	if got := se.keyScope(tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl}); got == scopeQuit {
		t.Errorf("ctrl+d quit with focused editor (must be gated)")
	}
}

// TestCtrlSpaceAlwaysAvailable: ctrl+space opens the palette even with a
// focused editor (and does not hit the textarea's ctrl bindings).
func TestCtrlSpaceAlwaysAvailable(t *testing.T) {
	s, _ := newEditorShell(t)
	_, _ = s.Update(tea.KeyPressMsg{Code: ' ', Mod: tea.ModCtrl})
	if s.OpenDialogID() != "palette" {
		t.Errorf("ctrl+space with editor: dialog = %q, want palette", s.OpenDialogID())
	}
}

// TestIsEditorKey table.
func TestIsEditorKey(t *testing.T) {
	owned := []string{"ctrl+a", "ctrl+k", "enter", "ctrl+m", "backspace", "up"}
	notOwned := []string{"ctrl+space", "ctrl+?", "esc", "q"}
	for _, k := range owned {
		msg := keyFor(k)
		if !IsEditorKey(msg) {
			t.Errorf("%q: IsEditorKey = false", k)
		}
	}
	for _, k := range notOwned {
		msg := keyFor(k)
		if IsEditorKey(msg) {
			t.Errorf("%q: IsEditorKey = true", k)
		}
	}
}
