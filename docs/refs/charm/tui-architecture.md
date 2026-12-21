# How to Structure a TUI Application

Charm provides the event loop (Bubble Tea), styling/layout (Lip Gloss),
components (Bubbles), and markdown (Glamour). It deliberately provides **no**
application framework: no router, no pages, no dialogs, no focus manager, no
palette. This doc covers the app-level architecture patterns that make a
multi-page TUI maintainable. It assumes the reference docs in this directory
([bubbletea.md](bubbletea.md), [lipgloss.md](lipgloss.md),
[components.md](components.md), [messages-and-keys.md](messages-and-keys.md),
[testing.md](testing.md)).

## 1. The model tree is the component tree

Composition in Elm terms: the root model holds child models; parent `Update`
forwards relevant messages to children and folds their commands
(`tea.Batch`); parent `View` composes child output.

- Prefer **one active page model + retained instances** over deeply nested
  full-screen models. Retention gives state survival across navigation for
  free: the runtime keeps constructed pages in a map and just swaps which one is
  rendered.
- Keep child rendering as strings when children are plain sub-views. When a
  parent needs per-region identity (hit testing, cursor offsets), children
  should hand up layers instead — see §2.

## 2. The root `View` is the composition point

One frame = one compositor. The root `View()` should:

1. Build the layer tree: header/chrome layer, container of the active page's
   layers, plus overlay (dialog) layers with increasing z.
2. Set declarative frame fields once: `AltScreen`, `MouseMode`, `OnMouse`
   (hit-test closure → an app-defined hit message carrying the layer ID, as
   in the `clickable` example), and surface the input cursor from the focused
   component (`View.Cursor` offset via `comp.GetLayer(id)` — remember
   `GetX/GetY` are parent-relative; `Hit` bounds are absolute).
3. Render with `comp.Render()`.

**Handing layers up is not a second contract.** `tea.Model` constrains only
what `View()` returns; `tea.View` is flat (`Content`, `Cursor`, `OnMouse`,
`AltScreen`, `MouseMode`, colors) and carries no child tree. A container that
exposes `Layers() []*lipgloss.Layer` is doing exactly what the upstream
`examples/clickable` does with `dialog.view() *lipgloss.Layer` — returning a
layer with `ID`, `X/Y`, `Z`, and nested children for the root to compose.
Upstream's own `tea.go` comment still says `View` "can be a string or a
[Layer]"; that is a stale comment, not an API.

The two shapes only conflict if a component *also* renders itself. A component
that flattens its tree to a string has thrown away IDs, Z, and positions that
the parent needed, so pick per component: either it returns a layer tree, or it
returns a string — never both. Do not give a container a `View() string` that
composes its own canvas; one compositor, at the root, is the whole point.

Per-view layer IDs are semantic constants (`"chat.input"`, `"list.table"`).
Layers stack by measured height (`lipgloss.Height`), never hardcoded rows —
hand-derived screen-row offsets are the single most common layout bug in
Bubble Tea apps and break the moment any header grows.

## 3. Pages, routing, and modules

A minimal page contract:

```go
type Page interface {
    tea.Model                    // Init/Update/View
    Route() string               // "agent.chat"
    Title() string
}
// capabilities, discovered by type assertion — never one fat interface:
type layerContributor   interface{ Layers() []*lipgloss.Layer }
type mouseHandler       interface{ HandleMouse(id string, msg tea.MouseMsg, relX, relY int) tea.Cmd }
type dialogContributor  interface{ DialogSpecs() []DialogSpec }
type helpContributor    interface{ HelpGroups() [][]key.Binding }
type keyContributor     interface{ KeyBindings() []key.Binding }
```

- **Routing is a registry, not a switch.** `pages map[string]Page` (lazily
  built, retained). CLI flags/args map to route params
  (`Route{Params: map[string]string}`) so a command like `app chat --session X`
  opens page `agent.chat` with a param instead of a second binary path.
- **Navigation is a message.** Pages emit `navigateMsg{route, params}`; the
  runtime handles it. Pages must never mutate runtime state directly
  (reaching back into the root with `root.setPage(...)` is a code smell).
