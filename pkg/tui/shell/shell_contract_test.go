package shell

// Modal input routing, theme propagation to consumers outside the shell, and
// View purity. Three contracts, each of which let a real defect pass before:
// a paste reaching a background textarea, a retained page rendering with the
// startup theme, and a View that mutated model state.

import (
	"image/color"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/verdverm/veg/pkg/tui/core"
	"github.com/verdverm/veg/pkg/tui/internal/goldentest"
)

// asyncResultMsg stands in for a page's own asynchronous command result. The
// type is arbitrary: what matters is that it is neither user input nor a
// message the shell handles.
type asyncResultMsg struct{ text string }

// A modal must consume paste rather than leak it. Terminals deliver a bracketed
// paste as a message, not as keys, so a shell that routed only KeyPressMsg to
// the dialog would paste straight into a hidden textarea.
func TestModalDialogConsumesPaste(t *testing.T) {
	spec, dlg := dialogSpec("pick", "p", nil)
	mod := (&fakeModule{name: "m"}).
		addPage(patternHome, "home", nil).
		addDialogSpec(spec)

	app := newTestApp(t, patternHome, mod)
	page := mod.page(t, patternHome)

	send(t, app, keyP(t))
	send(t, app, tea.PasteMsg{Content: "into the modal"}, tea.PasteEndMsg{})

	if dlg.pasteCount != 2 {
		t.Errorf("dialog saw %d paste messages, want 2", dlg.pasteCount)
	}
	if page.pasteCount != 0 {
		t.Errorf("paste reached the page under a modal dialog: %d", page.pasteCount)
	}
}

// With no dialog open, paste belongs to the page.
func TestPasteReachesThePageWhenNoDialogIsOpen(t *testing.T) {
	mod := (&fakeModule{name: "m"}).addPage(patternHome, "home", nil)
	app := newTestApp(t, patternHome, mod)
	page := mod.page(t, patternHome)

	send(t, app, tea.PasteMsg{Content: "pasted"}, tea.PasteEndMsg{})

	if page.pasteCount != 2 {
		t.Errorf("page saw %d paste messages, want 2", page.pasteCount)
	}
}

// A bracketed paste is the full Start/Paste/End triple and key releases are
// terminal input too. Both used to fall through the modal category test and
// reach the page under an open dialog.
func TestModalDialogConsumesPasteStartAndKeyRelease(t *testing.T) {
	for _, tc := range []struct {
		name string
		msg  tea.Msg
	}{
		{name: "paste start", msg: tea.PasteStartMsg{}},
		{name: "key release", msg: tea.KeyReleaseMsg{Code: 'a'}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			spec, dlg := dialogSpec("pick", "p", nil)
			mod := (&fakeModule{name: "m"}).
				addPage(patternHome, "home", nil).
				addDialogSpec(spec)

			app := newTestApp(t, patternHome, mod)
			page := mod.page(t, patternHome)

			send(t, app, keyP(t))
			send(t, app, tc.msg)

			if dlg.pasteCount != 1 {
				t.Errorf("dialog saw %d terminal-input messages, want 1", dlg.pasteCount)
			}
			if page.pasteCount != 0 {
				t.Errorf("terminal input reached the page under a modal dialog: %d", page.pasteCount)
			}
		})
	}
}

// The other half of the routing policy: a page's own async result still reaches
// the page while a dialog is open. A picker left open must not stall a load that
// happens to land underneath it — and the dialog has no business seeing it.
func TestAsyncResultsAreNotBroadcastToTheDialog(t *testing.T) {
	spec, dlg := dialogSpec("pick", "p", nil)
	mod := (&fakeModule{name: "m"}).
		addPage(patternHome, "home", nil).
		addDialogSpec(spec)

	app := newTestApp(t, patternHome, mod)
	page := mod.page(t, patternHome)

	send(t, app, keyP(t))
	send(t, app, asyncResultMsg{text: "sessions loaded"})

	if page.otherCount != 1 {
		t.Errorf("page got %d non-input messages, want 1 (its own async result)", page.otherCount)
	}
	if dlg.otherCount != 0 {
		t.Errorf("the page's async result was broadcast to the dialog: %d", dlg.otherCount)
	}
}

