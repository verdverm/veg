package core

import (
	"strings"

	"charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// Shell is the root tea.Model: it owns chrome (header/status), page routing,
// scoped key handling, theme, and the single compositor frame. It is the only
// model in the TUI that returns a tea.View.
type Shell struct {
	theme  Theme
	router *Router
	module []Module

	width, height int
	clock         string

	pages  map[string]Page
	active Page
	path   string

	dialogs      []DialogSpec
	openDialog   Dialog
	restoreFocus func()

	history    []string
	future     []string
	navigating bool // set while navigate() is replaying history
}

// NewShell builds the shell from registered modules and the initial route.
// Constructors do no I/O; nothing here touches a terminal.
func NewShell(theme Theme, modules []Module, initialPath string) (*Shell, error) {
	r := NewRouter()
	for _, m := range modules {
		if err := m.Routes(r); err != nil {
			return nil, err
		}
	}

	s := &Shell{
		theme:  theme,
		router: r,
		module: modules,
		pages:  map[string]Page{},
		clock:  "12:04",
	}
	r.SetNotFound(func(params map[string]string) Page { return NewNotFound(params) })

	// shell-owned dialogs: aggregated help and navigation palette.
	s.RegisterDialog(DialogSpec{
		ID:  "help",
		Key: "ctrl+?",
		Factory: func(sh *Shell) Dialog {
			return NewHelpDialog(sh)
		},
	})
	s.RegisterDialog(DialogSpec{
		ID:  "palette",
		Key: "ctrl+space",
		Factory: func(sh *Shell) Dialog {
			return NewPaletteDialog(sh)
		},
	})

	if err := s.navigate(initialPath); err != nil {
		return nil, err
	}
	return s, nil
}

// ActivePage returns the currently rendered page (test convenience).
func (s *Shell) ActivePage() Page { return s.active }

// Path returns the current route path (test convenience).
func (s *Shell) Path() string { return s.path }

// navigate resolves a path and makes its page active, retaining the old
// instance so its state survives navigation. History entries are pushed for
// user-initiated navigation only.
func (s *Shell) navigate(path string) error {
	path = strings.Trim(path, "/")
	if path == "" {
		path = "home"
	}
	page := s.pages[path]
	if page == nil {
		var err error
		page, _, err = s.router.Resolve(path)
		if err != nil {
			return err
		}
		s.pages[path] = page
	}
	s.active = page
	s.path = path
	if !s.navigating {
		if len(s.history) == 0 || s.history[len(s.history)-1] != path {
			s.history = append(s.history, path)
		}
		s.future = nil
	}
	return nil
}

// Back goes one entry back in the history stack.
func (s *Shell) Back() bool {
	if len(s.history) < 2 {
		return false
	}
	cur := s.history[len(s.history)-1]
	prev := s.history[len(s.history)-2]
	s.history = s.history[:len(s.history)-1]
	s.future = append(s.future, cur)
	s.navigating = true
	defer func() { s.navigating = false }()
	return s.navigate(prev) == nil
}

// Forward goes one entry forward in the future stack.
func (s *Shell) Forward() bool {
	if len(s.future) == 0 {
		return false
	}
	next := s.future[len(s.future)-1]
	s.future = s.future[:len(s.future)-1]
	s.navigating = true
	defer func() { s.navigating = false }()
	return s.navigate(next) == nil
}

func (s *Shell) Init() tea.Cmd {
	return tea.RequestWindowSize
}

func (s *Shell) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		s.width, s.height = msg.Width, msg.Height
		cmd := s.updateActive(msg)
		if s.openDialog != nil {
			_, dialogCmd := s.openDialog.Update(msg)
			cmd = tea.Batch(cmd, dialogCmd)
		}
		return s, cmd

	case tea.BackgroundColorMsg:
		s.theme = NewTheme(msg.IsDark())

	case LayerHitMsg:
		// While a dialog is open, only its overlay receives pointer events.
		if s.openDialog != nil {
			if msg.ID != "overlay."+s.openDialog.ID() {
				return s, nil
			}
			_, cmd := s.openDialog.Update(msg)
			return s, cmd
		}
		if mh, ok := s.active.(mouseHandler); ok {
			return s, mh.HandleMouse(msg.ID, msg.Mouse, msg.RelX, msg.RelY)
		}
		return s, nil

	case NavigateMsg:
		s.closeDialog()
		_ = s.navigate(msg.Path)
		return s, nil

	case tea.KeyPressMsg:
		// 1. dialog open: dialog consumes everything (incl. quit-with-esc;
		// same-key re-press toggles it closed).
		if s.openDialog != nil {
			scope := s.dialogKeyScope(msg)
			switch scope {
			case scopeCloseDialog:
				s.closeDialog()
				return s, nil
			case scopeQuit:
				return s, tea.Quit
			}
			// Everything else goes to the dialog, including its returned commands.
			_, cmd := s.openDialog.Update(msg)
			return s, cmd
		}

		scope := s.keyScope(msg)
		switch scope {
		case scopeQuit:
			return s, tea.Quit
		case scopeBack:
			if !s.Back() {
				// no history: fall back to home
				_ = s.navigate("home")
			}
		case scopeForward:
			_ = s.Forward()
		case scopeOpenDialog:
			if spec := s.dialogForKey(msg); spec != nil {
				s.OpenDialog(spec.ID)
			}
			return s, nil
		}
		return s, s.updateActive(msg)
	}
	return s, nil
}

