# TUI tracer bullet — `pkg/tui` + `veg tui`

Plan for the first runnable slice of the new TUI. Everything in here is scoped
so that the result is a **working `veg tui`**: real shell, real layout, real
navigation, real testing — but lorem-ipsum / mock content, mock actions, and
mock commands. No agent, no runtime, no DB, no Dagger.

The existing `veg agent` TUI (`pkg/agent/cmd/tui/`) stays exactly as-is and
keeps working. It is explicitly **out of scope**: we do not port, move, or
touch it in this phase. The two live side by side; porting happens in later
phases (see `tui-cmd-and-refactor-report-c.md` phases 2–3 for that work).

Status: plan. Incrementally checked off as the tracer bullet lands.

---

## 1. What the tracer bullet proves

By the end of this plan, these things are true and demonstrated end to end:

1. `veg tui` launches a brand-new, runtime-free TUI at a home page.
2. The shell owns: header/status chrome, page routing, dialog overlay,
   scoped key handling, theme, and the single compositor frame.
3. Pages are `tea.Model`s behind a small `Page` contract with optional
   capability interfaces; navigation is a message, never a root switch.
4. Placeholder modules (`home`, `agent` stub, `search` stub) register pages,
   dialogs, keybindings, and help content — without shell surgery.
5. A command palette (`ctrl+space`) and aggregated help (`ctrl+?`) work
   anywhere, driven by contributions rather than hardcoded lists.
6. The four-layer test strategy from `docs/refs/charm/tui-testing.md` is in
   place and green: pure-model tests, content goldens, headless programs,
   and a couple of terminal-byte goldens.
7. Zero imports of `pkg/agent`, runtimes, CUE, Dagger, or ADK in `pkg/tui`.

What is deliberately fake:

- All data is lorem ipsum / generated mock fixtures (fake session summaries,
  fake history trees, fake status values).
- All actions are mock commands: they update shell/page state and emit
  messages, but perform no real work.
- No `$`-command parsing, no prompt submission, no streaming.

This matches the report C constraint: `core` and generic `components` never
import domain packages; a module declares a narrow service interface it needs
and the composition root wires it — in this phase, the wiring target is a
mock service.

---

## 2. Layout of the TUI (what you see on screen)

```
┌──────────────────────────────────────────────────────────────┐
│ header:  veg ▸ agent ▸ sessions            ⏎ 12:04  ● main   │  ← chrome
├──────────────────────────────────────────────────────────────┤
│                                                              │
│   active page content                                        │  ← page layers
│   (home / agent / search / info / not-found)                 │
│                                                              │
├──────────────────────────────────────────────────────────────┤
│ status:  3 sessions  $0.00  …           ↑/k ↓/j enter esc q  │  ← chrome
└──────────────────────────────────────────────────────────────┘
```

Overlays render centered on top (z-increasing):

```
        ┌── palette / help / mock dialog ──┐
        │  consumed input while open       │
        └──────────────────────────────────┘
```

Geometry rules (from `docs/refs/charm/tui-lipgloss.md` and the existing
`pkg/agent/cmd/tui/layout.go`, which is the proven pattern we are
reimplementing, not copying):

- One `lipgloss.Compositor` per frame in the shell's `View()`.
- Layers have semantic IDs: `chrome.header`, `chrome.status`,
  `page.<route>.<name>`, `overlay.<dialogID>`. Empty-ID layers are invisible
  to `Hit` — every hit-testable layer gets an ID.
- Header/status heights are measured (`lipgloss.Height`), never hardcoded;
  the page area is the remainder. `stackLayers`-style measured stacking is
  the only vertical layout primitive.
- Pointer routing: `View.OnMouse` → `comp.Hit(x, y)` → `LayerHitMsg{ID, Mouse,
  RelX, RelY}` (layer-relative coords), dispatched by layer ID. Dialog-open
  clears/suppresses other layer IDs (consume-all parity), same as the current
  dialog manager does.
