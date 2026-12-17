# `veg chat` opening the TUI on a route with flags: query parameters on TUI routes

Goal: `veg chat --agent X --model Y --env Z --src W --sid S` opens the new shell
(`pkg/tui`) directly on the chat page for that session, with the flags carried
into the module the same way `?agent=X&model=Y` would carry into a web page's
router. The mechanism is intended to be shared with a future browser shell, so
the representation belongs in `pkg/tui/core`, not in the CLI or in the agent
module.

## 1. Why the path alone cannot carry this

`core.Route` is `{Pattern, Params}` (`pkg/tui/core/route.go:13`), and `Params`
is exactly the set of `:name` segments matched by `RouteTable.Resolve`
(`route.go:104-124`). Two consequences:

- A flag cannot be a path segment without inventing positional syntax
  (`agent/sessions/~/chat/agent/X/model/Y`) that no page wants to register a
  pattern for.
- Adding segments to a pattern changes the pattern's identity. `PageKey`
  (`route.go:138`) is pattern + the values of the pattern's params, and the
  router retains pages and stores history by that key. Encoding flags into the
  path would fork a retained `chatPage` per flag combination and pollute
  back/forward history with the same page at different flag values.

So options need to ride alongside the path, excluded from identity. That is
what a URL query string is, and the shell should model it explicitly rather
than through a side channel.

## 2. Representation in `pkg/tui/core`

`core/route.go`:

```go
type Route struct {
	Pattern string
	Params  map[string]string // :name segments, part of page identity
	Query   map[string]string // options, NOT part of page identity
}

func (r Route) Path() string // unchanged

// URL renders the route the way a browser shell will: /pat/with/params?k=v&k=v
func (r Route) URL() string

// ParseQuery turns "k=v&flag" into a map: the first '=' splits, an empty value
// is "", a bare key is "true". Sorted output on the way back out so URLs are
// stable for golden tests and for the header.
func ParseQuery(s string) map[string]string
func EncodeQuery(q map[string]string) string

type NavigateMsg struct {
	Path   string
	Params map[string]string
	Query  map[string]string
}

func GoTo(path string, params map[string]string) tea.Cmd               // unchanged
func GoToQuery(path string, params, query map[string]string) tea.Cmd
```

`core/page.go`:

```go
type PageFactory func(ctx PageCtx, params, query map[string]string) Page
```

Query stays off `PageCtx`. `PageCtx` is router-owned construction context — it
carries the theme and is re-pushed to already-built pages on a light/dark flip
(`Router.SetTheme`, `shell.App.forwardTheme`). Query is per-navigation and is
consumed once, at construction. Putting it on ctx would leave a mutable "last
navigation's query" visible to retained pages and give a future re-push path a
way to replay it.

## 3. Threading it through the shell

`shell.Options` gains `InitialQuery map[string]string` alongside `InitialPath`
(`pkg/tui/shell/app.go:56`). `New` passes both to `resolve`.

`App.resolve` today is variadic to allow an optional params map
(`app.go:364`). With query it becomes explicit:

```go
func (a *App) resolve(path string, params, query map[string]string) (core.Page, error)
```

Call sites: `New` (initial), `core.NavigateMsg` case in `Update`, and
`Router.NavigateOrNotFound` / `Router.Navigate` / `Router.Navigate`'s history
path. The router changes:

- `Navigate(path string, params, query map[string]string)` resolves the path as
  today, then stashes `query` on the resolved `Route` before asking the factory.
- The page map stays keyed by `PageKey(route)`, which ignores `Query`. Page
  retention, back/forward, and the palette's `goto:` entries are unaffected.
- History stores concrete path strings (`r.paths`), so query is not replayed on
  `Back`/`Forward`. Deliberate: query is initial state, and the state it seeds
  lives in the module, which is retained.
- `Router.CurrentRoute()` now carries the query of the navigation that last
  resolved, which is what a `URL()`-based header or a status-bar breadcrumb can
  render.

The factory's query map must be copied before being handed to the factory,
matching the existing params copy at `router.go:115-118`, so a page cannot
mutate a map the router still holds.

### 3.1 The one semantic that has to be chosen deliberately

A retained page never re-runs its factory. So navigating to a pattern+params
combination that has already been built ignores the new query, while a first
build consumes it. That is the same as a browser reload re-running the page
script against a fresh `location.search`, and it is the only behavior consistent
with query being excluded from `PageKey`.

