# A - TUI cmd and refactor — Charm v2 landscape, current assets, and architecture options

Companion to `tui-sketch-prompt.md` (the task list). Sources inspected directly:
`.extern/charm/{bubbletea,bubbles,lipgloss,x,glamour}` (pinned checkouts matching
the `charm.land/*` versions in `go.mod`: bubbletea v2.2.0, bubbles v2.2.2, lipgloss
v2.1.1, glamour v2.0.1), `pkg/agent/cmd/tui/*` (the working agent TUI), and the
existing working docs in `docs/refs/charm/` (`lipgloss.md`,
`tui-test-validation.md`; the older `charm-v2-*.md` working notes are no
longer in the tree).

---

## 1. What modern Charm v2 looks like

### 1.1 The Elm architecture is the base contract

`bubbletea/tea.go` defines the whole framework in a few types:

```go
type Msg = uv.Event                      // ultraviolet event
type Model interface {
    Init() Cmd
    Update(Msg) (Model, Cmd)
    View() View                          // v2: returns a struct, not a string
}
type Cmd func() Msg
```

Everything else is composition of these. There is deliberately no framework
above this — routing, pages, dialogs, and layout are application concerns.

### 1.2 Declarative views: the biggest v2 idea

v1's imperative toggles (`tea.WithAltScreen()`, `tea.EnterAltScreen`,
`tea.EnableMouseCellMotion`, `tea.ShowCursor`, `tea.SetWindowTitle`, …) are gone.
`View()` returns a `tea.View` struct whose fields *declare* the terminal state
each frame (verified against `tea.go:97-259` and the upgrade guide):

| Field | Purpose |
|---|---|
| `Content` | rendered styled string |
| `AltScreen` | alternate screen buffer |
| `MouseMode` | `None` / `CellMotion` / `AllMotion` |
| `OnMouse` | `func(MouseMsg) Cmd` — pointer routing hook, invoked against the *last rendered frame* |
| `Cursor` | hardware cursor position/shape/blink (`*tea.Cursor`), or nil to hide |
| `WindowTitle`, `ForegroundColor`, `BackgroundColor` | terminal chrome |
| `ReportFocus`, `DisableBracketedPasteMode`, `KeyboardEnhancements` | input protocol flags |
| `ProgramStatus`, `ProgramResume` | OSC 7501/7577 status & resume |
| `ProgressBar` | native terminal progress bar |

`OnMouse` is the important one for composability: the view owns a hit-test
closure and converts raw pointer events into addressed messages. The canonical
pattern is `bubbletea/examples/clickable/main.go`:

```go
func (m model) View() tea.View {
    root := lipgloss.NewLayer(bg).ID("bg")
    for i, d := range m.dialogs { root.AddLayers(d.view().Z(i+1)) }
    comp := lipgloss.NewCompositor(root)
    v.MouseMode = tea.MouseModeAllMotion
    v.OnMouse = func(msg tea.MouseMsg) tea.Cmd {
        return func() tea.Msg {
            if id := comp.Hit(msg.Mouse().X, msg.Mouse().Y).ID(); id != "" {
                return LayerHitMsg{ID: id, Mouse: msg}
            }
            return nil
        }
    }
    v.SetContent(comp.Render())
    return v
}
```

### 1.3 Keys, paste, and mouse messages

- `tea.KeyMsg` is an **interface** (press + release); ordinary handling matches
  `tea.KeyPressMsg` (`key.go:190`). Matching by `msg.String()` (`"ctrl+c"`,
  `"space"`) or fields (`Key.Code`, `Key.Text`, `Key.Mod`).
- New key fields: `ShiftedCode` (shift+letter), `BaseCode` (US PC-101 layout for
  international keyboards), `IsRepeat` (auto-repeat, Kitty protocol), and
  `Keystroke()` (modifier-explicit form). These matter for chat input feel and
  non-US layouts.
- Paste is no longer a key event: `tea.PasteMsg{Content}`, plus
  `PasteStartMsg`/`PasteEndMsg`. Bracketed paste is on by default, controlled by
  `View.DisableBracketedPasteMode`.
