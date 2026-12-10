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

// TestClickToAlertShowsUp drives the full chain the way the program loop
// does: double click over a user message -> clipboard write cmd -> copiedMsg
// -> root Update -> alert activation cmd -> root Update -> alert active and
// painted in the rendered view.
func TestClickToAlertShowsUp(t *testing.T) {
	root, cm := renderChatFixture(t)
	root.chat = cm
	root.curr = cm
	root.alerts = bubbleup.NewAlertModel(50, true, 4*time.Second).WithPosition(bubbleup.BottomRightPosition)

	click := tea.MouseClickMsg(tea.Mouse{Button: tea.MouseLeft, X: 5, Y: 1})
	cm.HandleMouse(chatLayerMessages, click, 5, 1)
	cmd := cm.HandleMouse(chatLayerMessages, click, 5, 1)
	if cmd == nil {
		t.Fatal("double click produced no copy cmd")
	}
	msg := cmd()
	if _, ok := msg.(copiedMsg); !ok {
		t.Fatalf("copy cmd returned %#v, want copiedMsg", msg)
	}

	// copiedMsg routes through root Update exactly as bubbletea delivers it,
	// then the alert cmd's message must land back in root Update: before the
	// forwarding fix it fell through to the view and the alert never showed.
	next, cmd := root.Update(msg)
	root = next.(*Model)
	if cmd == nil {
		t.Fatal("copiedMsg produced no alert cmd")
	}
	alertMsg := cmd()

	next, _ = root.Update(alertMsg)
	root = next.(*Model)
	if !root.alerts.HasActiveAlert() {
		t.Fatal("alert did not activate after the click chain")
	}

	out := ansi.Strip(root.View().Content)
	if !strings.Contains(out, "Copied!") {
		t.Fatalf("rendered view missing the alert after the click:\n%s", out)
	}
}

// TestCopiedMsgTriggersAlert checks that a clipboard write activates a
// bubbleup info alert (the dedicated copy feedback, no status line) which
// renders its overlay in the bottom right. Expiration timing is bubbleup's
// contract (covered by the library's tick lifecycle tests); veg only needs
// the alert to activate and paint.
func TestCopiedMsgTriggersAlert(t *testing.T) {
	m := &Model{}
	m.alerts = bubbleup.NewAlertModel(50, true, 4*time.Second).WithPosition(bubbleup.BottomRightPosition)

	next, cmd := m.Update(copiedMsg{})
	root := next.(*Model)
	// The alert is the dedicated copy feedback: no status line message.
	if root.msg != "" {
		t.Fatalf("copiedMsg set the status line to %q, want it untouched", root.msg)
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
	// the bottom rows with its nerd font glyph.
	content := strings.Repeat("body line\n", 10)
	out := ansi.Strip(model.Render(content))
	if !strings.Contains(out, "Copied!") {
		t.Fatalf("rendered overlay missing the alert text:\n%s", out)
	}
	lines := strings.Split(out, "\n")
	// Bottom placement: the alert rides the last few rows of the content.
	found := false
	for i := len(lines) - 5; i < len(lines); i++ {
		if i >= 0 && strings.Contains(lines[i], "Copied!") {
			found = true
			if !strings.Contains(lines[i], bubbleup.InfoNerdSymbol) {
				t.Fatalf("alert text missing its nerd font glyph:\n%s", lines[i])
			}
			break
		}
	}
	if !found {
		t.Fatalf("alert not placed near the bottom of the view:\n%s", out)
	}
}
