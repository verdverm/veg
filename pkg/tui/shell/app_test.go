package shell

// Layer 1 of the plan's test strategy: pure model tests. No program, no I/O —
// possible because New and every page factory do no I/O. These cover the shell
// contract: construction, routing, the scoped key order, the dialog overlay,
// pointer routing, cursor resolution, and the folded contributions.

import (
	"errors"
	"image/color"
	"slices"
	"strings"
	"testing"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/verdverm/veg/pkg/tui/core"
	"github.com/verdverm/veg/pkg/tui/internal/cmdtest"
	"github.com/verdverm/veg/pkg/tui/internal/goldentest"
)

const (
	patternHome     = "home"
	patternRecords  = "rec"
	patternRecordsP = "rec/:id"
)

// --- test doubles ---

// fakePage implements every page capability the shell discovers, with none of
// the domain, so a test can assert exactly which scope a key landed in.
type fakePage struct {
	route string
	title string

	declared []key.Binding
	dialogs  []core.DialogSpec
	help     []core.HelpSection

	editorSet bool
	editor    bool

	// oneLayer keeps geometry trivial for the cursor and hit-test tests
	oneLayer bool

	// noLayers makes the shell wrap View() content into a single layer, which is
	// how a plain string page renders. Use it when a test needs to identify the
	// page's own View output in the frame.
	noLayers bool

	cursor   *tea.Cursor
	cursorID string

	width     int
	height    int
	initCount int
	keysSeen  []string

	// pasteCount and otherCount record what reached Update, for the routing
	// tests: a modal must own paste, and a page must still own its own
	// asynchronous results.
	pasteCount int
	otherCount int

	// theme is recorded so a test can assert the shell pushed a theme flip to a
	// retained page rather than only to itself.
	theme core.Theme

	hitLayer string
	hitRelX  int
	hitRelY  int
	hitCount int
}

func newFakePage(route, title string) *fakePage {
	return &fakePage{route: route, title: title, theme: core.DefaultTheme()}
}

func (p *fakePage) Init() tea.Cmd                    { p.initCount++; return nil }
func (p *fakePage) Route() string                    { return p.route }
func (p *fakePage) Title() string                    { return p.title }
func (p *fakePage) KeyBindings() []key.Binding       { return p.declared }
func (p *fakePage) DialogSpecs() []core.DialogSpec   { return p.dialogs }
func (p *fakePage) HelpSections() []core.HelpSection { return p.help }

func (p *fakePage) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		p.width = msg.Width
		p.height = msg.Height
	case tea.KeyPressMsg:
		p.keysSeen = append(p.keysSeen, msg.String())
	case tea.PasteMsg, tea.PasteStartMsg, tea.PasteEndMsg, tea.KeyReleaseMsg:
		p.pasteCount++
	default:
		p.otherCount++
	}
	return p, nil
}

// SetTheme implements core.ThemeReceiver, recording the push.
func (p *fakePage) SetTheme(t core.Theme) { p.theme = t }

func (p *fakePage) View() tea.View {
	return tea.NewView(p.route + " body")
}

func (p *fakePage) HasFocusedEditor() bool { return p.editorSet && p.editor }

// SuspendFocus blurs and returns the restore closure, mirroring the chat page.
func (p *fakePage) SuspendFocus() func() {
	focused := p.editor
	p.editor = false
	return func() { p.editor = focused }
}

func (p *fakePage) Layers() []*lipgloss.Layer {
	if p.noLayers {
		return nil
	}
	if p.oneLayer {
		return []*lipgloss.Layer{lipgloss.NewLayer(p.route).ID("page." + p.route)}
	}
	return []*lipgloss.Layer{
		lipgloss.NewLayer(p.route).ID("page." + p.route),
		lipgloss.NewLayer(p.title).ID("title." + p.route),
	}
}

func (p *fakePage) HandleMouse(id string, _ tea.MouseMsg, relX, relY int) tea.Cmd {
	p.hitLayer, p.hitRelX, p.hitRelY = id, relX, relY
	p.hitCount++
	return nil
}

func (p *fakePage) Cursor() (string, *tea.Cursor) { return p.cursorID, p.cursor }

// fakeModule is the registration bundle a feature area contributes.
type fakeModule struct {
	name     string
	pages    []core.PageRegistration
	dialogs  []core.DialogSpec
	commands []core.Command
	help     []core.HelpSection
	status   []core.StatusItem

	built map[string]*fakePage
}

func (m *fakeModule) Name() string                     { return m.name }
func (m *fakeModule) Pages() []core.PageRegistration   { return m.pages }
func (m *fakeModule) DialogSpecs() []core.DialogSpec   { return m.dialogs }
func (m *fakeModule) Commands() []core.Command         { return m.commands }
func (m *fakeModule) HelpSections() []core.HelpSection { return m.help }
func (m *fakeModule) StatusItems() []core.StatusItem   { return m.status }

// page returns the most recently built instance for a pattern.
func (m *fakeModule) page(tb testing.TB, pattern string) *fakePage {
	tb.Helper()
	p, ok := m.built[pattern]
	if !ok {
		tb.Fatalf("pattern %q was never built", pattern)
	}
	return p
}

func (m *fakeModule) addDialogSpec(specs ...core.DialogSpec) *fakeModule {
	m.dialogs = append(m.dialogs, specs...)
	return m
}

func (m *fakeModule) addStatus(items ...core.StatusItem) *fakeModule {
	m.status = append(m.status, items...)
	return m
}

