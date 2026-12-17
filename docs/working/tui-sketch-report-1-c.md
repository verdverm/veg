# C - TUI refactor synthesis and validated implementation plan

This report selects A/B Option 2, using report B's `core` / `components` /
`modules` layout with adjustments. It is based on direct inspection of the
current implementation, the HTTP/WebSocket/common handler paths, and the
pinned Charm sources under `.extern/charm` (Bubble Tea 2.2.0, Bubbles 2.2.2,
Lip Gloss 2.1.1). It also answers the questions in `TASKS.md`; it is not only a
restatement of reports A and B.

## 1. Decision

Build an application shell with uniform page/module contracts, but keep the
following deliberately small:

- Bubble Tea remains the only event loop. No message bus, Redux store, or new
  component framework.
- A page is a `tea.Model` plus declarations consumed by the shell. Optional
  capabilities are preferable to one mandatory fat interface.
- The shell owns navigation, overlays, global/focus-aware keys, and terminal
  declarations. Modules own feature state and effects.
- Feature state is independent of the visible page. In particular, agent
  sessions are keyed by session ID and remain subscribed while another session
  or module is visible.
- Business operations live behind Go service interfaces with local and remote
  implementations. TUI, web, and VS Code consume the same commands, queries,
  events, and read models rather than independently implementing behavior.
- The initial CLI/TUI adapter may call the existing `common` package directly.
  Do not require an HTTP server for the terminal frontend. Add the remote
  adapter when the web extension needs it.
- Keep chat history as one scrollable, itemized projection. Do not make every
  message an independent full-screen layer or independent Bubble Tea model.

The most important sequencing change from A/B is: **establish the module-owned,
keyed session store before moving the agent pages**. Merely introducing a
router and retaining page instances preserves the current single-session
architecture.

## 2. Validated findings that change the plan

### 2.1 Bubble Tea commands are asynchronous; several current paths are not

Bubble Tea executes each returned `tea.Cmd` in its own goroutine
(`.extern/charm/bubbletea/tea.go`, `handleCommands`). A blocking Dagger or HTTP
call inside a normal command therefore does not itself freeze `Update`.
`tea.Batch` is concurrent; `tea.Sequence` orders command execution.
`tea.ExecProcess` is different: it deliberately blocks the event loop while it
releases the terminal to an interactive child (`exec.go`).

Current blocking calls in or directly below `Update` include:

- session creation: `root.createSession` -> `common.SessionCreate`;
- session deletion and immediate list refresh: `list.go`;
- list construction and manual refresh: `common.SessionListSummaries`;
- state mutation from `$agent`, `$model`, `$env`, `$title`, dialogs, and presets:
  `common.SessionStatePut`;
- prompt interruption: `AR.InterruptPrompt`;
- path/config decoding and other synchronous command handling in `chat.go`.

The existing git/Dagger stats calls are already correctly returned as commands.
Prompt submission is also a command; agent execution is owned by the runtime
dispatcher. Consequently, "Dagger freezes the TUI" is not a sufficient
diagnosis. Likely contributors are synchronous DB/runtime work on the update
thread, shared SQLite contention, and expensive history recomputation. Measure
`Update` duration and expensive render operations before assigning blame.

All migrated I/O must become commands carrying context, request/session IDs,
and revisions. No constructor, key handler, or `View` should perform I/O.

### 2.2 Background execution survives navigation; background observation does not

The runtime dispatcher is independent of the TUI, so agent execution continues.
The TUI currently has only one `currSid`, one streaming map, one subscription,
and one set of session statistics. `sessionUpdatesMsg` and `sessionLoadedMsg`
discard every update whose session ID is not current. `clearSession` closes the
previous subscription. `recordStreamEvent` repeats the same current-session
check.

Therefore report A's claim that background work is structurally handled by
retaining root state is incomplete. Required model:

```go
type SessionID string

type AgentStore struct {
    Sessions map[SessionID]*SessionProjection
    // subscription lifecycle and list revision also live here
}

type SessionProjection struct {
    Snapshot  SessionSnapshot
    Stream    StreamState
    Queue     QueueState
    Stats     SessionStats
    Revision  uint64
}
```

This is illustrative, not a request to expose these concrete types to the
shell. The agent module owns them. Pages read a selected projection and render
it; subscriptions deliver to the store regardless of route. Closing the TUI or
explicitly disposing a session closes its subscription, not merely pressing
Escape or opening search.

