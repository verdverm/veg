# TUI sketch refinement proposal

Response to the human comments in `c8a83bd` (`(human): some comments and changes
to pkg/tui/app.go`) and the follow-up note
`tui-sketch-shell-runtime-human-feedback.md`. Those comments are prose in the
working docs and in `pkg/tui`, not an implementation plan, so this proposal
reorganizes them and puts each one against the current tree.

Status of things referenced: `pkg/tui/app.go` already has the human's edit
(`Modules()` and `New()` deleted from the package, `Run` builds the slice
inline). The tests were not updated with it, so `go test ./pkg/tui/` no longer
builds — see §6.

## 0. The comments, collected

| # | Where | Comment |
| --- | --- | --- |
| C1 | `shell-role-report.md` §3 | `It's the "runtime"` — not `shell` |
| C2 | `shell-runtime-human-feedback.md` | `chrome` is really the layout package |
| C3 | `shell-runtime-human-feedback.md` | `palette` is a bad name and is not a component |
| C4 | `shell-runtime-human-feedback.md` §1 | This is not following the project patterns: subsystems have a `Runtime` type and package |
| C5 | `shell-runtime-human-feedback.md` §2 | `Modules()` was a slice returned for one call site. **Done** in `c8a83bd` |
| C6 | `shell-runtime-human-feedback.md` §2 | A public `New()` with no value when `Run` calls it and does more |
| C7 | `shell-runtime-human-feedback.md` §2 | Router validation/processing is an AI-slop knockoff; use a purpose-built router (Echo or similar) |
| C8 | `shell/app.go` `View` | Much of what this does could happen at startup; this rebuilds so much per frame |
| C9 | `shell/app.go` `View` | `App` should not decide layout. Root has a layout; pages have layouts; children render into the remainder |
| C10 | `shell/app.go` `View` | Why set all the IDs to `""` conditionally? Why not give everything a unique ID? How do things get IDs back? New IDs every frame? |
| C11 | `pointer-dispatch-report.md` §2 | Not a "component stack" — clicks were handled locally, not by a global hit-detection layer |
| C12 | `pointer-dispatch-report.md` §3 | The reference docs may not be correct and need revisiting |

Each is covered below. Nothing here is implemented except where stated.

---

## 1. `shell` → `runtime` (C1, C4)

### 1.1 The project pattern

The pattern the human points at is real and consistent in this tree:

| Subsystem | Type | Constructor |
| --- | --- | --- |
| `pkg/runtime` | `Runtime` | `runtime.New` |
| `pkg/gen/cmd` | `Runtime` (embeds `*runtime.Runtime`) | `NewGenRuntime` |
| `pkg/flow/cmd` | `Runtime` (embeds `*runtime.Runtime`) | `NewFlowRuntime` |
| `pkg/agent/runtime` | `Runtime` | `NewRuntime` |
| `pkg/container` | `Runtime` (interface) | — |

The core `veg` Runtime *composes* the subsystem Runtimes: `pkg/runtime.Runtime`
holds `Envs`, `Agentics`, `Generators`, `Workflows`, a `DB`, an `*echo.Echo`,
and a Dagger query. A subsystem's entry type is its Runtime, and the root is a
Runtime that connects the others.

`pkg/tui/shell.App` is exactly that role for the TUI: it owns the frame, the
router, the dialog manager, the theme, and folds module contributions. It is the
only `tea.Model` that returns a `tea.View`. That is a Runtime.

`shell` is also actively misleading here: `pkg/agent/policy/shell.go` and
`allowSubshells` in `schemas/agentic/policy.cue` already mean an OS shell, and
the old `pkg/agent/cmd/tui/views/doc.go` used "shell" for the root model that
is being replaced.

### 1.2 Proposed shape

```
pkg/tui/runtime/
  runtime.go    # type Runtime — the one tea.Model returning tea.View
  frame.go      # frame assembly (what View does today, minus decisions)
  layout.go     # see §2
  keys.go       # scoped key dispatch (updateKey)
  pointer.go    # hit → region → handler (see §5)
  runtime_test.go, contract_test.go
```

