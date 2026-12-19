package commandlist

// Selection visibility is the contract these tests exist for: an off-screen
// entry is a choice the user cannot see. Before the EnsureVisible fix, moving
// past the first page of results advanced an index nothing rendered, and Enter
// ran an entry no one had seen. These component packages had no test files.

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/verdverm/veg/pkg/tui/core"
	"github.com/verdverm/veg/pkg/tui/internal/cmdtest"
	"github.com/verdverm/veg/pkg/tui/internal/goldentest"
)

// driver adapts the dialog to tea.Model so cmdtest can expand the command
// chains Update returns. A Sequence handed to Update by hand matches nothing
// and is dropped, which is the exact bug the driver exists to prevent.
type driver struct {
	m     *Model
	seen  []tea.Msg
	count int
}

func (d *driver) Init() tea.Cmd { return nil }

func (d *driver) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	d.count++
	d.seen = append(d.seen, msg)
	return d, d.m.Update(msg)
}

func (d *driver) View() tea.View { return tea.NewView(d.m.View()) }

func (d *driver) send(tb testing.TB, msgs ...tea.Msg) {
	tb.Helper()
	cmdtest.Run(tb, d, msgs...)
}

// ranMsg is what a fake command entry returns: the list only has to run the
// entry's command and pass the resulting message on.
type ranMsg struct{ id string }

func keys(n int) []core.Command {
	out := make([]core.Command, 0, n)
	for i := range n {
		run := core.Command{ID: fmt.Sprintf("cmd-%02d", i)}
		run.Run = func() tea.Msg { return ranMsg{id: run.ID} }
		run.Title = fmt.Sprintf("command %02d", i)
		run.Group = "nav"
		out = append(out, run)
	}
	return out
}

// open builds a command dialog tall enough to render 2 rows, so 8 entries cannot all
// fit and scrolling is actually required: relayout uses height-10 rows, and
// New caps it at maxRows.
func open(tb testing.TB, n int) (*Model, *driver) {
	tb.Helper()
	m := New(keys(n), core.DefaultTheme())
	m.SetSize(60, 12)
	if got := m.viewport.Height(); got > 3 {
		tb.Fatalf("viewport is %d rows tall at height 12; the list fits and scrolling is untested", got)
	}
	return m, &driver{m: m}
}

func press(tb testing.TB, d *driver, want int) {
	tb.Helper()
	for i := range want {
		d.send(tb, tea.KeyPressMsg{Code: tea.KeyDown})
		if got := d.m.CursorIndex(); got != i+1 {
			tb.Fatalf("cursor after %d downs = %d, want %d", i+1, got, i+1)
		}
	}
}

// window is the slice the viewport actually renders. The full content is not
// the assertion — an off-screen row exists in the content and proves nothing.
func window(tb testing.TB, m *Model) string {
	tb.Helper()
	return goldentest.Normalize(m.viewport.View())
}

func TestSelectionStaysVisiblePastOneViewport(t *testing.T) {
	m, d := open(t, 8)

	if m.CursorIndex() != 0 || m.YOffset() != 0 {
		t.Fatalf("fresh dialog: cursor %d offset %d, want 0/0", m.CursorIndex(), m.YOffset())
	}

	press(t, d, 7)

	view := window(t, m)
	want := m.Visible()[m.CursorIndex()].Title
	if !strings.Contains(view, want) {
		t.Errorf("selected %q is not in the rendered window at cursor %d, offset %d:\n%s",
			want, m.CursorIndex(), m.YOffset(), view)
	}
	if !strings.Contains(view, "❯") {
		t.Errorf("no selection marker in the rendered window:\n%s", view)
	}
}

func TestScrollingBackHomeClearsTheOffset(t *testing.T) {
	m, d := open(t, 8)

	press(t, d, 6)
	if m.YOffset() == 0 {
		t.Fatal("6 downs did not scroll; the rest of this test would assert nothing")
	}
	for range 6 {
		d.send(t, tea.KeyPressMsg{Code: tea.KeyUp})
	}

	if m.CursorIndex() != 0 {
		t.Fatalf("cursor = %d, want 0", m.CursorIndex())
	}
	if m.YOffset() != 0 {
		t.Errorf("YOffset = %d after scrolling home, want 0", m.YOffset())
	}
	if view := window(t, m); !strings.Contains(view, "command 00") {
		t.Errorf("first entry not visible after scrolling home:\n%s", view)
	}
}