- Cursor: only the shell returns `tea.View`; pages may declare a cursor
  relative to a named layer and the shell resolves it. (`GetLayer`'s X/Y are
  parent-relative; `Hit` bounds are absolute — see
  `tui-cmd-and-refactor-report-c.md` §2.6. In this phase only the palette
  input needs a cursor, so the convention is exercised but simple.)

---

## 3. Architecture

### 3.1 Directory layout

```
pkg/tui/
  core/
    page.go        # Page interface + optional capability interfaces
    module.go      # Module registration
    route.go       # Route parsing/matching, params, navigation messages
    router.go      # retained page instances, back/forward
    app.go         # shell model: frame, chrome, overlays, key dispatch
    frame.go       # layer tree assembly, OnMouse, cursor resolution
    keymap.go      # scoped key dispatch (dialog > focused > page > global)
    help.go        # help aggregation over contributors
    theme.go       # immutable Theme value, LightDark styles
    mock.go        # mock Service/Ctx implementations for the tracer bullet

  components/
    chrome/        # header + status bar renderers (string content, no models)
    dialogs/       # Dialog interface, DialogSpec, dialog manager (from
                   # dialog.go/dialog_registry.go patterns)
    palette/       # ctrl+space command & navigation palette

  modules/
    home/
      module.go    # registers /home; welcome content
    agent/
      module.go    # registers /agent/...; mock service adapter
      pages/sessions.go   # mock session table (lorem data)
      pages/chat.go       # mock transcript + input (non-submitting)
      dialogs.go          # mock models/agents/envs dialogs (lorem)
    search/
      module.go    # registers /search/...; placeholder pages
      pages/history.go
      pages/search.go
    info/
      module.go    # registers /agent/info style detail page (lorem tabs)

  app.go           # composition root: build modules, wire mock service,
                   # construct shell, run program

cmd/veg/cmd/tui.go # replaces TuiRun stub: args → route → tuiapp.Run
```

Import direction is enforced and testable (see §6): `core` and `components`
import only Charm + stdlib. `modules/*` import `core` (+ optionally a narrow
service interface they define). Only `app.go` may know module constructors.
Nothing imports `pkg/agent`.

### 3.2 Page contract

Minimal interface, optional capabilities via type assertion (never one fat
interface — the lesson from both the architecture doc and report C §3.1):

```go
// core/page.go
type Page interface {
    tea.Model                     // Init / Update / View
    Route() string                // "home", "agent.sessions", …
    Title() string                // header text
}

// optional, discovered by the shell:
type layerContributor  interface{ Layers() []*lipgloss.Layer }
type mouseHandler      interface{ HandleMouse(id string, msg tea.MouseMsg, relX, relY int) tea.Cmd }
type dialogContributor interface{ DialogSpecs() []*DialogSpec }
type helpContributor   interface{ HelpSections() []HelpSection }
type cursorProvider    interface{ Cursor() (layerID string, cursor *tea.Cursor) }
```

Pages are constructed by their module with only what they need (theme,
navigate sink, their own mock service). They emit navigation as messages:

```go
type NavigateMsg struct {
    Path   string            // "agent/sessions"
    Params map[string]string // e.g. {"sid": "mock-1"}
}
```

The shell handles `NavigateMsg`; pages never mutate shell state. This deletes
the `m.root.updateCurrName(...)` reach-back pattern at birth instead of
porting it.

### 3.3 Routing

```text
/home
/agent/sessions
/agent/sessions/:sid/chat
/agent/sessions/:sid/info
/search/history
/search/search
```

- A `Route` is segments + typed params; `Resolve(path) (Page, params, error)`.
- Unknown route → a `not-found` page (renders the bad path), never an index
  into a `views []string` slice and never an error dialog.
- Page instances are retained per route pattern + param identity; domain data
  always comes from the (mock) store, retained UI state is draft/scroll/focus.
- Back/forward history in the router (alt+left/right).
- CLI args become the initial route: `veg tui agent/sessions/mock-1/chat`.

