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
// argument takes: `veg tui agent/sessions/7f3a1c92-4b8e-4d61-9a0c-2e5f8b1d3a41/chat`.
//
// Update with: go test ./pkg/tui -run TestPageGoldens -update

import (
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/verdverm/veg/pkg/tui/internal/cmdtest"
	"github.com/verdverm/veg/pkg/tui/internal/goldentest"
	"github.com/verdverm/veg/pkg/tui/runtime"
)

// goldenRoutes covers one entry per registered pattern, params included.
var goldenRoutes = []struct {
	name string
	path string
}{
	{name: "home", path: "home"},
	{name: "info", path: "info"},
	{name: "search_history", path: "search/history"},
	{name: "search_query", path: "search/mock"},
	{name: "agent_sessions", path: "agent/sessions"},
	{name: "agent_list", path: "agent/list"},
	{name: "agent_chat", path: "agent/sessions/7f3a1c92-4b8e-4d61-9a0c-2e5f8b1d3a41/chat"},
	{name: "agent_info", path: "agent/sessions/7f3a1c92-4b8e-4d61-9a0c-2e5f8b1d3a41/info"},
	{name: "notfound", path: "bogus/route"},
}

var goldenSizes = []struct{ w, h int }{
	{60, 24},
	{80, 24},
	{120, 24},
}

// goldenContains is the fixture assertion for each path. A golden only proves
// that output stopped changing: an empty table recorded as the expected
// baseline passes forever, which is exactly how an un-expanded BatchMsg hid.
// Every path therefore has to render something only its own fixture contains
// before the golden is allowed to matter.
var goldenContains = map[string][]string{
	"home":           {"mock runtime"},
	"info":           {"tracer bullet"},
	"search_history": {"recent routes"},
	"search_query":   {"mock"},
	"agent_sessions": {"7f3a1c92", "03:04"},
	"agent_list":     {"7f3a1c92", "03:04"},
	"agent_chat":     {"port the tracer bullet", "reading the tracer bullet plan"},
	"agent_info":     {"7f3a1c92", "port the tracer bullet"},
	"notfound":       {"no route matches", "bogus"},
}

// settle runs Init and drains the resulting command chain, so a golden captures
// a page in the state a user actually sees. Pages load their data from Init as a
// command — sessionsPage.Init returns the same reload command the refresh key
// binds — so skipping it renders an empty table and freezes that as the
// expected output. RequestBackgroundColor is a pure command: it returns a msg and
// performs no I/O, which is what keeps this a pure-model test.
//
// cmdtest is what makes this honest: Init returns a tea.Batch, and a BatchMsg
// handed to Update matches nothing and is dropped.
func settle(tb testing.TB, app *runtime.Runtime) {
	tb.Helper()
	cmdtest.InitRun(tb, app)
}

func TestPageGoldens(t *testing.T) {
	for _, route := range goldenRoutes {
		for _, size := range goldenSizes {
			name := route.name + "_" + strconv.Itoa(size.w) + "x" + strconv.Itoa(size.h)
			t.Run(name, func(t *testing.T) {
				app, err := newApp(route.path)
				if err != nil {
					t.Fatal(err)
				}
				// The size a page lays out against is forwarded by the runtime as a
				// command, so it must be resolved: discarding it captures an
				// unsized page, which is exactly the state the overflow was found in.
				cmdtest.Run(t, app, tea.WindowSizeMsg{Width: size.w, Height: size.h})
				settle(t, app)

				content := goldentest.Normalize(app.View().Content)

				for _, want := range goldenContains[route.name] {
					if !strings.Contains(content, want) {
						t.Errorf("%s at %dx%d is missing %q — the fixture never loaded:\n%s",
							route.name, size.w, size.h, want, content)
					}
				}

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
