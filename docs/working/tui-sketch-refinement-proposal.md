# TUI sketch refinement proposal

## Goal

Build a TUI with the same ownership model as the rest of `veg`, simple
path-and-argument navigation, reusable components, and local layout and input
handling. Keep the implementation small and validate the component model with
the mock chat described in `tui-sketch-chat-port-proposal.md` before connecting
real agent services.

## Architecture

1. `pkg/tui/runtime.Runtime` owns the Bubble Tea program and component tree.
2. The TUI runtime uses the core `pkg/runtime.Runtime` for services, just as
   the CLI does.
3. `pkg/tui/components/flex` provides nestable rows and columns. Pages and
   components arrange their own children; the runtime arranges only its root.
4. Reusable command registries are independent of dialogs, menus, and input
   completion views.
5. Navigation uses concrete paths plus arguments.
6. Persistent components own render and layout state. Resize updates geometry;
   data and theme changes redraw content.
7. The runtime translates root mouse coordinates and delivers events to the
   dialog or active page. Pages and components dispatch their own local events.
8. Chat uses nested message and part components, including interactive icons,
   links, and words.
9. Charm reference notes describe the verified implementation alongside the
   code that establishes these patterns.

## 1. Runtime and composition root [~]

> `pkg/tui/runtime` exists with `runtime.go`/`frame.go`/`keys.go`/`pointer.go`, `NewRuntime(Options) (*Runtime, error)`, the thin `pkg/tui/app.go` composition root, and the headless `newApp` test helper in `compose_test.go`. Chrome is gone: `components/chrome`, `core.LayerHeader`/`LayerStatus`, `core.StatusItem`, `core.SetStatusMsg`/`ErrMsg`, and the theme's header/status styles are deleted, so the runtime holds no header, status bar, error slot, or message slot and `core` carries no application-status concept. Still missing: `Options` carries only `Modules`/`InitialPath`/`InitialArgs` (no core runtime or services), `tui.Run` drops args entirely, and `pkg/agent/cmd/chat.go` still starts the old `pkg/agent/cmd/tui` model.

`pkg/tui/runtime` follows the subsystem pattern used elsewhere in the project:

```text
pkg/tui/runtime/
  runtime.go    # Runtime state, constructor, Init, Update
  frame.go      # persistent root layers and frame assembly
  keys.go       # runtime-owned key handling
  pointer.go    # root coordinate translation and local delivery
```

The constructor has the ordinary subsystem shape:

```go
func NewRuntime(opts Options) (*Runtime, error)
```

`Options` carries the core runtime or the narrow services the TUI needs, the
module list, initial path, and initial arguments. `pkg/tui/app.go` is the thin
composition root: it constructs the concrete modules, calls
`runtime.NewRuntime`, creates the Tea program, and runs it.

Tests in `package tui` use an unexported composition helper in a `_test.go`
file to build the same module list without running the program.

The runtime is the only model that returns the final `tea.View`. Pages and
components remain Tea-shaped models below it.

## 2. Reusable flex layout, owned locally [~]

> `pkg/tui/components/flex` is complete as a package: `Box`/`Layout`/`Arrange` with nesting, fixed and flex sizing, gap, justify, align, measured content, plus a full golden directory and examples. Nothing imports it: the runtime renders the active page's layers at the origin with no arrangement of its own, and no page (chat, explorer, sessions) composes its children with flex. `components/drawer` and `components/dropdown` do not exist yet.

`pkg/tui/components/flex` owns reusable row and column arithmetic. Header and
status rendering are ordinary components used by the runtime; they do not own
application layout.

The flex API should stay small and use familiar terms:

- direction: row or column;
- fixed width or height on the cross axis;
- flexible children sharing the remaining main-axis space;
- nesting, so a row can contain columns and vice versa;
- measured content and explicit remaining-space arithmetic.

A fixed header has a height, a file tree has a width, and their siblings
consume the remainder.

The runtime composes its root once:

```text
column
├── header       fixed height
├── active page  flexible height
└── status       fixed height
```

A page or component composes its own children in the same way. Chat can use a
column for chat history, input, and session information; each message can have
its own nested layout; an explorer can use a row for tree and content. A simple
list can render directly into the region it receives. Page-specific layout
stays in the page package, like a React component's local composition, rather
than being centralized in a runtime layout registry.

The root passes the already-computed content rectangle to the active page.
Pages use that rectangle directly, giving the runtime one geometry pass.

### Drawers and dropdowns

Header expansion is a component behavior, not a new layout kind. Add reusable
components when the interaction is implemented:

- `components/drawer`: orientation plus push/overlay behavior;
- `components/dropdown`: source corner and expansion direction.

A page-contributed header menu can therefore open a dropdown or full-width
drawer without changing the flex contract.

## 3. Command registries and presentations [~]