`type Runtime struct` in `package runtime`; the entry constructor
`NewRuntime(opts Options) (*Runtime, error)` — matching `pkg/agent/runtime`, and
distinct enough from `pkg/runtime.Runtime` that an import alias is the only
friction.

### 1.3 The `Shell` word

Delete it from the TUI vocabulary. `core.HelpSection` title `"Shell"` in
`App.staticHelp()` becomes `"Runtime"`; comments saying "the shell" become "the
runtime"; `docs/refs/charm/*` mentions of "shell" get the same treatment when
those docs are revisited (C12).

### 1.4 Import-direction consequence

`deps_test.go` bans `pkg/tui/shell` from `core`/`components`. The rename edits
`selfBanned`, the two imports in `pkg/tui/app.go`, and the `shell.App`
identifiers in `golden_test.go`, `headless_test.go`, `picker_test.go`,
`app_test.go`. No direction changes.

---

## 2. `chrome` → `layout` (C2)

### 2.1 What exists

`pkg/tui/components/chrome/chrome.go` is two pure string functions, 73 lines:
`Header(t, width, app, path, title)` and `StatusBar(t, width, statuses, binds)`.
It has no model and no state, and `chrome_test.go` already tests it as string
functions.

Meanwhile the *decisions* about space live in `shell/app.go`:
`chromeHeight()`, `pageArea()`, `forwardSize()`, all three re-render the header
and status bar through `chrome.*` and measure them with `lipgloss.Height`. So
today "chrome" is the renderer and "shell" is the layouter, split across two
packages, and the name `chrome` describes the wrong half.

### 2.2 What the human is describing

The root has a layout. Pages may have their own layouts. Whatever is left over
is what children render into.

- **Root layout**: header bar, content region, status bar. Pages *may* contribute
to the header in an expanded view — so the header is not a fixed string, it is a
slot set by the layout that contributors can fill.
- **Chat layout**: transcript on top, input below, session info at the bottom.
- **File explorer layout**: file tree on the left, content on the right.
- **List layout**: maybe nothing — the page fills the region.

That is one package owning the vertical and horizontal arithmetic, the measured
stacking, and the slot interfaces. Pages declare a layout or get the default
full-region one.

### 2.3 Proposed shape

```
pkg/tui/layout/
  layout.go     # Layout interface: Arrange(w, h int, slots ...) or similar
  root.go       # root layout: HeaderBar slot, Content region, StatusBar slot
  stack.go      # the measured vertical stack (today core.StackLayers)
  split.go      # horizontal split (the file explorer case)
  slots.go      # HeaderContributor / StatusContributor slots
```

The layout package owns geometry. `runtime` asks a layout to arrange and hands
the resulting `core.Offsets` to whatever needs absolute positions (cursor,
pointer). `chrome.Header`/`chrome.StatusBar` survive as renderers inside
`layout` (renamed), not as a separate package that the runtime calls before
laying out.

Decisions to make explicit:

1. **Is `layout` a core package or a component?** It is core functionality — the
   root needs it and pages need it. It should import only `core` and `lipgloss`,
   like `components`. `deps_test.go` gets a new group for it.
2. **Who decides the page region's height when the page has a layout that
   needs the full region?** The root computes `height - header - status` and
   passes it; the page's layout splits it. No page recomputes chrome height —
   that is the bug `forwardSize`'s comment documents.
3. **Slot expansion in the header**: an `Expanded` view is a real design
   question. The minimal version is a header that takes a slice of segments and
   a width; an expanded view adds a second row from the active page. Both fit a
   slot.

---

## 3. `palette` is not a component (C3)

### 3.1 Why the location is wrong

`pkg/tui/components/palette/palette.go` is 327 lines and `palette_test.go` is
245. It is not a building block used by pages: it takes `[]core.Command` folded
by the runtime, and the runtime registers it with `palette.Spec(a)` in `New`.
A command palette is core feature functionality — like the help dialog — that
every TUI has. It is a component only by the accident that it implements
`core.Dialog`.