func (m *fakeModule) addPage(pattern, title string, mutate func(*fakePage)) *fakeModule {
	if m.built == nil {
		m.built = map[string]*fakePage{}
	}
	m.pages = append(m.pages, core.PageRegistration{
		Pattern: pattern,
		Title:   title,
		Factory: func(core.PageCtx, map[string]string) core.Page {
			p := newFakePage(pattern, title)
			if mutate != nil {
				mutate(p)
			}
			m.built[pattern] = p
			return p
		},
	})
	return m
}

// fakeDialog is a modal whose identity and input the test keeps a handle on.
type fakeDialog struct {
	id       string
	cmd      func() tea.Msg
	width    int
	height   int
	keysSeen []string
	cursor   *tea.Cursor

	// setSizeCount records how many times the dialog was sized, so a test can
	// assert that sizing happens in Update rather than during View.
	setSizeCount int

	// pasteCount and otherCount record what reached the dialog, so a test can
	// assert what a modal owns and what it must not be handed.
	pasteCount int
	otherCount int

	theme core.Theme
}

func (d *fakeDialog) SetTheme(t core.Theme) { d.theme = t }

func (d *fakeDialog) Update(msg tea.Msg) tea.Cmd {
	switch msg.(type) {
	case tea.MouseMsg, core.LayerHitMsg:
		// Mirrors DialogManager.Update: pointer traffic is dropped while a
		// dialog is open, so a test that counted it would be asserting a lie.
	default:
		d.otherCount++
	}

	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		d.keysSeen = append(d.keysSeen, msg.String())
	case tea.PasteMsg, tea.PasteStartMsg, tea.PasteEndMsg, tea.KeyReleaseMsg:
		d.pasteCount++
		_ = msg
	}
	if d.cmd != nil {
		return func() tea.Msg { return d.cmd() }
	}
	return nil
}

func (d *fakeDialog) View() string {
	// Width must stay under the frame for the overlay to be visible at any
	// tested size.
	return strings.Join([]string{
		"┌" + strings.Repeat("─", 14) + "┐",
		"│ " + d.id + "        │",
		"└" + strings.Repeat("─", 14) + "┘",
	}, "\n")
}

func (d *fakeDialog) SetSize(width, height int) {
	d.width, d.height = width, height
	d.setSizeCount++
}

// DialogCursor reports a position relative to the dialog's own content, which
// the manager turns into a screen position by adding the centered offset.
func (d *fakeDialog) DialogCursor() *tea.Cursor { return d.cursor }

// --- helpers ---

func newTestApp(tb testing.TB, initial string, mods ...*fakeModule) *App {
	tb.Helper()

	modules := make([]core.Module, 0, len(mods))
	for _, m := range mods {
		modules = append(modules, m)
	}
	app, err := New(Options{Modules: modules, InitialPath: initial})
	if err != nil {
		tb.Fatalf("New: %v", err)
	}
	app.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	return app
}

// send drives Update, resolves the returned command chain, then assembles a
// frame. The View call is load-bearing: absolute layer offsets are recorded
// while the frame is assembled, and the cursor and hit-test tests read them
// back from the next View. Chain resolution is cmdtest's job — navigation and
// dialog commands both nest (show → relayout, Run → CloseDialog) and the shell
// returns a tea.Sequence, so an unresolved chain is an invisible no-op.
func send(tb testing.TB, a *App, msgs ...tea.Msg) {
	tb.Helper()

	cmdtest.Run(tb, a, msgs...)
	a.View()
}

// press builds a KeyPressMsg and asserts its terminal spelling, so a test that
// asks for "ctrl+k" can never silently send something else.
func press(tb testing.TB, want string, k tea.Key) tea.KeyPressMsg {
	tb.Helper()

	msg := tea.KeyPressMsg(k)
	if got := msg.String(); got != want {
		tb.Fatalf("key %q synthesizes as %q", want, got)
	}
	return msg
}

var (
	keyA      = func(tb testing.TB) tea.KeyPressMsg { return press(tb, "a", tea.Key{Code: 'a'}) }
	keyP      = func(tb testing.TB) tea.KeyPressMsg { return press(tb, "p", tea.Key{Code: 'p'}) }
	keyQ      = func(tb testing.TB) tea.KeyPressMsg { return press(tb, "q", tea.Key{Code: 'q'}) }
	keyEnter  = func(tb testing.TB) tea.KeyPressMsg { return press(tb, "enter", tea.Key{Code: tea.KeyEnter}) }
	keyEsc    = func(tb testing.TB) tea.KeyPressMsg { return press(tb, "esc", tea.Key{Code: tea.KeyEsc}) }
	keyDown   = func(tb testing.TB) tea.KeyPressMsg { return press(tb, "down", tea.Key{Code: tea.KeyDown}) }
	keyCtrlC  = func(tb testing.TB) tea.KeyPressMsg { return press(tb, "ctrl+c", tea.Key{Code: 'c', Mod: tea.ModCtrl}) }
	keyCtrlD  = func(tb testing.TB) tea.KeyPressMsg { return press(tb, "ctrl+d", tea.Key{Code: 'd', Mod: tea.ModCtrl}) }
	keyCtrlK  = func(tb testing.TB) tea.KeyPressMsg { return press(tb, "ctrl+k", tea.Key{Code: 'k', Mod: tea.ModCtrl}) }
	keyCtrlE  = func(tb testing.TB) tea.KeyPressMsg { return press(tb, "ctrl+e", tea.Key{Code: 'e', Mod: tea.ModCtrl}) }
	keyCtrlSp = func(tb testing.TB) tea.KeyPressMsg {
		return press(tb, "ctrl+space", tea.Key{Code: tea.KeySpace, Mod: tea.ModCtrl})
	}
	keyHelp = func(tb testing.TB) tea.KeyPressMsg {
		return press(tb, "ctrl+shift+/", tea.Key{Code: '/', Mod: tea.ModCtrl | tea.ModShift})
	}
	keyBack = func(tb testing.TB) tea.KeyPressMsg {
		return press(tb, "alt+left", tea.Key{Code: tea.KeyLeft, Mod: tea.ModAlt})
	}
	keyFwd = func(tb testing.TB) tea.KeyPressMsg {
		return press(tb, "alt+right", tea.Key{Code: tea.KeyRight, Mod: tea.ModAlt})
	}
)

