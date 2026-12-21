package runtime

import (
	tea "charm.land/bubbletea/v2"

	"github.com/verdverm/veg/pkg/tui/core"
)

// notFoundPrefix is the route prefix of the fallback page shown for a path
// nothing serves.
const notFoundPrefix = "notfound"

// notFoundPage renders the bad path instead of raising an error dialog, which
// keeps a mistyped CLI argument recoverable. It is the runtime's own fallback,
// not core vocabulary: whether a not-found page exists at all is an
// application decision.
type notFoundPage struct {
	path   string
	t      core.Theme
	width  int
	height int
}

// newNotFoundPage builds the fallback page for a path nothing served.
func newNotFoundPage(path string, ctx core.PageCtx) core.Page {
	return &notFoundPage{path: path, t: ctx.Theme}
}

func (p *notFoundPage) Route() string { return notFoundPrefix + "/" + p.path }
func (p *notFoundPage) Title() string { return "not found" }
func (p *notFoundPage) Init() tea.Cmd { return nil }

// SetTheme implements core.ThemeReceiver.
func (p *notFoundPage) SetTheme(t core.Theme) { p.t = t }

// SetSize implements core.Sizeable.
func (p *notFoundPage) SetSize(w, h int) {
	p.width = w
	p.height = h
}

func (p *notFoundPage) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	return p, nil
}

func (p *notFoundPage) View() tea.View {
	heading := p.t.Heading().Render("no route matches")
	path := p.t.Text().Render("/" + p.path)
	hint := p.t.Dim().Render("ctrl+space opens the command list; ctrl+? shows help")
	return tea.NewView(heading + "\n" + path + "\n\n" + hint)
}