The name is also wrong in Charm's vocabulary: a colour palette is a *font*
thing (`lipgloss` colours), and the app already has a `Theme`. "Command
palette" is a convention, but inside a tree that already has `palette` meaning
nothing else, the collision is avoidable.

### 3.2 Proposed shape

Move to `pkg/tui/command/` or `pkg/tui/commandbar/`, package name `commandbar`.
`Spec` stays (it returns `core.DialogSpec`), `Model` stays, `Source` stays.

Whether it is under `components/dialogs/` alongside help (both are
runtime-owned dialogs) or top-level under `pkg/tui/` is the real question:

| Option | Argument |
| --- | --- |
| `pkg/tui/command/` (top level) | It is core functionality, folded from module contributions, with a keyboard-first model; the help dialog lives in `components/dialogs/help.go` and is arguably the same category |
| `pkg/tui/components/dialogs/palette.go` | Smallest move; same package as help, same shapes |

Recommendation: top-level `pkg/tui/command/`, and move `components/dialogs/help.go`
to `pkg/tui/help/` in the same pass, or accept the inconsistency and leave help
where it is. Do not split: decide both names together.

### 3.3 What is *not* being proposed

The palette's `Model` needs no changes here. Its public methods
(`Filter`, `Visible`, `CursorIndex`, `YOffset`, `KeyBindings`, `SetTheme`,
`SetSize`, `DialogCursor`) are already the shape a test wants; only the import
path changes.

---

## 4. `pkg/tui/app.go` has no reason to exist (C5, C6)

### 4.1 What the human already did

`c8a83bd` deleted `New()` and `Modules()` from `pkg/tui/app.go` and inlined the
module slice into `Run` (42 lines total now). The comment above it asks why a
public `New` exists when `Run` calls it and then does more work.

The remaining `Run(initialRoute string) error` is now the same shape as
`pkg/flow/cmd`'s `prepRuntime` — a thin entry function that constructs the
modules, constructs the runtime, builds the program, and runs it.

### 4.2 What is left to do

1. **Update the tests.** `go test ./pkg/tui/` currently fails:

   ```text
   pkg/tui/app_test.go:16:14: undefined: New
   pkg/tui/golden_test.go:84:17: undefined: New
   pkg/tui/headless_test.go:119:14: undefined: New
   ... (7 sites)
   ```

   The fix is not to reinstate `New` in `pkg/tui`. The tests need a composition
   entry point that does not also run the program. Two options:

   - **Option A (recommended)**: a `testprogram` helper in
     `pkg/tui/internal/` that builds the module list and calls `runtime.NewRuntime`,
     returning the model plus a `runProgram`-style driver. Tests in `package tui`
     import it. This keeps `pkg/tui` as the CLI entrypoint only.
   - **Option B**: move the module list into an exported `Modules()` in a
     separate file that tests import, and keep `Run` constructing it. This is
     what the human deleted — don't.

2. **Rename `Run`?** `tui.Run(initialRoute)` is called from `cmd/veg/cmd/tui.go`.
   `runtime.Run(...)` becomes ambiguous with `pkg/runtime` if both are imported in
   the same file. Check that file — it imports `pkg/tui` only — so no alias is
   needed today, but name the package `tuiruntime` or keep the import as
   `tui` and the function as `Run`. Minor; decide now.

3. **`app.go` becomes `cmd.go` or stays `app.go`** — it now contains only `Run`.
   `app.go` is fine, or rename to `run.go` for honesty. No strong preference.

### 4.3 `Run`'s signature

`Run(initialRoute string) error` returns only errors. The other Runtimes return
`(*Runtime, error)` and the caller decides. If the TUI Runtime follows that
pattern literally:

```go
func NewRuntime(opts RuntimeOptions) (*Runtime, error)
func (r *Runtime) Run(opts ...tea.ProgramOption) error   // or (model, error)
```