- **Modules own features.** A module directory registers its pages, dialogs,
  keybindings, and help content with the runtime, and owns its state. Shared
  chrome/widgets live in a components tree; the core runtime must not import
  feature packages. This mirrors how cobra help builds through command nesting.

## 4. Registries over switches

Every cross-cutting feature should be a registry that pages/modules
contribute to, folded by the runtime:

- **Dialogs**: `DialogSpec{ID, Binding, Factory(DialogContext) Dialog}` plus a
  `Dialog` interface (`Update`, `View`, `SetSize`). A `DialogManager` handles
  open/close, focus suspend/restore, consume-all input, and renders centered
  on an overlay layer — no special-casing dialog keys in every page.
- **Help**: aggregate `ShortHelp`/`FullHelp` groups from root + page + focused
  component (all `key.Binding` based), rather than prose strings.
- **Command palette**: just another dialog whose entries are contributed via an
  interface (actions with titles + bindings). A plain list dialog is a
  component, not core functionality, merely because its entries are commands.
- **Status line**: status providers contributed by modules.

Resist letting these registries leak application concepts into shared code:
the runtime and any reusable package should not know what a "session", a
"file", or a "job" is. Cross-cutting registries move data; only the owning
feature interprets it.

## 5. Input routing: scopes, ordered

Define explicit input modes and resolve in a fixed order:

1. If a modal dialog is open → dialog consumes everything.
2. Focused component (e.g. textarea) consumes its bindings.
3. Active page bindings.
4. Global/application bindings (palette, help, quit).

Global keys cannot blindly precede the focused component: bubbles textarea
owns `ctrl+a/e/k/p/t/m` by default, so a naive "global first" palette binding
on those keys breaks text editing. Choose bindings the editor doesn't claim
(like `ctrl+space`) or gate by focus state. Write conflict tests per rule.

## 6. Focus and pointer routing together

Keyboard focus is app state (which component consumes keys); pointer routing
is geometry (which layer is under the cursor). Keep them separate but
consistent: `LayerHitMsg` routes wheel/clicks to whatever is under the pointer
regardless of focus; focus determines key delivery and cursor surfacing.
Routing on layer IDs from both paths unifies dialogs, panes, and pages.

## 7. Background work

- All I/O is `tea.Cmd` (own goroutine) or an external goroutine that only
  `p.Send`s messages. Nothing blocking in `Init`/`Update`/`View`.
- Feature state outlives the visible page. Long-lived state such as
  subscriptions and streams belongs to a module-owned store keyed by ID, not
  to the root's "current page" variables. Navigating away must not tear down
  subscriptions; closing the app or explicitly disposing of one should.
- Tag async results with revisions/IDs; `Update` drops stale ones.
- Batch high-frequency events (buffered channel + ticker flush in the producer)
  instead of flooding the event loop.
- Cache derived renderings. Re-rendering full history (e.g. glamour over every
  event) per update is quadratic-feeling and spinner ticks make it worse.
  Key content by event ID; keep volatile spinners separate from stable text.

## 8. Shared state and DI

No Redux-style global store. Go's analog is a small context struct passed to
constructors (`PageCtx{Theme, Navigate func, Service, Help}`) plus explicit
capability interfaces. Cross-module reads go through contributed providers
folded by the runtime (status line, palette items), not direct field access
into another module. Keep the context small and split by capability — a
god-context is the failure mode of this pattern.

## 9. Anti-pattern checklist

- ❌ `fmt.Sprintf` layout with implicit newline offsets; hardcoded screen rows.
- ❌ Root `Update` as a 200-line god-switch for everything.
- ❌ Pages mutating root/global state instead of emitting messages.
- ❌ Blocking service calls on the update thread.
- ❌ Stringly-typed help instead of `key.Binding` groups.
- ❌ Space matched as `" "`, paste handled as a key flag (v1 habits).
- ❌ Global mutable styles/theme; un-seamed service calls blocking tests.
- ❌ One-shot full-history re-render on every tick.
- ❌ Dependency-specific names, types, or flags from one application leaking
  into these notes or into shared packages. Reference docs describe the
  libraries; keep application vocabulary in the application.
