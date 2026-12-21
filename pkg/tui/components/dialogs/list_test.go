package dialogs

// The list dialog has two contracts these tests pin. Selecting an item has to
// produce a core.ChooseDialogMsg that the runtime can route — not a tea.Cmd
// delivered as a message, which Bubble Tea would never run. And the selection
// marker has to stay on screen while scrolling, because a choice the user
// cannot see is not a choice.

import (
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/verdverm/veg/pkg/tui/core"
	"github.com/verdverm/veg/pkg/tui/internal/goldentest"
)

func items(n int) []string {
	out := make([]string, 0, n)
	for i := range n {
		out = append(out, string(rune('a'+i))+"-item")
	}
	return out
}

func open(tb testing.TB, n int, w, h int) *List {
	tb.Helper()
	d := NewList("test.list", "pick", items(n), core.DefaultTheme())
	d.SetSize(w, h)
	if got := d.viewport.Height(); got >= n {
		tb.Fatalf("viewport is %d rows for %d items; everything fits and scrolling is untested",
			got, n)
	}
	return d
}

func press(tb testing.TB, d *List, msg tea.Msg, want int) {
	tb.Helper()
	d.Update(msg)
	if got := d.Current(); got != want {
		tb.Fatalf("cursor after %v = %d, want %d", msg, got, want)
	}
}

func window(tb testing.TB, d *List) string {
	tb.Helper()
	return goldentest.Normalize(d.viewport.View())
}

func TestSelectionStaysVisiblePastOneViewport(t *testing.T) {
	d := open(t, 8, 60, 12)

	for i := range 7 {
		press(t, d, tea.KeyPressMsg{Code: tea.KeyDown}, i+1)
	}

	view := window(t, d)
	want := d.items[d.Current()]
	if !strings.Contains(view, want) {
		t.Errorf("selected %q is not in the rendered window at cursor %d, offset %d:\n%s",
			want, d.Current(), d.viewport.YOffset(), view)
	}
	// The marker has to move with the cursor. Scrolling alone is not enough:
	// a stale ❯ on a row that is no longer selected is worse than none.
	if strings.Count(view, "❯") != 1 || !strings.Contains(view, "❯ "+want) {
		t.Errorf("selection marker is not on the selected row:\n%s", view)
	}
}

func TestScrollingBackHomeClearsTheOffset(t *testing.T) {
	d := open(t, 8, 60, 12)

	for i := range 6 {
		press(t, d, tea.KeyPressMsg{Code: tea.KeyDown}, i+1)
	}
	if d.viewport.YOffset() == 0 {
		t.Fatal("6 downs did not scroll; the rest of this test would assert nothing")
	}
	for i := 5; i >= 0; i-- {
		press(t, d, tea.KeyPressMsg{Code: tea.KeyUp}, i)
	}

	if d.viewport.YOffset() != 0 {
		t.Errorf("YOffset = %d after scrolling home, want 0", d.viewport.YOffset())
	}
	if view := window(t, d); !strings.Contains(view, "❯ a-item") {
		t.Errorf("first item is not the visible selection after scrolling home:\n%s", view)
	}
}

func TestCursorIsClampedAtBothEnds(t *testing.T) {
	d := open(t, 5, 60, 4)

	for range 9 {
		d.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	}
	if got := d.Current(); got != 4 {
		t.Errorf("cursor after overrun = %d, want the last index 4", got)
	}
	for range 9 {
		d.Update(tea.KeyPressMsg{Code: tea.KeyUp})
	}
	if got := d.Current(); got != 0 {
		t.Errorf("cursor after underrun = %d, want 0", got)
	}
}

// Choosing is a message the runtime resolves, never a command handed back as a
// message: Bubble Tea does not run a func value that arrives as input, which is
// how a pick used to vanish without closing the dialog.
func TestChooseReportsATypedMessageNotACommand(t *testing.T) {
	d := open(t, 3, 60, 4)
	press(t, d, tea.KeyPressMsg{Code: tea.KeyDown}, 1)

	msg := d.Update(tea.KeyPressMsg{Code: tea.KeyEnter})()

	if reflect.ValueOf(msg).Kind() == reflect.Func {
		t.Fatalf("choose returned a %T as a message; nothing would ever run it", msg)
	}
	choose, ok := msg.(core.ChooseDialogMsg)
	if !ok {
		t.Fatalf("choose produced %T, want core.ChooseDialogMsg", msg)
	}
	if choose.Dialog != "test.list" {
		t.Errorf("Dialog = %q, want the registration id test.list", choose.Dialog)
	}
	if choose.Value != "b-item" {
		t.Errorf("Value = %q, want the scrolled-to item b-item", choose.Value)
	}
}

// With nothing to choose, Enter still has to close rather than return nil and
// strand the dialog.
func TestChooseOnAnEmptyListCloses(t *testing.T) {
	d := NewList("test.list", "pick", nil, core.DefaultTheme())
	d.SetSize(60, 12)

	if view := window(t, d); !strings.Contains(view, "nothing to choose") {
		t.Errorf("empty list does not say so:\n%s", view)
	}

	cmd := d.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("Enter on an empty list returned no command; the dialog could not close")
	}
	if _, ok := cmd().(core.CloseDialogMsg); !ok {
		t.Errorf("Enter on an empty list produced %T, want a close", cmd())
	}
}
