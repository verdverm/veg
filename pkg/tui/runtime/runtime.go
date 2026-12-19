// Package runtime is the TUI runtime: it owns the Bubble Tea program and the
// component tree. It is the only model that returns a final tea.View; pages and
// components are Tea-shaped models below it.
//
// Navigation is concrete paths plus arguments. The runtime strips the first
// path segment, finds the module registered under that prefix, and hands the
// rest of the path and the destination's arguments to it. Nothing else in the
// tree knows what paths a module serves.
package runtime

import (
	"fmt"
	"sort"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/verdverm/veg/pkg/tui/components/commandlist"
	"github.com/verdverm/veg/pkg/tui/components/dialogs"
	"github.com/verdverm/veg/pkg/tui/core"
)

// DefaultPath is where the runtime lands with no path given.
const DefaultPath = "home"

// Runtime is the composition root of the model tree. It owns chrome, navigation,
// the dialog overlay, scoped key dispatch, and the theme. Pages are reached only
// through core.Page plus its optional capability interfaces.
type Runtime struct {
	// modules by prefix: the registry is the module list, nothing more.
	byPrefix map[string]core.Module

	theme   core.Theme
	globals core.GlobalBindings

	// module contributions, folded once at construction. Help is folded here,
	// not at open time, so a module must contribute its help sections before
	// NewRuntime (which is the contract: every module is registered at
	// construction). A contribution added later would be missed.
	modules     []core.Module
	dialogSpecs []core.DialogSpec
	commands    []core.Command
	help        []core.HelpSection
	status      []core.StatusItem

	dialogs core.DialogManager

	// pages retained by concrete path, and the paths that have run Init, so a
	// retained page does not re-run it on every visit.
	pages  map[string]core.Page
	inited map[string]bool

	// stack is the navigation state: the current path is the top. Back pops.
	stack []frame

	width  int
	height int

	err error
	msg string
}

// frame is one entry on the navigation stack.
type frame struct {
	path string
	args map[string]string
	page core.Page
}

// Options configures the composition. NewRuntime performs no I/O: everything
// blocking belongs to a module command, which is what makes the whole runtime
// constructible in a pure model test.
type Options struct {
	Modules []core.Module
	// InitialPath is the path shown at startup, e.g. "home" or
	// "agent/sessions/mock-1/chat".
	InitialPath string
	// InitialArgs are the destination arguments for InitialPath.
	InitialArgs map[string]string
}

// NewRuntime registers the modules, folds their contributions, and positions
// the runtime at Options.InitialPath.
func NewRuntime(opts Options) (*Runtime, error) {
	r := &Runtime{
		byPrefix: make(map[string]core.Module, len(opts.Modules)),
		theme:    core.DefaultTheme(),
		globals:  core.DefaultGlobalBindings(),
		modules:  opts.Modules,
		pages:    make(map[string]core.Page),
		inited:   make(map[string]bool),
	}

	// The registry must be complete before anything resolves a path. An empty
	// or duplicate prefix is a composition error, not a runtime surprise.
	for _, m := range opts.Modules {
		prefix := core.TrimPath(m.Prefix())
		if prefix == "" {
			return nil, fmt.Errorf("module %q: empty path prefix", m.Name())
		}
		if strings.Contains(prefix, "/") {
			return nil, fmt.Errorf("module %q: prefix %q must be one segment", m.Name(), prefix)
		}
		if _, ok := r.byPrefix[prefix]; ok {
			return nil, fmt.Errorf("module %q: prefix %q already registered", m.Name(), prefix)
		}
		r.byPrefix[prefix] = m

		r.dialogSpecs = append(r.dialogSpecs, m.DialogSpecs()...)
		r.commands = append(r.commands, m.Commands()...)
		r.help = append(r.help, m.HelpSections()...)
		r.status = append(r.status, m.StatusItems()...)
	}

	// Runtime-owned dialogs come last so a module can shadow their bindings.
	r.dialogSpecs = append(r.dialogSpecs,
		commandlist.Spec(r),
		dialogs.HelpSpec(r.HelpSections),
	)

	r.sortStatus()
	r.help = core.FoldHelpSections(r.help, r.staticHelp())

	if _, err := r.navigate(core.Destination{Path: opts.InitialPath, Args: opts.InitialArgs}); err != nil {
		return nil, err
	}
	return r, nil
}

func (r *Runtime) staticHelp() []core.HelpSection {
	return []core.HelpSection{
		core.BindingsSection("Runtime", r.globals.ShortHelp()...),
	}
}

func (r *Runtime) sortStatus() {
	sort.SliceStable(r.status, func(i, j int) bool { return r.status[i].Order < r.status[j].Order })
}

// --- tea.Model ---

func (r *Runtime) Init() tea.Cmd {
	return tea.Batch(tea.RequestBackgroundColor, r.initActive())
}

func (r *Runtime) initActive() tea.Cmd {
	f := r.current()
	if f == nil || f.page == nil {
		return nil
	}
	if r.inited[f.path] {
		return nil
	}
	r.inited[f.path] = true
	return f.page.Init()
}

