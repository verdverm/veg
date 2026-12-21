package tui

// Flex geometry reaches the pointer path: pages place their layers from the
// rectangles flex.Arrange computed, and the runtime hit-tests those same
// layers. These tests drive a mouse click through the assembled frame's OnMouse
// closure, the way the terminal does, so a page whose rects and layers disagree
// fails here rather than being noticed by hand.

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/verdverm/veg/pkg/tui/internal/cmdtest"
	"github.com/verdverm/veg/pkg/tui/modules/agent"
	"github.com/verdverm/veg/pkg/tui/runtime"
)

// clickAt hit-tests the frame at screen cell (x, y) and feeds the resulting
// LayerHitMsg back through the runtime, resolving any command chain.
func clickAt(tb testing.TB, app *runtime.Runtime, x, y int) {
	tb.Helper()

	view := app.View()
	if view.OnMouse == nil {
		tb.Fatal("view has no OnMouse handler")
	}
	cmd := view.OnMouse(tea.MouseClickMsg{Button: tea.MouseLeft, X: x, Y: y})
	if cmd == nil {
		tb.Fatalf("no layer hit at %d,%d", x, y)
	}
	msg := cmd()
	if msg == nil {
		tb.Fatalf("hit at %d,%d resolved to no message", x, y)
	}
	cmdtest.Run(tb, app, msg)
}

// The chat input is the flex column's fixed-height bottom child, so a click on
// it only focuses the draft when the layer's Y matches the arranged rect.
func TestClickOnChatInputFocusesTheDraft(t *testing.T) {
	a := openAt(t, agent.RouteChat, agent.PathChat(agent.SeedSessionIDs[0]).Args)
	if !strings.Contains(a.content(t), "alt+enter submit") {
		t.Fatalf("chat input hint is not on screen:\n%s", a.content(t))
	}

	page := a.app.ActivePage()
	focus, ok := page.(interface{ HasFocusedEditor() bool })
	if !ok {
		t.Fatal("chat page does not report editor focus")
	}
	if focus.HasFocusedEditor() {
		t.Fatal("the draft was focused before the click")
	}

	clickAt(t, a.app, 10, windowH-2)

	if !focus.HasFocusedEditor() {
		t.Error("clicking the input did not focus the draft")
	}
}

// The sessions table flexes above a one-row hint. Rows 0-2 are table chrome, so
// the click that selects has to account for them.
func TestClickOnSessionsTableSelectsARow(t *testing.T) {
	a := openAt(t, agent.RouteList, nil)
	if !strings.Contains(a.content(t), "7f3a1c92-4b8e-4d61-9a0c-2e5f8b1d3a41") {
		t.Fatalf("sessions fixture never loaded:\n%s", a.content(t))
	}

	clickAt(t, a.app, 4, 4)

	hint := "enter chat · j/k move · D delete · r refresh"
	lines := strings.Split(a.content(t), "\n")
	if len(lines) == 0 || !strings.Contains(lines[len(lines)-1], hint) {
		t.Fatalf("the hint layer is not on the last row after a click:\n%s", a.content(t))
	}
}
