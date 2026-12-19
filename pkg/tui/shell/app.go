package shell

import (
	"fmt"
	"image"
	"sort"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/verdverm/veg/pkg/tui/components/chrome"
	"github.com/verdverm/veg/pkg/tui/components/dialogs"
	"github.com/verdverm/veg/pkg/tui/components/palette"
	"github.com/verdverm/veg/pkg/tui/core"
)

// App is the shell: the only model that returns a tea.View. It owns chrome,
// routing, the dialog overlay, scoped key dispatch, and the theme. Pages are
// reached only through core.Page plus its optional capability interfaces.
type App struct {
	router *core.Router
	table  *core.RouteTable

	theme   core.Theme
	globals core.GlobalBindings

	// module contributions, folded once at construction. Help is folded here,
	// not at open time, so a module must contribute its help sections before New
	// (which is the contract: every module is registered at construction). A
	// contribution added later would be missed.
	modules     []core.Module
	dialogSpecs []core.DialogSpec
	commands    []core.Command
	help        []core.HelpSection
	status      []core.StatusItem

	dialogs core.DialogManager

	active core.Page
	// inited records which page keys have run Init, so a retained page does
	// not re-run it on every visit.
	inited map[string]bool

	width  int
	height int

	err error
	msg string
}

// Options configures the composition. New performs no I/O: everything blocking
// belongs to a module command, which is what makes the whole shell
// constructible in a pure model test.
type Options struct {
	Modules []core.Module
	// InitialPath is the route shown at startup, e.g. "home" or
	// "agent/sessions/mock-1/chat".
	InitialPath string
}

// New wires modules into the route, dialog, command, help, and status
// registries, then positions the shell at Options.InitialPath.
func New(opts Options) (*App, error) {
	table := core.NewRouteTable()
	if err := table.Add(core.NotFound, core.NotFoundPage()); err != nil {
		return nil, err
	}

	a := &App{
		table:   table,
		theme:   core.DefaultTheme(),
		globals: core.DefaultGlobalBindings(),
		modules: opts.Modules,
	}

	// The route table must be complete before the router resolves anything.
	for _, m := range a.modules {
		for _, p := range m.Pages() {
			if err := table.Add(p.Pattern, p.Factory); err != nil {
				return nil, fmt.Errorf("module %q: %w", m.Name(), err)
			}
		}
		a.dialogSpecs = append(a.dialogSpecs, m.DialogSpecs()...)
		a.commands = append(a.commands, m.Commands()...)
		a.help = append(a.help, m.HelpSections()...)
		a.status = append(a.status, m.StatusItems()...)
	}

	// Auto-generated navigation entries keep a new module reachable from the
	// palette without it writing any palette code.
	a.commands = append(a.commands, a.routeCommands()...)

	// Shell-owned dialogs come last so a module can shadow their bindings.
	a.dialogSpecs = append(a.dialogSpecs,
		palette.Spec(a),
		dialogs.HelpSpec(a.HelpSections),
	)

	a.sortStatus()
	a.help = core.FoldHelpSections(a.help, a.staticHelp())

	a.router = core.NewRouter(table, core.PageCtx{Theme: a.theme})
	if _, err := a.resolve(opts.InitialPath); err != nil {
		return nil, err
	}
	return a, nil
}

// routeCommands derives one "go to …" palette entry per registered page.
func (a *App) routeCommands() []core.Command {
	var cmds []core.Command
	for _, m := range a.modules {
		for _, p := range m.Pages() {
			if p.Title == "" {
				continue
			}
			// A pattern with params cannot be reached by path alone: there is no
			// value to substitute, so the entry would resolve to a literal ":sid"
			// session. Those routes are reached from the page that owns the ID.
			if strings.Contains(p.Pattern, ":") {
				continue
			}
			title, path := p.Title, p.Pattern
			cmds = append(cmds, core.Command{
				ID:       "goto:" + path,
				Title:    "go to " + title,
				Group:    "navigate",
				Keywords: []string{path, "open", "route"},
				Run:      core.GoTo(path, nil),
			})
		}
	}
	sort.SliceStable(cmds, func(i, j int) bool { return cmds[i].ID < cmds[j].ID })
	return cmds
}