// isQuit reports whether a command is the program-exit signal.
func isQuit(tb testing.TB, cmd tea.Cmd) bool {
	tb.Helper()
	if cmd == nil {
		return false
	}
	_, ok := cmd().(tea.QuitMsg)
	return ok
}

// updateQuit is the one place that calls Update without draining, for the tests
// that assert on the returned command itself.
func updateQuit(tb testing.TB, a *App, msg tea.Msg) bool {
	tb.Helper()
	return isQuit(tb, cmdtest.Once(tb, a, msg))
}

func dialogSpec(id, binding string, out func() tea.Msg) (core.DialogSpec, *fakeDialog) {
	d := &fakeDialog{id: id, cmd: out, theme: core.DefaultTheme()}
	return core.DialogSpec{
		ID:      id,
		Binding: key.NewBinding(key.WithKeys(binding)),
		New:     func(t core.Theme) core.Dialog { d.theme = t; return d },
	}, d
}

// click routes a pointer event the way the terminal does: through the view's
// OnMouse closure, so the compositor hit-test and the relative-coordinate math
// are exercised rather than bypassed.
func click(tb testing.TB, a *App, x, y int) tea.Msg {
	tb.Helper()

	view := a.View()
	if view.OnMouse == nil {
		tb.Fatal("view has no OnMouse handler")
	}
	cmd := view.OnMouse(tea.MouseClickMsg{Button: tea.MouseLeft, X: x, Y: y})
	if cmd == nil {
		return nil
	}
	return cmd()
}

// --- construction ---

func TestNewResolvesInitialPath(t *testing.T) {
	mod := (&fakeModule{name: "m"}).
		addPage(patternHome, "home", nil).
		addPage(patternRecords, "records", nil).
		addPage(patternRecordsP, "record", nil)

	tests := []struct {
		name    string
		initial string
		pattern string
		params  map[string]string
	}{
		{name: "empty defaults to the shell route", initial: "", pattern: patternHome},
		{name: "explicit path", initial: "rec", pattern: patternRecords},
		{name: "params resolve", initial: "rec/7", pattern: patternRecordsP, params: map[string]string{"id": "7"}},
		{name: "surrounding slashes are tolerated", initial: "/rec/", pattern: patternRecords},
		{
			name:    "unknown falls back to not-found",
			initial: "nope/deep/here",
			pattern: core.NotFound,
			params:  map[string]string{"path": "nope~deep~here"},
		},
		{name: "single bad segment still renders a page", initial: "nope", pattern: core.NotFound, params: map[string]string{"path": "nope"}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			app := newTestApp(t, tc.initial, mod)

			route := app.ActiveRoute()
			if route.Pattern != tc.pattern {
				t.Fatalf("pattern = %q, want %q", route.Pattern, tc.pattern)
			}
			for k, want := range tc.params {
				if got := route.Params[k]; got != want {
					t.Errorf("param %q = %q, want %q", k, got, want)
				}
			}
			if app.ActivePage() == nil {
				t.Fatal("no active page")
			}
		})
	}
}

func TestNewRejectsBadRegistration(t *testing.T) {
	dup := (&fakeModule{name: "dup"}).
		addPage(patternHome, "one", nil).
		addPage(patternHome, "two", nil)
	if _, err := New(Options{Modules: []core.Module{dup}}); err == nil {
		t.Fatal("duplicate pattern: expected an error")
	}

	noFactory := &fakeModule{name: "nil"}
	noFactory.pages = append(noFactory.pages, core.PageRegistration{Pattern: "x", Title: "x"})
	if _, err := New(Options{Modules: []core.Module{noFactory}}); err == nil {
		t.Fatal("nil factory: expected an error")
	}

	malformed := (&fakeModule{name: "bad"}).addPage("a/:x/:x", "dup param", nil)
	if _, err := New(Options{Modules: []core.Module{malformed}}); err == nil {
		t.Fatal("duplicate param name: expected an error")
	}
}

func TestInitRequestsBackgroundColorAndInitsPage(t *testing.T) {
	mod := (&fakeModule{name: "m"}).addPage(patternHome, "home", nil)
	app, err := New(Options{Modules: []core.Module{mod}, InitialPath: patternHome})
	if err != nil {
		t.Fatal(err)
	}

	cmd := app.Init()
	if cmd == nil {
		t.Fatal("Init returned no command")
	}
	if mod.page(t, patternHome).initCount != 1 {
		t.Fatalf("page Init ran %d times, want 1", mod.page(t, patternHome).initCount)
	}

	// The background report re-derives the theme rather than being swallowed.
	send(t, app, tea.BackgroundColorMsg{Color: color.White})
	if app.theme.IsDark() {
		t.Error("theme did not follow the reported light background")
	}
	app.Update(tea.BackgroundColorMsg{Color: color.Black})
	app.View()
}

// --- navigation ---