### 2.3 Existing business logic extends well beyond `root.go`

Move or isolate these concerns before the physical package move:

- root: session lifecycle, subscriptions, prompt queue reconciliation, model
  metadata lookup, usage/cost aggregation, environment-version selection;
- `chat.go`: `$` command parsing and execution, preset lookup/decode, path
  resolution, session creation policy, state persistence;
- `stream.go`: stream merge/finalization and persisted+partial event projection;
- `msgs.go` / `gitinfo.go`: turn derivation, prompt classification, environment
  lineage, work timing, environment statistics policy;
- dialogs: model/agent/environment selection commands and metadata assembly.

Pure formatting belongs in components. Cost calculation, stream reduction,
turn derivation, command semantics, and environment lineage belong in the agent
module or reusable agent application services. A future web frontend should not
need to port these algorithms.

### 2.4 Full history rendering is a responsiveness problem

Every content update currently calls `renderMessages`, constructs a Glamour
renderer, renders Markdown for all events, computes turns and costs, joins all
messages, and calls `viewport.SetContent`. Several helpers rescan the event
list; per-message turn counting is quadratic in history length. Spinner ticks
can invoke this path during processing.

`SetContent` also clears viewport highlights, and
`updateMessagesFromEvents` resets selection. One processing path avoids
rerendering while selection exists, but the `sessionUpdatesMsg` and
`sessionLoadedMsg` paths still update content directly. Pausing spinners during
selection is only a partial workaround.

The refactor should introduce cached, event-keyed rendering and separate
volatile activity/spinner presentation from stable message content. Selection
must survive unrelated updates; when selected source text itself changes,
rebase by event ID and source range or explicitly invalidate only that
selection.

### 2.5 Global keys cannot blindly precede the focused component

Report B's "root matches global first" rule would break the current textarea.
Bubbles' textarea defaults include:

- `ctrl+p`: previous line;
- `ctrl+a`: line start;
- `ctrl+t`: transpose;
- `ctrl+e`: line end;
- `ctrl+k`: delete after cursor;
- `ctrl+m`: insert newline.

The current dialog registry already conflicts with all of these except the
`ctrl+k` palette proposal. Adopt explicit input modes and conflict tests.
Recommended initial behavior: `ctrl+space` always opens the palette;
`ctrl+k` opens it only when a text editor does not own that binding. Dialog
open/close uses a focused scope first, then the active page, then application
bindings. Use only the binding scope mechanism needed for this; do not build a
general pub-sub key system.

### 2.6 Two Charm details need correction

1. Bubbles `textinput` has suggestions; `textarea` has no suggestion or input
   history API. Chat autocomplete requires a small controller and popup, not a
   setter on the existing textarea.
2. Lip Gloss layers nest and the compositor computes absolute flattened
   geometry, but `Compositor.GetLayer` returns the original layer whose
   `GetX/GetY` are parent-relative. It does not expose absolute coordinates.
   Cursor positioning needs a shell convention and an absolute-position helper
   over the known layer tree; simply replacing the current arithmetic with
   `GetLayer` is insufficient.

The compositor's `Hit` does return absolute hit bounds, which is why current
layer-relative mouse routing works.

## 3. Target architecture

Use B's layout, with module state and frontend-neutral application contracts:

```text
pkg/tui/
  core/
    app.go             # shell model and terminal declarations
    page.go            # Page plus small optional capabilities
    module.go          # module registration
    route.go           # route parsing/matching; navigation messages
    router.go          # retained page instances, back/forward
    overlay.go         # current dialog manager; stack only when required
    input.go           # scoped key dispatch
    frame.go           # layer tree, pointer routing, cursor resolution
    context.go         # small frontend context, no domain globals
    theme.go           # immutable Theme value
    effect.go          # optional revision/cancellation helpers

  components/
    chrome/            # header, status, layout helpers
    dialogs/           # shared dialog primitives and manager support
    palette/           # navigation and command palette
    transcript/        # itemized read model -> styled lines, line index
    selection/         # selection over the transcript viewport
    input/             # chat input controller, completion popup, history
    widgets/           # generic, domain-free widgets

  modules/
    agent/
      module.go        # registration and store wiring
      service.go       # frontend-facing interface, DTOs, subscriptions
      local.go         # adapter over existing common/runtime behavior
      remote.go        # later HTTP/WS implementation of the same interface
      store.go         # sessions by ID, subscriptions, revisions
      commands.go      # application command parsing and handlers
      projection.go    # stream, turns, usage/cost, environment lineage
      pages/
        sessions.go
        chat.go
        info.go
      components/      # agent-only dialogs and presentation
    search/
      module.go
      pages/history.go
      pages/search.go
    gen/
    flow/

  app.go               # composition root; the only broad runtime importer
```

