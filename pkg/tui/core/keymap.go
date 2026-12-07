package core

import "charm.land/bubbletea/v2"

// EditorKeys is the set of keys a focused text editor (bubbles textarea v2)
// consumes by default. Global bindings on these keys are gated to
// "no focused editor" so global keys cannot blindside the editor.
var EditorKeys = []string{
	"ctrl+a", "ctrl+b", "ctrl+d", "ctrl+e", "ctrl+f", "ctrl+h", "ctrl+k",
	"ctrl+m", "ctrl+n", "ctrl+p", "ctrl+t", "ctrl+u", "ctrl+v", "ctrl+w",
	"home", "end", "pgup", "pgdown", "up", "down", "left", "right",
	"enter", "backspace", "delete",
	"alt+a", "alt+b", "alt+c", "alt+d", "alt+f", "alt+l", "alt+u",
	"alt+backspace", "alt+delete", "alt+left", "alt+right",
}

// IsEditorKey reports whether a key press belongs to the editor's default
// keymap.
func IsEditorKey(msg tea.KeyPressMsg) bool {
	s := msg.String()
	for _, k := range EditorKeys {
		if k == s {
			return true
		}
	}
	return false
}

// focusedEditor is the optional capability a page implements when it hosts
// a focused text editor. While a page reports a focused editor, editor-owned
// keys are delivered to the page first and global editor-conflicting
// bindings are suppressed.
type focusedEditor interface {
	HasFocusedEditor() bool
}

// hasFocusedEditor checks the active page for the focusedEditor capability.
func (s *Shell) hasFocusedEditor() bool {
	if fe, ok := s.active.(focusedEditor); ok {
		return fe.HasFocusedEditor()
	}
	return false
}
