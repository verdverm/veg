package core

import (
	"strings"

	"charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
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

	helpOpen bool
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
// instance so its state survives navigation.
func (s *Shell) navigate(path string) error {
	page, _, err := s.router.Resolve(path)
	if err != nil {
		return err
	}
	path = strings.Trim(path, "/")
	if path == "" {
		path = "home"
	}
	s.pages[path] = page
	s.active = page
	s.path = path
	return nil
}

func (s *Shell) Init() tea.Cmd {
	return tea.Batch(tea.RequestBackgroundColor, tea.RequestWindowSize)
}

func (s *Shell) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		s.width, s.height = msg.Width, msg.Height
		if s.active != nil {
			s.active.Update(msg)
		}

	case tea.BackgroundColorMsg:
		s.theme = NewTheme(msg.IsDark())

	case NavigateMsg:
		if err := s.navigate(msg.Path); err != nil {
			// fall through: keep current page; route errors surface via Resolve
		}

	case tea.KeyPressMsg:
		switch s.keyScope(msg) {
		case scopeQuit:
			return s, tea.Quit
		case scopeBack:
			_ = s.navigate("home")
		}
		s.active.Update(msg)
	}
	return s, nil
}

type keyScopeKind int

const (
	scopeNone keyScopeKind = iota
	scopeQuit
	scopeBack
)

// keyScope implements the fixed input order: dialogs > focused > page >
// global. In this first slice only the global scope exists; dialog/palette
// scopes arrive in steps 4-6 and must be prepended here.
func (s *Shell) keyScope(msg tea.KeyPressMsg) keyScopeKind {
	switch msg.String() {
	case "ctrl+c", "ctrl+d":
		return scopeQuit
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

	var pageLayer *lipgloss.Layer
	if lc, ok := s.active.(layerContributor); ok {
		layers := lc.Layers(width, pageH)
		if len(layers) > 0 {
			pageLayer = layers[0]
		}
	}
	if pageLayer == nil {
		pageLayer = lipgloss.NewLayer(s.active.View().Content).
			ID("page." + s.path + ".main").Y(headerH)
	}

	root := lipgloss.NewLayer("").ID("root")
	root.AddLayers(
		lipgloss.NewLayer(header).ID("chrome.header"),
		pageLayer,
		lipgloss.NewLayer(status).ID("chrome.status").Y(headerH+pageH),
	)
	comp := lipgloss.NewCompositor(root)

	var v tea.View
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	v.WindowTitle = "veg tui"
	v.SetContent(comp.Render())
	return v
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

// strip is a small helper for tests (kept next to the frame code so golden
// tests and shell share one normalization path).
func strip(s string) string {
	return ansi.Strip(s)
}