`core` and generic `components` must not import `pkg/agent`, CUE runtime types,
Dagger, or ADK session types. Agent DTO conversion belongs at the agent service
boundary. `components/messages` is too generic a location for turn and tool
business semantics; `transcript` may render an agent-defined read model but
should not understand ADK events.

Do not add a generic `Registry.Get[T]("module", "key")` store. It recreates
stringly typed global state. A module store should be a typed value owned by
that module; the shell holds modules/pages, not arbitrary application data.
Cross-module contributions use explicit interfaces such as status providers or
palette items. Add event publication later only for a demonstrated need.

### 3.1 Page and module contracts

Start with a minimal page and optional interfaces:

```go
type Page interface {
    tea.Model
    Route() string
    Title() string
}

type LayerPage interface {
    Layers() []*lipgloss.Layer
    HandleMouse(id string, msg tea.MouseMsg, x, y int) tea.Cmd
}

type DialogContributor interface {
    DialogSpecs() []*DialogSpec
}

type HelpContributor interface {
    HelpSections() []HelpSection
}

type FocusOwner interface {
    SuspendFocus() (restore func())
    WantsKey(tea.KeyPressMsg) bool
}

type CursorProvider interface {
    Cursor() (layerID string, cursor *tea.Cursor)
}
```

These are contracts to refine during the tracer bullet, not a mandate to create
all interfaces at once. A `BasePage` is unnecessary until repetition proves its
value. Pages do not receive a `Navigate` closure plus a service registry plus
runtimes in a god context. They return typed navigation/commands as messages;
their constructor receives only the module store/service and theme they need.

### 3.2 Nested layouts and context

Yes, layouts can nest in the useful React sense:

- shell layout -> module layout -> page -> visual components;
- each returns content or a child layer subtree;
- parent owns region allocation and child coordinates;
- the shell composes the final layer tree and pointer hit testing.

This does **not** mean each visual box needs its own `Update`, focus lifecycle,
or `tea.Program`. Prefer pure render functions for layout and reserve models
for stateful widgets/pages.

Context providers should be explicit constructor arguments or immutable values
passed down the render tree. Theme, dimensions, and frontend capabilities fit
this pattern. Mutable session state belongs in the owning module store, not in
an implicit context chain. This gives the predictability of React context
without hidden global lookup.

### 3.3 Routes and retained pages

Use concrete routes such as:

```text
/home
/agent/sessions
/agent/sessions/:sid/chat
/agent/sessions/:sid/info
/search/history
/search/search
```

Flags and args resolve into the same route structure used by the palette.
Navigation is a message handled by the shell. Unknown routes and missing
parameters return an error page/message, not an index into a string slice.

Retain page UI state where useful, but key it appropriately. A chat page for
session A must not accidentally be reused for session B merely because both
match the same route pattern. Domain data always comes from the keyed store;
retained page state is draft input, scroll/focus, dialog-local state, and view
preferences.

### 3.4 Service seam shared by frontends

Define the agent application interface in terms of operations, not the current
package functions one-for-one:

```go
type Service interface {
    ListSessions(context.Context) ([]SessionSummary, error)
    GetSession(context.Context, SessionID) (SessionSnapshot, error)
    CreateSession(context.Context, CreateSession) (SessionSnapshot, error)
    DeleteSession(context.Context, SessionID) error
    UpdateSession(context.Context, SessionID, SessionPatch) error
    SubmitPrompt(context.Context, SubmitPrompt) (PromptReceipt, error)
    InterruptPrompt(context.Context, SessionID) error
    Subscribe(context.Context, SessionID) (Subscription, error)
}
```

DTO names are illustrative. Keep `SessionSnapshot` immutable from the UI's
perspective and convert ADK events/state at the boundary. Subscriptions emit
typed event/activity/prompt updates. A local adapter delegates to existing
`common` behavior; a remote adapter uses HTTP for commands/queries and WS for
subscription events. Authentication/user identity is transport configuration,
not page logic.

This is the point at which web and native behavior converges. Visual themes,
component trees, route names, palette items, help sections, and read models can
also be shared conceptually across frontends, but do not attempt to share Go
widget rendering with React.