func TestCursorIsClampedAtBothEnds(t *testing.T) {
	m, d := open(t, 5)

	for range 9 {
		d.send(t, tea.KeyPressMsg{Code: tea.KeyDown})
	}
	if got := m.CursorIndex(); got != 4 {
		t.Errorf("cursor after overrun = %d, want the last index 4", got)
	}
	for range 9 {
		d.send(t, tea.KeyPressMsg{Code: tea.KeyUp})
	}
	if got := m.CursorIndex(); got != 0 {
		t.Errorf("cursor after underrun = %d, want 0", got)
	}
}

func TestResizeFromShortToTallRevealsAndKeepsSelection(t *testing.T) {
	m, d := open(t, 8)
	short := window(t, m)

	m.SetSize(60, 40)
	tall := window(t, m)

	if strings.Count(tall, "command ") <= strings.Count(short, "command ") {
		t.Errorf("growing the frame revealed nothing:\nshort:\n%s\ntall:\n%s", short, tall)
	}

	press(t, d, 7)
	if view := window(t, m); !strings.Contains(view, m.Visible()[7].Title) {
		t.Errorf("selection lost after the resize:\n%s", view)
	}
}

// letter builds a printable key. Key.Text is what bubbles' textinput inserts
// (it reads msg.Text, not Code), so a filter test that set only Code typed
// nothing and proved nothing.
func letter(r rune) tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: r, Text: string(r)}
}

// typeInto types without draining the returned command. A focused bubbles
// editor re-arms its cursor-blink timer on every position change, and that
// chain never terminates — cmdtest's depth guard refuses it, correctly. Nothing
// a filter keystroke returns is worth resolving here; the list itself is
// re-filtered inside Update.
func typeInto(tb testing.TB, m *Model, s string) {
	tb.Helper()
	for _, r := range s {
		m.Update(letter(r))
	}
}

func TestEmptyResultStillRendersAndCloses(t *testing.T) {
	m, d := open(t, 4)

	// Filtering is just typing: the filter owns whatever the keymap does not.
	typeInto(t, m, "zzz")
	if m.Filter() != "zzz" {
		t.Fatalf("filter = %q, want zzz: nothing was typed, so this test would prove nothing", m.Filter())
	}
	if len(m.Visible()) != 0 {
		t.Fatalf("visible = %d entries, want 0", len(m.Visible()))
	}
	if got := window(t, m); !strings.Contains(got, "no matching") {
		t.Errorf("empty state is not reported:\n%s", got)
	}

	// Movement and accept on an empty list must not index past the end, and
	// accept still has to close rather than strand a dialog with no entries.
	d.send(t, tea.KeyPressMsg{Code: tea.KeyDown})
	d.send(t, tea.KeyPressMsg{Code: tea.KeyUp})
	d.send(t, tea.KeyPressMsg{Code: tea.KeyEnter})

	if _, ok := lastOf[core.CloseDialogMsg](d.seen); !ok {
		t.Errorf("accept on an empty list did not close:\n%s", msgTypes(d.seen))
	}
}

// The user-visible end of the visibility contract: after scrolling, the entry
// that runs is the one the marker was on — not the row still parked at index 0.
func TestAcceptRunsTheScrolledSelection(t *testing.T) {
	m, d := open(t, 8)

	press(t, d, 7)
	want := m.Visible()[m.CursorIndex()]

	d.send(t, tea.KeyPressMsg{Code: tea.KeyEnter})

	got, ok := lastOf[ranMsg](d.seen)
	if !ok {
		t.Fatalf("accept ran nothing:\n%s", msgTypes(d.seen))
	}
	if got.id != want.ID {
		t.Errorf("ran %q, want the selected entry %q", got.id, want.ID)
	}
	if _, ok := lastOf[core.CloseDialogMsg](d.seen); !ok {
		t.Error("accept did not close the dialog")
	}
}

func lastOf[T tea.Msg](msgs []tea.Msg) (T, bool) {
	var zero T
	for i := len(msgs) - 1; i >= 0; i-- {
		if v, ok := msgs[i].(T); ok {
			return v, true
		}
	}
	return zero, false
}

func msgTypes(msgs []tea.Msg) string {
	types := make([]string, 0, len(msgs))
	for _, m := range msgs {
		types = append(types, fmt.Sprintf("%T", m))
	}
	return strings.Join(types, " ")
}
