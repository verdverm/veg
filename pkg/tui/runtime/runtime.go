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
	"maps"
	"path"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/verdverm/veg/pkg/runtime"
	"github.com/verdverm/veg/pkg/tui/components/commandlist"
	"github.com/verdverm/veg/pkg/tui/components/dialogs"
	"github.com/verdverm/veg/pkg/tui/components/topbar"
	"github.com/verdverm/veg/pkg/tui/core"
)

// DefaultPath is where the runtime lands with no path given.
const DefaultPath = "home"

// Runtime is the composition root of the model tree. It owns navigation, the
// dialog overlay, scoped key dispatch, and the theme. Pages are reached only
// through core.Page plus its optional capability interfaces.
type Runtime struct {
	// R is the core veg runtime the TUI is backed by. Modules receive it at
	// construction; the TUI runtime only holds it so the composition root can
	// hand it back. Nil is allowed: a pure model test needs no CUE, database,
	// or container engine.
	R *runtime.Runtime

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

	dialogs core.DialogManager

	// topbar is the one-row header every page renders under. It is the root
	// flex column's first child; the page's layers take the remaining height.
	topbar *topbar.Model

	// page is the page currently shown and path is the destination it came
	// from. Retention, history, and init-once are the module's business.
	page core.Page
	path string

	width  int
	height int
	args   map[string]string
}

// Options configures the composition. NewRuntime performs no I/O: everything
// blocking belongs to a module command, which is what makes the whole runtime
// constructible in a pure model test.
type Options struct {
	// Runtime is the core veg runtime, already loaded and with services
	// initialized. Nil is allowed for headless model tests.
	Runtime *runtime.Runtime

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
		R:        opts.Runtime,
		byPrefix: make(map[string]core.Module, len(opts.Modules)),
		theme:    core.DefaultTheme(),
		globals:  core.DefaultGlobalBindings(),
		modules:  opts.Modules,
		topbar:   topbar.New(core.DefaultTheme(), opts.InitialPath),
	}

	// The registry must be complete before anything resolves a path. An empty
	// or duplicate prefix is a composition error, not a runtime surprise.
	for _, m := range opts.Modules {
		prefix := cleanPath(m.Prefix())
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
	}

	// Runtime-owned dialogs come last so a module can shadow their bindings.
	r.dialogSpecs = append(r.dialogSpecs,
		commandlist.Spec(r),
		dialogs.HelpSpec(r.HelpSections),
	)

	r.help = core.FoldHelpSections(r.help, r.staticHelp())

	r.navigate(core.Destination{Path: opts.InitialPath, Args: opts.InitialArgs})
	return r, nil
}

func (r *Runtime) staticHelp() []core.HelpSection {
	return []core.HelpSection{
		core.BindingsSection("Runtime", r.globals.ShortHelp()...),
	}
}

// --- tea.Model ---

func (r *Runtime) Init() tea.Cmd {
	return tea.Batch(tea.RequestBackgroundColor, r.pageInit())
}

// pageInit runs the active page's Init. Whether that is idempotent is the
// page's own concern: a module that retains a page decides if a revisit reloads.
func (r *Runtime) pageInit() tea.Cmd {
	if r.page == nil {
		return nil
	}
	return r.page.Init()
}

func (r *Runtime) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case nil:
		return r, nil

	case tea.BackgroundColorMsg:
		r.theme = core.NewTheme(msg.IsDark())
		// The open dialog and the active page each hold a Theme of their own,
		// copied in at construction, so the runtime reassigning its own field
		// would leave them rendering the startup theme. A page a module retains
		// and hands back later gets the theme pushed on navigate.
		r.dialogs.SetTheme(r.theme)
		r.topbar.SetTheme(r.theme)
		r.pushTheme(r.page)
		return r, nil

	case tea.WindowSizeMsg:
		r.width = msg.Width
		r.height = msg.Height
		// The overlay is sized here rather than during View: SetSize rebuilds
		// the dialog's content, and a View that mutates is not repeatable.
		r.dialogs.SetSize(r.width, r.height)
		r.relayout()
		return r, nil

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
		r.navigate(msg.Destination())
		r.relayout()
		return r, r.pageInit()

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

// pushTheme hands the current theme to a page. A module may retain a page built
// under an earlier theme, so the push happens every time one is shown.
func (r *Runtime) pushTheme(p core.Page) {
	if recv, ok := p.(core.ThemeReceiver); ok {
		recv.SetTheme(r.theme)
	}
}

// relayout sizes the active page for its slice of the frame: the window minus
// the topbar's rendered height. It runs synchronously inside Update — no
// command, no synthetic message. The runtime is the only reader of
// tea.WindowSizeMsg; pages are sized through core.Sizeable, as dialogs are.
func (r *Runtime) relayout() {
	if r.width <= 0 || r.height <= 0 || r.page == nil {
		return
	}
	r.topbar.SetWidth(r.width)
	r.topbar.SetPath(r.path)
	barHeight := lipgloss.Height(r.topbar.View())
	if s, ok := r.page.(core.Sizeable); ok {
		s.SetSize(r.width, max(0, r.height-barHeight))
	}
}

// --- navigation ---

// cleanPath normalizes a path: leading, trailing, and repeated slashes gone.
func cleanPath(p string) string {
	return strings.Trim(path.Join(p), "/")
}

// navigate resolves a destination to the page its module returns. An
// unresolvable path lands on the not-found page, never an error or a crash: a
// mistyped CLI argument stays recoverable. Whether a page is retained is the
// module's business, so the same destination may hand back the same instance.
func (r *Runtime) navigate(dest core.Destination) {
	p := cleanPath(dest.Path)
	if p == "" {
		p = DefaultPath
	}
	if p == r.path && maps.Equal(dest.Args, r.args) {
		return
	}
	segs := strings.Split(p, "/")
	var page core.Page
	if m, ok := r.byPrefix[segs[0]]; ok {
		// Modules are ignorant of their own prefix: the runtime strips it and
		// hands over only the segments below it.
		page = m.Route(core.PageCtx{Theme: r.theme}, segs[1:], copyArgs(dest.Args))
	}
	if page == nil {
		page = newNotFoundPage(p, core.PageCtx{Theme: r.theme})
	}
	// The factory got the theme through PageCtx, but a module may hand back a
	// page built under an earlier theme, so the push is unconditional.
	r.pushTheme(page)

	r.path = p
	r.args = copyArgs(dest.Args)
	r.page = page
}

// Runtime is the core veg runtime this TUI was built over.
func (r *Runtime) Runtime() *runtime.Runtime { return r.R }

// ActivePage is the page the active destination resolved to.
func (r *Runtime) ActivePage() core.Page { return r.page }

// ActivePath is the active destination's path.
func (r *Runtime) ActivePath() string { return r.path }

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
