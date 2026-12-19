# Chat TUI port proposal

## Goal

Build the chat experience in `pkg/tui/modules/agent` on the component model in
`tui-sketch-refinement-proposal.md`. Start with a fully interactive mock,
validate the TUI contracts with scripted conversations, then connect the real
session database, agent runtime, and model calls without rewriting the UI.

Use the old chat implementation as the source for renderers, behavior, and
regression coverage within the new runtime, flex, component, command, and
navigation contracts.

> where the code is now: the mock module exists as `agent.go` (module +
> `renderChatHistory`), `types.go` (DTOs, `Service`), `mock.go` (`MockStore` and
> seeded sessions), `chat.go` (chat page), `sessions.go` (table page), `info.go`,
> and `keymap.go`. `chat` and `info` pages load through `Service.GetSession`
> from `Init`; the sessions page lists and deletes. Dialogs are the shared
> `components/dialogs.ListSpec` pickers (`agent.agents`, `agent.models`,
> `agent.envs`). Not yet: the `chat-history/`, `selection/`, `alerts/`
> components, message/part models, streaming, submission, and `ModuleUpdater` —
> `renderChatHistory` in `agent.go` still draws one flat styled string. Chat
> layout is measured by hand in `chatPage.relayout` rather than composed with
> `components/flex`.

## Outcomes

The completed module supports:

- session creation, loading, listing, selection, and deletion;
- chat and session-information views;
- user and agent messages, markdown, thinking, tool calls, progress, and tool
  responses;
- streaming updates that continue while another page or dialog is active;
- prompt submission, queue state, and interruption;
- input focus, scrolling, follow-bottom behavior, selection, copying, and
  clickable message actions;
- agent, model, environment, and help dialogs;
- session status, usage, costs, source, and environment information;
- startup with the existing CLI agent and flag overrides.

## Package shape

```text
pkg/tui/modules/agent/
  agent.go           module registration and handle(); renderChatHistory today
  types.go           DTOs and the Service interface
  mock.go            MockStore and the seeded fixture sessions
  chat.go            chat page and its local layout
  sessions.go        session list
  info.go            session details
  keymap.go          agent module bindings
```

That is the tree as it stands. The target packages still to build under
`pkg/tui/components/` are:

```text
pkg/tui/components/
  chat-history/      reusable viewport, selection, and row-mapping pieces
  selection/         text and block selection
  dialogs/           reusable picker and table dialogs
  alerts/            transient notifications
```

Agent-specific ADK conversion, cost rules, environment statistics, and tool
renderers remain under `modules/agent`. Generic widgets remain domain-free.
Keep this boundary based on actual reuse; do not build a general plugin
renderer registry for the mock.

## 1. UI model and ownership

### Module state

The agent module owns state independently of the active page. Use a map keyed
by session ID:

```go
type SessionState struct {
    ID       SessionID
    Snapshot SessionSnapshot
    Stream   StreamState
    Queue    QueueState
    Stats    SessionStats
    View     ChatHistoryState
}
```

`ChatHistoryState` retains message identity, scroll position, selection, tool
verbosity, and thought verbosity. Loading a different session or opening its
chat page does not reset another session's state.

The module receives its own messages whether chat, session information, the
session list, or a dialog is active. The runtime offers a small module updater
capability:

```go
type ModuleUpdater interface {
    Update(tea.Msg) tea.Cmd
}
```

The runtime invokes registered module updaters for application messages and
routes keyboard and pointer input through the focused dialog or active page.
Module updaters type-switch on their own message types. State changes happen
on the Bubble Tea update path; views read the resulting state.

### Chat page

The chat page is a local flex column:

```text
chat history   flexible height
activity     present when active
error        present when set
input        measured dynamic height
session info fixed measured height
```

The chat history owns its viewport and message components. The input owns its
textarea, cursor, and completion list. Session information is an ordinary chat
component, not runtime layout policy. Opening a dialog suspends input focus
and restores it on close.

Keep the initial virtual-cursor behavior. Keyboard ownership belongs to the
focused editor, including `ctrl+a` for select-all and `ctrl+c` for copying an
input selection. `esc` first clears selection or blurs the editor, then returns
to sessions. `ctrl+x` requests interruption.

## 2. Chat history components

Port `pkg/agent/cmd/tui/components/messages` incrementally into
`modules/agent/chat-history`. Its existing `Session > Message > Part` structure
is the starting point.

