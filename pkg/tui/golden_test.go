package tui

// Layer 2 of the plan's test strategy: content goldens. Every registered route
// renders at three widths, so measured-chrome and width-clipping regressions
// surface as a diff rather than by eye.
//
// Determinism has three sources: the fixtures in modules/agent/mock.go are fixed
// IDs and fixed timestamps with no time.Now; the theme is never switched here;
// and goldentest.Normalize strips styling and trailing whitespace.
//
// Each path is passed as the initial route, which is the same resolution a CLI
// argument takes: `veg tui agent/sessions/mock-1/chat`.
//
// Update with: go test ./pkg/tui -run TestPageGoldens -update

import (
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/verdverm/veg/pkg/tui/internal/goldentest"
	"github.com/verdverm/veg/pkg/tui/shell"
)

// goldenRoutes covers one entry per registered pattern, params included.
var goldenRoutes = []struct {
	name string
	path string
}{
	{name: "home", path: "home"},
	{name: "info", path: "info"},
	{name: "search_history", path: "search/history"},
	{name: "search_query", path: "search/search/mock"},
	{name: "agent_sessions", path: "agent/sessions"},
	{name: "agent_chat", path: "agent/sessions/mock-1/chat"},
	{name: "agent_info", path: "agent/sessions/mock-1/info"},
	{name: "notfound", path: "bogus/route"},
}

var goldenSizes = []struct{ w, h int }{
	{60, 24},
	{80, 24},
	{120, 24},
}

// send drives Update and resolves the returned command chain, the same shape
// the shell's own tests use: navigation and sizing both nest a command
// (relayout emits the page-area size) that has to run before View is honest.
func send(tb testing.TB, app *shell.App, msgs ...tea.Msg) {
	tb.Helper()

	for _, msg := range msgs {
		_, cmd := app.Update(msg)
		sendCmd(tb, app, cmd, 0)
	}
}

// sendCmd resolves a command chain. tea.Batch returns a []tea.Msg and tea.Sequence
// returns them one at a time, so both shapes have to be walked: handing a slice
// to Update matches no case and silently drops the whole batch.
func sendCmd(tb testing.TB, app *shell.App, cmd tea.Cmd, depth int) {
	tb.Helper()
	if cmd == nil || depth > 8 {
		return
	}
	out := cmd()
	if out == nil {
		return
	}

	if batch, ok := out.([]tea.Msg); ok {
		for _, msg := range batch {
			_, next := app.Update(msg)
			sendCmd(tb, app, next, depth+1)
		}
		return
	}

	_, next := app.Update(out)
	sendCmd(tb, app, next, depth+1)
}

// settle runs Init and drains the resulting command chain, so a golden captures
// a page in the state a user actually sees. Pages load their data from Init as a
// command — sessionsPage.Init returns the same reload command the refresh key
// binds — so skipping it renders an empty table and freezes that as the
// expected output. RequestBackgroundColor is a pure command: it returns a msg and
// performs no I/O, which is what keeps this a pure-model test.
func settle(tb testing.TB, app *shell.App) {
	tb.Helper()
	sendCmd(tb, app, app.Init(), 0)
}

func TestPageGoldens(t *testing.T) {
	for _, route := range goldenRoutes {
		for _, size := range goldenSizes {
			name := route.name + "_" + strconv.Itoa(size.w) + "x" + strconv.Itoa(size.h)
			t.Run(name, func(t *testing.T) {
				app, err := New(route.path)
				if err != nil {
					t.Fatal(err)
				}
				// The size a page lays out against is forwarded by the shell as a
				// command, so it must be resolved: discarding it captures an
				// unsized page, which is exactly the state the overflow was found in.
				send(t, app, tea.WindowSizeMsg{Width: size.w, Height: size.h})
				settle(t, app)

				content := goldentest.Normalize(app.View().Content)
				// Guard the frame height here, so a frame that silently grew past
				// the terminal fails instead of recording the overflow.
				if lines := len(strings.Split(content, "\n")); lines > size.h {
					t.Errorf("frame is %d lines at %dx%d, want at most %d",
						lines, size.w, size.h, size.h)
				}

				goldentest.RequireEqual(t, name, content)
			})
		}
	}
}
