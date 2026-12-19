# Runner

Source: `runner/`. Import `google.golang.org/adk/v2/runner`. Paths are
relative to the ADK repo root.

The runner is the execution engine that drives a run loop for a root agent
within a session. This doc covers `runner.Config`, `Run`/`RunLive`, the run
options and agent modes, how events are appended, and what the runner wires up
for compaction and context caching. It owns session load/create, user-message
append, the agent/node invocation, event persistence, plugins, compaction and
context caching.

## Construction

```go
func New(cfg Config) (*Runner, error)
func NewInMemory(appName string, a agent.Agent) (*Runner, error)
```

`runner.Config`:
- `AppName`, `Agent` (root, required), `SessionService` (required).
- `ArtifactService`, `MemoryService` — optional.
- `PluginConfig PluginConfig{Plugins []*plugin.Plugin, CloseTimeout time.Duration}`.
- `AutoCreateSession bool` — when true, `Run`/`RunLive` create the session if
  the ID is empty or `Get` reports `session.ErrNotFound`; any other `Get` error
  is returned as-is (never replaces an existing session).
- `Compaction *compaction.Config` — nil disables. If no `Summarizer` is named,
  the runner installs `compaction.LLMSummarizer` over the root agent's model
  (which therefore must be an LLM agent).
- `ContextCache *model.ContextCacheConfig` — nil disables. Does not apply to
  `RunLive`. At invocation end the runner deletes the caches its calls created
  or stopped using, except those the latest stored record still names.

`NewInMemory(appName, a)` builds a runner with in-memory session/artifact/memory
services and `AutoCreateSession: true` (mirrors adk-python's `InMemoryRunner`; for
tests/dev only).

## Run

```go
func (r *Runner) Run(ctx context.Context, userID, sessionID string,
    msg *genai.Content, cfg agent.RunConfig, opts ...RunOption) iter.Seq2[*session.Event, error]
```

Behavior:
1. Wraps the run in a telemetry span (`telemetry.InstrumentInvocation`).
2. Normalizes the inbound message to a user turn (`Role = user`) so the
   invocation context, agent lookup, and stored event all agree.
3. Loads or creates the session (`getOrCreateSession`).
4. Finds the agent to run (`findAgentToRun` — follows transfer targets across
   the tree; checks transferability, isolation scope).
5. Runs the agent (an `llmagent` root runs through the node runtime; a
   non-LLM agent runs the wrapper graph).
6. Appends every emitted event to the session (plugins observed), applies
   state/artifact deltas.
7. Runs compaction after the invocation if enabled; post-run cache settling.

If an invocation ends in an error it is **not** summarized (a failed turn must
not become a permanent summary).

`RunOption`s:
- `runner.WithStateDelta(delta map[string]any)` — seed state for this run.
- `runner.WithYieldUserMessage()` — yield the user-message event before any
  agent/node events (currently honored by the node path).

`agent.RunConfig` (passed to `Run`):
- `StreamingMode` — `agent.StreamingModeNone` / `StreamingModeSSE`.
- `SaveInputBlobsAsArtifacts bool` — save blob parts of user input as artifacts.
- `MaxLLMCalls int` — bound on model calls per invocation across all agents
  (0 → default 500 or `ADK_MAX_LLM_CALLS`; negative → unlimited; nested
  agenttool runs get their own budget). Exceeding yields an error wrapping
  `agent.ErrLLMCallsLimitExceeded`. Compaction summarizer calls are not counted.

## RunLive

```go
func (r *Runner) RunLive(ctx context.Context, userID, sessionID string,
    cfg agent.LiveRunConfig, opts ...RunOption) (agent.LiveSession, iter.Seq2[*session.Event, error], error)
```

Bidirectional streaming for agents that implement live support (`llmagent` with
`RunLive`). Not compatible with `ContextCache` or `OutputArtifact`.

## Root agent modes

- An `llmagent` root **must** be in chat mode; the runner errors otherwise
  (`root agent %s must be a chat LlmAgent, but has mode %s`).
- A standalone non-LLM agent is wrapped in a synthetic single-node workflow
  (`workflow.WithRootWrapper`) so all execution rides the graph engine.

## Event appending & summary

- Events are appended through the session service (`AppendEvent`), which strips
  `temp:` state keys.
- The runner applies caller `EventActions` (state/artifact deltas, tool
  confirmations, auth requests) when persisting.
- `asUserContent` forces the inbound message's role; `stampTimestamp` stamps
  events through the `platform` time provider.

## Compaction wiring (what the runner does)

- Sliding-window compaction runs **after** an invocation completes
  (`compactAfterInvocation`); its summary goes through the normal append path
  (plugins see it).
- Tail-retention compaction runs **inside** an invocation before a model call
  and appends directly (plugins do not see it).
- `compaction.ErrCompaction` marks a compaction failure that the caller may
  log instead of failing the turn.