func (a *App) staticHelp() []core.HelpSection {
	return []core.HelpSection{
		core.BindingsSection("Shell", a.globals.ShortHelp()...),
	}
}

func (a *App) sortStatus() {
	sort.SliceStable(a.status, func(i, j int) bool { return a.status[i].Order < a.status[j].Order })
}

// --- tea.Model ---

func (a *App) Init() tea.Cmd {
	return tea.Batch(tea.RequestBackgroundColor, a.initActive())
}

func (a *App) initActive() tea.Cmd {
	if a.active == nil {
		return nil
	}
	key := a.router.PageKeyOf()
	if a.inited[key] {
		return nil
	}
	if a.inited == nil {
		a.inited = make(map[string]bool)
	}
	a.inited[key] = true
	return a.active.Init()
}

func (a *App) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case nil:
		return a, nil

	case tea.BackgroundColorMsg:
		a.theme = core.NewTheme(msg.IsDark())
		// Retained pages and an open dialog each hold a Theme of their own,
		// copied in at construction, so the shell reassigning its own field
		// would leave everything downstream rendering the startup theme. The
		// push goes to every consumer that exists right now, including pages
		// nobody is looking at — a retained page is one alt+left away.
		a.router.SetTheme(a.theme)
		a.dialogs.SetTheme(a.theme)
		a.forwardTheme()
		return a, nil

	case tea.WindowSizeMsg:
		a.width = msg.Width
		a.height = msg.Height
		// The overlay is sized here rather than during View: SetSize rebuilds
		// the dialog's content, and a View that mutates is not repeatable.
		a.dialogs.SetSize(a.width, a.height)
		// A page is nested inside chrome, so the area it may draw in is smaller
		// than the window. Forwarding the full window height makes every page
		// exactly chrome-height too tall, and pages that lay out against their
		// own height (viewport + input, table + hint) then overflow the frame.
		return a, a.forwardSize()

	case tea.KeyPressMsg:
		return a.updateKey(msg)

	case tea.MouseMsg:
		// Raw mouse arrives here as well as through View.OnMouse. Routing is the
		// hit-test path only, so the raw duplicate is swallowed and a page is
		// never driven twice.
		return a, nil

	case core.LayerHitMsg:
		return a.updateHit(msg)

	case core.NavigateMsg:
		a.dialogs.Close()
		page, err := a.resolve(msg.Path, msg.Params)
		if err != nil {
			a.err = err
			return a, nil
		}
		return a, tea.Sequence(a.show(page), a.relayout())

	case core.BackMsg:
		page, ok := a.router.Back()
		if !ok {
			return a, nil
		}
		a.dialogs.Close()
		return a, tea.Sequence(a.show(page), a.relayout())

	case core.ForwardMsg:
		page, ok := a.router.Forward()
		if !ok {
			return a, nil
		}
		a.dialogs.Close()
		return a, tea.Sequence(a.show(page), a.relayout())

	case core.OpenDialogMsg:
		if spec := core.SpecForID(a.pageDialogSpecs(), msg.ID); spec != nil {
			a.openDialog(*spec)
		}
		return a, nil

	case core.CloseDialogMsg:
		a.dialogs.Close()
		return a, nil

	case core.ChooseDialogMsg:
		// A dialog's choice is handled here, synchronously, against the spec
		// registered for that ID: the owner's Select runs inside Update rather
		// than inside a command, so a module mutates its own state in the
		// ordered loop. Closing after is the shell's job.
		spec := core.SpecForID(a.pageDialogSpecs(), msg.Dialog)
		if spec == nil || !a.dialogs.IsOpen() || a.dialogs.ID() != msg.Dialog {
			return a, nil
		}
		var cmd tea.Cmd
		if spec.Select != nil {
			cmd = spec.Select(msg.Value)
		}
		a.dialogs.Close()
		return a, cmd

	case core.SetStatusMsg:
		a.msg = msg.Text
		return a, nil

	case core.ErrMsg:
		a.err = msg
		return a, nil
	}

	// Everything else is a command result or a module message. An open dialog is
	// modal, so ownership is decided by category rather than broadcast to both
	// models:
	//
	//   - user input (keys, paste, pointer, layer hits) belongs to the dialog
	//     alone. This is what a modal means, and it is why a paste can no longer
	//     land in a background textarea.
	//   - everything else — a page's own command results, ticks, module events —
	//     still reaches the page only. A picker left open must not stall a load
	//     that happens to land underneath it, and no dialog of this phase emits
	//     messages the page has any business reacting to.
	//
	// Cursor traffic is the one case that is neither category, and it is
	// contained by focus rather than by type: openDialog suspends page focus, and
	// a blurred bubbles editor ignores every message. (bubbles' first blink
	// message is an unexported type and could not be matched from here even if
	// this policy wanted to.)
	if a.dialogs.IsOpen() && core.IsUserInput(msg) {
		return a, a.dialogs.Update(msg)
	}
	return a, a.forward(msg)
}

