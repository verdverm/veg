package core

import (
	tea "charm.land/bubbletea/v2"
)

// Destination is where navigation goes: a concrete path plus the arguments
// that configure it. Args are not path segments - they are what a page needs
// that is not part of its identity, such as view state carried from the caller.
type Destination struct {
	Path string
	Args map[string]string
}

// NavigateMsg asks the runtime to show the given destination. Pages emit it;
// they never reach into runtime state to change the view.
type NavigateMsg struct {
	Path string
	Args map[string]string
}

// Destination returns the message as a Destination.
func (m NavigateMsg) Destination() Destination {
	return Destination{Path: m.Path, Args: m.Args}
}

// GoTo is the path-only form of GoToDest: no arguments.
func GoTo(path string, args map[string]string) tea.Cmd {
	return GoToDest(Destination{Path: path, Args: args})
}

// GoToDest wraps a Destination in a command so a page or dialog can navigate by
// returning a Cmd from Update.
func GoToDest(dest Destination) tea.Cmd {
	return func() tea.Msg { return NavigateMsg{Path: dest.Path, Args: dest.Args} }
}

// NotFoundPrefix is the prefix of the page shown for a path nothing serves.
const NotFoundPrefix = "notfound"

// notFoundPage renders the bad path instead of raising an error dialog, which
// keeps a mistyped CLI argument recoverable.
type notFoundPage struct {
	path   string
	t      Theme
	width  int
	height int
}

// NotFoundPage builds the not-found page for a path nothing served.
func NotFoundPage(path string, ctx PageCtx) Page {
	return &notFoundPage{path: path, t: ctx.Theme}
}

func (p *notFoundPage) Route() string { return NotFoundPrefix + "/" + p.path }
func (p *notFoundPage) Title() string { return "not found" }
func (p *notFoundPage) Init() tea.Cmd { return nil }

// SetTheme implements ThemeReceiver.
func (p *notFoundPage) SetTheme(t Theme) { p.t = t }

func (p *notFoundPage) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		p.width = msg.Width
		p.height = msg.Height
	}
	return p, nil
}

func (p *notFoundPage) View() tea.View {
	heading := p.t.Heading().Render("no route matches")
	path := p.t.Text().Render("/" + p.path)
	hint := p.t.Dim().Render("ctrl+space opens the command list; ctrl+? shows help")
	return tea.NewView(heading + "\n" + path + "\n\n" + hint)
}