and `pkg/tui`'s `Run` becomes the thin composition over `NewRuntime`. That is
exactly the `pkg/runtime` pattern and satisfies C4 and C6 together: no public
`New` in `pkg/tui`, a `Runtime` with a constructor, and the entry function does
only composition + run.

---

## 5. The router (C7)

### 5.1 What exists

`pkg/tui/core/route.go` + `router.go` = 448 lines:

- `RouteTable.Add` validates patterns (`ValidPattern`, ~40 lines: empty segment,
  bad param name, duplicate param, illegal characters).
- `RouteTable.Resolve` matches a path segment by segment against every entry
  (O(routes × segments)), extracting params.
- `Router` holds `[]string` history with a cursor and a `map[string]Page` keyed
  by `PageKey(route)` (pattern + param values), and re-resolves on Back/Forward.
- `EncodeParam`/`DecodeParam` collapse a bad path into one param segment with
  `~` for the not-found page.

The human's read: this is a hand-rolled take on an HTTP router. The repo already
ships `github.com/labstack/echo/v4` (used by `pkg/agent/runtime` for its API
server) and `github.com/julienschmidt/httprouter` transitively through
Prometheus. Either has a radix-tree matcher with `:param` syntax, and neither
requires HTTP handling.

### 5.2 What Echo gives, and doesn't

`echo.Router` (v4.12.0) is a struct with:

```go
func (r *Router) Add(method, path string, h HandlerFunc)
func (r *Router) Find(method, path string, c Context)   // fills c.ParamNames/Values via unexported ctx
func (r *Router) Routes() []*Route
```

`Find` needs a `echo.Context`, which is HTTP-aware (`Request()`, `Response()`,
`Bind()`, etc.) — creating a fake one is the kind of adapter that makes the
"just use Echo" argument worse than it sounds. You would need to implement
~40 interface methods or pass a real `*echo.Echo` plus `e.NewContext(req,
rec)` with a fake `http.Request`. That is not better than 448 lines.

`julienschmidt/httprouter` is more honest: `Router.Get(path, Handle)`,
`Router.Lookup(method, path) (Handle, httprouter.Params, bool)`. No `Context`
interface, no HTTP types beyond `method string`. Its `:param` syntax is the same
`:` prefix `ValidPattern` uses. But it is not in `go.mod` as a direct require
(it is indirect via Prometheus), and adding a direct require to a router for a
TUI path is a dependency decision, not a refactor.

### 5.3 What the router actually needs

Strip the HTTP framing and the actual requirements are:

1. Register patterns with `:name` segments; reject duplicates and malformed
   patterns at startup.
2. Match a concrete path to a pattern + param map.
3. Render a pattern + params back to a path (`Route.Path()`).
4. Fold a bad path into the not-found param (`EncodeParam`).
5. Page identity: `PageKey = pattern + param values`, used for retention.
6. History: `[]string` + cursor, back/forward.

Items 5 and 6 are not routing — they are the *page manager* (retention and
history), and any router library stops at item 2. Even with `httprouter`, you
still write the path manipulation, the not-found encoding, and the page/history
manager. The router part of `core/route.go` is `Add` + `ValidPattern` +
`Resolve` = ~130 lines.

So the question is narrower than the comment implies: it is not "replace the
router with Echo", it is "is 130 lines of segment matching worse than a
dependency on a radix tree that carries no HTTP context".

### 5.4 Options