// forwardTheme pushes the current theme to every retained page. Pages are kept
// by the router across visits, so a page that is not on screen still has to
// re-derive its styles: it renders the moment navigation lands on it.
func (a *App) forwardTheme() {
	for _, p := range a.router.Pages() {
		if r, ok := p.(core.ThemeReceiver); ok {
			r.SetTheme(a.theme)
		}
	}
}

// relayout re-sends the page area so the newly shown page sizes itself. A
// navigation message is never forwarded to a page: it addressed the shell.
func (a *App) relayout() tea.Cmd {
	w, h, ok := a.pageArea()
	if !ok {
		return nil
	}
	return func() tea.Msg {
		return tea.WindowSizeMsg{Width: w, Height: h}
	}
}

// show swaps the active page and runs its Init once. Sizing is owned by Update
// and relayout, the only paths that know the measured chrome height.
func (a *App) show(page core.Page) tea.Cmd {
	if page == nil {
		return nil
	}
	a.active = page
	return a.initActive()
}

// chromeHeight is the measured height of the header and status bars. It derives
// from the same rendered chrome View assembles, so layout and frame cannot
// drift apart.
func (a *App) chromeHeight() int {
	header := chrome.Header(a.theme, a.width, "veg", a.router.CurrentPath(), a.activeTitle())
	status := chrome.StatusBar(a.theme, a.width, a.statusStrings(), a.globals.ShortHelp())
	return lipgloss.Height(header) + lipgloss.Height(status)
}

// pageArea is the region a page may draw into: full width, window height minus
// measured chrome. ok is false before the first WindowSizeMsg.
func (a *App) pageArea() (w, h int, ok bool) {
	if a.width <= 0 || a.height <= 0 {
		return 0, 0, false
	}
	return a.width, max(1, a.height-a.chromeHeight()), true
}

// forwardSize sends the page area, not the window, to the active page.
func (a *App) forwardSize() tea.Cmd {
	w, h, ok := a.pageArea()
	if !ok || a.active == nil {
		return nil
	}
	return a.forward(tea.WindowSizeMsg{Width: w, Height: h})
}

func (a *App) forward(msg tea.Msg) tea.Cmd {
	if a.active == nil {
		return nil
	}
	_, cmd := a.active.Update(msg)
	return cmd
}

// --- routing ---

func (a *App) resolve(path string, params ...map[string]string) (core.Page, error) {
	if path == "" {
		path = DefaultRoute
	}
	var p map[string]string
	if len(params) > 0 {
		p = params[0]
	}
	page, err := a.router.NavigateOrNotFound(path, p)
	if err != nil {
		return nil, err
	}
	a.active = page
	return page, nil
}

// DefaultRoute is where the shell and the CLI land with no arguments.
const DefaultRoute = "home"

// --- key dispatch, scoped and ordered ---