## 4. Chat history: itemized content, one scroll owner

### 4.1 Recommended design

Build a transcript projection:

```go
type Item struct {
    Key        string // stable event/tool/turn ID
    Kind       ItemKind
    Source     any    // agent-owned typed read model
}

type RenderedItem struct {
    Key         string
    Lines       []string
    SourceSpans []SourceSpan
}
```

The transcript component owns one viewport and the concatenated rendered
items. It maintains:

- rendered content start/end line per item;
- event/tool/turn ID per line;
- raw Markdown or plain-text source references for copying;
- a selected/focused item;
- width, theme, and verbosity-aware caches.

On resize, invalidate width-dependent renders and rebuild the line index.
`ctrl+[` / `ctrl+]` selects previous/next item and calls `EnsureVisible` or
sets the viewport offset from the item range. A right border and sliding
indicator are transcript state, not spinner state. Verbosity changes preserve
the first visible item and relative line where possible; if at the bottom,
remain at the bottom. Clicking a tool item can toggle its individual verbosity
because the hit maps to a stable item key.

Cache expensive Markdown by `(event ID, event revision/final state, width,
theme, verbosity)`. Update only changed/new stream items and derived summary
items. Compute turns and usage incrementally or in one pass, rather than
rescanning history per message and per frame.

### 4.2 Mouse/focus below a scrollable parent

The viewport is the only hit-tested layer initially. Convert pointer position
to content coordinates using `viewport.YOffset`, then consult the line index.
This is exactly how current selection maps positions; extend that mapping with
item identity. The focused transcript receives keyboard navigation; the input
receives editing keys. Clicking an item focuses the transcript and selects that
item; clicking input transfers focus.

Independent message layers are technically possible only if the application
implements scrolling, clipping, virtualization, resize, and per-layer offsets.
The compositor does not provide a React-style scroll container that
automatically clips and offsets child models. Bubbles viewport accepts string
content, not child models. That added complexity is not justified now.

### 4.3 Selection and spinners

Do not solve selection by freezing all activity. Keep a stable transcript while
a selection is active, update status/spinner regions independently, and queue
visual reconciliation of changed items. Preserve selection by item/source
range when content is unchanged. Streaming into the selected item may
intentionally invalidate that selection with clear behavior. Raw Markdown
copy remains available independently of styled terminal lines.

## 5. Commands, optimistic updates, and autocomplete

### 5.1 `$` commands

Split input handling into three pieces:

1. classify input without mutating state (`chat`, `$command`, future `!`/`/`);
2. parse a command into a typed request with quoted arguments and validation;
3. dispatch to the agent/application service and return a completion message.

The chat page only classifies and invokes. Command handlers must not access
`m.root`, textarea, viewport, CUE values, or global config. Preset resolution,
source URI normalization, title policy, and session creation belong in the
agent application layer. `$title` with no argument should dispatch an automatic
title-generation request using configured title-model policy, not clear the
title as the current placeholder comment suggests.

The palette and `$` commands should reuse command metadata, but not necessarily
the same syntax parser. Both produce the same typed application request.

### 5.2 Optimistic prompts

A robust prompt flow needs a client-generated request/prompt ID:

1. append a local pending user item and clear the input immediately;
2. submit with that ID and show queued state;
3. reconcile subscription/receipt updates by ID;
4. replace the pending item when the authoritative persisted user event
   arrives, without duplicating it;
5. mark failed/interrupted states and allow retry;
6. restore queued/running state from the service after restart.

This fixes the current delay where the local input clears but the user message
is not visible until persistence/reload. Do not invent a second conflicting
prompt identity if the existing prompt queue can accept/propagate a client ID;
extend that contract instead. Settings updates should be optimistic only when
rollback is well-defined; otherwise show pending until the service confirms.

Streaming is already present through ADK SSE and runtime subscriptions. The
remaining work is projection efficiency and lifecycle, not adding streaming
from scratch.

### 5.3 Autocomplete

Implement a controller around textarea:

- identify the trigger/token at the cursor (`@path`, `$command`, later others);
- compute candidates from registered providers;
- debounce filesystem requests and attach a generation number;
- discard stale responses and cancel prior requests;
- render matches in a separate overlay layer anchored to the input;
- intercept next/previous/accept/dismiss only while the popup is active;
- replace the token at the cursor, preserving the rest of the multiline input.