func TestNavigateSwitchesPage(t *testing.T) {
	mod := (&fakeModule{name: "m"}).
		addPage(patternHome, "home", nil).
		addPage(patternRecords, "records", nil)

	app := newTestApp(t, patternHome, mod)
	send(t, app, core.NavigateMsg{Path: patternRecords})

	if got := app.ActiveRoute().Pattern; got != patternRecords {
		t.Fatalf("pattern = %q, want %q", got, patternRecords)
	}
	page := mod.page(t, patternRecords)
	if app.ActivePage() != core.Page(page) {
		t.Fatal("active page is not the page the factory built")
	}
	// Navigation re-sends the size so the new page can lay itself out.
	if page.width != 80 {
		t.Fatalf("page width = %d, want 80", page.width)
	}
}

func TestRetainedPageRunsInitOnce(t *testing.T) {
	mod := (&fakeModule{name: "m"}).
		addPage(patternHome, "home", nil).
		addPage(patternRecords, "records", nil)

	app := newTestApp(t, patternHome, mod)
	send(t, app, core.NavigateMsg{Path: patternRecords})

	page := mod.page(t, patternRecords)
	if page.initCount != 1 {
		t.Fatalf("Init ran %d times on first visit, want 1", page.initCount)
	}

	send(t, app, core.NavigateMsg{Path: patternHome}, core.BackMsg{})

	if page.initCount != 1 {
		t.Errorf("Init re-ran on a retained page: %d times", page.initCount)
	}
	if got := app.ActiveRoute().Pattern; got != patternRecords {
		t.Errorf("back landed on %q, want %q", got, patternRecords)
	}
}

func TestParamsArePageIdentity(t *testing.T) {
	mod := (&fakeModule{name: "m"}).
		addPage(patternHome, "home", nil).
		addPage(patternRecordsP, "record", nil)

	app := newTestApp(t, patternHome, mod)

	send(t, app, core.NavigateMsg{Path: patternRecordsP, Params: map[string]string{"id": "abc"}})
	first := mod.page(t, patternRecordsP)
	if got := app.ActiveRoute().Params["id"]; got != "abc" {
		t.Fatalf("param id = %q, want abc", got)
	}

	send(t, app, core.NavigateMsg{Path: patternRecordsP, Params: map[string]string{"id": "def"}})
	second := mod.page(t, patternRecordsP)
	if first == second {
		t.Fatal("two params shared one page instance: draft state would leak between them")
	}

	send(t, app, core.BackMsg{})
	// The double only tracks the most recently built page, so the retained
	// instance is asserted through the shell rather than back through the map.
	if app.ActivePage() != core.Page(first) {
		t.Error("back did not restore the first instance")
	}
}

func TestNavigateAndBackAreNotForwardLeaks(t *testing.T) {
	mod := (&fakeModule{name: "m"}).
		addPage(patternHome, "home", nil).
		addPage(patternRecords, "records", nil)

	app := newTestApp(t, patternHome, mod)
	send(t, app, core.NavigateMsg{Path: patternRecords})

	for range 6 {
		send(t, app, keyBack(t))
	}
	if got := app.ActiveRoute().Pattern; got != patternHome {
		t.Fatalf("back stopped at %q, want %q", got, patternHome)
	}
	for range 6 {
		send(t, app, keyFwd(t))
	}
	if got := app.ActiveRoute().Pattern; got != patternRecords {
		t.Fatalf("forward stopped at %q, want %q", got, patternRecords)
	}

	// Branching from the start discards forward history.
	send(t, app, keyBack(t))
	send(t, app, core.NavigateMsg{Path: patternHome})
	send(t, app, keyFwd(t))
	if got := app.ActiveRoute().Pattern; got != patternHome {
		t.Errorf("branch left forward history: landed on %q, want %q", got, patternHome)
	}
}

func TestNavigateToCurrentPathIsIdempotent(t *testing.T) {
	mod := (&fakeModule{name: "m"}).addPage(patternHome, "home", nil)

	app := newTestApp(t, patternHome, mod)
	for range 3 {
		send(t, app, core.NavigateMsg{Path: patternHome})
	}
	if got := app.ActiveRoute().Pattern; got != patternHome {
		t.Fatalf("pattern = %q", got)
	}
	send(t, app, keyBack(t))
	if got := app.ActiveRoute().Pattern; got != patternHome {
		t.Errorf("repeat navigation grew history: back landed on %q, want %q", got, patternHome)
	}
}

// --- key scope order ---

func TestQuitKeysQuitWhenNoEditorHoldsThem(t *testing.T) {
	tests := []struct {
		name string
		key  func(testing.TB) tea.KeyPressMsg
		want bool
	}{
		{name: "q", key: keyQ, want: true},
		{name: "ctrl+c", key: keyCtrlC, want: true},
		{name: "ctrl+d", key: keyCtrlD, want: true},
		{name: "ctrl+e is not a quit", key: keyCtrlE, want: false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			mod := (&fakeModule{name: "m"}).addPage(patternHome, "home", nil)
			app := newTestApp(t, patternHome, mod)

			if got := updateQuit(t, app, tc.key(t)); got != tc.want {
				t.Fatalf("quit = %v, want %v", got, tc.want)
			}
		})
	}
}

