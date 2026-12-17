# B - TUI cmd and refactor — Charm v2 landscape, current assets, and architecture options

Answers four questions for `docs/working/tui-sketch-prompt.md`:

1. What does modern v2 Charm look like?
2. What features/components already exist (upstream + in veg)?
3. How do we do well-structured, composable Charm code?
4. What are 2-3 architecture options, with pros/cons?

Sources: `.extern/charm/{bubbletea,bubbles,lipgloss,glamour,x}` at the pinned
versions, `go.mod`, `pkg/agent/cmd/tui/`, the `docs/refs/charm/` references
(`lipgloss.md`, `tui-test-validation.md`, …). The older
`docs/working/charm-v2-*.md` notes are no longer in the tree.

Pinned versions: Bubble Tea v2.2.0, Bubbles v2.2.2, Lip Gloss v2.1.1, Glamour
v2.0.1, Ultraviolet `v0.0.0-20261008173134` (indirect).

---

## 1. What modern Charm v2 looks like

### 1.1 Vanity domain, companion upgrade

`charm.land/bubbletea/v2`, `charm.land/bubbles/v2`, `charm.land/lipgloss/v2`,
`charm.land/glamour/v2`. Support libraries keep `github.com/charmbracelet/*`
paths (`x/ansi`, `x/exp/golden`, `colorprofile`, `ultraviolet`). A v2 `go.mod`
legitimately mixes both domains — veg's does today.

### 1.2 The core shift: imperative → declarative

v1 controlled the terminal from three places (program options, commands, model
fields). v2 collapses all of it into `tea.View` fields, declared once per
frame:

```go
func (m model) View() tea.View {
    v := tea.NewView(content)
    v.AltScreen = true
    v.MouseMode = tea.MouseModeCellMotion
    v.Cursor = tea.NewCursor(x, y)
    v.WindowTitle = "veg"
    v.OnMouse = m.routeMouse
    return v
}
```

The `tea.View` struct is a rendering contract, not a string box. Fields include
`Content`, `AltScreen`, `MouseMode`, `ReportFocus`,
`DisableBracketedPasteMode`, `WindowTitle`, `Cursor`, `ForegroundColor`,
`BackgroundColor`, `ProgressBar`, `ProgramStatus` (OSC 7501), `ProgramResume`
(OSC 7577), `KeyboardEnhancements`, and `OnMouse`.

Removed with no replacement: `WithAltScreen`, `WithMouse*Motion`,
`WithReportFocus`, `WithoutBracketedPaste`, `WithInputTTY` (v2 always opens the
TTY), `WithANSICompressor`, `tea.EnterAltScreen`, `tea.ShowCursor`/
`HideCursor`, `tea.SetWindowTitle`, `p.Start()`, `p.EnterAltScreen()`.

**Consequence for structure**: a child component cannot "own" a terminal
feature. Only the root returns a `tea.View`, so composition must happen at the
root, and children must expose *declarations* (cursor position, key bindings,
layers) rather than imperative calls. veg already discovered this: the chat
cursor is offset into absolute screen coordinates by the root, not by
`chatModel` (`root.go:605-614`). That pattern is the correct one and should be
systematized, not special-cased per view.

### 1.3 Rendering engine: Ultraviolet

Bubble Tea v2 renders through Ultraviolet cell buffers with synchronized
output. The renderer owns diffing/optimization; models no longer emit
ANSI-compressed strings. Practical effect: `View().Content` is the string to
assert on in tests, and layout math should be measured, not assumed.

### 1.4 Layout and hit-testing are framework features

`charm.land/lipgloss/v2/layer.go` is the v2 layout answer:

- `NewLayer(content, children...)` → `Layer` with `ID()`, `X()`, `Y()`, `Z()`,
  `AddLayers()` (nesting), `GetLayer(id)`.
- `NewCompositor(layers...)` → `flatten()` measures content and computes
  absolute positions recursively **on every render**; dynamic heights and
  resizes are correct by construction.