Bubbles `textinput.SetSuggestions` demonstrates UI behavior but cannot be used
on textarea. File completion must run through an async workspace/file service
with scoped paths and cancellation, never synchronous directory walking in
`Update`. Input history can use the same controller: save submitted text,
navigate only at the appropriate cursor/mode boundary, and restore the in-progress
draft.

## 6. Shell details worth deciding now

### Help

Keep the custom help dialog; adopting Bubbles help is optional. Replace the
monolithic strings with contributed `HelpSection{Title, Entries}` values from
shell, page, and focused component. The current viewport help dialog is
sufficient. Reuse table/reflow formatting if useful, but do not force every
binding through Bubbles merely for architectural purity.

### Dialogs

A single active dialog is enough for the tracer bullet. Opening the same dialog
binding should close it. Route input to the dialog first while active, suspend
and restore page focus, and make pointer behavior consistent. Implement a stack
only when a real flow requires nested dialogs; it is not a prerequisite for a
palette.

### Cursor and frame declarations

Only the root returns terminal state. Pages may declare a cursor relative to a
named layer. The shell resolves that layer to absolute coordinates while
constructing the frame. Keep all alt-screen, mouse, cursor, and overlay choices
in the shell. Do not let child pages call terminal-affecting APIs.

### Theme

Replace package-level style mutation with a `Theme` value. Pages/components
receive it and derive styles without modifying globals. This enables parallel
tests and makes the same theme semantics portable to web/VS Code. A theme may
contain semantic colors (`diffAdd`, `diffDelete`, `toolPending`) rather than
spreading raw color indices throughout tool rendering.

### Effects and shutdown

Use contexts and request generations for loads, completion, and stats. Revision
guards remain necessary. Subscription goroutines must select on their own done
channel and program context, close cleanly, and never read model fields
concurrently. Pass a sender/program handle at construction or through a small
event sink; do not capture mutable root state in goroutines.

## 7. Tracer-bullet implementation sequence

Each step leaves a runnable TUI and adds tests before the next move.

### Phase 0: characterization and measurements

- Add direct tests for existing key conflicts, dialog toggle/focus, stream
  reduction, turn derivation, and history selection invalidation.
- Add temporary update/render timing instrumentation for long histories and
  slow DB/Dagger operations; use the results to prioritize optimization.
- Preserve current behavior except where a task explicitly changes it.

### Phase 1: runtime-free core and welcome route

- Create `pkg/tui/core` with route parsing, shell, frame, theme, and minimal
  page contracts.
- Add immutable theme, headless helpers, router tests, hit/cursor tests, and
  scoped-key tests.
- Implement welcome/home and placeholder search/history/search pages.
- Wire the generated `veg tui` handler through a thin composition root.
- Keep the existing agent TUI callable until parity; do not maintain two
  feature-developing implementations indefinitely.

### Phase 2: agent service and keyed store

- Define DTOs/service/subscription contracts and local adapter.
- Move constructor/list/create/delete/state/interrupt I/O into commands.
- Implement sessions keyed by ID and independent subscription lifecycles.
- Move stream projection, queue state, usage/cost, turn derivation, and env
  lineage behind that module boundary.
- Test two concurrently updating sessions while a third route is visible;
  verify no updates are dropped or applied to the wrong session.

### Phase 3: port agent pages without redesigning their appearance

- Port sessions, chat, and info one at a time to pages reading the store.
- Replace root reach-backs with typed messages.
- Centralize program setup and route resolution for `veg tui`, `veg agent`,
  and `veg chat`.
- Remove the old package after navigation, streaming, queue, dialogs, and
  multi-session tests pass.

### Phase 4: composable interaction

- Contribute help/dialog/palette items from modules.
- Add the palette and conflict-aware key scopes.
- Extract `$` parsing/handlers and add their table-driven tests.
- Introduce itemized transcript/caches, message navigation, focus indicator,
  and resize/verbosity position preservation.
- Add optimistic prompts, completion, and input history as separate increments.

### Phase 5: remote frontend readiness

- Implement the remote adapter only when web/VS Code work starts.
- Fill API/WS contract gaps (summaries, subscriptions, client prompt IDs,
  consistent error/DTO shapes) without duplicating business logic in handlers.
- Share route names, command definitions, read models, and semantic theme
  values where practical.

## 8. Validation strategy

Use the four-level approach in `docs/refs/charm/tui-test-validation.md`; the
pinned Bubble Tea sources support it. Do not add `teatest`.