// Cursor traffic is contained by focus rather than by message type: a blurred
// bubbles editor ignores everything, which is why openDialog suspends page
// focus. This asserts the focus handoff at the shell boundary, which is the
// part the shell owns.
func TestCursorTrafficIsContainedByFocusNotByType(t *testing.T) {
	spec, _ := dialogSpec("pick", "p", nil)
	mod := (&fakeModule{name: "m"}).addPage(patternHome, "home", func(p *fakePage) {
		p.editorSet = true
		p.editor = true
	}).addDialogSpec(spec)

	app := newTestApp(t, patternHome, mod)
	page := mod.page(t, patternHome)

	// OpenDialogMsg rather than the "p" key: a focused editor owns plain letters,
	// which is the scope rule the keymap tests already pin.
	send(t, app, core.OpenDialogMsg{ID: "pick"})
	if page.HasFocusedEditor() {
		t.Fatal("the page editor kept focus while a dialog was open")
	}

	// A blink reaches the page, and a blurred editor is what discards it. That
	// containment is the page's job; the shell's is only to have blurred it.
	send(t, app, asyncResultMsg{text: "blink"})
	if page.otherCount != 1 {
		t.Errorf("page got %d messages, want 1", page.otherCount)
	}

	send(t, app, keyEsc(t))
	if !page.HasFocusedEditor() {
		t.Error("focus was not restored, so the blur guard would not survive a reopen")
	}
}

// The shell reassigning its own theme field is not enough: pages are retained
// and dialogs can be open across the flip, and each holds its own Theme value.
func TestThemeChangeReachesRetainedPagesAndOpenDialogs(t *testing.T) {
	spec, dlg := dialogSpec("pick", "p", nil)
	mod := (&fakeModule{name: "m"}).
		// noLayers routes the page's own View() content through the shell's
		// wrapping layer, which is what a plain string page does. "home body" is
		// then page output only: chrome never renders it, and the records page
		// renders "records body", so a stale or dropped page cannot pass.
		addPage(patternHome, "themed page", func(p *fakePage) { p.noLayers = true }).
		addPage(patternRecords, "records page", func(p *fakePage) { p.noLayers = true }).
		addDialogSpec(spec)

	app := newTestApp(t, patternHome, mod)

	// Visiting records keeps two retained instances alive at once, which is the
	// case that a shell-only theme field would get wrong.
	send(t, app, core.NavigateMsg{Path: patternRecords})
	send(t, app, core.NavigateMsg{Path: patternHome})

	themed := map[string]*fakePage{
		"active":   mod.page(t, patternHome),
		"retained": mod.page(t, patternRecords),
	}
	for name, p := range themed {
		if !p.theme.IsDark() {
			t.Fatalf("%s page did not start dark", name)
		}
	}

	send(t, app, tea.BackgroundColorMsg{Color: color.White})
	if app.ActiveTheme().IsDark() {
		t.Fatal("shell theme did not follow the reported light background")
	}
	for name, p := range themed {
		if p.theme.IsDark() {
			t.Errorf("%s page still renders dark after a light background was reported", name)
		}
	}

	// And a dialog opened after that flip, then flipped again while open.
	send(t, app, keyP(t))
	if dlg.theme.IsDark() {
		t.Fatal("dialog did not open with the shell's current light theme")
	}
	send(t, app, tea.BackgroundColorMsg{Color: color.Black})
	if !dlg.theme.IsDark() {
		t.Error("open dialog did not follow the flip back to dark")
	}
	for name, p := range themed {
		if !p.theme.IsDark() {
			t.Errorf("%s page did not follow the flip back to dark", name)
		}
	}

	// Back to light, and a real frame is what proves nothing was lost.
	send(t, app, keyEsc(t))
	send(t, app, tea.BackgroundColorMsg{Color: color.White})
	content := goldentest.Normalize(app.View().Content)
	if !strings.Contains(content, "home body") {
		t.Errorf("active page content lost across a theme flip:\n%s", content)
	}
	if strings.Contains(content, "records body") {
		t.Errorf("the retained page leaked into the active frame:\n%s", content)
	}
}