### 3.4 Module contract

```go
type Module interface {
    Name() string
    Pages() []Page            // factories actually; lazily constructed
    DialogSpecs() []*DialogSpec
    HelpSections() []HelpSection
    StatusItems() []StatusItem   // status-bar contributions
}
```

Modules register once in `app.go`. Adding the `gen` or `flow` stub later is a
directory plus one registration line — that is the acceptance test for the
architecture.

### 3.5 Input routing (scoped, ordered)

Per `docs/refs/charm/tui-architecture.md` §5 and report C §2.5 — global keys
cannot blindly precede a focused text editor (bubbles textarea owns
`ctrl+a/e/k/p/t/m` by default):

1. dialog open → dialog consumes everything (incl. mouse)
2. focused component consumes its bindings (e.g. textarea, palette filter)
3. active page bindings
4. global bindings: `ctrl+space` palette, `ctrl+?` help, `alt+left/right`
   history, `ctrl+d` quit

`ctrl+space` is safe everywhere; `ctrl+k` for the palette is gated to
"no focused editor" (textarea owns it as delete-after-cursor). Same-key
re-press closes the open dialog (fixes the existing toggle gap). Every rule
gets a conflict test (§6).

### 3.6 Theme

Immutable `Theme` value derived from `tea.BackgroundColorMsg.IsDark()` via
`lipgloss.LightDark`, threaded through constructors. No package-level style
mutation (the `applyTheme` global-mutation pattern is the anti-pattern here;
report C §6). Semantic colors: `text`, `accent`, `border`, `selected`,
`statusOK`, `statusWarn`, `statusErr`.

### 3.7 Mock service seam

One tiny interface, defined where the mock consumer needs it, satisfied by
mock data in this phase and by real adapters in later phases:

```go
type SessionsService interface {
    List(ctx context.Context) ([]SessionSummary, error)
    Get(ctx context.Context, sid string) (SessionSnapshot, error)
}
```

`core/mock.go` provides lorem fixtures and a fake stream of activity events
(buffered channel + ticker → `p.Send`, exercising the background-work
pattern with zero runtime dependencies).

---

## 4. Shell frame assembly

The shell (`core/app.go`) is the only `tea.Model` that returns `tea.View`.
Per frame:

1. Ask the active page for its layers (`layerContributor`), or wrap its
   string `View()` in a single full-area layer for simple pages.
2. Stack chrome (header, status) by measured height; page area below.
3. Append the overlay layer if a dialog is open (measured centering, `Z(1)`).
4. Build the compositor, set `AltScreen`, `MouseMode=CellMotion`, the
   `OnMouse` hit closure, `WindowTitle`, and the resolved cursor.
5. `comp.Render()` into `View.Content`.

Everything blocking is a `tea.Cmd`; the only goroutines are the mock-event
producer and (in tests) the message injector, both `p.Send`-only with
revision tags.

---

## 5. Implementation order (each step leaves `veg tui` runnable)

| Step | Deliverable | Tests added |
|---|---|---|
| 1 | `core`: Theme, Route/Resolve, NavigateMsg, shell skeleton rendering chrome + home page (all lorem) | route table, theme value, home content golden |
| 2 | capability interfaces + frame assembly (layers, OnMouse, cursor) | hit-test coordinates, RelX/RelY, cursor resolution |
| 3 | `veg tui` command wired: args → initial route; unknown route page | cmd-level arg parsing table |
| 4 | dialog system (DialogSpec/manager from existing patterns) + help dialog with aggregated sections | open/close/toggle, Esc, focus restore, consume-all |
| 5 | scoped key dispatch (§3.5 rules) | global-vs-editor conflict table (esp. textarea `ctrl+a/e/k/p/t/m`), `ctrl+space` always |
| 6 | palette component (fuzzy over routes + mock commands) → NavigateMsg | palette filter/accept emits navigate; headless end-to-end nav |
| 7 | modules: home, agent (sessions/chat mock), search stubs, info | per-page content goldens at 80x24 / narrow / wide |
| 8 | back/forward + status-bar contributions + status items | router history, status fold |
| 9 | headless program harness (per `tui-testing.md` §5 helper shape) + a few terminal-byte goldens | nav workflow, dialog workflow, race runs |
| 10 | import-direction lint (go test that `pkg/tui/core|components` do not import `pkg/agent`) | the lint itself |

