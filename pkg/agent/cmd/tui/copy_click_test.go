package tui

import (
	"os"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	bubbleup "go.dalton.dog/bubbleup/v2"
	"google.golang.org/genai"
)

// renderChatFixture builds a root model whose viewport content and components
// match, mirroring updateMessagesFromEvents, for click hit-testing.
func renderChatFixture(t *testing.T) (*Model, *chatModel) {
	t.Helper()
	events := testEvents{
		{Author: "user", LLMResponse: toolContent("user", &genai.Part{Text: "copy me"})},
		{Author: "agent", LLMResponse: toolContent("agent", &genai.Part{Text: "a reply"})},
	}
	root := testRenderModel(events, toolVerbosityPreview, thoughtVerbosityLine)
	cm := initialChatModel(root)
	cm.updateMessagesFromEvents()
	// textarea autofocus: a click over history must be able to blur it
	if cm.textarea.Focused() {
		cm.textarea.Blur()
	}
	return root, cm
}

// TestUserPromptTextAtLocatesUserMessageBox checks that a row inside a
// rendered user prompt box resolves to the message's original text, and rows
// outside it (agent output, separators) resolve to nothing.
func TestUserPromptTextAtLocatesUserMessageBox(t *testing.T) {
	root, cm := renderChatFixture(t)

	var user *component
	for _, c := range root.components {
		if c.kind == componentUser {
			user = c
		}
	}
	if user == nil || user.original != "copy me" {
		t.Fatalf("fixture captured user component with original %q", user.original)
	}

	got := cm.userPromptTextAt(1)
	if got != "copy me" {
		t.Fatalf("userPromptTextAt() inside the user box = %q, want %q", got, "copy me")
	}
	// Agent output rows are not user messages: no copy target there.
	if got := cm.userPromptTextAt(len(user.lines) + 2); got != "" {
		t.Fatalf("userPromptTextAt() in agent output = %q, want empty", got)
	}
}

// TestDoubleClickCopiesUserMessage drives the real mouse handler: a single
// click only starts a selection, while a second click within the window at
// nearly the same position returns a copy command for the user's text.
func TestDoubleClickCopiesUserMessage(t *testing.T) {
	_, cm := renderChatFixture(t)

	click := func(x, y int) tea.MouseClickMsg {
		return tea.MouseClickMsg(tea.Mouse{Button: tea.MouseLeft, X: x, Y: y})
	}

	if cmd := cm.HandleMouse(chatLayerMessages, click(5, 1), 5, 1); cmd != nil {
		t.Fatalf("single click produced a copy cmd (%v), want none", cmd)
	}
	if !cm.sel.set {
		t.Fatal("single click did not anchor a selection")
	}

	// A late second click is not a double click.
	cm.lastClick = time.Now().Add(-time.Second)
	if cmd := cm.HandleMouse(chatLayerMessages, click(5, 1), 5, 1); cmd != nil {
		t.Fatalf("late second click produced a copy cmd (%v), want none", cmd)
	}

	// Within the window, at the same place: copy. The installed xclip stub
	// round-trips through /tmp/veg-clipboard-test, so verify content.
	cmd := cm.HandleMouse(chatLayerMessages, click(5, 1), 5, 1)
	if cmd == nil {
		t.Fatal("double click over the user message produced no cmd")
	}
	msg := cmd()
	switch v := msg.(type) {
	case errMsg:
		t.Fatalf("double click copy failed: %v", v)
	case copiedMsg:
		// read back what was written and verify content
		out, err := os.ReadFile("/tmp/veg-clipboard-test")
		if err != nil {
			t.Fatalf("could not read clipboard stub file: %v", err)
		}
		if string(out) != "copy me" {
			t.Fatalf("clipboard contents = %q, want %q", string(out), "copy me")
		}
	default:
		t.Fatalf("unexpected copy result: %#v", msg)
	}
}

// TestCopiedMsgTriggersAlert checks that a clipboard write surfaces both the
// status message and a bubbleup info alert, which then goes active and
// renders its overlay in the top right. Expiration timing is bubbleup's
// contract (covered by the library's tick lifecycle tests); veg only needs
// the alert to activate and paint.
func TestCopiedMsgTriggersAlert(t *testing.T) {
	m := &Model{}
	m.alerts = bubbleup.NewAlertModel(50, true, 4*time.Second).WithPosition(bubbleup.TopRightPosition)

	next, cmd := m.Update(copiedMsg{})
	root := next.(*Model)
	if root.msg != "copied to clipboard" {
		t.Fatalf("copiedMsg left msg = %q, want the status line", root.msg)
	}
	if cmd == nil {
		t.Fatal("copiedMsg returned no alert cmd")
	}

	up, _ := root.alerts.Update(cmd())
	model := up.(bubbleup.AlertModel)
	if !model.HasActiveAlert() {
		t.Fatal("alert cmd did not activate an alert")
	}

	// Placement: render over content and check that the alert text appears on
	// the top rows with its nerd font glyph.
	content := strings.Repeat("body line\n", 10)
	out := ansi.Strip(model.Render(content))
	if !strings.Contains(out, "Copied!") {
		t.Fatalf("rendered overlay missing the alert text:\n%s", out)
	}
	lines := strings.Split(out, "\n")
	// The alert box is 3 lines (border, text, border); check the first few rows.
	found := false
	for i := 0; i < len(lines) && i < 5; i++ {
		if strings.Contains(lines[i], "Copied!") {
			found = true
			if !strings.Contains(lines[i], bubbleup.InfoNerdSymbol) {
				t.Fatalf("alert text missing its nerd font glyph:\n%s", lines[i])
			}
			break
		}
	}
	if !found {
		t.Fatalf("alert not placed near the top of the view:\n%s", out)
	}
}