// The #1 predictable bug: bubbles' textarea claims plain q, ctrl+d, and ctrl+k.
// A page that reports a focused editor must own those keys outright.
func TestFocusedEditorClaimsShellAliases(t *testing.T) {
	tests := []struct {
		name string
		key  func(testing.TB) tea.KeyPressMsg
		want bool
	}{
		{name: "q goes to the editor", key: keyQ, want: false},
		{name: "ctrl+d goes to the editor", key: keyCtrlD, want: false},
		{name: "ctrl+k goes to the editor", key: keyCtrlK, want: false},
		// ctrl+c is claimed by nothing, so it stays the escape hatch.
		{name: "ctrl+c still quits", key: keyCtrlC, want: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			mod := (&fakeModule{name: "m"}).addPage(patternHome, "home", func(p *fakePage) {
				p.editorSet = true
				p.editor = true
			})
			app := newTestApp(t, patternHome, mod)

			if got := updateQuit(t, app, tc.key(t)); got != tc.want {
				t.Fatalf("quit = %v, want %v", got, tc.want)
			}
		})
	}

	t.Run("editor owns keys the shell also binds", func(t *testing.T) {
		mod := (&fakeModule{name: "m"}).addPage(patternHome, "home", func(p *fakePage) {
			p.editorSet = true
			p.editor = true
		})
		app := newTestApp(t, patternHome, mod)
		page := mod.page(t, patternHome)

		send(t, app, keyCtrlK(t), keyQ(t), keyCtrlD(t))

		for _, want := range []string{"ctrl+k", "q", "ctrl+d"} {
			if !slices.Contains(page.keysSeen, want) {
				t.Errorf("editor never saw %q: %v", want, page.keysSeen)
			}
		}
		if app.DialogID() != "" {
			t.Errorf("ctrl+k opened %q while the editor was focused", app.DialogID())
		}
	})
}

// ctrl+space is claimed by nothing, so the palette opens from any scope; ctrl+k
// is its alias and only works with no focused editor.
func TestPaletteOpensFromEveryScope(t *testing.T) {
	for _, focused := range []bool{false, true} {
		t.Run(map[bool]string{true: "editor focused", false: "no editor"}[focused], func(t *testing.T) {
			mod := (&fakeModule{name: "m"}).addPage(patternHome, "home", func(p *fakePage) {
				p.editorSet = true
				p.editor = focused
			})
			app := newTestApp(t, patternHome, mod)

			send(t, app, keyCtrlSp(t))
			if app.DialogID() != "palette" {
				t.Fatalf("dialog = %q, want palette", app.DialogID())
			}
			// Same key again toggles it closed.
			send(t, app, keyCtrlSp(t))
			if app.DialogID() != "" {
				t.Fatalf("ctrl+space did not toggle closed: %q", app.DialogID())
			}
		})
	}

	t.Run("ctrl+k alias only without an editor", func(t *testing.T) {
		for _, focused := range []bool{false, true} {
			mod := (&fakeModule{name: "m"}).addPage(patternHome, "home", func(p *fakePage) {
				p.editorSet = true
				p.editor = focused
			})
			app := newTestApp(t, patternHome, mod)

			send(t, app, keyCtrlK(t))
			if focused {
				if app.DialogID() != "" {
					t.Errorf("ctrl+k opened %q over a focused editor", app.DialogID())
				}
				continue
			}
			if app.DialogID() != "palette" {
				t.Errorf("ctrl+k opened %q, want palette", app.DialogID())
			}
		}
	})
}

// A page that declares a binding owns it, ahead of the shell's aliases.
func TestPageBindingsWinOverShellAliases(t *testing.T) {
	mod := (&fakeModule{name: "m"}).addPage(patternHome, "home", func(p *fakePage) {
		p.declared = []key.Binding{
			key.NewBinding(key.WithKeys("q", "down", "l")),
		}
	})
	app := newTestApp(t, patternHome, mod)
	page := mod.page(t, patternHome)

	if updateQuit(t, app, keyQ(t)) {
		t.Error("q quit despite the page declaring it")
	}
	send(t, app, keyQ(t), keyDown(t))
	if !slices.Contains(page.keysSeen, "q") {
		t.Errorf("page never saw q: %v", page.keysSeen)
	}
}

func TestHelpOpensButHelpKeyIsExplicit(t *testing.T) {
	mod := (&fakeModule{name: "m"}).addPage(patternHome, "home", nil)
	app := newTestApp(t, patternHome, mod)

	send(t, app, keyHelp(t))
	if got := app.DialogID(); got != "help" {
		t.Fatalf("dialog = %q, want help", got)
	}
	send(t, app, keyEsc(t))

	// Bare "/" is a page key, not help: terminals deliver ctrl+? as ctrl+/.
	send(t, app, press(t, "/", tea.Key{Code: '/'}))
	if got := app.DialogID(); got != "" {
		t.Errorf("bare / opened %q, want nothing", got)
	}
}

// While a dialog is open it consumes everything: the page sees no keys, and no
// other dialog opens on top of it (nesting is an explicit non-goal).
func TestOpenDialogConsumesAllInput(t *testing.T) {
	spec, dlg := dialogSpec("pick", "p", nil)
	mod := (&fakeModule{name: "m"}).
		addPage(patternHome, "home", nil).
		addDialogSpec(spec)

	app := newTestApp(t, patternHome, mod)
	page := mod.page(t, patternHome)

	send(t, app, keyP(t))
	if app.DialogID() != "pick" {
		t.Fatalf("dialog = %q, want pick", app.DialogID())
	}

	send(t, app, keyQ(t), keyDown(t), keyA(t))
	if len(page.keysSeen) != 0 {
		t.Errorf("page received keys while a dialog was open: %v", page.keysSeen)
	}
	if !slices.Contains(dlg.keysSeen, "q") {
		t.Errorf("dialog did not consume q: %v", dlg.keysSeen)
	}

	// ctrl+? and the palette cannot stack on an open dialog.
	send(t, app, keyHelp(t))
	if got := app.DialogID(); got != "pick" {
		t.Errorf("help stacked over the open dialog: %q", got)
	}

	// esc closes it, and the page gets its keys back.
	send(t, app, keyEsc(t))
	if app.DialogID() != "" {
		t.Fatalf("esc left %q open", app.DialogID())
	}
	send(t, app, keyDown(t))
	if !slices.Contains(page.keysSeen, "down") {
		t.Errorf("page stayed starved after close: %v", page.keysSeen)
	}
}

