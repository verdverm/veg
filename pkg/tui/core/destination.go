package core

import (
	"fmt"
	"strings"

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

// GoTo wraps a NavigateMsg in a command so a page or dialog can navigate by
// returning a Cmd from Update.
func GoTo(path string, args map[string]string) tea.Cmd {
	return func() tea.Msg { return NavigateMsg{Path: path, Args: args} }
}

// BackMsg pops the navigation stack.
type BackMsg struct{}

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

// SplitPath splits a concrete path into its segments, dropping empty ones.
func SplitPath(p string) []string {
	var segs []string
	for _, s := range strings.Split(strings.Trim(p, "/"), "/") {
		if s != "" {
			segs = append(segs, s)
		}
	}
	return segs
}

// TrimPath normalizes a path: leading, trailing, and repeated slashes gone.
func TrimPath(p string) string {
	return strings.Join(SplitPath(p), "/")
}

// JoinPath joins already-split segments.
func JoinPath(segs []string) string {
	return strings.Join(segs, "/")
}

// ErrEmptyPath is returned for a path with no segments.
var ErrEmptyPath = fmt.Errorf("empty path")