func (s *Shell) updateActive(msg tea.Msg) tea.Cmd {
	if s.active == nil {
		return nil
	}
	model, cmd := s.active.Update(msg)
	if page, ok := model.(Page); ok {
		s.active = page
		s.pages[s.path] = page
	}
	return cmd
}

type keyScopeKind int

const (
	scopeNone keyScopeKind = iota
	scopeQuit
	scopeBack
	scopeForward
	scopeOpenDialog
	scopeCloseDialog
)

// dialogKeyScope resolves keys while a dialog is open.
func (s *Shell) dialogKeyScope(msg tea.KeyPressMsg) keyScopeKind {
	switch msg.String() {
	case "ctrl+c":
		return scopeQuit
	case "esc":
		return scopeCloseDialog
	}
	// same-key re-press closes the open dialog (toggle gap fix)
	if spec := s.dialogForKey(msg); spec != nil && spec.ID == s.openDialog.ID() {
		return scopeCloseDialog
	}
	return scopeNone
}

// routeItems builds palette navigation entries from registered routes.
// Parametrized routes get a sample param value for navigability.
func (s *Shell) routeItems() []PaletteItem {
	var items []PaletteItem
	for _, pattern := range s.router.Patterns() {
		path := strings.ReplaceAll(pattern, ":sid", "mock-1")
		path = strings.ReplaceAll(path, ":id", "mock-1")
		label := strings.ReplaceAll(strings.Trim(path, "/"), "/", " ")
		items = append(items, PaletteItem{Label: label, Path: path})
	}
	return items
}

// dialogForKey resolves a key press to a registered dialog by its toggle
// key, matching the physical key rather than the printed string: terminals
// report ctrl+? as ctrl+shift+/ or similar, so String() alone is unreliable.
func (s *Shell) dialogForKey(msg tea.KeyPressMsg) *DialogSpec {
	k := msg.Key()
	for i := range s.dialogs {
		spec := &s.dialogs[i]
		if spec.Key == "" {
			continue
		}
		if spec.Key == msg.String() || matchesQuestionMark(k, spec.Key) {
			return spec
		}
	}
	return nil
}

// matchesQuestionMark reports whether a key press and a spec key refer to
// the same physical ? key. Terminal decoders vary: ctrl+? may arrive as
// Code '?' with ModCtrl, or as '/' with ShiftedCode '?' plus ctrl and shift.
func matchesQuestionMark(k tea.Key, specKey string) bool {
	if specKey != "ctrl+?" && specKey != "?" {
		return false
	}
	question := k.Code == '?' || k.ShiftedCode == '?' ||
		(k.Code == '/' && k.Mod&tea.ModShift != 0) ||
		(k.Code == '?' && k.Mod&tea.ModShift != 0 && k.Mod&tea.ModCtrl == 0)
	if !question {
		return false
	}
	switch specKey {
	case "?":
		return k.Mod&tea.ModCtrl == 0
	default:
		return k.Mod&tea.ModCtrl != 0
	}
}

// keyScope implements the fixed input order: dialogs > focused editor >
// page > global. Only explicitly editor-safe bindings precede the editor.
func (s *Shell) keyScope(msg tea.KeyPressMsg) keyScopeKind {
	// Help and the palette are safe everywhere.
	if s.dialogForKey(msg) != nil {
		return scopeOpenDialog
	}
	switch msg.String() {
	case "ctrl+c":
		return scopeQuit
	case "ctrl+d":
		// textarea owns ctrl+d (delete forward): gated to no-focused-editor
		if !s.hasFocusedEditor() {
			return scopeQuit
		}
	case "alt+left":
		if !s.hasFocusedEditor() {
			return scopeBack
		}
	case "alt+right":
		if !s.hasFocusedEditor() {
			return scopeForward
		}
	case "q":
		if !s.hasFocusedEditor() {
			return scopeQuit
		}
	case "esc":
		if s.path != "home" {
			return scopeBack
		}
	}
	return scopeNone
}

