package chat

// Two contracts for the chat draft, both of which were broken:
//
//  1. The cursor. Both bubbles editors default to a virtual cursor, and
//     Cursor() returns nil in that mode — the caret is drawn into the content,
//     not positioned as a hardware cursor. That is deliberate, so it has to be
//     asserted: an accidental SetVirtualCursor(false) would produce a hardware
//     cursor at an offset that ignores renderInput's border and padding.
//
//  2. Editor ownership of keys. "i" was matched as a page key before the
//     textarea, so typing the letter i left the draft: it lost that character
//     and everything typed after it.

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/verdverm/veg/pkg/tui/core"
	"github.com/verdverm/veg/pkg/tui/internal/goldentest"
	"github.com/verdverm/veg/pkg/tui/modules/agent/session"
)

func chatAt(tb testing.TB) *chatPage {
	tb.Helper()
	store := session.NewMockStore()
	p := New(core.PageCtx{Theme: core.DefaultTheme()}, store, "7f3a1c92-4b8e-4d61-9a0c-2e5f8b1d3a41").(*chatPage)
	p.SetSize(80, 24)

	snap, err := store.GetSession("7f3a1c92-4b8e-4d61-9a0c-2e5f8b1d3a41")
	if err != nil {
		tb.Fatal(err)
	}
	p.Update(chatLoadedMsg{sid: "7f3a1c92-4b8e-4d61-9a0c-2e5f8b1d3a41", snapshot: snap})
	return p
}

// typeIntoFocused types a string the way the terminal delivers it. Key.Text is
// what the editors insert, so a test that set only Code typed nothing.
func typeIntoFocused(tb testing.TB, p *chatPage, s string) {
	tb.Helper()
	for _, r := range s {
		p.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
}

// The regression: every character the user typed has to survive, and no key may
// navigate while the draft owns the keyboard.
func TestFocusedDraftKeepsEveryCharacter(t *testing.T) {
	for _, want := range []string{
		"hi there",
		"fix the i key leak",
		"escape a model then e",
	} {
		p := chatAt(t)
		p.textarea.Focus()

		typeIntoFocused(t, p, want)

		if got := p.draft; got != want {
			t.Errorf("draft = %q, want %q — an intercepted key swallowed a character", got, want)
		}
		if !p.textarea.Focused() {
			t.Errorf("typing %q left the editor blurred", want)
		}
	}
}

// esc is not a character the editor consumes, so it stays the way back even
// with a draft in progress.
func TestEscStillLeavesAFocusedDraft(t *testing.T) {
	p := chatAt(t)
	p.textarea.Focus()
	typeIntoFocused(t, p, "draft in progress")

	_, cmd := p.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	if cmd == nil {
		t.Fatal("esc did nothing with a draft focused, want navigation to sessions")
	}
	if _, ok := cmd().(core.NavigateMsg); !ok {
		t.Errorf("esc produced %T, want core.NavigateMsg", cmd())
	}
}

// alt+enter is the submit key and is deliberately not an editor newline. The
// draft is captured into the page's own notice; nothing leaves the page.
func TestAltEnterCapturesTheFocusedDraft(t *testing.T) {
	p := chatAt(t)
	p.textarea.Focus()
	typeIntoFocused(t, p, "ship it")

	_, cmd := p.Update(tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModAlt})
	if cmd != nil {
		t.Errorf("alt+enter returned a command; the notice is page state")
	}
	if !strings.Contains(p.notice, "ship it") {
		t.Errorf("notice = %q, want the draft echoed", p.notice)
	}
}

// With no draft focused, page letter keys are live again: the chat page claims
// only esc and alt+enter, and the pickers a, m, e open through the module.
func TestPageKeysRecoverWithNoDraft(t *testing.T) {
	p := chatAt(t)

	_, cmd := p.Update(tea.KeyPressMsg{Code: 'a', Text: "a"})
	if cmd != nil {
		t.Errorf("a produced %v; the module dialog keys are not page bindings", cmd)
	}
}

func TestChatVirtualCursorIsTheContract(t *testing.T) {
	p := chatAt(t)

	t.Run("blurred page reports no cursor", func(t *testing.T) {
		if p.textarea.Focused() {
			t.Fatal("the textarea focused itself, which would claim the keyboard on open")
		}
		if id, c := p.Cursor(); id != "" || c != nil {
			t.Errorf("blurred page declared a cursor on layer %q at %+v", id, c)
		}
	})

	t.Run("focused page reports the input layer, still virtual", func(t *testing.T) {
		p.textarea.Focus()
		defer p.textarea.Blur()

		id, c := p.Cursor()
		if c != nil {
			t.Errorf("a hardware cursor was declared (%+v on layer %q); "+
				"that offset ignores renderInput's border and padding and would sit wrong", c, id)
		}
		if id != layerChatInput {
			t.Errorf("layer id = %q, want %q", id, layerChatInput)
		}
	})

	t.Run("the caret lives in the content", func(t *testing.T) {
		p.textarea.Focus()
		defer p.textarea.Blur()
		typeIntoFocused(t, p, "hi")

		raw := p.Layers()[1].GetContent()
		view := goldentest.Normalize(raw)
		if !strings.Contains(view, "hi") {
			t.Fatalf("draft text is absent from the input layer:\n%s", view)
		}
		// No hardware cursor means the caret has to be drawn, which means the
		// layer is styled. Raw differing from normalized is that proof.
		if raw == view {
			t.Error("the input layer carries no styling, so no virtual caret is drawn")
		}
	})

	t.Run("suspending focus removes the declaration", func(t *testing.T) {
		p.textarea.Focus()
		restore := p.SuspendFocus()
		defer restore()

		if p.HasFocusedEditor() {
			t.Fatal("SuspendFocus left the editor focused")
		}
		if id, c := p.Cursor(); id != "" || c != nil {
			t.Errorf("a suspended page still declares a cursor: %q %+v", id, c)
		}

		restore()
		if !p.HasFocusedEditor() {
			t.Fatal("restore did not return focus")
		}
	})
}