// View assembles a frame. Rendering twice has to produce the same content and
// the same cursor, with nothing recorded in between — the failure mode is a View
// that stores frame geometry into the model and accumulates it per frame.
func TestViewIsRepeatable(t *testing.T) {
	cursorSpec, dlg := dialogSpec("pick", "p", nil)
	dlg.cursor = tea.NewCursor(1, 1)

	mod := (&fakeModule{name: "m"}).
		addPage(patternHome, "home", func(p *fakePage) {
			p.oneLayer = true
			p.cursorID = "page." + patternHome
			p.cursor = tea.NewCursor(2, 0)
		}).
		addDialogSpec(cursorSpec)

	app := newTestApp(t, patternHome, mod)
	send(t, app, tea.WindowSizeMsg{Width: 80, Height: 24})

	for _, tc := range []struct {
		name       string
		openDialog bool
	}{{name: "page cursor"}, {name: "dialog cursor", openDialog: true}} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.openDialog {
				send(t, app, keyP(t))
				if app.DialogID() != "pick" {
					t.Fatalf("dialog = %q, want pick", app.DialogID())
				}
			}

			first := app.View()
			if first.Cursor == nil {
				t.Fatal("no cursor on the frame")
			}
			prevContent, prevCursor := first.Content, cursorPos(first.Cursor)

			for range 5 {
				next := app.View()
				if next.Content != prevContent {
					t.Fatalf("View changed content between calls:\n%q\n%q", prevContent, next.Content)
				}
				if got := cursorPos(next.Cursor); got != prevCursor {
					t.Fatalf("View moved the cursor between calls: %v → %v", prevCursor, got)
				}
				prevContent = next.Content
			}

			if tc.openDialog {
				send(t, app, keyEsc(t))
			}
		})
	}
}

func cursorPos(c *tea.Cursor) [2]int {
	if c == nil {
		return [2]int{-1, -1}
	}
	return [2]int{c.X, c.Y}
}

// View renders; it must not size anything. A dialog sized during View is a
// dialog that rebuilds content on every frame, which is what makes View a
// mutation.
func TestViewDoesNotSizeTheDialog(t *testing.T) {
	spec, dlg := dialogSpec("pick", "p", nil)
	mod := (&fakeModule{name: "m"}).
		addPage(patternHome, "home", nil).
		addDialogSpec(spec)

	app := newTestApp(t, patternHome, mod)
	send(t, app, keyP(t))

	before := dlg.setSizeCount
	for range 5 {
		app.View()
	}
	if dlg.setSizeCount != before {
		t.Errorf("View sized the dialog %d times; sizing belongs to Update", dlg.setSizeCount-before)
	}
}

// A page first visited after a theme flip used to be built with the theme the
// router captured in New (always the startup dark one). Pages are constructed
// lazily, so the router's context has to follow the flip too.
func TestPageBuiltAfterAThemeFlipGetsTheCurrentTheme(t *testing.T) {
	mod := (&fakeModule{name: "m"}).
		addPage(patternHome, "home", nil).
		addPage(patternRecords, "records", nil)

	app := newTestApp(t, patternHome, mod)
	send(t, app, tea.BackgroundColorMsg{Color: color.White})
	if app.ActiveTheme().IsDark() {
		t.Fatal("shell theme did not follow the reported light background")
	}

	// records has never been built yet.
	send(t, app, core.NavigateMsg{Path: patternRecords})
	if mod.page(t, patternRecords).theme.IsDark() {
		t.Error("a page built after a light flip still has the startup dark theme")
	}

	// The not-found page is built the same lazy way, so a bad path after a flip
	// has to pick up the current theme rather than the router's startup value.
	send(t, app, core.NavigateMsg{Path: "no/such/route"})
	content := goldentest.Normalize(app.View().Content)
	if !strings.Contains(content, "no route matches") {
		t.Fatalf("not-found page did not render:\n%s", content)
	}
}

// Resizing between renders is the case a cached overlay layout must not get
// wrong: a dialog sized once would keep the old width forever.
func TestDialogResizesWithTheFrame(t *testing.T) {
	spec, dlg := dialogSpec("pick", "p", nil)
	mod := (&fakeModule{name: "m"}).
		addPage(patternHome, "home", nil).
		addDialogSpec(spec)

	app := newTestApp(t, patternHome, mod)
	send(t, app, keyP(t))

	for _, size := range []tea.WindowSizeMsg{
		{Width: 80, Height: 24}, {Width: 60, Height: 30}, {Width: 100, Height: 20},
	} {
		send(t, app, size)
		app.View()
		if dlg.width != size.Width || dlg.height != size.Height {
			t.Fatalf("dialog sized %dx%d after %dx%d, want %dx%d",
				dlg.width, dlg.height, size.Width, size.Height, size.Width, size.Height)
		}
	}
}