// updateKey resolves input in a fixed order:
//
//  1. an open dialog consumes everything (esc closes; the opening key toggles)
//  2. global bindings no editor claims: ctrl+space, ctrl+?, ctrl+c, alt+arrows
//  3. a focused editor owns the keyboard outright
//  4. keys the page declares as its own
//  5. global bindings an editor would claim: q, ctrl+d, ctrl+k
//  6. otherwise the page still sees the message, so component input works
//
// ctrl+c quits at every scope, which is the escape hatch when a dialog or page
// swallows everything else.
func (a *App) updateKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if a.dialogs.IsOpen() {
		switch msg.String() {
		case "esc":
			a.dialogs.Close()
			return a, nil
		case "ctrl+c":
			return a, tea.Quit
		}
		if spec := core.SpecForKey(a.pageDialogSpecs(), msg); spec != nil && spec.ID == a.dialogs.ID() {
			// re-pressing the opening key toggles the dialog closed
			a.dialogs.Close()
			return a, nil
		}
		return a, a.dialogs.Update(msg)
	}

	// 2. editor-safe globals
	if core.HelpKeyMatches(msg, a.globals.Help) {
		if spec := core.SpecForID(a.pageDialogSpecs(), dialogs.HelpID); spec != nil {
			a.openDialog(*spec)
		}
		return a, nil
	}
	if key.Matches(msg, a.globals.Palette) && !core.EditorClaimed(msg, a.globals.Palette) {
		return a, a.togglePalette()
	}
	if key.Matches(msg, a.globals.Quit) && msg.String() == "ctrl+c" {
		return a, tea.Quit
	}
	if key.Matches(msg, a.globals.Back) {
		return a, func() tea.Msg { return core.BackMsg{} }
	}
	if key.Matches(msg, a.globals.Forward) {
		return a, func() tea.Msg { return core.ForwardMsg{} }
	}

	// 3. focused editor owns the keyboard
	if a.pageHasFocusedEditor() {
		return a, a.forward(msg)
	}

	// 4. page-declared bindings win over shell aliases like q / ctrl+k
	if pageMatchesBinding(a.active, msg) {
		return a, a.forward(msg)
	}

	// 5. editor-claimed globals
	switch {
	case key.Matches(msg, a.globals.Quit):
		return a, tea.Quit
	case key.Matches(msg, a.globals.Palette):
		return a, a.togglePalette()
	}

	// contributed dialogs bind whatever is left
	if spec := core.SpecForKey(a.pageDialogSpecs(), msg); spec != nil {
		a.openDialog(*spec)
		return a, nil
	}

	// 6. let the page see it (viewport scrolling, component input)
	return a, a.forward(msg)
}

func (a *App) togglePalette() tea.Cmd {
	if a.dialogs.ID() == palette.DialogID {
		a.dialogs.Close()
		return nil
	}
	if spec := core.SpecForID(a.pageDialogSpecs(), palette.DialogID); spec != nil {
		a.openDialog(*spec)
	}
	return nil
}

// pageDialogSpecs folds the active page's contributions ahead of module and
// shell specs, so a page can shadow a binding on the same key.
func (a *App) pageDialogSpecs() []core.DialogSpec {
	out := make([]core.DialogSpec, 0, len(a.dialogSpecs))
	if p, ok := a.active.(core.DialogContributor); ok {
		out = append(out, p.DialogSpecs()...)
	}
	return append(out, a.dialogSpecs...)
}

func (a *App) pageHasFocusedEditor() bool {
	p, ok := a.active.(core.EditorFocused)
	return ok && p.HasFocusedEditor()
}

func pageMatchesBinding(page core.Page, msg tea.KeyPressMsg) bool {
	p, ok := page.(core.KeyContributor)
	if !ok {
		return false
	}
	return key.Matches(msg, p.KeyBindings()...)
}

func (a *App) openDialog(spec core.DialogSpec) {
	var restore func()
	if p, ok := a.active.(core.FocusSuspend); ok {
		restore = p.SuspendFocus()
	}
	a.dialogs.Open(spec, a.theme, restore)
}