- Mouse is an interface with concrete event types: `MouseClickMsg`,
  `MouseReleaseMsg`, `MouseWheelMsg`, `MouseMotionMsg` (`mouse.go:46-130`);
  data via `msg.Mouse()` (`Mouse{X, Y, Button, Mod}`). Buttons renamed
  (`MouseLeft`, `MouseWheelUp`, …).
- Focus events exist as messages (`FocusMsg`/`BlurMsg`) when `ReportFocus` is on.

### 1.4 Lip Gloss v2: layers and the compositor

`lipgloss/layer.go` is the first-party overlay/layout system:

- `Layer` is pure data: content, `X()/Y()/Z()`, `ID()`, child layers. Measured
  bounds are computed at flatten time — dynamic sizes and resizes are handled
  by construction.
- `Compositor` flattens the tree once per frame (`flatten()`), sorts by z,
  indexes layers by ID, and provides:
  - `Hit(x, y) LayerHit` — highest-z-first walk, empty-ID layers ignored
  - `GetLayer(id)` — lookup (used for cursor offsetting)
  - `Render()` — draw onto a canvas sized to the union of bounds
  - `Refresh()` — re-flatten after tree mutation
- Under the hood the renderer is Ultraviolet cell-buffer rendering with
  synchronized output (`x/cellbuf`, `x/vt` terminal emulator), color-profile
  downsampling at the output layer, and cross-platform termios.

Other Lip Gloss v2 facts: `Style` is a plain value (renderer removed),
`lipgloss.Color(...)` is a function returning `image/color.Color`,
`LightDark(isDark)` replaces `AdaptiveColor`, and `lipgloss/tree` exists as a
rendering subpackage (distinct from bubbles' interactive `tree`).

### 1.5 Bubbles v2 inventory

`charm.land/bubbles/v2` components, all v2-migrated (getter/setter sizing,
`DefaultStyles(isDark)`, `KeyPressMsg` in `Update`, explicit light/dark):

`textarea`, `textinput`, `list` (fuzzy filtering, delegates), `table`, `tree`
(**new in v2** — interactive expand/collapse, selection, keymap + help model),
`viewport` (now with native wheel including horizontal, `SoftWrap`,
`LeftGutterFunc`, highlights, `StyleLineFunc`, `FillHeight`, `GetContent`),
`filepicker`, `help` (`ShortHelp`/`FullHelp` via the `key.Binding` keymap
interface), `key`, `spinner`, `progress`, `paginator`, `stopwatch`, `timer`,
`cursor`.

Two patterns worth internalizing from their source:

- **Capability via interfaces**: `help.KeyMap` is implemented by every
  component's `KeyMap` struct (`ShortHelp() []key.Binding`,
  `FullHelp() [][]key.Binding`); `list.ItemDelegate` lets items contribute
  render/update behavior. Help and delegation are folds over small interfaces,
  not hardcoded switches.
- **Constructor + options + setters**: `New(opts ...Option)` then
  `SetWidth/SetHeight`; no public fields.

### 1.6 Testing

v2 has first-class headless support; `x/exp/teatest/v2` and `x/exp/golden` are
the helpers. Program options relevant to tests: `WithContext`, `WithInput`
(nil disables input and startup probes), `WithOutput`, `WithWindowSize`,
`WithColorProfile`, `WithEnvironment`, `WithFPS`, `WithoutRenderer`,
`WithoutSignals`, `WithoutSignalHandler`, `WithFilter`. `teatest.NewTestModel`
wraps this with `Type`, `Send`, `Quit`, `Output`, `FinalOutput`, `FinalModel`,
and `RequireEqualOutput`. Golden helpers: `golden.RequireEqual` with
`go test -update`. The four layers and their veg mapping are already specified
in `docs/refs/charm/tui-test-validation.md` (pure model tests → content goldens →
headless program → terminal-byte goldens).

### 1.7 Examples as pattern library