func (r *Runtime) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case nil:
		return r, nil

	case tea.BackgroundColorMsg:
		r.theme = core.NewTheme(msg.IsDark())
		// Retained pages and an open dialog each hold a Theme of their own,
		// copied in at construction, so the runtime reassigning its own field
		// would leave everything downstream rendering the startup theme. The
		// push goes to every consumer that exists right now, including pages
		// nobody is looking at — a retained page is one back away.
		r.dialogs.SetTheme(r.theme)
		r.forwardTheme()
		return r, nil

	case tea.WindowSizeMsg:
		r.width = msg.Width
		r.height = msg.Height
		// The overlay is sized here rather than during View: SetSize rebuilds
		// the dialog's content, and a View that mutates is not repeatable.
		r.dialogs.SetSize(r.width, r.height)
		// A page is nested inside chrome, so the area it may draw in is smaller
		// than the window. Forwarding the full window height makes every page
		// exactly chrome-height too tall, and pages that lay out against their
		// own height (viewport + input, table + hint) then overflow the frame.
		return r, r.forwardSize()

	case tea.KeyPressMsg:
		return r.updateKey(msg)

	case tea.MouseMsg:
		// Raw mouse arrives here as well as through View.OnMouse. Routing is the
		// hit-test path only, so the raw duplicate is swallowed and a page is
		// never driven twice.
		return r, nil

	case core.LayerHitMsg:
		return r.updateHit(msg)

	case core.NavigateMsg:
		r.dialogs.Close()
		if _, err := r.navigate(msg.Destination()); err != nil {
			r.err = err
			return r, nil
		}
		return r, tea.Sequence(r.initActive(), r.relayout())

	case core.BackMsg:
		if !r.pop() {
			return r, nil
		}
		r.dialogs.Close()
		return r, tea.Sequence(r.initActive(), r.relayout())

	case core.OpenDialogMsg:
		if spec := core.SpecForID(r.pageDialogSpecs(), msg.ID); spec != nil {
			r.openDialog(*spec)
		}
		return r, nil

	case core.CloseDialogMsg:
		r.dialogs.Close()
		return r, nil

	case core.ChooseDialogMsg:
		// A dialog's choice is handled here, synchronously, against the spec
		// registered for that ID: the owner's Select runs inside Update rather
		// than inside a command, so a module mutates its own state in the
		// ordered loop. Closing after is the runtime's job.
		spec := core.SpecForID(r.pageDialogSpecs(), msg.Dialog)
		if spec == nil || !r.dialogs.IsOpen() || r.dialogs.ID() != msg.Dialog {
			return r, nil
		}
		var cmd tea.Cmd
		if spec.Select != nil {
			cmd = spec.Select(msg.Value)
		}
		r.dialogs.Close()
		return r, cmd

	case core.SetStatusMsg:
		r.msg = msg.Text
		return r, nil

	case core.ErrMsg:
		r.err = msg
		return r, nil
	}

	// Everything else is a command result or a module message. An open dialog is
	// modal, so ownership is decided by category rather than broadcast to both
	// models:
	//
	//   - user input (keys, paste, pointer, layer hits) belongs to the dialog
	//     alone. This is what a modal means, and it is why a paste can no longer
	//     land in a background textarea.
	//   - everything else — a page's own command results, ticks, module events —
	//     still reaches the page only.
	//
	// Cursor traffic is the one case that is neither category, and it is
	// contained by focus rather than by type: openDialog suspends page focus, and
	// a blurred bubbles editor ignores every message.
	if r.dialogs.IsOpen() && core.IsUserInput(msg) {
		return r, r.dialogs.Update(msg)
	}
	return r, r.forward(msg)
}

// forwardTheme pushes the current theme to every retained page. Pages are kept
// across visits, so a page that is not on screen still has to re-derive its
// styles: it renders the moment navigation lands on it.
func (r *Runtime) forwardTheme() {
	for _, p := range r.pages {
		if recv, ok := p.(core.ThemeReceiver); ok {
			recv.SetTheme(r.theme)
		}
	}
}

// relayout re-sends the page area so the newly shown page sizes itself. A
// navigation message is never forwarded to a page: it addressed the runtime.
func (r *Runtime) relayout() tea.Cmd {
	w, h, ok := r.pageArea()
	if !ok {
		return nil
	}
	return func() tea.Msg {
		return tea.WindowSizeMsg{Width: w, Height: h}
	}
}

// --- navigation ---

// navigate resolves a destination and pushes it on the navigation stack. An
// unresolvable path lands on the not-found page, never an error dialog or a
// crash: a mistyped CLI argument stays recoverable.
func (r *Runtime) navigate(dest core.Destination) (core.Page, error) {
	path := core.TrimPath(dest.Path)
	if path == "" {
		path = DefaultPath
	}

	// Already at the top of the stack: never grow the stack, never rebuild.
	if f := r.current(); f != nil && f.path == path {
		return f.page, nil
	}

	page := r.pageAt(path, dest.Args)
	r.stack = append(r.stack, frame{path: path, args: copyArgs(dest.Args), page: page})
	return page, nil
}