> The registry/view split partially landed: `core.Command` is contributed by modules and folded by the runtime, and `components/commandlist` is a reusable filterable/selectable view registered as a dialog (`commandlist.Spec`). No `pkg/tui/command/` package exists, `core.CommandContributor` on pages is declared but never folded, and the chat input completion example exists only as a flex golden (`chat_completion.golden`), not as working behavior.

Command functionality has three reusable parts:

```text
pkg/tui/command/                 command definitions and registries
pkg/tui/components/commandlist/  filterable/selectable command view
pkg/tui/runtime/                 global registry and dialog wiring
```

The runtime owns the global registry and opens a dialog containing a command
list. A page may own a scoped registry and present those commands differently.
The registry does not know whether its consumer is a dialog, menu, or input
completion source.

Help remains a reusable dialog component. A dialog containing a list and
emitting a message is not "core functionality" merely because its entries are
commands. Runtime wiring may aggregate help sections, but the view belongs
with the other components.

The chat input gets a concrete completion example: provide a predefined local
command list, filter it as the user types, and render suggestions adjacent to
the input. Selecting a suggestion emits an ordinary message handled by the
chat page. This exercises the same registry/view split as the global command
dialog without coupling either presentation to the other.

## 4. Simple paths plus arguments [~]

> `core.Destination{Path, Args}`, `NavigateMsg`, path normalization, copied args, and the not-found page all exist. Divergences: dispatch is per-module prefix routing (`map[string]core.Module`) rather than a `map[string]PageFactory`, re-navigating to the same path silently drops new args instead of messaging the page, and neither `veg tui` (`RouteFromArgs`) nor `pkg/agent/cmd/chat.go` maps flags to destination args yet — the chat command never reaches the new runtime.

The navigation requirement is CLI parity. For example,
`veg agent chat [cue agent] [--flags ...]` can start a session with defaults
and overrides; opening the same area inside the TUI must provide equivalent
inputs. Internal navigation constructs these values directly—users do not type
paths to move around.

Use a small destination value:

```go
type Destination struct {
    Path string
    Args map[string]string
}
```

The argument representation can become a typed struct if repeated flags or
positional arguments require it. A path identifies an area and arguments
configure construction or navigation.

### Registry and page construction

Use a `map[string]PageFactory` for page registration. Paths are concrete and
normalized once. Duplicate or empty registrations fail at startup. Lookup is a
map access, and breadcrumbs split the current concrete path for display.

`PageFactory` receives the construction context and destination arguments.
Initial startup supplies `InitialArgs`; `NavigateMsg` supplies args for later
navigation. Arguments are copied before being handed to a page. They configure
the destination and are not displayed as breadcrumb segments.

Page retention is a map keyed by concrete path when retention is useful.
Navigating to an existing path with new arguments delivers those arguments
through an explicit page message rather than rerunning construction.

An unknown startup path opens a simple not-found page containing the requested
path.

### CLI startup

The hand-written `pkg/agent/cmd/chat.go` retains source resolution and other
startup I/O, maps the existing chat flags and optional CUE agent argument to
destination args, then calls the TUI entry point. Generated Cobra and flagpole
files do not change.

The chat factory applies agent, model, environment, source, and session
arguments through the same selection path used by its pickers. A no-session
startup builds a draft chat view instead of attempting to load a mock session.
Resolve repository references before page construction; factories remain free
of I/O. `veg tui` accepts the same path-plus-args destination.

## 5. Persistent rendering and stable identity [~]

> Retention, theme push to retained pages and the open dialog, stable per-page layer IDs, measured stacking via `StackLayers`/`Offsets`, and one compositor per root `View` are in place. `WindowSizeMsg` forwards the whole window; a page owns the window and lays itself out (no flex arrangement yet, and nothing arrives from the runtime). Pages measure rather than assume rows: the chat page sizes its input, measures the rendered result, and gives the remainder to the history viewport, so a wrapped draft no longer overflows the frame. Dialog visibility still alters layer identity — frame assembly clears every non-overlay layer ID while a modal is open.

Runtime, page, and component structs are created once and updated through Tea
messages:

- layer/component children have stable IDs for their lifetime;
- `WindowSizeMsg` performs flex arrangement and updates rectangles;
- data and theme updates redraw only the affected model's rendered content;
- `View` assembles the current component output into one compositor;
- absolute offsets come from the arranged rectangles and serve both cursor
  placement and pointer translation.

Start with straightforward redraw-on-data-update semantics and optimize only
measured hot spots. Dialog visibility does not alter layer identity.

## 6. Local pointer handling [~]

> Steps 1, 3, 4 and 5 are done: `runtime/mouseHandler` hit-tests the assembled compositor and emits `core.LayerHitMsg` with relative coordinates, `updateHit` delivers to the active page, and pages switch on their own layer IDs (`sessions.go`, `chat.go`) with click tests. Step 2 is missing: `DialogManager.Update` drops mouse messages and layer hits, so an open dialog gets no pointer events and has no outside-click behavior.