The first pass can retain ADK event types inside this agent-owned package.
That gets useful rendering and streaming behavior under test quickly without
making generic TUI components depend on ADK. Extract a neutral read model only
when another frontend or component actually needs it.

Each message has a stable event-derived identity and owns independently
rendered parts:

- user text;
- agent markdown;
- thinking;
- tool call and response;
- metadata and turn summaries.

A session update reconciles existing messages by identity. Unchanged messages
retain their rendered lines; changed partial events redraw; width, theme, or
verbosity changes redraw affected content. Calculate turn counters and usage
in the stream projection rather than rescanning history for every message.

Pre-wrap content to the chat history width. Viewport offsets, source row maps,
and selection coordinates must use the same rendered rows. Each interactive
part records its rectangle and handles local pointer events. Start with a
clickable icon and a marked word in fake data; then connect copy, link, and
tool-expansion actions.

Port `utils/selection.go` into `components/selection` with its clipboard
function injected. Keep clipboard tests hermetic. Add drag behavior after
basic click dispatch works; no global capture framework is needed.

## 3. Service boundary

Define the service around UI operations, with context on operations that can
block:

```go
type Service interface {
    ListSessions(context.Context) ([]SessionSummary, error)
    GetSession(context.Context, SessionID) (SessionSnapshot, error)
    CreateSession(context.Context, CreateOptions) (SessionSnapshot, error)
    DeleteSession(context.Context, SessionID) error
    PutState(context.Context, SessionID, string, any) error
    SubmitPrompt(context.Context, SessionID, string) error
    InterruptPrompt(context.Context, SessionID) error
    QueueState(context.Context, SessionID) (QueueState, error)
    Subscribe(context.Context, SessionID) (Subscription, error)

    Agents() []string
    Models() []ModelChoice
    Environs() []string
}
```

Adjust the concrete signatures to the real adapter rather than adding parallel
wrappers around existing runtime methods. A subscription exposes ordered
session updates and completion; it does not expose `*tea.Program`.

Start and stop subscriptions from module commands. A self-reissuing command
receives the next update:

```go
func waitForUpdate(sub Subscription) tea.Cmd {
    return func() tea.Msg {
        update, ok := <-sub.Updates()
        if !ok {
            return subscriptionClosedMsg{sid: sub.SessionID()}
        }
        return sessionUpdateMsg{sid: sub.SessionID(), update: update}
    }
}
```

The module handles the update and returns the next receive command. Associate
each subscription with a generation so late messages from a replaced or closed
subscription are ignored. Cancellation closes the subscription and releases
its resources. Coalesce only if scripted load or profiling shows the update
rate requires it.

## 4. Mock module

Build the mock before connecting `pkg/agent` services. It should be the default
composition for `veg tui` during this work and support the complete UI loop.

### Fixtures

Use deterministic fixtures with fixed IDs and timestamps covering:

- empty, draft, populated, and long sessions;
- markdown, Unicode, links, and multiline user prompts;
- streamed and complete thoughts and answers;
- pending, running, successful, failed, and interrupted tool calls;
- filesystem, execution, edit, and cache tool renderers;
- usage, model pricing, source, environment, and turn summaries;
- narrow and wide layouts.

### Scripted fake service

The fake service implements the same interface as the real adapter. A script
contains ordered steps such as:

```text
user "inspect the repository"
activity "loading context"
thought "checking files"
text "Found "
text "the relevant package."
tool-call fs_read id=call-1
tool-result fs_read id=call-1
usage prompt=120 output=18
complete
```

Tests advance scripts explicitly. An optional timer command can drive the same
steps for visual inspection. No wall clock, network, database, LLM, or agent
process is required.

Submitting a prompt appends the user event, starts the selected script, and
updates queue and activity state. Interruption stops subsequent script steps,
emits an interrupted event, clears transient activity and queue state, restores
input focus, and leaves the persisted chat history intact. Unknown commands,
service failures, and subscription closure have scripted cases too.

### Mock interactions

Wire these before the real service:

- draft chat creation from CLI-style args;
- `$chat`, `$agent`, `$model`, `$env`, `$dir`, `$preset`, and `$title`;
- completion in the input from the local command registry;
- selection dialogs using the same state-update commands;
- prompt send, streaming, completion, and interruption;
- chat history scrolling, follow-bottom, selection, and copy;
- clickable message icons, words, and tool expansion;
- session list and information pages;
- navigation away during streaming and back to the same session.

