package tui

// Layer 3 of the plan's test strategy: headless programs. These drive the real
// event loop — no input, output to a buffer, fixed window size and color
// profile — and assert on the final model returned by Run. That is what catches
// wiring which only exists inside the loop: commands that never resolve, sends
// that arrive out of order, and goroutines that block forever.
//
// No teatest: v2's teatest is pinned to rc.1, and upstream uses these native
// program options.

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/verdverm/veg/pkg/tui/core"
	"github.com/verdverm/veg/pkg/tui/internal/goldentest"
	"github.com/verdverm/veg/pkg/tui/runtime"
)

// withoutInitWrap zeroes out Init so a workflow test observes only what it
// sends. Init's own behavior — the background-color request plus the page Init —
// is covered by TestInitRequestsBackgroundColorAndInitsPage.
type withoutInitWrap struct{ tea.Model }

func (m withoutInitWrap) Init() tea.Cmd { return nil }

// windowW/windowH are the window every headless program declares. The runtime
// adds no chrome of its own, so the window height is also the frame ceiling.
const (
	windowW = 80
	windowH = 24
)

// runProgram drives msgs in order through p.Send, quits, and returns the final
// runtime plus everything written to the terminal.
//
// Send blocks until the loop has taken the message, so one goroutine sending in
// sequence gives a deterministic order without calling Update directly. Note
// that this only orders the messages sent here: anything a key handler emits as
// a command resolves later, which is why history is driven by explicit messages
// rather than by synthesized keystrokes.
//
// The default signal handler is deliberately kept: it is what turns SIGINT into
// a QuitMsg, so p.Quit exits the loop cleanly instead of waiting out the
// deadline. WithInput(nil) keeps it from ever reading the real terminal.
func runProgram(tb testing.TB, app *runtime.Runtime, msgs ...tea.Msg) (*runtime.Runtime, string) {
	tb.Helper()

	// The deadline is a backstop, not the exit path: if Quit stops working this
	// fails rather than silently passing on a killed program.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	var out bytes.Buffer
	p := tea.NewProgram(
		withoutInitWrap{app},
		tea.WithContext(ctx),
		tea.WithInput(nil),
		tea.WithOutput(&out),
		tea.WithWindowSize(windowW, windowH),
		tea.WithColorProfile(colorprofile.Ascii),
	)

	done := make(chan struct{})
	go func() {
		defer close(done)
		// bubbletea sends its own initial WindowSizeMsg as the first thing the
		// loop sees, and with no TTY attached that is 0x0. Ours is sent after it
		// and wins, which is what makes every assertion below deterministic.
		p.Send(tea.WindowSizeMsg{Width: windowW, Height: windowH})
		for _, msg := range msgs {
			p.Send(msg)
		}
		p.Quit()
	}()

	model, err := p.Run()
	if err != nil {
		tb.Fatalf("run: %v", err)
	}

	// Run returning means the loop stopped, which releases a sender still
	// blocked in Send. Bounding the wait is enough: a stuck goroutine fails here
	// instead of leaking into the next test.
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		tb.Fatal("sender goroutine did not finish; it would leak")
	}

	// Update promotes the inner method and returns the bare *App, so the final
	// model is unwrapped after the first message. Accept either shape.
	switch m := model.(type) {
	case *runtime.Runtime:
		return m, out.String()
	case withoutInitWrap:
		final, ok := m.Model.(*runtime.Runtime)
		if !ok {
			tb.Fatalf("inner model is %T, want *runtime.Runtime", m.Model)
		}
		return final, out.String()
	default:
		tb.Fatalf("final model is %T, want *runtime.Runtime", model)
		return nil, ""
	}
}

// A param route is spelled out in full both by the CLI and by the sessions
// page, so this uses the same path shape they produce.
func TestHeadlessNavigationWorkflow(t *testing.T) {
	app, err := newApp("home")
	if err != nil {
		t.Fatal(err)
	}

	// withoutInitWrap means the page's load command never runs and no size reaches
	// the page, so the chat history viewport is empty. The input layer is what
	// this page always renders: asserting on it proves the navigation reached a
	// real page rather than the not-found fallback.
	final, out := runProgram(t, app,
		core.NavigateMsg{Path: "agent/sessions"},
		core.NavigateMsg{Path: "agent/sessions/mock-1/chat"},
	)

	if got := final.ActivePath(); got != "agent/sessions/mock-1/chat" {
		t.Errorf("path = %q, want agent/sessions/mock-1/chat", got)
	}
	if !strings.Contains(goldentest.Normalize(out), "alt+enter submit") {
		t.Error("chat input absent from the rendered frame")
	}
}

