package tui

// The picker flow, end to end through the real agent module. Every other dialog
// test uses a fake whose callback already returned a navigation message, which
// is how a broken selection passed for a full phase: the list dialog used to hand
// the owner's tea.Cmd back as a message, Bubble Tea never ran it, and pressing
// Enter in the agents/models/environments pickers did nothing at all — no
// selection, no close.
//
// cmdtest is what makes this honest. A ChooseDialogMsg is resolved through the
// shell's Update, the owner's Select runs there (not inside a command), and the
// SetStatus the handler returns is a nested chain that a naive driver drops.

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/verdverm/veg/pkg/tui/internal/cmdtest"
	"github.com/verdverm/veg/pkg/tui/internal/goldentest"
	"github.com/verdverm/veg/pkg/tui/modules/agent"
	"github.com/verdverm/veg/pkg/tui/shell"
)

func keyOf(tb testing.TB, want string, k tea.Key) tea.KeyPressMsg {
	tb.Helper()
	msg := tea.KeyPressMsg(k)
	if got := msg.String(); got != want {
		tb.Fatalf("key %q synthesizes as %q", want, got)
	}
	return msg
}

// openAt resolves the route, sizes the shell, and runs Init plus its chain, so
// the sessions table is loaded and the page is laid out. A picker over an
// unloaded page would not be the state a user is in.
func openAt(tb testing.TB, route string) *appTester {
	tb.Helper()
	app, err := newApp(route)
	if err != nil {
		tb.Fatal(err)
	}
	a := &appTester{app: app}
	cmdtest.Run(tb, app, tea.WindowSizeMsg{Width: 120, Height: 24})
	cmdtest.InitRun(tb, app)
	if got := a.app.ActiveRoute().Pattern; got != route {
		tb.Fatalf("route = %q, want %q", got, route)
	}
	return a
}

// appTester keeps the composition plus the frame helpers the tests share. The
// shell is driven as the tea.Model it is, so cmdtest expands its chains.
type appTester struct {
	app *shell.App
}

func (a *appTester) send(tb testing.TB, msgs ...tea.Msg) {
	tb.Helper()
	cmdtest.Run(tb, a.app, msgs...)
}

func (a *appTester) content(tb testing.TB) string {
	tb.Helper()
	return goldentest.Normalize(a.app.View().Content)
}

// pick drives one picker end to end: open, verify the fixture is on screen,
// move, choose, and assert the whole observable result.
func TestPickerSelectionAppliesAndCloses(t *testing.T) {
	tests := []struct {
		name string
		open tea.KeyPressMsg
		// down is how many rows to move; items are sorted by the mock store.
		down     int
		wantItem string
		// wantStatus is the module's own status contribution; wantMsg is the
		// confirmation Select emits as core.SetStatus. Both have to land: one
		// proves state, the other proves the returned command ran.
		wantStatus string
		wantMsg    string
	}{{
		name: "agents",
		open: keyOf(t, "a", tea.Key{Code: 'a', Text: "a"}),
		// sorted by the store: coding_assist, planner, reviewer
		down:       2,
		wantItem:   "reviewer",
		wantStatus: "agent:reviewer",
		wantMsg:    "agent: reviewer",
	}, {
		name: "models",
		open: keyOf(t, "m", tea.Key{Code: 'm', Text: "m"}),
		// sorted by the store: claude-opus-4-5, glm-5.3, gpt-5.2
		down:       1,
		wantItem:   "glm-5.3",
		wantStatus: "model:glm-5.3",
		wantMsg:    "model: glm-5.3",
	}, {
		name: "environs",
		open: keyOf(t, "e", tea.Key{Code: 'e', Text: "e"}),
		// sorted by the store: debian13, go127, node24
		down:       0,
		wantItem:   "debian13",
		wantStatus: "env:debian13",
		wantMsg:    "environ: debian13",
	}}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			a := openAt(t, agent.RouteSessions)

			// The table has to be loaded first: over an empty page the picker
			// would be the only thing in frame and a stuck flow would look fine.
			if got := a.content(t); !strings.Contains(got, "mock-1") {
				t.Fatalf("sessions never loaded:\n%s", got)
			}

			a.send(t, tc.open)
			if got := a.app.DialogID(); got != dialogIDFor(tc.name) {
				t.Fatalf("dialog = %q, want %q — the %s picker did not open",
					got, dialogIDFor(tc.name), tc.name)
			}

			// The chosen value has to be on screen before it can be chosen.
			if got := a.content(t); !strings.Contains(got, tc.wantItem) {
				t.Errorf("%q is not visible in the open %s picker:\n%s", tc.wantItem, tc.name, got)
			}

			for range tc.down {
				a.send(t, keyOf(t, "down", tea.Key{Code: tea.KeyDown}))
			}
			a.send(t, keyOf(t, "enter", tea.Key{Code: tea.KeyEnter}))

			// The three observable outcomes: closed, applied, reported.
			if got := a.app.DialogID(); got != "" {
				t.Errorf("dialog %q survived the choice, want closed", got)
			}

			content := a.content(t)
			if !strings.Contains(content, tc.wantStatus) {
				t.Errorf("module status contribution does not show the selection %q:\n%s", tc.wantStatus, content)
			}
			if !strings.Contains(content, tc.wantMsg) {
				t.Errorf("the command Select returned (%q) never reached the status bar:\n%s", tc.wantMsg, content)
			}

			// The page gets its keys back: a stuck modal would still swallow them.
			before := a.app.ActiveRoute().Pattern
			a.send(t, keyOf(t, "i", tea.Key{Code: 'i', Text: "i"}))
			if got := a.app.ActiveRoute().Pattern; got == before && got == agent.RouteSessions {
				t.Errorf("the page stopped responding after the picker closed (route %q)", got)
			}
		})
	}
}

func dialogIDFor(name string) string {
	switch name {
	case "agents":
		return agent.DialogAgents
	case "models":
		return agent.DialogModels
	default:
		return agent.DialogEnvirons
	}
}

// Escalating: a dismissed picker must apply nothing, and reopening one has to
// show the current list rather than a stale snapshot.
func TestDismissedPickerAppliesNothing(t *testing.T) {
	a := openAt(t, agent.RouteSessions)

	a.send(t, keyOf(t, "a", tea.Key{Code: 'a', Text: "a"}))
	if a.app.DialogID() != agent.DialogAgents {
		t.Fatalf("dialog = %q, want %q", a.app.DialogID(), agent.DialogAgents)
	}

	a.send(t, keyOf(t, "down", tea.Key{Code: tea.KeyDown}))
	a.send(t, keyOf(t, "esc", tea.Key{Code: tea.KeyEsc}))

	if got := a.app.DialogID(); got != "" {
		t.Fatalf("esc left %q open", got)
	}
	if content := a.content(t); strings.Contains(content, "agent:") {
		t.Errorf("a dismissed picker still wrote a selection:\n%s", content)
	}

	// Reopening works, and the list is there again.
	a.send(t, keyOf(t, "a", tea.Key{Code: 'a', Text: "a"}))
	if a.app.DialogID() != agent.DialogAgents {
		t.Fatalf("reopen produced %q, want %q", a.app.DialogID(), agent.DialogAgents)
	}
	if got := a.content(t); !strings.Contains(got, "coding_assist") {
		t.Errorf("reopened picker lost its items:\n%s", got)
	}
}