Deliberately not in this phase: real services, `$` commands, streaming,
transcript caching, optimistic prompts, autocomplete, multi-session stores,
porting any `pkg/agent/cmd/tui` file. Those are report C phases 2–4.

---

## 6. Testing

Per `docs/refs/charm/tui-testing.md` — four layers, **no teatest** (v2 teatest
is pinned to rc.1; upstream uses native program options):

1. **Pure model tests** (default). Construct pages/shell, `Update` with
   synthetic `tea.KeyPressMsg{Code:…}`, `WindowSizeMsg{80,24}`, assert state.
   No program, no I/O — possible because everything is mock-seamed and
   constructors do no I/O.
2. **View-content goldens** on `View().Content`, `ansi.Strip` + CRLF
   normalized, `ansi.StringWidth` for width invariants. Fixed `TERM`, fixed
   color profile (`Ascii` for content goldens), fixed timestamps/IDs in
   fixtures. Widths: 60, 80, 120.
3. **Headless program**: `WithContext` timeout, `WithInput(nil)`,
   `WithOutput(&buf)`, `WithWindowSize`, `WithColorProfile`,
   `WithoutSignalHandler`; ordered `p.Send` from a goroutine; assert on the
   **final model** from `p.Run()`. Wrapper to zero out `Init` for workflow
   tests (a `WithoutInit` model wrapper), while Init behavior itself gets its
   own test (ticks + `RequestBackgroundColor` handled explicitly).
4. **Terminal-byte goldens**: a handful only — altscreen + cursor metadata +
   final flush. Updated with `go test -update`, reviewed deliberately.

Key test targets for this phase specifically:

| Target | Why |
|---|---|
| Route resolve table (every path, unknown, missing param) | the router is the core contract |
| Key-scope conflicts vs textarea defaults | the #1 predictable bug (report C §2.5) |
| Dialog open/close/re-open same key, Esc, focus restore | ports the existing gap fix |
| Palette: filter, accept → NavigateMsg → shell switches page | proves navigation end to end |
| Hit-test RelX/RelY at header-grown and dialog-open frames | measured-layout regression guard |
| Cursor resolution with overlay open | parent-relative GetLayer trap |
| Mock event stream arrives, is revision-guarded, races clean | background pattern proof |
| Content goldens for every page at 3 widths | layout discipline |
| Import-direction lint | keeps core domain-free forever |

Commands: `go test ./pkg/tui/...`, `-race` once async mock wiring lands,
`-count=20` for flake hunting.

---

## 7. Acceptance criteria

- [ ] `veg tui` opens at `/home` with chrome + lorem content; `go build ./cmd/veg` clean.
- [ ] `veg tui agent/sessions` (and deep paths) land on the right mock page; bad paths show not-found.
- [ ] Navigate anywhere via palette (`ctrl+space`) and via page-local actions; back/forward works.
- [ ] Help (`ctrl+?`) shows aggregated, structured sections from all modules; help text lives with contributors.
- [ ] Dialogs open/consume/close/toggle correctly; focus restores; conflicts with a focused editor are impossible per tests.
- [ ] All four test layers present; `go test -race ./pkg/tui/...` clean; goldens stable across runs (`-count=20`).
- [ ] `pkg/tui/core` + `components` import zero domain packages (lint-enforced).
- [ ] `veg agent` and `pkg/agent/cmd/tui` untouched and still working (`go build` + existing tests pass).

---

## 8. Risks / notes