If a future shell needs query to re-apply on an already-retained page, that is a
new message type (`core.ApplyQueryMsg` or similar) delivered to the page, not a
change to the factory contract. Do not make the factory rerun on query change;
it would defeat retention and make `Init` re-run on every palette entry.

## 4. Module side: the agent module consumes query as selection seed

The agent module already has the state object query should seed. `State.selected`
(`pkg/tui/modules/agent/agent.go:41`) is a `Selection{Agent, Model, EnvName}` that
the agents/models/environs picker dialogs write from their `Select` callbacks
(`agent.go:76-92`). Query is the same source of truth, applied once at
construction:

```go
// pkg/tui/modules/agent/agent.go
m.AddPage(RouteChat, "chat", func(ctx core.PageCtx, params, query map[string]string) core.Page {
	st.applySelection(query) // agent, model, env, src: non-empty values only
	return newChatPage(ctx, st, SessionID(params["sid"]))
})
```

`applySelection` writes into `st.selected` and, for `src`, into a new field, so
the existing status item (`agent.go:104-118`) renders the CLI-supplied values
without a second code path.

`--src` is resolved in the CLI and passed through as a `file://` URI or a repo
ref. The factory must not shell out to `git` for `@ref`; factories are I/O-free
by contract (`pkg/tui/core/page.go:20`: "Factories must not perform I/O"). That
is why the CLI is the right place for `resolveSrc` / `resolveCurrentRepoSrc`
(`pkg/agent/cmd/chat.go:76-90`), and why the browser shell will need the same
pair: resolve on the server/CLI side, put the resolved value in the query.

### 4.1 The draft session is the real prerequisite

`veg chat` with no `--sid` creates a session today. The new chat page does not:
`newChatPage` takes a `SessionID` from `params["sid"]`, and `chatPage.Init`
loads it through `Service.GetSession` (`pkg/tui/modules/agent/chat.go:49-63`).
`Service` (`pkg/tui/modules/agent/types.go:53-61`) is a read interface — no
create, no draft. `MockStore.GetSession` returns `ErrNotFound` for anything not
in the fixture set, which surfaces as `core.ErrMsg` in the status bar.

So a first navigation to `agent/sessions/<unknown>/chat` currently lands on a
chat page whose status line says "mock session not found". Before flags can map
onto query, the module needs a session identity that means "no session yet":

- A reserved path value for the new-session case. `new` is the obvious segment:
  `agent/sessions/new/chat`. It is a concrete path, so `Resolve` matches
  `agent/sessions/:sid/chat` with `sid = "new"` with no route table change. The
  factory branches on it and builds a chat page with an empty transcript and no
  `GetSession` call; the `seedSelection` query then defines the whole visible
  state, which is exactly what `veg chat --agent X` without `--sid` means.
- `Service` grows a create-or-draft entry when the real adapter lands. The
  mock can keep returning `ErrNotFound` for real IDs and simply not be called
  for `new`.
- Any `CreateSession` behavior currently inside the old `pkg/agent/cmd/tui`
  `InitialModel` / `CreateSession()` (`pkg/agent/cmd/chat.go:50-55`) is replaced
  by "navigate to `agent/sessions/new/chat`", not ported.

Guard the reserved segment: if a real session ID can ever be the string `new`,
the page factory's branch would shadow it. Either the service assigns IDs with a
prefix (mock IDs are `mock-N`, so nothing collides today) or the draft is a
separate pattern (`agent/new/chat`), which avoids the class entirely at the cost
of one more `AddPage` line. Prefer the separate pattern once the real ID scheme
is known; the `:sid` branch is acceptable for the mock phase.

## 5. CLI side

`cmd/veg/cmd/agent/chat.go` is generated from `design/cmds/agent.cue:35-77`
(Cobra wiring and the `flags.Agent__ChatPflagpole` setup only). The `Run` body
calls `libagentcmd.Chat(args, flags.RootPflags, flags.AgentPflags,
flags.Agent__ChatPflags)` — the function in `pkg/agent/cmd/chat.go`, which is
hand-written. The routing change belongs there, and nothing in `design/` or
`cmd/veg/flags/` changes.