Charm provides root hit testing. The root uses it to translate the event, then
ownership determines behavior:

1. The root translates a mouse position using the last arranged frame.
2. With a modal open, the event goes to that dialog, which handles inside
   clicks and defines outside-click behavior. The page receives nothing.
3. Otherwise, the active page receives the event in its local coordinates.
4. The page forwards to the child component that owns the hit rectangle;
   components may do the same for their children.
5. Unhandled blank space does nothing.

Local components own the geometry and behavior needed for dispatch.

## 7. Chat components and fine-grained interaction [~]

> The mock side exists: `modules/agent/mock.go` seeds fake sessions with user/assistant/tool messages and thinking blocks, and the chat page loads them. The port itself is not done — `renderChatHistory` in `modules/agent/agent.go` draws one flat styled string, so there are no message/part component models, no per-icon/link/word rectangles, no local click handling, and no text selection; the old `pkg/agent/cmd/tui` message components are untouched.

Port the useful session/message work under `pkg/agent/cmd/tui` into the new TUI
component tree, separating reusable rendering from agent service adapters.
Start with fake sessions containing:

- user and agent messages;
- streamed and complete text;
- thinking blocks;
- tool calls, progress, and responses;
- message metadata, icons, links, and selectable text.

The chat history owns message components; messages own their part components.
Each message can use nested flex rows and columns for metadata, rails, content,
and tool details. Individual icons, actions, links, and words can own small
rectangles and handle clicks locally. An action emits a typed message to its
parent rather than requiring a runtime-wide registry of every word.

Build these interactions with fake sessions first. Clicking an icon or marked
word produces a visible fake-data state change. This verifies component
geometry, pointer delivery, updates, and redraw behavior at the scale of dozens
or hundreds of components. Text selection and drag behavior are implemented in
the owning chat history component.

## 8. Reusable dependency-direction tests [x]

> `pkg/yagu/deptest.go` provides `CheckDependencyDirection` with per-subsystem allow/deny policy, and it is used by `pkg/tui/deps_test.go` (core/components stay domain-free; modules never import each other or runtime) and `pkg/runtime/deps_test.go`. The runtime's own edges are only covered indirectly, by the module and component tests.

Use the reusable transitive dependency test helper for the TUI contracts and
other subsystems:

- core and components depend only on each other, stdlib, and allowed Charm
  packages;
- components and core never import runtime or modules;
- modules do not import one another;
- runtime composes components and modules without reversing those edges.

Keep policy in each subsystem's test configuration rather than embedding
TUI-specific allow lists in the shared helper.

## 9. Documentation updates [~]

> `docs/refs/charm` is verified against `.extern/charm` with source references, and `tui-architecture.md` labels its recommendations. The veg-specific testing research moved to `docs/working/tui-test-validation.md`, out of the dependency reference set, and the remaining refs no longer present veg types, names, or command lines as Charm facts. Still to record: the coordinate-translation rationale, why stable IDs must not double as modal reachability switches (the code still clears them while a modal is open), and drawer/dropdown or flex composition notes.

Update `docs/refs/charm` alongside the corresponding code. Verify library
claims against `.extern/charm` and label architectural recommendations as
advice.

Record:

- the root translates coordinates because it owns the final frame;
- stable IDs name rendered regions and are not modal reachability switches;
- dialogs and pages receive and locally dispatch their pointer events;
- flex composition and persistent components are application patterns, not
  newly claimed Charm APIs.

## 10. Implementation order [~]

> Steps 1 and 3 have foundations in place, step 2 is partial (args dropped on same-path navigation, no CLI mapping), step 4 is half done (global registry only), step 5 is half done (dialog pointer path missing), steps 6 and 7 are not started, and step 8 is partly done (`pkg/agent/cmd/tui` naming updated, flex undocumented). The chrome removal is done; the next change is composing the root and pages with flex.

| # | Change | Outcome |
| --- | --- | --- |
| 1 | Establish runtime ownership and reusable dependency-direction tests | Project-consistent subsystem and import contracts |
| 2 | Implement concrete path registration and startup/navigation args | CLI-compatible destinations |
| 3 | Add nested flex and persistent root/page/component geometry | Local layout and stable component identity |
| 4 | Split command registries from command-list views; add chat input completion | Reusable global and local command presentations |
| 5 | Deliver pointer events to dialogs, pages, and child components | Working local mouse input |
| 6 | Validate the abstractions with the mock chat in the paired proposal | Fine-grained interaction at realistic component scale |
| 7 | Connect real session and message behavior; add drawers/dropdowns as needed | Real chat on the validated component model |
| 8 | Keep Charm refs and component documentation current | Documentation matches verified behavior |

Each step should keep its tests close to the owner: flex arithmetic in flex,
command filtering and selection in command components, path/args in runtime,
CLI mapping in `pkg/agent/cmd`, pointer behavior in the page/component that
handles it, and one headless composition smoke test in `pkg/tui`.