- `Compositor.Hit(x, y) LayerHit` returns the topmost z-ordered layer at a
  point, with `ID()` and measured `Bounds()`.
- `Compositor.Render()` produces the frame string; `Compositor.GetLayer(id)`
  gives absolute position for cursor offsetting.

Pair that with `View.OnMouse`, which runs against the **last rendered frame**
(`cursed_renderer.go:928-936`). The canonical pattern is
`bubbletea/examples/clickable/main.go`: `OnMouse` → hit-test → app message
with the layer ID.

This is the single most important architectural fact. veg's own
`charm-v2-layout-mouse-gap.md` (since removed from the tree) called out that the
v2 port kept v1
string-concatenation layout and bolted mouse on with hand-derived row offsets.
That interim code (`mouse.go`) has since been replaced — `layout.go` now defines
`LayerHitMsg{ID, Mouse, RelX, RelY}` plus `layerProvider`/`mouseHandler`
interfaces, and `root.go:View()` builds a real layer tree, runs
`comp.Hit()`, and rewrites hit coordinates to be layer-relative. **This is the
composition foundation. Everything in §3 builds on it.**

Also available: `lipgloss.NewCanvas` (cell-level `SetCell`/`Compose`),
`JoinHorizontal`/`JoinVertical`, `Place*`, `Blend1D`/`Blend2D` gradients,
`lipgloss/table`, `lipgloss/list`, `lipgloss/tree` (rendering), `lipgloss.Wrap`,
`WrapWriter`.

### 1.5 Input model

- `tea.KeyMsg` is an **interface**; handle `tea.KeyPressMsg` (and
  `KeyReleaseMsg` when keyboard enhancements are requested).
- Fields: `Code` (rune), `Text` (string), `Mod` (`tea.ModCtrl` etc.), plus new
  `ShiftedCode`, `BaseCode`, `IsRepeat`, and `Keystroke()`.
- Space is `"space"` from `String()`, while `Code` stays `' '`.
- Paste is its own messages: `PasteMsg{Content}`, `PasteStartMsg`,
  `PasteEndMsg`.
- Mouse is an interface split into `MouseClickMsg`, `MouseReleaseMsg`,
  `MouseWheelMsg`, `MouseMotionMsg`; data via `msg.Mouse()`; buttons renamed
  (`tea.MouseLeft`, `MouseWheelUp`, …).
- `tea.RequestBackgroundColor` → `BackgroundColorMsg` → `msg.IsDark()` is the
  supported light/dark signal inside the event loop. veg uses this
  (`root.go:466-473`) and threads `isDark` into `applyTheme`.
- Keyboard enhancements (`KeyboardEnhancements`) unlock release events and
  repeat detection — relevant for a command-line input that wants history.
- `tea.Cmd` stays `func() Msg`. `Batch` = concurrent, no ordering guarantee.
  `Sequence` = ordered. Use `Sequence` for anything whose steps depend on each
  other; veg already does this in root routing.
- Program surface for embedding/testing: `Send`, `Quit`, `Wait`, plus options
  `WithContext`, `WithInput`, `WithOutput`, `WithWindowSize`,
  `WithColorProfile`, `WithEnvironment`, `WithFPS`, `WithoutRenderer`,
  `WithoutSignalHandler`, `WithFilter`.

### 1.6 What is *not* in the framework

Charm v2 gives you a renderer, components, and layout primitives. It does not
give you: routing, navigation history, route params, a shared store, per-module
keymap/help contribution, dialog stacking beyond one active dialog, or lazy
view construction. Those are veg's job — this is the actual subject of the
refactor.

---

## 2. What already exists

### 2.1 Upstream components (`charm.land/bubbles/v2`)

`cursor`, `filepicker`, `help`, `key`, `list`, `paginator`, `progress`,
`spinner`, `stopwatch`, `table`, `textarea`, `textinput`, `timer`, `tree`,
`viewport`.

Two matter for the refactor:

**`key`** — 140 lines, no `Group`/`ShortHelp` composition helpers. Just
`Binding`, `NewBinding(WithKeys, WithHelp, WithDisabled)`, `SetEnabled`,
`Enabled()`, `Unbind()`, `Help{Key,Desc}`, and
`Matches[fmt.Stringer](k, ...Binding)`. **Composable keymaps are a pattern you
write, not something the package provides.** Note `SetEnabled(false)` removes a
binding from both matching and rendered help — useful for scope-dependent
bindings.

**`help`** — `help.Model` + `help.View(k KeyMap)` generating short/full help
from bindings, with width-aware truncation (`shouldAddItem`,
`shouldRenderColumn`) and `DefaultStyles(isDark)`. `KeyMap` is an interface, so
*any* type with `ShortHelp() []key.Binding` and `FullHelp() [][]key.Binding`
works. The Bubbles `tree` component demonstrates the aggregation idiom —
`SetAdditionalShortHelpKeys(func() []key.Binding)` / `...FullHelp...` — i.e.
child help appended to a parent's. This is the mechanism for the
"cobra-style nested help" requirement.

**`tree`** — first-party, selection, expand/collapse, viewport-managed, own
KeyMap, `SetAdditional*HelpKeys`, `AllNodes()`, `Root()`. Replaces the
third-party tree dependency for history/search navigation.

Also: `bubbles/tree`, `lipgloss/tree`, and `bubbles/list` all give free
fuzzy/filter behavior worth stealing for the search module rather than
re-implementing.

### 2.2 `charm.land/glamour/v2`

`NewTermRenderer(WithStylePath(...), WithWordWrap(w))`. veg uses it correctly
with explicit style + wrap width, which is what v2 requires (auto detection and
color-profile options were removed).

### 2.3 `charmbracelet/x/*` — what is actually usable

| Package | State | Worth it? |
|---|---|---|
| `x/ansi` | stable | Yes — `ansi.Strip`, `ansi.StringWidth` for test assertions and width math |
| `x/exp/golden` | stable-ish | Yes — `golden.RequireEqual`, `go test -update` |
| `x/exp/teatest/v2` | separate module, exists | **No.** v2 module still pins `bubbletea v2.0.0-rc.1` and drives input through a pty + `time.Sleep`. v2's own tests use native program options instead |
| `x/pony` | README says *"EXPERIMENTAL… primarily AI-generated"* | Watch only. Declarative XML markup with `vstack`/`box`/flex-grow/absolute positioning/layering/slots, type-safe templates, Bubble Tea integration. Closest upstream thing to the React instinct, far from production-grade |
| `x/mosaic` | terminal images | No |
| `x/vcr` | HTTP record/replay | Only for agent-upstream fixture tests |
| `huh` v2 | exists | Deferred (forms). The earlier v2 report already deferred it |

Upstream's own testing convention (per `tui-test-validation.md`) is direct
`Update` + content goldens, not program-driving.

### 2.4 veg today — `pkg/agent/cmd/tui/` (~5.8k LOC, 23 files)

**Genuinely good, and reusable:**

- **Layer/compositor composition** (`layout.go` 39 LOC + `root.go:View()`).
  `layerProvider` gives a view its own layer subtree; `stackLayers` positions
  by *measured* height; `mouseHandler` receives layer-relative coords; raw
  `tea.MouseMsg` is deliberately swallowed (`root.go:525`) so components are
  driven exactly once. Dialog-open suppresses all other layer IDs —
  consume-all parity. This is v2's intended architecture, implemented.
- **Dialog registry** (`dialog_registry.go`). `Dialog` = `Update/View/SetSize`;
  `dialogSpec{id, binding, new(DialogContext) Dialog}`; `dialogProvider`
  interface so **each view contributes its own dialogs**
  (`dialogSpecsForView`); `dialogForKey` matches bindings, with the
  `ctrl+?`/help special case. Module-contributed affordances already work.