// --- dialog lifecycle ---

func TestDialogSameKeyTogglesAndEscCloses(t *testing.T) {
	spec, _ := dialogSpec("pick", "p", nil)
	mod := (&fakeModule{name: "m"}).
		addPage(patternHome, "home", nil).
		addDialogSpec(spec)

	app := newTestApp(t, patternHome, mod)

	send(t, app, keyP(t))
	send(t, app, keyP(t))
	if got := app.DialogID(); got != "" {
		t.Fatalf("re-press left %q open, want closed", got)
	}

	send(t, app, keyP(t), keyEsc(t))
	if got := app.DialogID(); got != "" {
		t.Fatalf("esc left %q open", got)
	}

	// ctrl+c remains the escape hatch while a dialog is open.
	send(t, app, keyP(t))
	if !updateQuit(t, app, keyCtrlC(t)) {
		t.Error("ctrl+c did not quit with a dialog open")
	}
}

// One dialog at a time: a second open is a no-op, not a stack.
func TestDialogManagerKeepsOne(t *testing.T) {
	first, _ := dialogSpec("first", "p", nil)
	second, _ := dialogSpec("second", "s", nil)
	mod := (&fakeModule{name: "m"}).
		addPage(patternHome, "home", nil).
		addDialogSpec(first).
		addDialogSpec(second)

	app := newTestApp(t, patternHome, mod)

	send(t, app,
		core.OpenDialogMsg{ID: "first"},
		core.OpenDialogMsg{ID: "second"},
	)
	if got := app.DialogID(); got != "first" {
		t.Fatalf("dialog = %q, want first", got)
	}

	send(t, app, core.CloseDialogMsg{})
	send(t, app, core.OpenDialogMsg{ID: "second"})
	if got := app.DialogID(); got != "second" {
		t.Fatalf("after close, dialog = %q, want second", got)
	}
}

func TestUnknownDialogIDIsIgnored(t *testing.T) {
	mod := (&fakeModule{name: "m"}).addPage(patternHome, "home", nil)
	app := newTestApp(t, patternHome, mod)

	send(t, app, core.OpenDialogMsg{ID: "nope"})
	if got := app.DialogID(); got != "" {
		t.Fatalf("unknown id opened %q", got)
	}
}

// The chat page blurs its textarea for a dialog and restores it after.
func TestFocusIsSuspendedAndRestored(t *testing.T) {
	mod := (&fakeModule{name: "m"}).addPage(patternHome, "home", func(p *fakePage) {
		p.editorSet = true
		p.editor = true
	})
	app := newTestApp(t, patternHome, mod)
	page := mod.page(t, patternHome)

	send(t, app, core.OpenDialogMsg{ID: "palette"})
	if page.HasFocusedEditor() {
		t.Error("editor kept focus while a dialog was open")
	}

	send(t, app, core.CloseDialogMsg{})
	if !page.HasFocusedEditor() {
		t.Error("focus was not restored after the dialog closed")
	}
}

func TestNavigateClosesDialog(t *testing.T) {
	spec, _ := dialogSpec("pick", "p", nil)
	mod := (&fakeModule{name: "m"}).
		addPage(patternHome, "home", nil).
		addPage(patternRecords, "records", nil).
		addDialogSpec(spec)

	app := newTestApp(t, patternHome, mod)

	send(t, app, keyP(t))
	send(t, app, core.NavigateMsg{Path: patternRecords})

	if got := app.DialogID(); got != "" {
		t.Fatalf("dialog %q survived navigation", got)
	}
}

// A dialog command that navigates must not have the navigation swallowed by the
// dialog's own close.
func TestDialogCommandCanDriveNavigation(t *testing.T) {
	spec, _ := dialogSpec("pick", "p", func() tea.Msg {
		return core.NavigateMsg{Path: patternRecords}
	})
	mod := (&fakeModule{name: "m"}).
		addPage(patternHome, "home", nil).
		addPage(patternRecords, "records", nil).
		addDialogSpec(spec)

	app := newTestApp(t, patternHome, mod)

	send(t, app, keyP(t), keyEnter(t))

	if got := app.ActiveRoute().Pattern; got != patternRecords {
		t.Fatalf("pattern = %q, want %q", got, patternRecords)
	}
	if got := app.DialogID(); got != "" {
		t.Fatalf("dialog %q survived the navigation", got)
	}
}

func TestDialogReceivesFrameSize(t *testing.T) {
	spec, dlg := dialogSpec("pick", "p", nil)
	mod := (&fakeModule{name: "m"}).
		addPage(patternHome, "home", nil).
		addDialogSpec(spec)

	app := newTestApp(t, patternHome, mod)
	send(t, app, keyP(t))

	if dlg.width != 80 || dlg.height != 24 {
		t.Errorf("dialog sized %dx%d, want 80x24", dlg.width, dlg.height)
	}
}

// --- pointer routing ---