```go
// pkg/agent/cmd/chat.go
func Chat(args []string, rflags flags.RootPflagpole, aflags flags.AgentPflagpole, cflags flags.Agent__ChatPflagpole) error {
	// commonStart, resolveSrc, resolveCurrentRepoSrc as today: src resolution
	// shells out to git and stays here.

	path, query, err := chatRoute(cflags, srcUri)
	if err != nil {
		return err
	}
	return tui.Run(path, query)
}

func chatRoute(cflags flags.Agent__ChatPflagpole, srcUri string) (string, map[string]string, error) {
	sid := cflags.Sid
	if sid == "" {
		sid = "new"
	}
	// A sid that is itself a path would otherwise change the route's shape.
	if strings.Contains(sid, "/") {
		return "", nil, fmt.Errorf("invalid session id %q", sid)
	}
	query := map[string]string{}
	for k, v := range map[string]string{
		"agent": cflags.Agent, "model": cflags.Model,
		"env": cflags.Env, "src": srcUri,
	} {
		if v != "" {
			query[k] = v
		}
	}
	return "agent/sessions/" + sid + "/chat", query, nil
}
```

`pkg/tui/app.go` grows the matching signature:

```go
func Run(initialRoute string, query map[string]string) error
func New(initialRoute string, query map[string]string) (*shell.App, error)
```

`shell.Options.InitialQuery` is what `New` forwards. `app_test.go:16` and the
other `New("")` callers in tests need the extra arg; a two-value variant is
worse than just updating the callers, given the count.

`veg tui` (`cmd/veg/cmd/tui.go:27`) can share the plumbing later: `RouteFromArgs`
would split a `?` off each arg and call `core.ParseQuery`. Today it passes an
empty query. The same function is the CLI↔browser parity point, so it should
live in `core` and be used by `tui` args, `chat`, and the browser shell's
`location.search` parse.

Note that `cmd/veg/cmd/tui.go` is also generated from `design/cmds/tui.cue`, and
the `TuiRun(args)` wrapper is hand-written. If `veg tui` should accept `?` query
args, the change belongs in the hand-written `RouteFromArgs`, not in the cue.

## 6. Files touched

| File | Change |
| --- | --- |
| `pkg/tui/core/route.go` | `Route.Query`, `Route.URL()`, `ParseQuery`/`EncodeQuery`, `NavigateMsg.Query`, `GoToQuery` |
| `pkg/tui/core/page.go` | `PageFactory` gains a `query` arg |
| `pkg/tui/core/router.go` | `Navigate`/`NavigateOrNotFound` take query, stash it on the resolved `Route`, copy into the factory call; `PageKey` unchanged |
| `pkg/tui/shell/app.go` | `Options.InitialQuery`, `resolve(path, params, query)`, `NavigateMsg` case |
| `pkg/tui/app.go` | `Run`/`New` take query; forward to `shell.Options` |
| `pkg/tui/modules/*/*.go` | five factories: ignore or read the new arg (agent seeds selection; home/info/search ignore) |
| `pkg/tui/modules/agent/agent.go` | `applySelection(query)`, draft-session branch if `new` is reserved |
| `pkg/agent/cmd/chat.go` | `chatRoute`, call `tui.Run` instead of `tui.InitialModel` + `CreateSession` |
| `pkg/tui/shell/app_test.go`, `pkg/tui/app_test.go` | `New` call sites; new table for query-excluded-from-identity and query-consumed-at-construction |

Not touched: `pkg/tui/core/route.go`'s `Resolve`/`ValidPattern` (query is never in
a path), `PageKey`, `design/`, `cmd/veg/flags/`, `pkg/agent/cmd/tui` (the old
chat TUI stays until `veg chat` is switched over, then it is deleted in a
separate change).

## 7. Tests worth writing

- `core`: `ParseQuery`/`EncodeQuery` round trip including bare keys, empty
  values, and `=` inside a value; `URL()` renders params and sorted query.
- `core`: two navigations to the same pattern+params with different query return
  the same retained page instance (`==` on the `core.Page`), and the factory ran
  once. This is the guard for query-excluded-from-identity.
- `core`: back/forward after a query navigation restores the path without
  re-running the factory.
- `shell`: `New` with `InitialQuery` delivers it to the factory for the initial
  page; `NavigateMsg{Query: ...}` delivers it for a later one; the not-found
  fallback drops the query rather than smuggling it into the not-found factory.
- `agent`: `applySelection` with all four keys sets the status item's render; a
  query with unknown keys does not panic or affect selection; `new` as `sid`
  builds a chat page with no `GetSession` call.
- `cmd`: `chatRoute` for empty flags (→ `agent/sessions/new/chat`, empty query),
  `--sid`, `--agent/--model/--env/--src`, `--src @main` resolving through
  `resolveCurrentRepoSrc`, and a `sid` containing `/` erroring.