## 5. Tests

Keep test controls deterministic. Advance fake subscriptions and scripts by
sending messages through the normal update path; do not sleep for progress.

### Component tests

- flex arrangement at zero, narrow, and wide sizes;
- markdown and tool rendering at each verbosity;
- partial-event growth with stable event identity;
- thought and response text remaining separate;
- Unicode width and ANSI-safe selection;
- user prompt and interactive-part row mapping;
- click, wheel, focus, cursor, and clipboard behavior;
- light/dark theme changes without stale rendered content.

Use goldens for selected whole-page states and direct content assertions for
behavior. Golden coverage should include draft, populated, streaming,
interrupted, error, and dialog states at representative widths.

### Projection and command tests

- partial deltas merge by event ID;
- final persisted events replace matching partials;
- interrupted invocations remove their outstanding partials;
- usage, turns, elapsed work, and costs derive from the projected events;
- every chat command handles valid, empty, and invalid input;
- multiline command blocks preserve ordered state updates;
- stale subscription generations cannot modify current state.

### Module and headless tests

Drive `Runtime.Update` with fake service messages:

1. create a draft session with agent/model/environment/source overrides;
2. focus input, type, and submit;
3. advance activity, thought, text, tool, usage, and completion steps;
4. navigate away during streaming, advance more steps, and return;
5. resize during streaming and verify follow-bottom behavior;
6. open and close dialogs while a draft and stream are active;
7. submit another prompt and interrupt midway;
8. run concurrent session scripts and verify events stay with their session;
9. close subscriptions and verify late updates are ignored.

Run asynchronous adapter tests with the race detector.

Port relevant old chat regression cases into these package-level tests and
remove them with the old implementation.

## 6. Real adapter and behavior port

After the mock contracts pass, implement the service over the existing core
runtime, agent runtime, and session services. Replace only the service
implementation at composition.

Move the remaining domain behavior into ordinary module functions:

- stream projection merges persisted and partial events;
- usage/cost derivation consumes model metadata;
- environment and working-tree statistic commands store results by
  environment/version;
- chat commands become parsed actions and service commands;
- CLI startup maps existing flags and the optional CUE agent to create/load
  args;
- dialogs and alerts call module operations through typed messages.

Source resolution and other startup I/O remain outside page factories. New
session creation is asynchronous and reports success or failure in the TUI.
Prompt submission returns after durable enqueue; session updates arrive through
the subscription, not through `Program.Send`.

Session state persists through the real service. Environment and git calls run
in Tea commands, never in update or render methods. Preserve pending-result
guards when the environment changes and avoid recomputing settled statistics
on spinner ticks.

## 7. Execution sequence

| Stage | Deliverable | Exit condition |
| --- | --- | --- |
| 1 | Runtime module updater and key ownership contracts | Background messages and focused-editor keys have runtime tests |
| 2 | Chat page with deterministic fixtures and local flex composition | Draft, populated, narrow, and wide states render correctly |
| 3 | Port chat history messages and tool parts | Component tests and representative goldens pass |
| 4 | Add fake service, scripts, submission, and interruption | Full mock conversations run without external services |
| 5 | Add selection, clickable parts, dialogs, commands, and completion | Interaction and pointer tests pass |
| 6 | Add module streaming, multi-session retention, and navigation tests | Background progression and race tests pass |
| 7 | Implement the real service adapter and domain statistics | Existing database/session tests plus adapter tests pass |
| 8 | Switch `veg chat`/`veg agent chat` to the new composition | Real create/load/send/stream/interrupt works end to end |
| 9 | Complete the real chat migration | Real interactions and regression coverage pass; all composition uses `pkg/tui` |

Stages 2–6 are the design validation. Changes to flex, component identity,
module updates, pointer delivery, or command registries discovered there belong
in the shared TUI implementation before the real adapter proceeds.

## Completion criteria

- The mock can demonstrate all chat states without running an agent.
- Streaming and interruption are reproducible through scripted tests.
- Chat continues updating while not on screen and retains independent state for
  multiple sessions.
- Rendering and pointer behavior work for nested message components.
- Real composition changes only service wiring and CLI entry setup.
- `veg chat` supports its existing startup overrides and core interactions.
- Relevant old regression tests have equivalents in `pkg/tui`.
- All chat composition uses `pkg/tui` and the new service contracts.