| Option | What changes | Cost |
| --- | --- | --- |
| **A. Keep, tidy** | Delete nothing. Document `RouteTable` as a path-pattern matcher, not an HTTP router. Trim `ValidPattern` to the checks that matter (`:name` non-empty, no duplicate param, no illegal char). Add a test for duplicate-pattern error and for param-order independence. | Small; no new dep. |
| **B. `httprouter`** | `RouteTable` holds a `*httprouter.Router`; `Add` wraps the factory in a `Handle`; `Resolve` calls `Lookup`. Replace `ValidPattern` with `httprouter`'s panic-on-bad-pattern recovery. | Direct `go.mod` require; drops `Route.Path()` simplicity (httprouter params are `Params` slice, not map — you rebuild the map); history/retention unchanged. |
| **C. `chi` or `gorilla/mux`** | Not currently in `go.mod`. chi does not use `:param` syntax (`/users/{id}`), so every pattern in the tree changes and the tests' route strings change. | Large; new dep. |
| **D. Move retention + history out of `core.Router`** | The router does matching only; a `PageManager` (or on the Runtime) owns the page map, history, and re-resolve. `core.Router` becomes ~130 lines and the name is defensible. | Medium; no new dep; orthogonal to A/B/C. |

Recommendation: **A + D** first. Do A as a small pass; do D when the runtime
is renamed and `shell/app.go` is split (both touch the same lines). Revisit B
only if the pattern syntax needs features a hand matcher lacks (wildcards,
regex, middleware). Note for the record: 448 lines includes the page map, the
history stack, `PageKey`, `EncodeParam`, and the not-found page — a library
would cover only ~100 of those lines.

### 5.5 If `httprouter` is chosen

Do it as a separate commit after the rename, with `deps_test.go` updated for
the new allow-listed dependency (it would fail the allow list otherwise:
`core` is checked against `allowedPrefixes`). `httprouter` would be the first
non-Charm, non-stdlib entry in `allowedPrefixes`. That is the cost the comment
is asking about, and it should be an explicit decision in the plan, not a
side-effect of a refactor.

---

## 6. `View()` rebuilds too much (C8)

### 6.1 What it does per frame

`App.View()` (`shell/app.go:523-618`, 95 lines) on every render:

1. Calls `chrome.Header` and `chrome.StatusBar` and measures both with
   `lipgloss.Height`. The header text includes `a.router.CurrentPath()` and
   `a.activeTitle()`; the status bar includes `statusStrings()` which iterates
   `a.status`, calls every `Render(theme)` closure, and appends `msg`/`err`.
2. Computes `pageAreaH` from the measured chrome.
3. Calls `a.pageLayers(pageAreaH)`: for a `LayerContributor` page, takes the
   page's layers and stacks them with `core.StackLayers` (mutates each layer's
   `Y`, records offsets in a fresh `map[string]image.Point`).
4. Builds a fresh `*lipgloss.Layer` for header, status, container, root, and
   a fresh `core.Offsets`, then sets each offset.
5. Calls `a.dialogs.Layer(width, height)` — calls the dialog's `View()` and
   measures it to center it (read-only only because `SetSize` was moved to
   `Update`; `chatPage.renderInput` etc. are still built in `Layers()` per
   call).
6. `lipgloss.NewCompositor(root)` — the compositor is new each frame; it
   flattens the tree and allocates a new canvas.
7. Rebuilds the compositor a *second* time when an overlay exists (after
   clearing IDs — see §7).
8. Installs a fresh `OnMouse` closure.
9. Resolves the cursor and builds a fresh `tea.View`.

Items 3-7 are per-frame allocations that do not depend on the frame except for
`width` and `height`, which changed only on `WindowSizeMsg`. Items 1-2 depend on
the active page, the route, the theme, and status/msg/err. Item 4 (`Offsets`) is
rebuilt each frame from the stacking — but the stacking only changes when a
page's layer heights change, which is a page render change, i.e. every frame
*can* change it.

### 6.2 What can be built once

| Thing | Depends on | Verdict |
| --- | --- | --- |
| `tea.View` struct, `AltScreen`/`MouseMode`/`WindowTitle` | nothing | Build once; set `Content`/`Cursor`/`OnMouse` per frame — `tea.View` is a struct, `View()` returns a value |
| `Compositor` | root layer tree | One per frame is fine (the tree changes); what is wasteful is **two** |
| Header/status *strings* | route, title, theme, status items, msg, err, width | Can be cached by a revision counter on the runtime; but measured height also changes with width |
| `core.Offsets` | page layer heights | Per frame; the map alloc is small |
| `OnMouse` closure | the compositor for this frame | Per frame (it closes over `comp`); this is the hit-test design, not waste |
| `lipgloss.NewLayer` x N | every frame | Per frame but cheap; the strip is the `NewCompositor` twice |