func TestClickRoutesByLayerIDWithRelativeCoords(t *testing.T) {
	mod := (&fakeModule{name: "m"}).addPage(patternHome, "home", func(p *fakePage) {
		p.oneLayer = true
	})
	app := newTestApp(t, patternHome, mod)
	page := mod.page(t, patternHome)

	// The header is measured, so the page area begins below it rather than at
	// a hardcoded row. Click inside the page layer.
	view := app.View()
	headerBottom := 1
	msg := click(t, app, 2, headerBottom)
	if msg == nil {
		t.Fatalf("no hit at the top of the page area; view height %d", len(strings.Split(view.Content, "\n")))
	}

	hit, ok := msg.(core.LayerHitMsg)
	if !ok {
		t.Fatalf("click produced %T, want core.LayerHitMsg", msg)
	}
	if hit.ID != "page."+patternHome {
		t.Fatalf("hit layer = %q, want %q", hit.ID, "page."+patternHome)
	}

	send(t, app, msg)
	if page.hitCount != 1 || page.hitLayer != hit.ID {
		t.Fatalf("page got %d hits on %q, want 1 on %q", page.hitCount, page.hitLayer, hit.ID)
	}
	if page.hitRelX != 2 {
		t.Errorf("relX = %d, want 2", page.hitRelX)
	}
}

// Consume-all parity: with a dialog open, every other layer loses its ID, so a
// click anywhere can only hit the overlay — and the overlay takes no pointer
// actions in this phase, so the page must see nothing.
func TestClickWhileDialogOpenReachesNoPage(t *testing.T) {
	spec, _ := dialogSpec("pick", "p", nil)
	mod := (&fakeModule{name: "m"}).
		addPage(patternHome, "home", func(p *fakePage) { p.oneLayer = true }).
		addDialogSpec(spec)

	app := newTestApp(t, patternHome, mod)
	page := mod.page(t, patternHome)

	send(t, app, keyP(t))

	for _, xy := range [][2]int{{0, 0}, {2, 1}, {5, 12}} {
		if msg := click(t, app, xy[0], xy[1]); msg != nil {
			if hit, ok := msg.(core.LayerHitMsg); ok && hit.ID == core.LayerOverlay {
				continue
			}
			t.Errorf("click at %v produced %v, want the overlay or nothing", xy, msg)
		}
	}

	send(t, app, click(t, app, 2, 5))
	if page.hitCount != 0 {
		t.Errorf("page handled %d pointer events under an open dialog", page.hitCount)
	}
}

func TestRawMouseMessagesAreSwallowed(t *testing.T) {
	mod := (&fakeModule{name: "m"}).addPage(patternHome, "home", func(p *fakePage) {
		p.oneLayer = true
	})
	app := newTestApp(t, patternHome, mod)
	page := mod.page(t, patternHome)

	// The terminal delivers raw mouse too; routing is the hit-test path only.
	send(t, app, tea.MouseClickMsg{Button: tea.MouseLeft, X: 2, Y: 2})
	if page.hitCount != 0 {
		t.Errorf("raw mouse drove the page %d times, want 0", page.hitCount)
	}
}

// --- cursor ---

// A page reports a cursor relative to one of its own layers; the shell adds that
// layer's absolute position. GetLayer X/Y are parent-relative and unusable here,
// which is why core.Offsets records positions during frame assembly.
func TestPageCursorResolvesToAbsoluteFramePosition(t *testing.T) {
	mod := (&fakeModule{name: "m"}).addPage(patternHome, "home", func(p *fakePage) {
		p.oneLayer = true
		p.cursorID = "page." + patternHome
		p.cursor = tea.NewCursor(3, 0)
	})
	app := newTestApp(t, patternHome, mod)

	view := app.View()
	if view.Cursor == nil {
		t.Fatal("no cursor on the frame")
	}
	if view.Cursor.X != 3 {
		t.Errorf("cursor X = %d, want 3", view.Cursor.X)
	}
	// One row of header sits above the page area, so Y must be past 0.
	if view.Cursor.Y < 1 {
		t.Errorf("cursor Y = %d, want a page row below the header", view.Cursor.Y)
	}
}

func TestStackedPageCursorLandsOnItsOwnLayer(t *testing.T) {
	mod := (&fakeModule{name: "m"}).addPage(patternHome, "home", func(p *fakePage) {
		p.cursorID = "title." + patternHome
		p.cursor = tea.NewCursor(0, 0)
	})
	app := newTestApp(t, patternHome, mod)

	view := app.View()
	if view.Cursor == nil {
		t.Fatal("no cursor on the frame")
	}
	// The second layer sits below the first, so its absolute Y must be deeper
	// than the first layer's row.
	if view.Cursor.Y < 2 {
		t.Errorf("cursor Y = %d, want the second stacked layer", view.Cursor.Y)
	}
}

func TestUnknownCursorLayerIsIgnored(t *testing.T) {
	mod := (&fakeModule{name: "m"}).addPage(patternHome, "home", func(p *fakePage) {
		p.cursorID = "no.such.layer"
		p.cursor = tea.NewCursor(1, 1)
	})
	app := newTestApp(t, patternHome, mod)

	if c := app.View().Cursor; c != nil {
		t.Errorf("unknown layer produced a cursor at %+v", c)
	}
}