`bubbletea/examples/` (~60 programs) is the practical reference set. Most
relevant here: `clickable` (layers + hit routing + drag), `composable-views`
(focus-switch between two child models), `tabs` (view-state switching with
`LightDark` styles), `views` (update-function dispatch per state),
`split-editors` and `textinputs` (multiple inputs with focus switching),
`tui-daemon-combo` (TUI + daemon mode via `WithoutRenderer`), `suspend`,
`exec`, `pipe`, `send-msg`, `capability`, `query-term`. No example implements a
multi-page application with a router or command palette — that layer doesn't
exist in Charm and must be application-owned (which is exactly the refactor's
scope).

---

## 2. What already exists in the veg TUI

`pkg/agent/cmd/tui/` is substantially built and already uses the key v2
mechanisms. Inventory by concern:

### 2.1 Root model and view switching (`root.go`)

- `Model` root with `curr tea.Model` plus named fields for each view
  (`dash`, `list`, `info`, `chat`); `views = ["list", "chat", "info"]` with
  index-cycling (`updateCurr`/`updateCurrName`). Views are lazily constructed
  and retained — state survives switching.
- `InitialModel(R, AR, view)` entry used by `pkg/agent/cmd/main.go` (`veg agent`
  → view `list`) and `pkg/agent/cmd/chat.go` (`veg chat` → view `chat`). The
  "open the TUI at a specific page" mechanism exists; it's just a hardcoded
  switch.
- Header layer rendered in root `View()` (hidden on chat), measured with
  `lipgloss.Height`.
- Frame clock: `tea.Every(300ms)` → `TickMsg`; used for redraws, cost recompute
  after the model fetch, env-stats and git-stats refresh.
- Session plumbing: `sessionUpdatesMsg` (batched subscription events via
  `program.Send` from a goroutine at 120Hz flush), revision-guarded
  `sessionLoadedMsg` / `queueStateMsg` reconciliation, `sendResultMsg` for
  async chat sends, `activityMsg`.

### 2.2 Layer-based pointer routing (`layout.go`, `root.go`)

Completed per the layout-migration plan (the interim zone code is gone):

- `LayerHitMsg{ID, Mouse, RelX, RelY}` — compositor hit result with
  layer-relative coordinates.
- `layerProvider` (`Layers() []*lipgloss.Layer`) and `mouseHandler`
  (`HandleMouse(id, msg, relX, relY) tea.Cmd`) interfaces; every view
  implements both.
- Root `View()` builds one compositor per frame: header layer + container of
  view layers (+ dialog layer, with ID-clearing for consume-all parity), sets
  `AltScreen`, `MouseMode`, the `OnMouse` hit-test closure, and offsets the
  textarea cursor by `comp.GetLayer(chatLayerInput)` for `View.Cursor`.
- Per-view layer IDs are semantic constants (`chat.messages`, `chat.status`,
  `chat.error`, `chat.input`, `chat.info`, `list.table`, `list.input`,
  `info.tab.N`, `info.content`) and mouse handlers route on them.
- `stackLayers` helper positions layers by measured height.

### 2.3 Dialog system (`dialog_registry.go`, `dialog.go`, `*_dialog.go`)

- `Dialog` interface: `Update(tea.Msg) tea.Cmd`, `View() string`,
  `SetSize(w, h)` — self-contained components owning their keymaps.
- `dialogSpec{id, key.Binding, func(DialogContext) Dialog}` — a registry of
  keybound dialog constructors, with a shared `DialogContext` carrying view
  name, theme, help text, and current models/agents/environs.
- `dialogProvider` interface lets each view contribute its own dialog specs
  (`dialogSpecsForView`); help dialog aggregates per-view `HelpText()`
  (`helpProvider` interface + `fullHelpText()`).
- `dialogManager` handles open/close, focus suspend/restore
  (`dialogFocus.SuspendFocus`), keyed consume-only mouse routing, and centered
  layer rendering.