Highest-value contract tests:

1. Route parsing, params, unknown routes, back/forward, and per-session page
   identity.
2. Two or more session projections receiving interleaved persisted, partial,
   terminal, activity, and queue updates while inactive.
3. Stale load/completion/stat responses discarded by revision/generation.
4. Focused-editor key behavior: every global/dialog binding tested against
   textarea defaults, especially ctrl+p/a/t/e/k/m.
5. Dialog same-key close, Esc close, focus restore, and pointer consumption.
6. Nested layer hit coordinates and absolute cursor placement after resize and
   overlay display.
7. Transcript item boundaries, ctrl+bracket navigation, click-to-item,
   resize, verbosity anchoring, and selection survival.
8. Optimistic submit deduplication across queued/persisted/streamed/final and
   failure/interruption paths.
9. Command parse/dispatch tests, quoted args, unknown commands, and automatic
   title requests.
10. Completion stale-response rejection, accept/dismiss editing behavior, and
    input-history draft restoration.
11. Content goldens at narrow/normal/wide widths and a small terminal-renderer
    contract suite.
12. Race tests around subscriptions and shutdown, with bounded channels and no
    sleeps for synchronization.

## 9. Scope boundaries

Do not build a generic TUI framework, a global Redux-like registry, a pub-sub
message bus, per-message Bubble Tea programs, or a universal nested-dialog
system as part of this refactor. Do not require the terminal to use HTTP, and
do not put Go terminal rendering behind a web-shaped abstraction.

The portable unit is the **Go application contract**: typed commands/queries,
subscriptions, projections, routes, command metadata, and semantic presentation
models. Charm components are the terminal implementation of that contract;
React and VS Code will be other implementations.

## 10. Primary evidence

- Current shell/state/lifecycle: `pkg/agent/cmd/tui/root.go`.
- Blocking list operations: `pkg/agent/cmd/tui/list.go`.
- `$` commands, input/focus, chat rerendering: `pkg/agent/cmd/tui/chat.go`.
- Current-session stream filtering: `pkg/agent/cmd/tui/stream.go`.
- Full-history formatting and tool semantics: `pkg/agent/cmd/tui/msgs.go`.
- Turn/env/stats derivation: `pkg/agent/cmd/tui/gitinfo.go`, `costs.go`.
- Selection invalidation/mapping: `selection.go`, viewport `SetContent`.
- Existing local business operations: `pkg/agent/runtime/handlers/common/`.
- Existing remote adapters: `pkg/agent/runtime/handlers/{api,ws}/`.
- Runtime-owned execution and streaming: `pkg/agent/runtime/prompt_execution.go`.
- Command goroutine semantics: `.extern/charm/bubbletea/tea.go`.
- Interactive process pause semantics: `.extern/charm/bubbletea/exec.go`.
- Textarea key conflicts and lack of suggestions:
  `.extern/charm/bubbles/textarea/textarea.go`.
- Textinput suggestions: `.extern/charm/bubbles/textinput/textinput.go` and
  `.extern/charm/bubbletea/examples/autocomplete/main.go`.
- Viewport content model and scrolling:
  `.extern/charm/bubbles/viewport/viewport.go`.
- Nested layers, hit bounds, and parent-relative layer positions:
  `.extern/charm/lipgloss/layer.go`.


--- thoughts and notes on report ---

Let's go with Option 2 from A / B, they are very similar, I like B's directory layout just before it presents options. Keep in mind, eventually we will have React/Web and VS Code versions of these things too. The system should be designed in a way that these various frontends look very similar, and the core business logic lives in the Go code and server (thought the CLI / TUI gets to bypass the API, eventually this will be refactored, hence the current handler common/abstraction/<implementations>)

Random thoughts while reading:
- what else from below might get easier, or can we mock as we build out overall arch and flow (generally too)
- can layouts be nested like React? What about context providers?
- I suspect there is a lot of business logic that does not belong in ./pkg/tui (currently in  ./pkg/agent/cmd/tui)
- the $<cmd> in the chat input is bad arch, those concepts should be decoupled more I suspect, at least the parsing and handling ought to be in a separate function all together
- I'm definitely ok with not using Charm/bubble's builtin help system if we don't need it. What we have seems to work well enough
- what does redoing chat history look like with multiple components? What does click/focus registering look like when a message component lives under a scrollable view component?
- how do we do optimistic updates? what about auto-complete?