- **Dialog manager** (`dialog.go`): single active dialog, `SuspendFocus()
  func()` restore contract, centered overlay layer, decisions return as
  ordinary messages (`selectModelMsg`, `selectNameMsg`, `closeDialogMsg`).
  Commands-as-messages is right; dialogs never mutate the root.
- **Async discipline** (root.go): revision counters
  (`sessionRevision`, `queueRevision`) + `sessionLoadPending`/`sessionLoadAgain`
  drop stale DB results; `Program.Send` from subscription goroutines with
  `SetProgram` wired before `Run`; sticky text caches (`gitInfoTextCache`,
  `turnTextCache`) so background fetches don't flash placeholders; per-key
  immutable `envStats` cache. Background work genuinely decoupled from the
  foreground view.
- Rendering/cost work computed on event batches, never inside `View()`;
  explicit glamour style+wrap; deterministic map iteration via
  `slices.Sorted(maps.Keys(...))`.

**Blockers for the requested refactor:**

- `views = []string{"list", "chat", "info"}` + `currIdx` integer cycling +
  `updateCurrName(string)` linear scan. Flat, ordered, stringly-typed. Not a
  tree, no params, no history.
- `InitialModel(R, AR, view)` errors on unknown view → only
  `"list"`/`"chat"` reachable; `"info"` unreachable at construction; no args
  beyond a bare name. `pkg/agent/cmd/main.go:Main` and `chat.go:Chat` are
  near-duplicates of `NewProgram(m, WithFPS(120))` + `SetProgram` + `Run`.
- Root `Model` holds agent domain state directly: session, `asession`,
  streaming events/order, costs (5 fields), queue, `envStats`, `gitStats`,
  presets, verbosity, `currModel/currAgent/currEnvName`.
- Root `Update` is a ~250-line switch whose own comment admits it:
  *"this is getting message, especially the key handling, which has been
  resistant to nested handling and passing around control"* (`root.go:293`).
  Two views are type-asserted to interfaces (`layerProvider`,
  `mouseHandler`); `chat`/`list`/`info` are concrete pointer fields reached
  directly (`root.go:350-360`, `486-518`) — root knows each view's internals
  (`m.chat.viewport.AtBottom()`, `m.chat.textarea.Focused()`,
  `m.list.input.Focused()`). Root also derives per-view header text in a switch
  inside `View()` — a view's title is view knowledge living at root.
- Help text: `m.fullHelpText()` (root.go:736) built into
  `DialogContext.Help`, so the existing help dialog is one blob rather than a
  per-module aggregation.
- `styles.go applyTheme(isDark)` mutates **package-level** style variables:
  process-global mutable state — a test hazard
  (`tui-test-validation.md` §6.3) and a wall against multiple concurrent
  themes.
- `msgs.go` (625 LOC) is message + pure formatting/rendering + tool-verbosity
  enums mixed together. `chat.go` (810) and `root.go` (1047) are load-bearing
  monoliths.
- **`cmd/veg/cmd/tui.go` is a stub** — `TuiRun` prints `"not implemented"`.
  There is no `veg tui` today. It is generated-style, so regenerating it is a
  no-op; its `Run` should delegate to a `pkg/tui` entry function.
- **Test seams**: only 2 test files (msgs, stream). Constructor-time I/O via
  `common.SessionList`; session ops are direct `common.*` package calls
  (`SessionCreate/Get/Del/StatePut/Chat`). `tui.InitialModel` needs
  `*runtime.Runtime` + `*aruntime.Runtime` — a DB, config, and model gateway —
  so **a runtime-free TUI is currently impossible to construct**. Everything
  else depends on fixing this.
- **Import direction**: `pkg/agent/cmd/tui` imports agent packages
  (`agents`, `models`, `aruntime`, `handlers/common`, `services/environ`,
  `services/session`). A future `pkg/tui/modules/agent` would import agent in
  the same direction — no cycle — but a *generic* `pkg/tui` core importing
  `pkg/agent` would be backwards. The core must own an app-level contract
  (service registry / opaque per-module state) rather than name any domain
  type. This constraint decides the options in §4.