The honest answer: the compositor work is inherent to the layer-based frame
model, and the `Compositor` *must* be rebuilt when content changes (which is
every frame while a page is live). What is clearly waste:

- **The second `NewCompositor`** when an overlay is open (§7).
- **`chromeHeight()` re-rendering chrome** in `Update` (via `forwardSize` →
  `pageArea` → `chromeHeight`) and then `View` rendering it again. Cache the
  rendered header/status strings and their heights in a small struct recomputed
  on state change (route, title, theme, status, msg, err, width), not on every
  frame. The measured chrome is needed by `forwardSize` (Update) and `View`
  (frame) — that is two renders per event already.
- **Status item closures**: `statusStrings()` calls every module's `Render(t)`
  per frame. Those closures read module state; a revision on the module state
  would let the runtime skip re-rendering when nothing changed. This is the
  only one that needs a contract change (a `StatusItem.Revision` or a dirty
  flag), and it is minor at three items.

### 6.3 What is *not* cacheable

Page content, layer heights, and the compositor. A page's layers are rebuilt by
`Layers()` per frame (that is its contract today). Changing *that* is the
layout change (§2) and is a different, larger question than caching in `View`.

### 6.4 Proposed first step

Add a `frameCache` struct on the Runtime:

```go
type frameCache struct {
    header, status string
    headerH, statusH int
    width, height int
    rev uint64 // bumped on route/title/theme/status/msg/err changes
}
```

`chrome()` returns the cached strings if `rev` and `width` match, else renders
and stores. `updateRev()` is called from the places that change route/title/
theme/status/msg/err. `View` and `chromeHeight`/`pageArea` both use it. This
removes the duplicate render between `Update` and `View` and makes the header
cost nothing on frames where nothing changed.

---

## 7. IDs and the overlay (C10)

### 7.1 What the code does

`shell/app.go:570-586`:

```go
if overlay != nil {
    headerLayer.ID("")
    statusLayer.ID("")
    for _, l := range pageLayers {
        l.ID("")
    }
    root.AddLayers(overlay)
    comp = lipgloss.NewCompositor(root)
}
```

and the questions in the comment: why not give everything a unique ID; how do
things get their ID back next frame; are we generating new IDs every frame.

### 7.2 Answering the questions directly

- **Are we generating new IDs every frame?** For the page layers: yes, `pageLayers`
  is rebuilt from `a.active.Layers()`, and the pages (`chatPage.Layers()`) call
  `lipgloss.NewLayer(...).ID(constant)`. The ID *string* is a package-level
  constant (`layerChatInput`), so the value is stable, not generated. For the
  header/status layers: the layers are new structs each frame with
  `ID(LayerHeader)`/`ID(LayerStatus)`.
- **How do things get their ID back next frame?** They never lost it outside
  `View`: the ID clearing mutates the `*lipgloss.Layer` that was just built for
  this frame, then the frame is rendered, and the layer is dropped. Next frame
  builds new layers with their IDs. So the answer is "the next frame starts
  over". There is no ID state carried across frames.
- **So why conditional clearing?** Because `Compositor.Hit` returns the top-most
  layer with a non-empty ID, and the overlay is a sibling in z-order, not a
  parent. Without clearing, a click outside the dialog but over the page would
  hit the page layer. Clearing is the cheapest way to express "only the overlay
  is hittable" given `Hit`'s flat scan.

### 7.3 The design question

The human is asking for the alternative: give every layer a unique stable ID
(done — they are constants or `page.<route>`), and make the hit test decide
reachability by *where the hit is in the tree*, not by an ID being present or
absent. That is the pointer target tree from
`tui-sketch-pointer-dispatch-report.md` §5 — a modal becomes a barrier node that
claims events outside the dialog, and no ID ever changes.