// Retention and history across a real sequence of navigations: each visit must
// resolve, and the two params of the same pattern must not share a page.
func TestHeadlessRetentionAcrossNavigation(t *testing.T) {
	app, err := newApp("home")
	if err != nil {
		t.Fatal(err)
	}

	final, _ := runProgram(t, app,
		core.NavigateMsg{Path: "agent/sessions/mock-1/chat"},
		core.NavigateMsg{Path: "agent/sessions/mock-2/chat"},
	)

	if got := final.ActivePath(); got != "agent/sessions/mock-2/chat" {
		t.Fatalf("path = %q, want agent/sessions/mock-2/chat", got)
	}
	snapshot := final.ActivePage()

	final, _ = runProgram(t, final, core.BackMsg{})
	if got := final.ActivePath(); got != "agent/sessions/mock-1/chat" {
		t.Fatalf("back landed on %q, want agent/sessions/mock-1/chat", got)
	}
	if final.ActivePage() == snapshot {
		t.Error("two session ids share one page instance: drafts would leak between them")
	}
}

// The command list opens and filters through the loop, and esc leaves the runtime
// clean with the page still reachable.
func TestHeadlessDialogWorkflow(t *testing.T) {
	app, err := newApp("home")
	if err != nil {
		t.Fatal(err)
	}

	// No page holds a focused editor at /home, so plain letters belong to the
	// command list filter rather than to a textarea.
	final, out := runProgram(t, app,
		tea.KeyPressMsg{Code: tea.KeySpace, Mod: tea.ModCtrl},
		tea.KeyPressMsg{Code: 's'},
		tea.KeyPressMsg{Code: 'e'},
		tea.KeyPressMsg{Code: 's'},
	)

	if got := final.DialogID(); got != "commands" {
		t.Fatalf("dialog = %q, want commands", got)
	}
	if !strings.Contains(goldentest.Normalize(out), "sessions") {
		t.Error("command list filter did not keep the sessions entry visible")
	}

	closed, _ := runProgram(t, final, tea.KeyPressMsg{Code: tea.KeyEsc})

	if got := closed.DialogID(); got != "" {
		t.Errorf("esc left %q open", got)
	}
	if got := closed.ActivePath(); got != "home" {
		t.Errorf("pattern = %q, want home", got)
	}
}

// The size a page receives is forwarded by the loop, so no Update-only test
// observes it end to end. The page owns the whole window now: the runtime adds
// no chrome, so the window height is the frame ceiling.
//
// Both bounds matter: without the floor, a page that received no size at all
// would also report a small total and pass.
func TestHeadlessPageSizeReachesThePage(t *testing.T) {
	tests := []struct {
		path     string
		minBody  int // first layer is the viewport, sized from the page area
		maxTotal int // ceiling: the window height
	}{
		{path: "agent/sessions", minBody: 5, maxTotal: windowH},
		{path: "agent/sessions/mock-1/chat", minBody: 5, maxTotal: windowH},
	}

	for _, tc := range tests {
		t.Run(tc.path, func(t *testing.T) {
			app, err := newApp(tc.path)
			if err != nil {
				t.Fatal(err)
			}
			page := app.ActivePage()
			if page == nil {
				t.Fatal("no active page")
			}

			runProgram(t, app)

			lc, ok := page.(core.LayerContributor)
			if !ok {
				t.Fatalf("page contributes no layers")
			}
			layers := lc.Layers()
			if len(layers) == 0 {
				t.Fatal("no layers to measure")
			}

			if got := lipgloss.Height(layers[0].GetContent()); got < tc.minBody {
				t.Errorf("body layer is %d rows, want at least %d: "+
					"the page-area size never reached the page", got, tc.minBody)
			}

			total := 0
			for _, l := range layers {
				total += lipgloss.Height(l.GetContent())
			}
			if total > tc.maxTotal {
				t.Errorf("page layers total %d rows, want at most %d", total, tc.maxTotal)
			}
		})
	}
}