// An open dialog owns the cursor: it sits at the centered overlay, not at the
// page's declared position.
func TestDialogCursorWinsOverPageCursor(t *testing.T) {
	spec, dlg := dialogSpec("pick", "p", nil)
	dlg.cursor = tea.NewCursor(2, 1)
	mod := (&fakeModule{name: "m"}).
		addPage(patternHome, "home", func(p *fakePage) {
			p.cursorID = "page." + patternHome
			p.cursor = tea.NewCursor(1, 0)
		}).
		addDialogSpec(spec)

	app := newTestApp(t, patternHome, mod)
	before := app.View().Cursor
	if before == nil || before.Y != 1 {
		t.Fatalf("page cursor = %+v, want Y 1", before)
	}

	send(t, app, keyP(t))
	after := app.View().Cursor
	if after == nil {
		t.Fatal("no cursor with a dialog open")
	}
	if after == before {
		t.Fatal("the page cursor survived the dialog")
	}
	// The overlay is centered, so its cursor is well below the page row.
	if after.Y < 4 {
		t.Errorf("dialog cursor Y = %d, want a centered offset", after.Y)
	}

	send(t, app, keyEsc(t))
	if back := app.View().Cursor; back == nil || back.Y != 1 {
		t.Errorf("page cursor %+v did not return after close", back)
	}
}

// --- folded contributions ---

func TestStatusItemsRenderInOrderIntoTheBar(t *testing.T) {
	mod := (&fakeModule{name: "m"}).
		addPage(patternHome, "home", nil).
		addStatus(core.StatusItem{ID: "late", Order: 20, Render: func(core.Theme) string { return "second" }}).
		addStatus(core.StatusItem{ID: "early", Order: -5, Render: func(core.Theme) string { return "first" }}).
		addStatus(core.StatusItem{ID: "blank", Order: 0, Render: func(core.Theme) string { return "" }})

	app := newTestApp(t, patternHome, mod)
	content := goldentest.Normalize(app.View().Content)

	if !strings.Contains(content, "first") || !strings.Contains(content, "second") {
		t.Fatalf("status bar missing contributions:\n%s", content)
	}
	if strings.Contains(content, "blank") {
		t.Errorf("empty status rendered:\n%s", content)
	}
	if strings.Index(content, "first") > strings.Index(content, "second") {
		t.Errorf("status order wrong (Order -5 then 20 expected):\n%s", content)
	}
}

func TestSetStatusAndErrSurfaceInTheStatusBar(t *testing.T) {
	errFixture := errors.New("fixture failed")

	mod := (&fakeModule{name: "m"}).addPage(patternHome, "home", nil)
	app := newTestApp(t, patternHome, mod)

	send(t, app, core.SetStatusMsg{Text: "saved mock"})
	if content := goldentest.Normalize(app.View().Content); !strings.Contains(content, "saved mock") {
		t.Errorf("status message absent from:\n%s", content)
	}

	send(t, app, core.ErrMsg{Err: errFixture})
	if content := goldentest.Normalize(app.View().Content); !strings.Contains(content, "fixture failed") {
		t.Errorf("error absent from:\n%s", content)
	}
}

const patternTitle = "long ▸ breadcrumb ▸ path ▸ that ▸ wraps ▸ around ▸ for ▸ sure"

// Chrome height is measured, so a taller header must not desync the page area.
func TestMeasuredHeaderGrowthKeepsPageAreaCorrect(t *testing.T) {
	mod := (&fakeModule{name: "m"}).
		addPage(patternHome, patternTitle, nil)

	app := newTestApp(t, patternHome, mod)
	send(t, app, tea.WindowSizeMsg{Width: 20, Height: 12})

	view := app.View()
	lines := strings.Split(view.Content, "\n")
	if len(lines) > 12 {
		t.Fatalf("frame is %d rows tall, want at most 12", len(lines))
	}
	if !strings.Contains(goldentest.Normalize(view.Content), "home") {
		t.Errorf("page content lost when the header grew:\n%s", view.Content)
	}
}

func TestTinyFrameStillRenders(t *testing.T) {
	mod := (&fakeModule{name: "m"}).
		addPage(patternHome, "home", nil)

	app := newTestApp(t, patternHome, mod)
	for _, size := range []tea.WindowSizeMsg{
		{Width: 1, Height: 1}, {Width: 4, Height: 3}, {Width: 0, Height: 0},
	} {
		send(t, app, size)
		send(t, app, keyCtrlSp(t))
		send(t, app, keyHelp(t))
		send(t, app, keyEsc(t))
	}
}

func TestPageSizeForwardedOnResize(t *testing.T) {
	mod := (&fakeModule{name: "m"}).addPage(patternHome, "home", nil)
	app := newTestApp(t, patternHome, mod)
	page := mod.page(t, patternHome)

	send(t, app, tea.WindowSizeMsg{Width: 120, Height: 40})
	if page.width != 120 {
		t.Errorf("page width = %d, want 120", page.width)
	}

	// A page is nested inside chrome, so it must receive the page area rather
	// than the window: forwarding the full height makes every page exactly
	// chrome-height too tall, and the frame then overflows.
	if page.height >= 40 {
		t.Errorf("page height = %d, want less than the window height of 40", page.height)
	}
	if page.height < 1 {
		t.Errorf("page height = %d, want at least 1", page.height)
	}
}

// The frame is the contract: chrome plus the page has to fit the window, which
// is what every page's own layer heights depend on.
func TestFrameNeverExceedsWindow(t *testing.T) {
	for _, size := range []tea.WindowSizeMsg{
		{Width: 60, Height: 24}, {Width: 120, Height: 40}, {Width: 20, Height: 6},
	} {
		mod := (&fakeModule{name: "m"}).
			addPage(patternHome, patternTitle, nil).
			addStatus(core.StatusItem{ID: "s", Render: func(core.Theme) string { return "status text" }})
		app := newTestApp(t, patternHome, mod)

		send(t, app, size)
		if got := len(strings.Split(app.View().Content, "\n")); got > size.Height {
			t.Errorf("frame is %d lines at %dx%d, want at most %d",
				got, size.Width, size.Height, size.Height)
		}
	}
}