// --- pointer routing ---

func (a *App) updateHit(msg core.LayerHitMsg) (tea.Model, tea.Cmd) {
	if a.dialogs.IsOpen() {
		// consume-all parity: only the overlay is hittable while a dialog is
		// open, and it takes no pointer actions in this phase
		return a, nil
	}
	p, ok := a.active.(core.MouseHandler)
	if !ok {
		return a, nil
	}
	return a, p.HandleMouse(msg.ID, msg.Mouse, msg.RelX, msg.RelY)
}

// --- view: one compositor per frame ---

// much of what is happening here seems like it could be done once at startup
// then smaller changes made here, this appears to rebuild so much stuff

func (a *App) View() tea.View {
	// (human): the App should not be deciding layout or calculating anything
	// this is the job of a layout, different pages will have different layouts
	// we should also have a root layout, such that pages/components underneath
	// news and render themselves according to the remaining height
	// there will be similar for a page like a file browser
	// where there will be a LHS filetree and the main content is the file content

	header := chrome.Header(a.theme, a.width, "veg", a.router.CurrentPath(), a.activeTitle())
	status := chrome.StatusBar(a.theme, a.width, a.statusStrings(), a.globals.ShortHelp())

	headerH := lipgloss.Height(header)
	statusH := lipgloss.Height(status)
	pageAreaH := max(0, a.height-headerH-statusH)

	headerLayer := lipgloss.NewLayer(header).ID(core.LayerHeader)
	statusLayer := lipgloss.NewLayer(status).ID(core.LayerStatus)
	statusLayer.Y(max(0, a.height-statusH))

	// Page layers are stacked by measured height inside the page area, and the
	// resulting offsets are recorded here: lipgloss exposes no child list and
	// GetX/GetY are parent-relative, so absolute positions have to be computed
	// while the frame is assembled rather than read back later.
	pageLayers, pageOffsets := a.pageLayers(pageAreaH)

	container := lipgloss.NewLayer("", pageLayers...).Y(headerH)

	offsets := core.NewOffsets()
	offsets.Set(core.LayerHeader, image.Point{})
	offsets.Set(core.LayerStatus, image.Point{Y: max(0, a.height-statusH)})
	offsets.SetAll(pageOffsets, image.Point{Y: headerH})

	root := lipgloss.NewLayer("")
	root.AddLayers(headerLayer, statusLayer, container)

	// Read-only: the manager was sized in Update, so Layer only measures the
	// dialog's current content and centers it.
	overlay := a.dialogs.Layer(a.width, a.height)

	view := tea.NewView("")
	view.AltScreen = true
	view.MouseMode = tea.MouseModeCellMotion
	view.WindowTitle = "veg"

	comp := lipgloss.NewCompositor(root)

	// Consume-all parity: while a dialog is open every non-overlay layer loses
	// its ID, so Compositor.Hit can only return the overlay. Empty-ID layers are
	// invisible to Hit.
	if overlay != nil {
		// why not give everything a unique name/id
		// instead of setting all these ID's to "" conditionally?
		// how do things get their ID's back next frame?
		// are we generating new ID's every frame?
		headerLayer.ID("")
		statusLayer.ID("")
		for _, l := range pageLayers {
			l.ID("")
		}
		root.AddLayers(overlay)
		comp = lipgloss.NewCompositor(root)
	}

	view.SetContent(comp.Render())

	view.OnMouse = func(msg tea.MouseMsg) tea.Cmd {
		return func() tea.Msg {
			mouse := msg.Mouse()
			hit := comp.Hit(mouse.X, mouse.Y)
			if hit.ID() == "" {
				return nil
			}
			b := hit.Bounds()
			return core.LayerHitMsg{
				ID:    hit.ID(),
				Mouse: msg,
				RelX:  mouse.X - b.Min.X,
				RelY:  mouse.Y - b.Min.Y,
			}
		}
	}

	// An open dialog owns the cursor; otherwise the page's declaration wins.
	// The overlay is passed in so the dialog's offset comes from the layer just
	// measured, not from state View had to record.
	if cursor := a.dialogs.Cursor(overlay); cursor != nil {
		view.Cursor = cursor
	} else if cursor := a.pageCursor(offsets); cursor != nil {
		view.Cursor = cursor
	}

	return view
}

