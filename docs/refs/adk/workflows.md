# Workflows (graph engine)

Source: `workflow/`. Import `google.golang.org/adk/v2/workflow`. Paths are
relative to the ADK repo root.

The workflow package is a typed, resumable node/graph runtime. It is what the
runner uses under the hood for LLM agents and what you use directly for
multi-node orchestration: branching routes, fan-out/join, dynamic subtrees,
retry/timeouts, and human-in-the-loop pauses. This doc covers nodes, edges and
routes, the node kinds and `NodeConfig`, the scheduler, dynamic subtree calls
(`RunNode`), fan-out/join, and human-in-the-loop pause/resume.

## Node, Edge, Route

```go
type Node interface {
    Name() string
    Description() string
    Config() NodeConfig
    InputSchema() *jsonschema.Resolved
    OutputSchema() *jsonschema.Resolved
    ValidateInput(input any) (any, error)
    ValidateOutput(output any) (any, error)
    Run(ctx agent.Context, input any) iter.Seq2[*session.Event, error]
}

type Edge struct { From, To Node; Route Route }

type Route interface { Matches(event *session.Event) bool }
```

Routes: `StringRoute`, `IntRoute`, `BoolRoute`, `MultiRoute[T]`,
`workflow.Default` (matches when no concrete route matches; `Matches` returns
false, treated specially by the scheduler). Routing matches against
`event.Routes []string`.

Sentinel `workflow.Start` is the entry node. A workflow is created with
```go
func New(name string, edges []Edge, opts ...Option) (*Workflow, error)
```
`Option`s: `WithRootWrapper()`, `WithMaxConcurrency(n)` (0 = unlimited),
`WithStateSchema(*jsonschema.Resolved)` (enables static state-schema validation).

Custom nodes embed `BaseNode` (`NewBaseNode(name, desc, cfg)` or
`NewBaseNodeWithSchemas(...)`) and supply `Run`.

## Node kinds

- **AgentNode** — `NewAgentNode(a, cfg)`, `NewAgentNodeTyped[In,Out](a, cfg)`,
  `NewAgentNodeWithSchemas(a, inSchema, outSchema, cfg)`. Runs an `agent.Agent`
  as a node; derives output from the final event (text or `Output`).
- **FunctionNode** — `NewFunctionNode[In,Out](name, fn, cfg)`,
  `NewFunctionNodeWithSchema(...)`, `NewEmittingFunctionNode[In,Out]`
  (`func(ctx, in, emit) (out, error)`), `NewFunctionNodeFromState[Params,Out]`.
- **DynamicNode** — `NewDynamicNode[In,Out](name, fn, cfg)` where
  `DynamicFn[In,Out] = func(ctx agent.Context, in In, emit func(*session.Event) error) (Out, error)`.
  A dynamic node can run arbitrary child nodes via `RunNode`, recurse under
  its own path, and resolve nested structures at runtime.
- **ToolNode** — `NewToolNode(t, cfg)` (`NewNamedToolNode`, `NewToolNodeTyped`,
  `NewToolNodeWithSchemas`).
- **JoinNode** — `NewJoinNode(name)`, `NewJoinNodeWithSchema(name, schema)` —
  fan-in barrier; resolves the common branch prefix of its predecessors.
- **WorkflowNode** — `NewWorkflowNode(name, edges)` — a nested workflow as a
  node.

Every constructor takes a `NodeConfig` (except Join/WorkflowNode variants that
take the resolver). `NodeConfig`:
- `ParallelWorker bool` — run concurrently per list item, aggregate outputs.
- `RerunOnResume *bool` — resumption behavior (tri-state; nil = engine default,
  currently handoff). true = re-entry (re-run the node with the response via
  `ctx.ResumedInput`); false = handoff (route response to successor).
- `WaitForOutput *bool` — park the parent unless the child sets `Event.Output`.
- `RetryConfig *RetryConfig` — nil = no retries. Build with
  `workflow.DefaultRetryConfig()` (flat struct of plain values, no external
  backoff dependency; `MaxAttempts` 0/1 = no retries, default 5).
- `Timeout time.Duration` — per-activation timeout (0 = parent deadline only).
- `EmitsOwnSpan bool` — node starts its own telemetry span.

## Running

```go
func (w *Workflow) Run(ctx agent.InvocationContext) iter.Seq2[*session.Event, error]
func (w *Workflow) RunNode(ctx agent.Context, input any) iter.Seq2[*session.Event, error]
```