---

## 3. Well-structured, composable Charm

Charm is unidirectional Elm: `Model + Msg → (Model, Cmd)`, one root, one
`View()` per frame. The React/TanStack/Redux instinct is directionally right
but must be translated. Three concrete mis-translations to avoid:

| Web instinct | Why it breaks in Bubble Tea |
|---|---|
| Components own their DOM/effects | Only root returns `tea.View`. Terminal features are *declared* at root |
| `useEffect` — side effects where data appears | Side effects belong in `Cmd`s. A `Cmd` never runs from `Update` |
| Re-render = cheap, diffed | Every `View()` is full string/layer rebuild. Work belongs in `Update`; `View` composes |

The good news: the Elm loop **already is** Redux
(`Msg` = action, `Update` = reducer, `Model` = store, `Cmd` = thunk). The
missing pieces are routing and selectors. So: do not add a store abstraction;
add routing, module contracts, and read-only selectors. And note the
composition idiom v2 *does* have: **declarative + measured**, where
`Layer`/`Compositor` compose geometry and the `help.KeyMap` + `tree`
additional-keys pattern composes behavior.

### 3.1 The two contracts the whole refactor hangs on

```go
// pkg/tui/core — the unit of composition: a node in the view tree.
type Page interface {
    tea.Model                        // Init / Update / View
    Route() []string                 // path segment(s), module owns its subtree
    Title(ctx Ctx) string            // header text (root stops switching on name)
    Layers() []*lipgloss.Layer         // id'd, measurable, own subtree
    SetSize(w, h int)
    HandleMouse(id string, msg tea.MouseMsg, relX, relY int) tea.Cmd
    ShortHelp() []key.Binding        // bubbles help.KeyMap
    FullHelp() [][]key.Binding
    DialogSpecs() []*DialogSpec      // per-page dialogs (already works)
}

// pkg/tui/core — module registration. One per feature dir.
type Module interface {
    Name() string                    // "agent", "gen", "flow", "search"
    Pages() []Page
}

// pkg/tui/core — the app-level seam. Anything runtime-shaped lives here.
type Service interface{ Agent() AgentService /* … */ }
type Ctx struct {
    Size   Size
    IsDark bool
    Params map[string]string
    Reg    *Registry        // opaque per-module state, keyed by name
    Svc    Service
}
```

Page is deliberately a fat interface with default-providing embeddable bases
(`BasePage`) so a trivial page implements 3 methods. The non-negotiable ones
are `Route`, the help methods, and `Layers`/`HandleMouse` — they are what make
module-contributed navigation, help, and mouse routing possible instead of
root-level switches. `Title` and `DialogSpecs` kill two existing switches.

**Critical**: `Ctx`/`Service`/`Registry` must know nothing about agents,
CUE, or Dagger. The core stays domain-free; a module that needs a runtime
depends on a narrow interface it declares and the composition root wires.

### 3.2 The rest, each mapping to an existing file

**Router** (`core/router.go`, new). A `Path` is a route segment string slice —
`["agent","session",sid,"chat"]` maps 1:1 to the CLI's
`Agent__Chat__Session__Chat`, so the CLI tree *is* the route grammar.
`Resolve(path) (Page, params, error)`, `Push`/`Replace`/`Pop`, small typed query
struct (never a `map[string]any`). This makes `veg agent --session X`
and `veg tui agent/session/X` the same code path. Persist the path; keep the
stack in memory.

**Registry** (`core/registry.go`, new). Per-module mutable state, keyed by
module name, with typed accessors: `Get[T](reg, "agent", "sessions")`. This is
the Redux slice equivalent, but explicit and per-module instead of one god
model. Cross-module reads go through exported selector funcs on the owning
module — no reaching into fields (root.go:350 is the thing to delete).

