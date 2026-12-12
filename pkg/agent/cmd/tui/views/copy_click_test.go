package views

import (
	"github.com/verdverm/veg/pkg/agent/cmd/tui/components/alerts"
	"github.com/verdverm/veg/pkg/agent/cmd/tui/utils"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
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

// stubClipboard captures copied text without an OS clipboard.
func stubClipboard(t *testing.T) *string {
	t.Helper()
	var got string
	prev := utils.WriteClipboard
	utils.WriteClipboard = func(text string) error { got = text; return nil }
	t.Cleanup(func() { utils.WriteClipboard = prev })
	return &got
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
	copied := stubClipboard(t)

	click := func(x, y int) tea.MouseClickMsg {
		return tea.MouseClickMsg(tea.Mouse{Button: tea.MouseLeft, X: x, Y: y})
	}

	if cmd := cm.HandleMouse(chatLayerMessages, click(5, 1), 5, 1); cmd != nil {
		t.Fatalf("single click produced a copy cmd (%v), want none", cmd)
	}
	if !cm.sel.Set {
		t.Fatal("single click did not anchor a selection")
	}

	// A late second click is not a double click.
	cm.lastClick = time.Now().Add(-time.Second)
	if cmd := cm.HandleMouse(chatLayerMessages, click(5, 1), 5, 1); cmd != nil {
		t.Fatalf("late second click produced a copy cmd (%v), want none", cmd)
	}

	// Within the window, at the same place: copy. The stubbed clipboard
	// records the text, so verify content.
	cmd := cm.HandleMouse(chatLayerMessages, click(5, 1), 5, 1)
	if cmd == nil {
		t.Fatal("double click over the user message produced no cmd")
	}
	msg := cmd()
	switch v := msg.(type) {
	case ErrMsg:
		t.Fatalf("double click copy failed: %v", v)
	case utils.CopiedMsg:
		if *copied != "copy me" {
			t.Fatalf("clipboard contents = %q, want %q", *copied, "copy me")
		}
	default:
		t.Fatalf("unexpected copy result: %#v", msg)
	}
}

// TestClickToAlertShowsUp drives the full chain the way the program loop
// does: double click over a user message -> clipboard write cmd -> utils.CopiedMsg
// -> root Update -> alert armed and painted in the rendered view.
func TestClickToAlertShowsUp(t *testing.T) {
	root, cm := renderChatFixture(t)
	root.chat = cm
	root.curr = cm
	root.alerts = alerts.NewAlerts(50)
	stubClipboard(t)

	click := tea.MouseClickMsg(tea.Mouse{Button: tea.MouseLeft, X: 5, Y: 1})
	cm.HandleMouse(chatLayerMessages, click, 5, 1)
	cmd := cm.HandleMouse(chatLayerMessages, click, 5, 1)
	if cmd == nil {
		t.Fatal("double click produced no copy cmd")
	}
	msg := cmd()
	if _, ok := msg.(utils.CopiedMsg); !ok {
		t.Fatalf("copy cmd returned %#v, want utils.CopiedMsg", msg)
	}

	// utils.CopiedMsg routes through root Update exactly as bubbletea delivers it;
	// the alert is armed by a plain method call, no cmd round trip needed.
	next, _ := root.Update(msg)
	root = next.(*Model)
	if !root.alerts.Active() {
		t.Fatal("alert did not activate after the click chain")
	}

	out := ansi.Strip(root.View().Content)
	if !strings.Contains(out, "Copied!") {
		t.Fatalf("rendered view missing the alert after the click:\n%s", out)
	}
}

// TestCopiedMsgTriggersAlert checks that a clipboard write arms an info alert
// (the dedicated copy feedback, no status line) which renders its overlay in
// the bottom right and expires on its own after its duration.
func TestCopiedMsgTriggersAlert(t *testing.T) {
	m := &Model{}
	m.alerts = alerts.NewAlerts(50)

	next, _ := m.Update(utils.CopiedMsg{})
	root := next.(*Model)
	// The alert is the dedicated copy feedback: no status line message.
	if root.msg != "" {
		t.Fatalf("utils.CopiedMsg set the status line to %q, want it untouched", root.msg)
	}

	if !root.alerts.Active() {
		t.Fatal("utils.CopiedMsg did not arm an alert")
	}

	// Placement: render over content and check that the alert text appears on
	// the bottom rows.
	content := strings.Repeat("body line\n", 10)
	out := ansi.Strip(root.alerts.Render(content))
	if !strings.Contains(out, "Copied!") {
		t.Fatalf("rendered overlay missing the alert text:\n%s", out)
	}
	lines := strings.Split(out, "\n")
	// Bottom placement: the alert rides the last few rows of the content.
	found := false
	for i := len(lines) - 5; i < len(lines); i++ {
		if i >= 0 && strings.Contains(lines[i], "Copied!") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("alert not placed near the bottom of the view:\n%s", out)
	}

	// Expiry: once past its duration the alert clears itself without any
	// external stimulus.
	root.alerts.Expire()
	if root.alerts.Active() {
		t.Fatal("expired alert still reports active")
	}
	if out := root.alerts.Render(content); out != content {
		t.Fatal("expired alert still overlays content")
	}
}