- Concrete dialogs: `modelsDialog` (table with cost/context columns),
  `agentsDialog`, `envsDialog`, `helpDialog` (scrollable viewport), and
  `messageDialog` (placeholder for settings/history).
- **Gap vs. the task list:** there is no ctrl+space/k global palette dialog
  yet — but the registry/overlay machinery to add it (another dialogSpec +
  dialog) is in place.

### 2.4 Keymaps (`keymaps.go`)

Root (`add`, `quit`), dash, list (`del`, `back`, `info`, `load`, `refresh`,
`sort`), chat, info keymaps — all `key.Binding` sets implementing the
`help.KeyMap` short/full interface. Root key handling in `Update` shows the
current tension: dialog gate → `dialogForKey` → view-specific special cases
(`n` for new session, `q` quit-vs-input passthrough) → forward to `curr`.

### 2.5 Chat rendering pipeline (`msgs.go`, `chat.go`, `stream.go`)

- `renderMessages` folds session events into styled lines: user/agent text
  (glamour markdown, `WithStylePath("dark")`, `WithWordWrap`), thoughts
  (3-level verbosity), tool calls/responses (compact/preview/full), per-turn
  summary lines with durations, token/cost columns, and env-version diffs.
- `completedTurns` maps events into turn ranges; costs (`costs.go`) attach USD
  amounts to events and turns from fetched model metadata; context-window
  gauge blends 256-color levels (`gaugeStyle`).
- Streaming accumulation (`recordStreamEvent`/`mergeStreamEvent`) merges
  partial deltas by event ID with thought/text separation and interruption
  cleanup; covered by unit tests (`stream_test.go`, `msgs_test.go` — direct
  model tests with synthetic `testSession` fixtures, the tracer-bullet
  approach already started).
- Chat view composes five ID'd layers; drag selection (`selection.go`) does
  normal/block selection over the viewport with clipboard copy.

### 2.6 Background data (`gitinfo.go`, `costs.go`)

Env-stats (per-turn Dagger diffs, batched DB lookups, bounded in-flight
fetches), git working-tree stats (5-minute staleness, sticky text + spinner
icon slot), cost recompute — all tea.Cmd-based with revision/immutability
discipline. This is the "background work must survive navigation" machinery;
it lives on the root, which is why pages retain state today.

<!--
No, the background work is being able to start an agent session and switch over to another session.
Or go do a search, or go check in on workflows, or go deal with the kanban / issue comments (none exist yet)
 -->

### 2.7 Known structural gaps (the refactor's targets)

1. **View switching is a switch statement + index**, not a router. `views`
   slice, per-view pointer fields on root, hardcoded header/title logic per
   view name.
2. **Root `Update` is a god-switch** — session events, queue state, dialogs,
   key routing, ticks, resizes, per-view passthroughs all in one function
   (~200 lines, with acknowledged slop in `createSession`).
3. **Pages reach back into root**: `m.root.clearSession()`,
   `m.root.updateCurrName("chat")`, `m.root.createSession()` — views mutate
   global state rather than emitting messages.
4. **Help is stringly typed**: `HelpText()` returns prose; bubbles' structured
   `ShortHelp`/`FullHelp` keymap model is only partially used (root keymap
   implements it; help dialog renders hand-written text).
5. **No welcome/home page, no search/history modules, no command palette.**
6. **Session service seam missing**: `common.Session*` package-level calls in
   root/list block headless tests for list and creation flows (documented in
   `tui-test-validation.md` §6).
7. **Cobra-side duplication**: `veg agent` and `veg chat` are two command
   entrypoints each doing runtime setup + `InitialModel(view)`; the "one TUI
   binary, many pages, args as route params" shape isn't there yet.

---

## 3. What "well-structured, composable Charm" looks like

Charm provides the Elm loop, declarative views, layers, and components. It
deliberately does not provide an application framework. The idiomatic
composition patterns, drawn from the upstream sources and from what the veg
codebase has already proven out:

1. **The model tree is the component tree.** Composition = parent `Update`
   forwarding scoped messages to children, parent `View` composing child
   output (`examples/composable-views`). For full-screen pages, prefer
   "one active page model + retained instances" over giant nestings — this is
   what the veg root does and it works.