The scheduler (`scheduler.go`) manages node status transitions:
`NodeInactive` → `NodePending` → `NodeRunning` → `NodeCompleted` /
`NodeWaiting` / `NodeFailed` / `NodeCancelled`. It
- triggers nodes when inputs arrive (the trigger buffer),
- enforces `WithMaxConcurrency`,
- handles retries per `RetryConfig`,
- cancels siblings on failure/context cancellation, distinguishing
  failed vs cancelled by whether the run reports an error,
- stamps branches (see `branch.go`: sub-branches on fan-out, common prefix for
  joins) so parallel sub-agents do not see each other's history,
- validates input/output via `ValidateInput`/`ValidateOutput` on every
  activation / emitted output.

`NodeStatus` and `NodeState` / `RunState` (`state.go`) are the persisted
lifecycle model; `RunState` is reconstructed each turn from session event
history (`ReconstructRunState` in `persistence.go`).

## Routes and output

- Node output comes from `Event.Output`, or (when `NodeInfo.MessageAsOutput`)
  the event's model text. `NodeInfo.OutputFor` lets one event stand in for a
  delegation chain (`WithUseAsOutput`).
- `Event.Routes` drives routing; the scheduler forwards the output event to
  successors whose `Route.Matches` returns true (or `Default` when none do).
- Graph constraints validated at construction: unique names, a START, no
  incoming edges to START, no duplicate edges, cycle handling, fan-in requires a
  JoinNode unless parallel, sub-workflow name uniqueness, static schema checks,
  task-mode wiring.

## RunNode (dynamic subtree calls)

Inside a `DynamicNode` you call children with:
```go
func RunNode[OUT any](ctx agent.Context, child Node, input any, opts ...RunNodeOption) (OUT, error)
```
Options:
- `WithRunID(id string)` — stable custom run ID (must be non-empty, contain a
  non-digit, no `/` or `@`); deduplicates within one activation. Mirrors
  adk-python's `run_id`.
- `WithUseSubBranch()` — per-child sub-branch `<parent>.<child>@<runID>` so
  concurrent children do not see each other's history.
- `WithUseAsOutput()` — promote child output to the parent's terminal Output
  (at most one per activation; a second fails `ErrOutputAlreadyDelegated`).
- `WithOverrideBranch(branch)` — verbatim branch override (combinable with
  `WithUseSubBranch`).
- `WithIsolationScope(scope)` / `WithIsolationScopeFromNodePath()` — scope the
  child's LLM history to matching events (task-mode LLM agent uses this).
- `WithRaiseOnWait()` — treat an unresolved long-running tool call as an
  interruption rather than a completion.

## Human-in-the-loop pause/resume

- A node asks for input by emitting an event with `RequestedInput`
  (`workflow.NewRequestInputEvent(ctx, session.RequestInput{...})`) and using
  `workflow.ResumeOrRequestInput(ctx, emit, req)` to either deliver a resumed
  input or raise the interrupt.
- Persisted in session state; the resume turn rebuilds `RunState` from event
  history and calls
  ```go
  func (w *Workflow) Resume(ctx agent.Context, state *RunState, responses map[string]any) iter.Seq2[*session.Event, error]
  ```
  `responses` maps `InterruptID` → payload.
- Behavior: responses are validated against each interrupt's declared
  `ResponseSchema` (mismatch → `ErrInvalidResumeResponse`, node stays waiting);
  re-entry nodes re-run with the response via `ctx.ResumedInput`, handoff nodes
  route it to successors without re-running; an unanswered non-empty map yields
  `ErrNothingToResume` (distinguishes a stale/duplicate submit); empty/nil is a
  no-op.
- A duplicate `Resume` after a handoff completion yields `ErrNothingToResume`
  (callers that must treat double-submit as success tolerate that).

## Fan-out / join

- `ParallelWorker` on a node runs it per list item and aggregates outputs.
- `JoinNode` is the fan-in barrier: waits for all predecessors, derives its
  branch as the common prefix of theirs.
- `parallel_worker.go`, `scheduler.go`, `join_node.go` implement the concurrency
  and cancellation.

## Provenance and recovery

`failure_inventory.go` tracks which subtrees failed on retry so completed
siblings are not repeated; `node_span.go`/`telemetry` emit `invoke_node` spans
(unless a node sets `EmitsOwnSpan`). `validation.go` enforces graph rules at
construction.