**Keymap scoping** (`core/keymap.go`, new). One global `Route` block —
`ctrl+space`/`ctrl+k` palette, `ctrl+?` help, `ctrl+d` quit, `alt+left/right`
back/forward — then the active page's own map. Root matches global first, then
routes to the page. Use `Binding.SetEnabled(false)` for scope-dependent
bindings so they also vanish from generated help. The existing
`key.Matches(msg, m.keymap.quit)` + focused-textarea carve-out
(`root.go:475-522`) becomes a rule, not an if-chain. Retire the `doesnotexist`
placeholder in `dash.go` — disabled bindings are the supported mechanism.

**Help as reduction** (`core/help.go`, new). `help.Model`'s `KeyMap` interface
accepts any aggregator: root builds
`ShortHelp() = global ++ page.ShortHelp()` and
`FullHelp() = columns(global) ++ each module's columns`. This is the cobra
nesting analogue, and the built-in width-aware truncation is what makes
"contribute freely" safe at narrow widths.

**Palette / goto** (`components/palette/`, new). One fuzzy-matched overlay
(bubbles' `list` filtering, or `sahilm/fuzzy`) over every route + command.
Emits `navigateMsg{path, params}`; a `goto` route feeds the same router.
Because commands carry args and args become params, `ctrl+k` → `agent chat
--session X` is genuinely identical to the CLI — which is only true once the
router exists.

**Dialog stack** (`components/dialogs/`, promoted from `dialog.go`). Change
`active Dialog` to a **stack**; root routes keys to top only; `esc` pops.
Today's single-dialog limit is the reason `chat.go`'s pickers and
`ctrl+space` cannot coexist.

**Effects** (`core/effects.go`, new). Typed commands + revision-guard
combinators, generalizing the `sessionRevision` pattern into
`guard(rev, fn)`. Keep sticky caches — good background/foreground decoupling.
Keep `Sequence` for ordered work; never assume `Batch` ordering.

**Theme** (`core/theme.go`, new). Replace `styles.go`'s mutating globals with a
`Theme` value threaded through `Ctx`, derived from `BackgroundColorMsg` (already
in root). Removes the "don't run these tests in parallel" tax and keeps the
Bubbles v2 `LightDark`/`help.DefaultStyles(isDark)` requirement.

**Composition root** (`app.go` + `core/program.go`, new). One
`app.Run(route Route, flags Flags)` that builds runtimes, constructs
modules, wires `Service`, constructs the root, then owns the three duplicated
program options (`WithFPS(120)`, `SetProgram`, `Run`). `pkg/agent/cmd/main.go`
and `chat.go` become "compute a Route, call `app.Run`". `cmd/veg/cmd/tui.go`'s
`TuiRun` delegates to the same.

### 3.3 Directory layout (mirrors the CLI tree, as asked)

```
pkg/tui/
  core/               # runtime-free: Model wiring, Router, Registry,
                      # Keymap scoping, Dialog stack, Theme, Ctx, Service,
                      # layerProvider/mouseHandler (from layout.go)
  components/         # cross-cutting UI, no domain knowledge
    chrome/           # header, footer, status
    dialogs/          # dialog.go + DialogSpec; generic list/table/confirm
    palette/          # ctrl+k command & goto palette
    messages/         # renderMessages et al.
    selection/        # drag-select + clipboard
  modules/            # one dir per feature, mirrors CLI nesting
    agent/
      module.go
      pages/{list,chat,info,dash}.go
      keymaps.go      # per-Page ShortHelp/FullHelp
      dialogs.go      # DialogSpecs: models, agents, envs, costs, history
      agent.go        # narrow session interface + production adapter
    gen/{module.go,pages/}
    flow/{module.go,pages/}
    search/
      pages/{history,search}.go   # placeholder, bubbles/tree + filter
  app.go              # composition root: modules, runtimes, route, program

# external entrypoints (thin)
pkg/agent/cmd/main.go   # Route{Module:"agent", …} -> tuiapp.Run
pkg/agent/cmd/chat.go   # ""
cmd/veg/cmd/tui.go      # stub today; delegates to tuiapp.Run with args as path
```

**Two constraints, stated plainly.** (a) Only the composition root imports
`pkg/agent`, `pkg/runtime`, or the runtimes; `core` and `components` stay
dependency-light, and a module depends only on `core` plus a narrow service
interface it declares. (b) `core` stays free of layer *position* policy —
`stackLayers` stays a helper pages call, so the core never needs to know a
view's internal structure. That second one is what lets a new page add a layer
without a core change, and it is how `layout.go` already behaves — a helper,
not a framework.

### 3.4 Tests, from day one

Per `tui-test-validation.md`: 4 layers (pure `Update` → content goldens →
headless program → terminal-byte goldens), **no `teatest`** (its v2 module is
still pinned to `rc.1`), `WithInput(nil)` for message-driven tests,
`WithWindowSize` (a buffer is not a TTY and otherwise gets 0x0), fixed
`colorprofile` + `TERM`, `ansi.Strip` + CRLF-normalized content goldens.

Highest-value targets, chosen because they pin the refactor's contracts and
catch regressions in the hand-derived geometry the mouse-gap doc warns about:

1. **Router** — table of path → (page, params) across every module route;
   malformed/unreachable paths.
2. **Registry** — typed get/set, revision guards drop stale writes.
3. **Keymap scoping** — global beats page; disabled bindings neither match nor
   render; literal `q` into a focused textarea does not quit.
4. **Help reduction** — N pages → expected aggregated ShortHelp/FullHelp at
   fixed widths.
5. **Dialog stack** — push/pop, top-only routing, focus restore, Esc unwinds.
6. **Layer layout invariants** — `Compositor.Hit` returns the expected ID at
   expected cells; header growth shifts hit bounds correctly; `RelX/RelY` are
   layer-relative.
7. **`renderMessages`** — Markdown, tool calls/responses, Unicode.

Blocker first, before any of it: the narrow session-service seam + removing
constructor-time I/O, exactly as `tui-test-validation.md` §5–6 prescribes.

---

## 4. Architecture options

Three decisions are already made and shared by all options: **keep v2
layers/compositor** (working, correct, measured); **route by path** (needed for
CLI parity and a tree); **per-module pages/dialogs/keymaps/help** via the Page +
Module contracts. What differs is *how much indirection between root and pages*
— the axis where Elm purity meets a 250-line switch.

### Option 1 — Router + registry, explicit dispatch (*minimal*)

Root holds the router and registry, switches on the active page's route, and
reaches into concrete fields (`m.chat.viewport`, `m.list.input`) as today.

- ✅ Least new machinery; fastest to land; zero indirection to debug.
- ✅ Directly enables `veg tui` welcome + deep links, the two things the goal
  doc leads with.
- ❌ Does **not** fix the thing the code comments complain about. Root stays
  coupled to every view's internals; 4 modules ≈ 4× that coupling. "Add a page
  without touching root" stays false.

**Best if** the only goal is `veg tui` + deep links, with modules later.

### Option 2 — Uniform `Page`/`Module` contracts, root as compositor (*recommended*)

Root does global keys → dialog stack → delegate to active page. All
view-specific knowledge lives behind Page methods; `Ctx` carries
size/isDark/params/registry/services. Cross-module reads are selector funcs on
the owning module. Root becomes ~200 LOC: dispatch, compose, and collect
declarations (keymaps, help, dialog specs, cursor, title, alt-screen) from the
active page into one `tea.View`.

- ✅ Matches how v2 actually works: root is a *frame announcer* (declarative
  View fields) and a compositor (`Compositor`/`Hit`), not a god model. The
  two interfaces root already type-assert (`layerProvider`, `mouseHandler`)
  become one contract, and Title/help/dialogs join the same collected set.
- ✅ Genuinely composable: a new module = files in `modules/<name>/` + one
  registration line. Directly answers the goal doc's *"Modules should be able
  to contribute their own pieces"* and the cobra-style help requirement.
- ✅ Tests: pages are pure given a `Ctx` + narrow service; no runtime needed
  once the seam lands. Router/registry/keymap/stack suites are ordinary
  table-driven Go tests.
- ✅ Background work keeps running while navigating — the registry's
  revision-guarded caches are page-independent by construction.
- ❌ Most upfront surface: 2 interfaces + 2 structs + 1 stack, and
  `chat.go`/`root.go` need real restructuring. The existing 3 pages must
  satisfy `Route()`/`Title()`/help methods before the root can delegate.
- ❌ The 2026-Chat-Cursor Problem (absolute cursor coords) needs a small
  convention (e.g. `Page.CursorOrigin()`, or pages return a cursor relative to
  a named layer and the compositor resolves it) rather than the inline
  `+headerH+1` arithmetic in `root.go:605-614`.
- ❌ No escape hatch for "just one quick hack in root" — by design.

### Option 3 — Message-bus / pub-sub routing (*defer*)

Modules declare key bindings plus a handler, register on a central dispatch, and
modules communicate by publishing messages on named topics; no root switch at
all.

- ✅ Maximum decoupling; strongest "modules can do anything."
- ✅ Genuinely nice for the palette: global commands publish, whoever owns
  that path answers.
- ❌ Loses the one thing Bubble Tea gives for free — a single, ordered,
  synchronous `Update` path. Bus dispatch is a second control plane, and
  "where did this message go?" becomes grep-and-hope across N modules.
- ❌ Terminal ownership (View fields, cursor, alt-screen) still demands a root
  decision point, so a bus buys less than it appears to. Terminal ownership
  cannot be decentralized.
- ❌ Ordering hazards (`Sequence` vs. `Batch`) multiplied by bus fan-out,
  against a repo that already needed revision counters to make
  async DB reads deterministic. Debugging would need a router log from day 1
  for a problem not yet felt.

**Note:** Option 2 is a superset of 1, so 1 is strictly worse than 2. 3 is a
reasonable *later* increment — add per-topic publish for cross-module
notifications (e.g. session-created → refresh lists) if N modules make
direct selector calls painful. The repo's own Watermill background makes the
idiom familiar.

**Recommendation: Option 2**, with 3's publish step deferred.

---

## 5. Tracer bullet (no moves yet, per the goal doc)

1. **Test seam first** — narrow `SessionService` interface + adapter over
   `common.*`, constructor-time `SessionList` I/O → explicit command.
   Nothing testable until this lands.
2. **Theme to value** — retire `applyTheme` globals.
3. **`core/`**: Router + Registry + Ctx. Test them as pure functions.
4. **Contract**: one tiny page — reuse the placeholder `dash.go` — as the first
   `Page` to prove the interface is satisfiable before touching
   `chat.go`/`root.go`.
5. **`veg tui` welcome** — wire the stub `cmd/veg/cmd/tui.go` → `app.Run`, the
   real `WithFPS`/`SetProgram`/`Run` program setup, and a
   `components/welcome` page. Then `veg agent --session X` resolves to a path
   through the same router.
6. **Keymaps + help reduction** — global block, per-page `ShortHelp`/`FullHelp`,
   aggregated into the existing help dialog.
7. **`components/palette`** — `ctrl+space`/`ctrl+k` goto + commands, emitting
   `navigateMsg`. First proof that navigation works "anywhere."
8. **Dialog stack** — single → stack; move `dialog*` into
   `components/dialogs`; give `search` a placeholder `modules/search` page.
9. **Then extract** `agent/pages/*` and `modules/{gen,flow}` — now genuinely
   independent, one module at a time.

Deliberately **out of scope**: porting/`hof/` assets, and any generic
"TUI framework" extraction (YAGNI until a second binary wants it — the
`core`/`modules` split leaves that door open at zero cost).