2. **Interfaces are the composition contract.** Small optional interfaces
   (`layerProvider`, `mouseHandler`, `dialogProvider`, `helpProvider`,
   `SuspendFocus`) let the root discover capabilities without knowing page
   types. Bubbles does the same (`help.KeyMap`, `list.ItemDelegate`). New
   cross-cutting features (palette, help) should follow this pattern, not add
   root switch arms.
3. **Layers for everything positional.** ID'd layers + compositor for hit
   routing and cursor surfacing; measured heights (`lipgloss.Height/Width`)
   everywhere; no hand-derived offsets (the layout migration plan's acceptance
   criteria are the standing rule).
4. **Registries over switches for contribution.** Dialogs already do this
   (`dialogSpec` + `dialogProvider`). Keybindings, help content, palette
   entries, and pages should aggregate the same way — analogous to how cobra
   help builds through command nesting. This directly answers the task list's
   `ctrl+?` and `ctrl+space/k` requirements.
5. **Messages as facts, addressed narrowly.** One message type per fact
   (`selectModelMsg`, `sessionUpdatesMsg`, `LayerHitMsg`), revision-tagged for
   async staleness, `tea.Batch`/`tea.Sequence` with understood ordering rules.
   A Redux-style global store is not idiomatic here; the shared-context
   constructor pattern (`DialogContext`) is the Go analog of dependency
   injection.
6. **Background work lives behind seams.** Goroutines write to the program via
   `program.Send` only; all DB/Dagger/network work is `tea.Cmd` returning
   messages; caches carry immutability or revision guards. To make pages
   movable, the *service calls* (`common.Session*`) need an interface seam
   owned by the TUI package.
7. **Testability shapes the architecture.** The headless strategy in
   `docs/refs/charm/tui-test-validation.md` requires: construction without I/O
   (list currently violates this), service seam, no package-global style
   mutation during parallel tests. A refactor that adds these seams pays for
   itself immediately in the test layer.

---

## 4. Architecture options

Three options, ordered by how much they change the current code. All keep the
same Charm primitives; they differ in where the seams go.

---

### Option A — Flat refactor in place (evolve the current root)

Keep `pkg/agent/cmd/tui` where it is; generalize what exists without moving
directories.

```
pkg/agent/cmd/tui/
  root.go          // slimmer: router + global keys + overlay stack
  router.go        // NEW: page registry, route params
  registry.go      // NEW: keybinding/dialog/help/palette aggregation
  page.go          // NEW: Page interface
  (existing views and dialogs unchanged)
```

Sketch of the Page interface:

```go
type Page interface {
    tea.Model                       // Init/Update/View
    Route() string                  // "agent.chat", "agent.list", ...
    Title() string
}
// optional capabilities, discovered via type assertion:
type keyContributor interface{ KeyBindings() []key.Binding }
type dialogContributor interface{ DialogSpecs() []*dialogSpec }
type helpContributor interface{ HelpMap() [][]key.Binding }
```

- Replace the `views []string` switch and per-view root fields with
  `pages map[string]Page` (lazily built, retained).
- `veg agent` → `InitialModel(R, AR, "agent.list")`; `veg chat` →
  `"agent.chat"`. Flags/args become route params in a small `RouteParams`
  struct.
- Add the palette as one more `dialogSpec` bound to ctrl+space, whose entries
  aggregate from registered pages.
- Help dialog reads structured `FullHelp` groups folded across root + page +
  focused component instead of `HelpText()` strings.
- Do NOT move session calls behind a seam in this option; root keeps owning
  them.

**Pros**

- Lowest risk; no import churn; everything keeps working while each step lands.
- Matches "let's not move things to begin with" and the tracer-bullet approach.
- Registries give immediate wins: palette, aggregated help, args-as-routes.
- Root `Update` can shrink incrementally (each case that becomes a registry
  fold is one less hardcoded arm).

**Cons**