This is the same change as the pointer report, and it is also the reason the
second `NewCompositor` goes away (§6). The proposal here is:

1. Treat the ID clearing block as the *only* place reachability is encoded in
drawing. Confirm by grep: `ID("")` appears only at `shell/app.go:577-580`.
2. Land the pointer target tree (pointer report §5) — modal barrier node,
   page targets, dialog targets. Delete the clearing block and the `IsOpen`
   early return in `updateHit` and the mouse drop in `DialogManager.Update`
   (pointer report §5.2).
3. Until then, do not add more conditional ID logic. If a third reachability
   rule appears, that is the signal to do step 2 first.

Note the interaction with C10's "why not give everything a unique name/id":
all layers already have unique IDs; the "empty" is deliberate to silence
`Hit`. The answer to the comment is that the fix is not a better ID scheme, it
is to stop using ID presence as the reachability signal. That is the pointer
report's proposal.

---

## 8. "Clicks were handled locally, not by a global hit layer" (C11)

### 8.1 The correction

`pointer-dispatch-report.md` §2 opens with "The old tree was not a component
stack either" and then describes `views/root.go:370-384` and
`chat.go:153-215`. The human's note says that is not what they said: the old
tree handled clicks *locally* — the page that drew the layers owned the ID set
and the dispatch — and the complaint is that the new tree has a global
hit-detection layer (in what is now `shell`/`runtime`) instead.

What that means for the argument in §2:

- The old tree did have a central `utils.LayerHitMsg` path and a
  `utils.MouseHandler` interface (`utils/layout.go:14-22`), so it was not
  entirely local — the *page* switched on its own ID constants, which is what
  §2 shows. But "handled locally" is the right description of who owned the
  region semantics: the page's `HandleMouse` mapped coordinates with its own
  constants.
- The new tree's `updateHit` + `IsOpen` + capability gate is a layer of
  *policy* on top of that, in the runtime, not in the page. That is the
  difference the human objects to, and §2 of the pointer report buries it by
  arguing about the old shape instead.
- §2's claim "What the new shell adds beyond that is policy" is the correct
  sentence and should lead the section. The "not a component stack either"
  framing is a misreading and should be deleted.

### 8.2 What to keep from the report

The pointer report's actual proposal (§5, target tree with bubbling, modal
barrier node) is unchanged and is the right response to C9 and C10 too. What
changes is the prose:

- §2's heading and first paragraph: rewrite to "the old tree handled clicks
  locally in the page that owned the regions; the new runtime adds a global
  policy layer (ID clearing, `IsOpen`, capability gate, dialog mouse drop) that
  the old tree did not have."
- §3's claim that the reference docs prescribe the current shape: keep the
  citations but flag them as **to be revisited** (C12), not as authority.

---

## 9. The reference docs may be wrong (C12)

`docs/refs/charm/*.md` is treated as authoritative in the reports and in
`AGENTS.md` ("progressive reveal"). The human's note says they may not be
correct and need revisiting. Concretely, the pointer report §3 records that
`tui-architecture.md` §3/§5/§6 and `lipgloss.md`'s "pointer-routing pattern"
prescribe the ID-switch-and-consume-all shape that the report argues against.

So there is a circular authority problem: the implementation follows the
docs, the report says the implementation is wrong, and cites the docs as
prescribing it. Resolve it in this order:

1. **Treat the docs as a recorded past observation, not a spec.** Mark the
   disputed sections in `docs/refs/charm/tui-architecture.md` §3/§5/§6 and
   `lipgloss.md` pointer pattern with a "superseded by
   `docs/working/tui-sketch-pointer-dispatch-report.md`" note when that change
   lands, not before.