// View assembles the single compositor frame: header, active page, status.
// Heights are measured, never hardcoded.
func (s *Shell) View() tea.View {
	width := s.width
	height := s.height
	if width == 0 {
		width = 80
	}
	if height == 0 {
		height = 24
	}

	header := s.renderHeader(width)
	status := s.renderStatus(width)

	headerH := lipgloss.Height(header)
	statusH := lipgloss.Height(status)
	pageH := height - headerH - statusH
	if pageH < 0 {
		pageH = 0
	}

	pageLayers := []*lipgloss.Layer{}
	if lc, ok := s.active.(layerContributor); ok {
		pageLayers = lc.Layers(width, pageH)
	}
	if len(pageLayers) == 0 {
		pageLayers = append(pageLayers, lipgloss.NewLayer(s.active.View().Content).
			ID("page."+s.path+".main").Y(headerH))
	}

	root := lipgloss.NewLayer(strings.Repeat(" ", width)).ID("root")
	root.AddLayers(lipgloss.NewLayer(header).ID("chrome.header"))
	root.AddLayers(pageLayers...)
	root.AddLayers(lipgloss.NewLayer(status).ID("chrome.status").Y(headerH + pageH))

	// overlay: an open dialog renders centered on top, consuming all input.
	if s.openDialog != nil {
		dlg := s.openDialog.View().Content
		dw := lipgloss.Width(dlg)
		dh := lipgloss.Height(dlg)
		x := (width - dw) / 2
		if x < 0 {
			x = 0
		}
		y := (height - dh) / 2
		if y < 0 {
			y = 0
		}
		root.AddLayers(lipgloss.NewLayer(dlg).ID("overlay." + s.openDialog.ID()).
			X(x).Y(y).Z(1))
	}

	comp := lipgloss.NewCompositor(root)

	var v tea.View
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	v.WindowTitle = "veg tui"
	v.OnMouse = s.onMouseFunc(comp)
	v.Cursor = s.resolveCursor(comp)
	v.SetContent(comp.Render())
	return v
}

// onMouseFunc returns the View.OnMouse closure: compositor hit test,
// converted to an addressed LayerHitMsg with layer-relative coordinates.
func (s *Shell) onMouseFunc(comp *lipgloss.Compositor) func(tea.MouseMsg) tea.Cmd {
	return func(msg tea.MouseMsg) tea.Cmd {
		return func() tea.Msg {
			m := msg.Mouse()
			hit := comp.Hit(m.X, m.Y)
			if hit.Empty() {
				return nil
			}
			b := hit.Bounds()
			return LayerHitMsg{
				ID:    hit.ID(),
				Mouse: msg,
				RelX:  m.X - b.Min.X,
				RelY:  m.Y - b.Min.Y,
			}
		}
	}
}

// resolveCursor implements the cursor convention: a page declares
// (layerID, cursor); the shell resolves the position by finding the named
// layer in the compositor and adding the page-declared offset to the layer's
// origin.
func (s *Shell) resolveCursor(comp *lipgloss.Compositor) *tea.Cursor {
	cp, ok := s.active.(cursorProvider)
	if !ok {
		return nil
	}
	layerID, cur := cp.Cursor()
	if cur == nil || layerID == "" {
		return nil
	}
	layer := comp.GetLayer(layerID)
	if layer == nil {
		return nil
	}
	// The layer's X/Y are parent-relative but the shell places the default
	// page layer with Y(headerH), so the declared Y already encodes the chrome
	// offset. Page-provided layers must declare their own Y in Layers().
	// Absolute cursor position = layer origin + page-declared offset.
	cur.X += layer.GetX()
	cur.Y += layer.GetY()
	return cur
}

// renderHeader builds the chrome.header content for the current width.
func (s *Shell) renderHeader(width int) string {
	left := s.theme.Accent().Render("veg") + " " + s.theme.Muted().Render("\u25b8 "+s.path)
	right := s.theme.Muted().Render(s.clock)
	pad := width - lipgloss.Width(left) - lipgloss.Width(right)
	if pad < 1 {
		pad = 1
	}
	return s.theme.Header().Width(width).Render(left + strings.Repeat(" ", pad) + right)
}

// renderStatus builds the chrome.status content for the current width.
func (s *Shell) renderStatus(width int) string {
	var items []StatusItem
	for _, m := range s.module {
		items = append(items, m.StatusItems()...)
	}

	var parts []string
	for _, it := range items {
		st := s.theme.Muted()
		if it.Style != nil {
			st = *it.Style
		}
		parts = append(parts, st.Render(it.Text))
	}

	hints := s.theme.Muted().Render("\u2191/k \u2193/j enter esc q")
	left := strings.Join(parts, s.theme.Muted().Render("  "))
	pad := width - lipgloss.Width(left) - lipgloss.Width(hints)
	if pad < 1 {
		pad = 1
	}
	return s.theme.Status().Width(width).Render(left + strings.Repeat(" ", pad) + hints)
}