- **Fat-interface drift.** The Page contract must stay minimal; capabilities
  are added only when a second page needs them. Revisit before phase 2 (agent
  port) so the contract the agent pages must satisfy is not invented twice.
- **Router/CLI grammar alignment.** Route segments should mirror the CLI tree
  (`Agent__Chat__Session__Chat` ↔ `agent/sessions/:sid/chat`) so future
  `veg agent --session X` resolution is the same code path.
- **Cursor convention** must be decided in step 2, not retrofitted: pages
  declare (layerID, cursor); shell resolves. Absolute coords come from hit
  bounds math over the known tree, not `GetLayer` X/Y.
- **Mock realism.** Mock fixtures should mimic the shape of report C's DTOs
  (`SessionSummary`, `SessionSnapshot`) so phase 2's real adapter is a
  swap-the-implementation change, not a page rewrite.
- **Charm version pinning.** bubbletea v2.2.0 / bubbles v2.2.2 / lipgloss
  v2.1.1 as in go.mod; verify APIs against `.extern/charm/` sources when in
  doubt (per `docs/refs/charm/AGENTS.md`).

---

## 9. STATUS (read first)

Branch `tui-refactor-b-1` @ `874f578`. Steps 1–8 landed: `pkg/tui/{core,shell,
components,modules,app.go}` + `cmd/veg/cmd/tui.go` (~4k LoC). `go build ./...`
and `go vet ./pkg/tui/...` clean. `pkg/agent/cmd/tui` untouched.

**Left: steps 9–10 — zero tests exist** (no `_test.go`, no `testdata`). No §7
criterion is verified. §3 drifted from the code; these notes win.

Divergences (deliberate, don't revert):
- Shell is its own package. `core` ← `components` ← `shell` ← `tuiapp`; modules
  → core+components. Shell-in-core was an import cycle, and "core = charm +
  stdlib only" is now literally true — that's what step 10's lint should assert.
- No cursor tree-walk: `lipgloss.Layer` has no child list and `GetX/GetY` are
  parent-relative. `core.Offsets` records absolute positions during frame
  assembly instead. Never read geometry back off the compositor.
- Two cursor interfaces: pages `CursorProvider`, dialogs `DialogCursor` (the
  manager knows the centered offset). Open dialog wins.
- `Command.Run` is a `tea.Cmd`. `chrome.Header/StatusBar` take a `width`.
  Back/forward are alt-arrows only (bare arrows belong to pages).
- Goldens: local `pkg/tui/internal/goldentest` (`Normalize` + `RequireEqual`,
  `-update`) to avoid a go.mod require. `teatest` is confirmed absent — headless
  tests use native program options.

Fix before goldens: `chatPage.View()` and `infoPage.View()` call `relayout()` —
mutation in View. Also a real bug: search registers `search/search` (no params)
but reads `params["q"]`, so the query is always empty — register
`search/search/:q` or drop it. `palette.SetSize` writes back to `m.maxFit`, so
it can only shrink. `core/mock.go` is dead: it wants a `*tea.Program`, which is
the `SetProgram` reach-back we're deleting — prefer a module-owned `tea.Cmd`.

Resume:
1. Step 10 first, cheapest and permanent: import-bound test via `go list -deps`
   for `core` + `components/...` — no `pkg/agent`, dagger, cue, ADK, and never
   `pkg/tui/shell` or `modules`. Whitelist charm.land/*, charmbracelet/x/ansi,
   and charmbracelet's transitive leaves only.
2. Pure-model tests: route table (all registered paths, params, unknown, dup),
   key-scope conflicts (assert q/ctrl+k/ctrl+d don't fire when a page reports
   `HasFocusedEditor()`), dialog open/toggle/esc/focus-restore, history trunc.
   Drive `Update` with `tea.KeyPressMsg{Code: …}`.
3. Content goldens at 60/80/120 for home, sessions, chat, info, search, search
   query, notfound; `-update` → re-run plain → `-count=20` → `-race`.
4. Headless program tests (assert the model from `p.Run()`) + a few byte goldens.