2. **Re-audit the refs against the Charm source**, not against the old TUI.
   The claims that matter: `lipgloss.Layer` has no child accessor and
   `GetX/GetY` are parent-relative (verify in `.extern/charm/lipgloss/layer.go`,
   which the pointer report does cite); `Compositor.Hit` is a flat scan (same
   file, confirmed — `layer.go:289-303`); `tui-architecture.md`'s
   `mouseHandler` interface is a recommendation, not a Charm API.
   The first two are facts about the library and are verifiable; the third is
   someone's architecture advice and should be labelled as advice.
3. **Record in `docs/refs/charm/AGENTS.md`** (or the nearest index) that these
   documents are collected notes with known errors, to stop readers treating
   them as normative.

Do not rewrite the refs wholesale. The audit target is the specific claims the
reports rely on.

---

## 10. Suggested order

Each step is a commit, smallest first, so a rename never hides a behavior
change. The renames and the behavior changes (pointer, layout) are deliberately
separated.

| # | Step | Comments | Size |
| --- | --- | --- | --- |
| 1 | Fix the tests after C5/C6: add the `internal/testprogram` composition helper, drop the `New` calls | C5, C6 | S; restores green |
| 2 | Rename `pkg/tui/shell` → `pkg/tui/runtime`, `App` → `Runtime`, `New` → `NewRuntime`; update `deps_test.go` and the test identifiers; purge "shell" prose from the TUI tree | C1, C4 | M; mechanical |
| 3 | Split `runtime/app.go`: `frame.go` (View), `keys.go` (updateKey), `pointer.go` (updateHit), keep `runtime.go` (state, Init, Update) | C8, C9 prep | M |
| 4 | Add `frameCache` (§6.4); remove the duplicate chrome render between `Update` and `View` | C8 | S |
| 5 | Router tidy (§5.4 option A): document `RouteTable` as a path matcher, trim `ValidPattern`, add tests | C7 | S |
| 6 | Move `components/palette` → `pkg/tui/command`; decide help's home at the same time | C3 | M; mechanical |
| 7 | Pointer target tree (pointer report §5): delete the ID clearing, `IsOpen` gate, capability gate, dialog mouse drop; add the barrier node; the second compositor goes away | C10, C11 | L; behavior change |
| 8 | `layout` package (§2): root layout, slots, stack/split; move `chromeHeight`/`pageArea`/`forwardSize` out of `runtime`; pages declare layouts where they need one | C2, C9 | L; behavior change |
| 9 | Move retention + history into a `PageManager` (router tidy option D) | C7 | M |
| 10 | Re-audit the disputed `docs/refs/charm` claims and annotate (§9) | C12 | S |

Steps 1–2 are what the human's commit points at and are safe to do
immediately: 1 fixes a red build, 2 is the naming correction the feedback file
is titled after.

### What this does not propose

- Reintroducing `New()`/`Modules()` in `pkg/tui` (C5 explicitly removed them).
- Replacing the router with Echo (C7, §5.2: `echo.Router.Find` needs an
  `echo.Context`).
- Renaming `core`, `components`, `modules` (untouched by the comments).
- Any change to the golden baseline or the test layers; the goldens will need
  regenerating once the chrome strings change (step 5/6), which is the existing
  `-update` path.

---

## 11. Open questions for the human

1. **`palette` and `help` together?** If `palette` is core functionality, the
   help dialog in `components/dialogs/help.go` is in the same category. Move
   both or neither?
2. **Router**: is a direct `httprouter` require acceptable on the `allowedPrefixes`
   allow list, or is the thin-matcher option (A) the intent?
3. **`Runtime` vs `runtime`**: `pkg/runtime` already owns the `Runtime` name at
   the root. `pkg/tui/runtime.Runtime` is a subsystem Runtime by the pattern, so
   probably fine — confirm there is no plan to unify them under one type.
4. **Layout ownership**: does a page's layout live in the page package or a
   shared `layout` package (as in §2.3)? The chat page's split (transcript /
   input) is page-specific, but the root/explorer splits are shared.
5. **Header expansion** (from the feedback note): is the "expanded view" a
   second header row contributed by the page, or a separate mode? It changes
   the header slot's contract.
