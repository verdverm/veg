package core

import (
	tea "charm.land/bubbletea/v2"
)

// Router resolves paths, retains page instances, and walks history. Retention
// is keyed by pattern + concrete params, so two sessions that match the same
// pattern never share draft UI state. Domain data does not live here at all: it
// belongs to the module that owns it.
type Router struct {
	table *RouteTable
	ctx   PageCtx

	// pages by PageKey(route)
	pages map[string]Page

	// history of resolved paths with a cursor. Unbounded in this phase; real
	// navigation depth is in the dozens.
	paths   []string
	cursor  int
	current Route
}

func NewRouter(table *RouteTable, ctx PageCtx) *Router {
	return &Router{
		table: table,
		ctx:   ctx,
		pages: make(map[string]Page),
	}
}

// Navigate resolves a path and, on success, truncates forward history (a fresh
// branch from the cursor, like a browser) and returns the page to show.
func (r *Router) Navigate(path string, params map[string]string) (Page, error) {
	route, err := r.table.Resolve(MergeParams(path, params))
	if err != nil {
		return nil, err
	}

	full := route.Path()
	if r.cursor < len(r.paths) && r.paths[r.cursor] == full {
		// Already here: never grow history, but a navigation from the middle of
		// it still discards the forward entries, as a browser does.
		r.paths = r.paths[:min(r.cursor+1, len(r.paths))]
		r.current = route
		return r.page(route), nil
	}

	// Truncating forward history then branching. cursor+1 is clamped to len:
	// the first navigation has an empty history with the cursor already at 0,
	// and slicing to 1 on a zero-length slice is a panic.
	r.paths = append(r.paths[:min(r.cursor+1, len(r.paths))], full)
	r.cursor = len(r.paths) - 1
	r.current = route
	return r.page(route), nil
}

// NavigateOrNotFound resolves a path, falling back to the not-found page with
// the bad path encoded as its param. An unresolvable path is a page, never a
// crash or an error dialog.
func (r *Router) NavigateOrNotFound(path string, params map[string]string) (Page, error) {
	p, err := r.Navigate(path, params)
	if err == nil {
		return p, nil
	}
	if path == "" {
		return nil, err
	}
	return r.Navigate(NotFound, map[string]string{"path": EncodeParam(TrimPath(path))})
}

// Back and Forward move the cursor and re-resolve, which keeps params correct
// without a second source of truth.
func (r *Router) Back() (Page, bool) {
	if r.cursor <= 0 {
		return nil, false
	}
	r.cursor--
	return r.reresolve()
}

func (r *Router) Forward() (Page, bool) {
	if r.cursor >= len(r.paths)-1 {
		return nil, false
	}
	r.cursor++
	return r.reresolve()
}

func (r *Router) reresolve() (Page, bool) {
	route, err := r.table.Resolve(r.paths[r.cursor])
	if err != nil {
		return nil, false
	}
	r.current = route
	return r.page(route), true
}

// SetTheme updates the construction context for pages not built yet. Retained
// pages are reached separately (Pages + SetTheme), so a page first visited after
// a light/dark flip builds with the theme the terminal last reported rather
// than the one the router captured in New.
func (r *Router) SetTheme(t Theme) { r.ctx.Theme = t }

// page returns the retained page for a route, building it once.
func (r *Router) page(route Route) Page {
	key := r.table.PageKey(route)
	if p, ok := r.pages[key]; ok {
		return p
	}
	factory := r.table.Factory(route.Pattern)
	if factory == nil {
		return nil
	}
	params := make(map[string]string, len(route.Params))
	for k, v := range route.Params {
		params[k] = v
	}
	p := factory(r.ctx, params)
	// The factory got the theme through PageCtx, but a page that ignores its
	// context would still build with its own default. Pushing here makes every
	// new instance render with the current theme, uniformly with the flip push.
	if recv, ok := p.(ThemeReceiver); ok {
		recv.SetTheme(r.ctx.Theme)
	}
	r.pages[key] = p
	return p
}

// Pages returns every retained page instance, which is how the shell reaches a
// page that is built but not on screen. Retention is what makes this list
// longer than one: a theme flip has to reach those too, because a retained page
// renders the instant navigation lands on it.
func (r *Router) Pages() []Page {
	out := make([]Page, 0, len(r.pages))
	for _, p := range r.pages {
		out = append(out, p)
	}
	return out
}

// CurrentPath is the path the header shows.
func (r *Router) CurrentPath() string {
	if r.current.Pattern == "" {
		return ""
	}
	return r.current.Path()
}

// CurrentRoute is the resolved route, for palette highlighting and CLI parity.
func (r *Router) CurrentRoute() Route { return r.current }

// MergeParams folds NavigateMsg.Params into a path so callers can pass them
// separately: ("agent/sessions/:sid/chat", {sid: "mock-1"}).
func MergeParams(path string, params map[string]string) string {
	if len(params) == 0 {
		return path
	}
	segs := SplitPath(path)
	for i, s := range segs {
		if IsParam(s) {
			if v, ok := params[ParamName(s)]; ok {
				segs[i] = v
			}
		}
	}
	return JoinPath(segs)
}

func JoinPath(segs []string) string {
	out := ""
	for i, s := range segs {
		if i > 0 {
			out += "/"
		}
		out += s
	}
	return out
}

func TrimPath(p string) string {
	segs := SplitPath(p)
	return JoinPath(segs)
}

// NotFound is the route pattern the shell registers for unresolvable paths.
const NotFound = "notfound/:path"

// notFoundPage renders the bad path instead of raising an error dialog, which
// keeps a mistyped CLI argument recoverable.
type notFoundPage struct {
	path   string
	t      Theme
	width  int
	height int
}

// NotFoundPage is the factory registered under NotFound.
func NotFoundPage() PageFactory {
	return func(ctx PageCtx, params map[string]string) Page {
		return &notFoundPage{
			path: DecodeParam(params["path"]),
			t:    ctx.Theme,
		}
	}
}

func (p *notFoundPage) Route() string { return NotFound }
func (p *notFoundPage) Title() string { return "not found" }
func (p *notFoundPage) Init() tea.Cmd { return nil }

// SetTheme implements ThemeReceiver. Rendered content is derived at View time,
// so swapping the value is the whole update.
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
	hint := p.t.Dim().Render("ctrl+space opens the palette; ctrl+? shows help")
	return tea.NewView(heading + "\n" + path + "\n\n" + hint)
}