// pageLayers returns the active page's layers plus their offsets within the
// page area. A plain string page is wrapped in one full-area layer so the shell
// still has a hittable region for it.
func (a *App) pageLayers(areaHeight int) ([]*lipgloss.Layer, map[string]image.Point) {
	if a.active == nil {
		layer := lipgloss.NewLayer("").ID(pageLayerID("none"))
		return []*lipgloss.Layer{layer}, map[string]image.Point{pageLayerID("none"): {}}
	}
	if lc, ok := a.active.(core.LayerContributor); ok {
		if layers := lc.Layers(); len(layers) > 0 {
			return layers, core.StackLayers(layers...)
		}
	}

	content := a.active.View().Content
	if a.width > 0 {
		content = lipgloss.NewStyle().
			Width(a.width).
			Height(max(0, areaHeight)).
			MaxWidth(a.width).
			MaxHeight(max(0, areaHeight)).
			Render(content)
	}
	id := pageLayerID(a.active.Route())
	layer := lipgloss.NewLayer(content).ID(id)
	return []*lipgloss.Layer{layer}, map[string]image.Point{id: {}}
}

func pageLayerID(route string) string { return "page." + route }

// pageCursor resolves the page-declared cursor: the page reports a position
// relative to one of its own layers, and the shell adds that layer's recorded
// absolute position.
func (a *App) pageCursor(offsets *core.Offsets) *tea.Cursor {
	provider, ok := a.active.(core.CursorProvider)
	if !ok {
		return nil
	}
	layerID, cursor := provider.Cursor()
	if cursor == nil || layerID == "" {
		return nil
	}
	pos, ok := offsets.Get(layerID)
	if !ok {
		return nil
	}
	// Copy: View must not mutate page state, and accumulating the offset into
	// the page's own cursor would walk it off-screen one frame at a time.
	frame := *cursor
	frame.X += pos.X
	frame.Y += pos.Y
	return &frame
}

func (a *App) activeTitle() string {
	if a.active == nil {
		return ""
	}
	return a.active.Title()
}

func (a *App) statusStrings() []string {
	out := make([]string, 0, len(a.status))
	for _, item := range a.status {
		if item.Render == nil {
			continue
		}
		if s := item.Render(a.theme); s != "" {
			out = append(out, s)
		}
	}
	if a.msg != "" {
		out = append(out, a.theme.Text().Render(a.msg))
	}
	if a.err != nil {
		out = append(out, a.theme.StatusErr().Render(a.err.Error()))
	}
	return out
}

// --- accessors for tests and the composition root ---

// ActiveRoute is the current route.
func (a *App) ActiveRoute() core.Route { return a.router.CurrentRoute() }

// ActivePage is the active page.
func (a *App) ActivePage() core.Page { return a.active }

// DialogID is the open dialog, "" when none.
func (a *App) DialogID() string { return a.dialogs.ID() }

// ActiveTheme is the theme the shell re-derived from the terminal background.
// Exposed so a test can distinguish "the shell knows" from "everything renders
// with it" — the two were different things until theme propagation existed.
func (a *App) ActiveTheme() core.Theme { return a.theme }

// Commands is the folded palette entry list.
func (a *App) Commands() []core.Command { return a.commands }

// HelpSections is the folded help list the help dialog renders. Page-level
// sections are appended so the page in view is documented too.
func (a *App) HelpSections() []core.HelpSection {
	var pageHelp []core.HelpSection
	if p, ok := a.active.(core.HelpContributor); ok {
		pageHelp = p.HelpSections()
	}
	return core.FoldHelpSections(pageHelp, a.help)
}