// pageAt returns the retained page for a concrete path, building it once. The
// module registered under the first segment owns everything below it: the
// runtime strips the prefix and hands over the remaining segments and the
// arguments, and never learns what those segments mean.
func (r *Runtime) pageAt(path string, args map[string]string) core.Page {
	if p, ok := r.pages[path]; ok {
		return p
	}

	segs := core.SplitPath(path)
	var p core.Page
	if m, ok := r.byPrefix[segs[0]]; ok {
		// Modules are ignorant of their own prefix: the runtime strips it and
		// hands over only the segments below it.
		p = m.Route(core.PageCtx{Theme: r.theme}, segs[1:], copyArgs(args))
	}
	if p == nil {
		p = core.NotFoundPage(path, core.PageCtx{Theme: r.theme})
	}

	// The factory got the theme through PageCtx, but a page that ignores its
	// context would still build with its own default. Pushing here makes every
	// new instance render with the current theme, uniformly with the flip push.
	if recv, ok := p.(core.ThemeReceiver); ok {
		recv.SetTheme(r.theme)
	}
	r.pages[path] = p
	return p
}

// pop removes the top of the stack. The first path stays: there is nothing
// beneath it.
func (r *Runtime) pop() bool {
	if len(r.stack) <= 1 {
		return false
	}
	r.stack = r.stack[:len(r.stack)-1]
	return true
}

// current is the frame on top of the stack, nil before the first navigation.
func (r *Runtime) current() *frame {
	if len(r.stack) == 0 {
		return nil
	}
	return &r.stack[len(r.stack)-1]
}

// ActivePage is the page on top of the navigation stack.
func (r *Runtime) ActivePage() core.Page {
	if f := r.current(); f != nil {
		return f.page
	}
	return nil
}

// ActivePath is the concrete path on top of the navigation stack.
func (r *Runtime) ActivePath() string {
	if f := r.current(); f != nil {
		return f.path
	}
	return ""
}

// ActiveArgs are the arguments the active destination was constructed with.
func (r *Runtime) ActiveArgs() map[string]string {
	if f := r.current(); f != nil {
		return f.args
	}
	return nil
}

func copyArgs(args map[string]string) map[string]string {
	if len(args) == 0 {
		return nil
	}
	out := make(map[string]string, len(args))
	for k, v := range args {
		out[k] = v
	}
	return out
}

// --- dialogs ---

func (r *Runtime) toggleCommands() tea.Cmd {
	if r.dialogs.ID() == commandlist.DialogID {
		r.dialogs.Close()
		return nil
	}
	if spec := core.SpecForID(r.pageDialogSpecs(), commandlist.DialogID); spec != nil {
		r.openDialog(*spec)
	}
	return nil
}

// pageDialogSpecs folds the active page's contributions ahead of module and
// runtime specs, so a page can shadow a binding on the same key.
func (r *Runtime) pageDialogSpecs() []core.DialogSpec {
	out := make([]core.DialogSpec, 0, len(r.dialogSpecs))
	if p, ok := r.ActivePage().(core.DialogContributor); ok {
		out = append(out, p.DialogSpecs()...)
	}
	return append(out, r.dialogSpecs...)
}

func (r *Runtime) pageHasFocusedEditor() bool {
	p, ok := r.ActivePage().(core.EditorFocused)
	return ok && p.HasFocusedEditor()
}

func pageMatchesBinding(page core.Page, msg tea.KeyPressMsg) bool {
	p, ok := page.(core.KeyContributor)
	if !ok {
		return false
	}
	return key.Matches(msg, p.KeyBindings()...)
}

func (r *Runtime) openDialog(spec core.DialogSpec) {
	var restore func()
	if p, ok := r.ActivePage().(core.FocusSuspend); ok {
		restore = p.SuspendFocus()
	}
	r.dialogs.Open(spec, r.theme, restore)
}

// updateHit delivers a pointer hit to the active page. With a dialog open the
// overlay owns the frame, and it takes no pointer actions in this phase.
func (r *Runtime) updateHit(msg core.LayerHitMsg) (tea.Model, tea.Cmd) {
	if r.dialogs.IsOpen() {
		return r, nil
	}
	p, ok := r.ActivePage().(core.MouseHandler)
	if !ok {
		return r, nil
	}
	return r, p.HandleMouse(msg.ID, msg.Mouse, msg.RelX, msg.RelY)
}

// --- accessors for tests and the composition root ---

// DialogID is the open dialog, "" when none.
func (r *Runtime) DialogID() string { return r.dialogs.ID() }

// ActiveTheme is the theme the runtime re-derived from the terminal background.
func (r *Runtime) ActiveTheme() core.Theme { return r.theme }

// Commands is the folded command entry list.
func (r *Runtime) Commands() []core.Command { return r.commands }

// HelpSections is the folded help list the help dialog renders. Page-level
// sections are appended so the page in view is documented too.
func (r *Runtime) HelpSections() []core.HelpSection {
	var pageHelp []core.HelpSection
	if p, ok := r.ActivePage().(core.HelpContributor); ok {
		pageHelp = p.HelpSections()
	}
	return core.FoldHelpSections(pageHelp, r.help)
}