- Root stays the composition god; pages still mutate root state
  (`m.root.updateCurrName`), so coupling persists.
- No test seam → list/creation flows remain untestable headlessly.
- "Modules" are conventions, not enforced boundaries; the modules/ vs
  components/ directory ask in the task list goes unmet.
- The `dash.go` dead scaffold stays tempting-but-unused.

---

### Option B — App shell + module-scoped pages (router-first, service-seamed)

Introduce a real shell/page split with module directories and a service seam.
This is the React-router/TanStack-inspired shape mapped onto Elm terms.

```
pkg/tui/
  app/                     // the shell: owns the tea.Program, frame, nav stack
    app.go                 // App model: header, page host, overlay stack
    router.go              // registry: route name -> PageFactory
    route.go               // Route{name, params}; commands to navigate
    keys.go                // global key routing + aggregation
    help.go                // help model aggregation (ShortHelp/FullHelp)
    palette.go             // ctrl+space/k command palette dialog
  page/
    page.go                // Page interface + capability interfaces
  components/              // shared chrome and widgets
    dialog/                // Dialog interface + manager (from current code)
    header/, selection/, ...
  modules/
    agent/
      module.go            // registers pages, dialogs, keys, help
      pages/list.go, chat.go, info.go
      service.go           // SessionSvc interface + common.* adapter
      components/          // agent-private views
    search/
      pages/history.go, search.go   // placeholder module
```

Key design points:

- **Page contract** (superset of Option A's): `Route()`, `Title()`,
  `Init/Update/View`, optional `Layers()`, `HandleMouse()`, `DialogSpecs()`,
  `KeyBindings()`, `Help()`, `SuspendFocus()`. Pages are constructed by their
  module's factory with `(PageCtx)` carrying runtimes, theme, a `Navigate`
  func, and the module's service handle.
- **Pages emit; shell disposes.** Navigation becomes a message
  (`navigateMsg{route, params}`) handled by the shell — this deletes the
  `m.root.updateCurrName(...)` reach-backs and is what makes `veg agent`'s
  flags fill in a "path or query" naturally (`Route{Params: map[string]string}`).
- **Service seam.** `modules/agent/service.go` defines the narrow interface the
  pages use (`ListSummaries`, `Create`, `Get`, `Del`, `StatePut`, `Chat`,
  `Subscribe`) adapted from `common.*`. This is the prerequisite the test
  research doc identifies; it also gives gen/flow modules the same pattern.
- **Background work is module-scoped.** The session subscription goroutine
  moves into the agent module's service; it holds the `program` handle and
  batches into module-defined messages. Navigating away from a page does not
  tear down its subscriptions — the shell only swaps which page's layers are
  composited (Option A's retention semantics, made structural).
- **Shared state becomes explicit.** Today root owns session/costs/env-stats.
  Under B these move to the agent module's state, and cross-module reads
  (e.g. a future status bar showing session cost) happen via shell-level
  contributed status-line providers rather than direct field access.
- **Physical migration last.** Copy `pkg/agent/cmd/tui/{list,chat,info}.go`
  into `modules/agent/pages/`, adapt construction to `PageCtx`, keep
  `pkg/agent/cmd/{main,chat}.go` calling `tuiapp.New(...).Run()` with an
  initial route.

**Pros**

- Real module boundaries: each module compiles against interfaces only; new
  modules (search, gen, flow) are directory + registration work, not root
  surgery.
- The test seam falls out of the service split — the coverage plan in
  `tui-test-validation.md` §7 becomes directly implementable.
- Matches the CLI-tree layout ask (`modules/` + `components/` + nested help).
- Navigation as messages makes URLs-as-routes, history, and deep links
  (e.g. `veg agent --session <sid>` opening `agent.chat` at that session)
  natural.
- Structural fix for the god-root: shell handles chrome + routing only;
  module state is module-owned.

**Cons**

- Biggest diff; two TUI packages exist briefly (`pkg/agent/cmd/tui` must be
  deleted at the end or it rots).
- PageCtx risks becoming a god-context; needs discipline (small interfaces
  per capability, not one fat struct).
- Routing boilerplate in Go is more explicit than in React — expect a
  `route.go` DSL that must be kept simple.
- Requires deciding ownership of shared things (session state, costs, git
  stats) before pages can move; that's design work, not just plumbing.

---

### Option C — Layer-tree-first: everything is a view node

Push the compositor to its logical end: the application is a tree of view
nodes, each owning a screen region, its layers, its input, and focus. Pages
are subtrees; dialogs and palette are overlay subtrees; routing is a transform
on the tree.

- Core abstraction: `Node { Layers() []*lipgloss.Layer;
  HandleInput(msg) Cmd; Resize(w,h); Focus()/Blur() }`, with the root
  maintaining a stack of subtrees (current page + overlays).
- All input — keyboard focus and pointer — routes through one mechanism:
  focus is an explicit property of a node; pointer routes by hit test (already
  built). Keyboard events go to the focused node; pointer events go to the
  hit node.
- Navigation = push/pop subtrees. Background-alive navigation is natural:
  off-screen subtrees simply stop being composited but keep their state and
  goroutines.
- The veg root's existing machinery (layer providers, `LayerHitMsg`, dialog
  layers) is already 70% of this; what's missing is unifying keyboard focus
  under the same node model.

**Pros**

- Most uniform mental model; eliminates the keyboard-focus special cases that
  complicate root `Update` today (`q` passthrough, dialog gate, textarea
  focus toggling).
- Excellent fit for heavy-overlay, multi-pane workspace UIs (the
  "Bloomberg-like UX" note in `root.go`); palette, help, and dialogs are just
  overlay nodes, and split panes come almost free.
- Background-work survival is structural, not a convention.

**Cons**

- Departs from `tea.Model` as the unit: bubbles components don't fit the Node
  interface without adapters (they are Models with their own Update), so you
  end up wrapping everything — a mini-framework Charm doesn't ship.
- Harder to test with the established patterns (teatest/goldens assume
  `tea.Model`).
- Highest design risk: focus management, resize propagation, and node
  lifecycle are all yours. Easy to over-engineer before the page-count
  justifies it.
- Furthest from Go idiom; new contributors must learn the in-house framework.

---

## 5. Comparison and recommendation

| Dimension | A (in-place) | B (shell + modules) | C (node tree) |
|---|---|---|---|
| Risk | lowest | medium | highest |
| Test seam | none | yes (service split) | yes |
| Module boundaries | conventions | enforced | enforced |
| God-root eliminated | partially | yes | yes |
| Palette/help aggregation | easy | easy | easy |
| Suits future multi-pane UX | no | yes | best |
| Matches task-list asks | ~half | most | most |
| New-framework risk | none | low | high |

**Recommendation: B's architecture at A's pace.** Concretely:

1. First PR (no moves): introduce `Page` + registry inside
   `pkg/agent/cmd/tui`, convert `views`/`updateCurr` to it, wire
   `veg agent`/`veg chat` through routes, add the palette dialog and
   structured help aggregation. This is Option A's work, but designed so the
   `Page` interface is B's interface.
2. Second PR: the service seam (`SessionSvc`) inside the same package; add the
   headless tests for list/chat flows per the research doc.
3. Then: create `pkg/tui/` with `app/`, `page/`, `components/`, move the shell
   (root, dialogs, layout, keymaps), move agent pages to `modules/agent`,
   delete the old package. `dash.go` either becomes the welcome page or dies.
4. Hold C in reserve: adopt its ideas selectively (explicit focus ownership
   in the shell; unified input routing rules) without abandoning `tea.Model`
   as the page unit. If the app grows real split-pane workspaces, revisit.

Option A alone is defensible if the TUI stays agent-only — but the task list
already commits to modules, palette, aggregated help, and multiple pages, and
those are exactly the things that get more expensive in A's shape over time.
The decisive factor is the service seam: without it, none of the testing goals
can be met regardless of which option is chosen.
