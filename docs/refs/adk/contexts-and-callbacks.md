# Contexts and Callbacks

Source: `agent/context.go`, `agent/common_context.go`,
`agent/callback_context_wrapper.go`, `agent/agent.go`, `agent/context_mock.go`.
Paths are relative to the ADK repo root.

Every agent, model and tool callback in ADK v2 receives the same
`agent.Context`. This doc lays out the three context interfaces and how they
nest, how an invocation breaks down into agent calls and steps, how identity is
recovered from a plain `context.Context`, and which callback results
short-circuit the call they wrap. Mutation is not done in place — it is written
into `EventActions`, which the runner applies when the event is appended.

## The hierarchy

ADK v2 unified the old `CallbackContext` and `ToolContext` into one `Context`
type. There are three interfaces, layered:

```go
type ReadonlyContext interface {
    context.Context
    UserContent() *genai.Content
    InvocationID() string
    AgentName() string
    ReadonlyState() session.ReadonlyState
    UserID() string
    AppName() string
    SessionID() string
    Branch() string
}

type InvocationContext interface {
    context.Context
    Agent() Agent
    Artifacts() Artifacts
    Memory() Memory
    Session() session.Session
    InvocationID() string
    Branch() string
    IsolationScope() string
    UserContent() *genai.Content
    RunConfig() *RunConfig
    EndInvocation()
    Ended() bool
    ResumedInput(interruptID string) (any, bool)
    WithContext(ctx context.Context) InvocationContext
    WithICDelta(d *InvocationContextDelta) InvocationContext
}

// Context = ReadonlyContext + InvocationContext + callback/tool surface
type Context interface {
    ReadonlyContext
    InvocationContext

    // callback side
    State() session.State

    // tool side
    FunctionCallID() string
    Actions() *session.EventActions
    SearchMemory(ctx context.Context, query string) (*memory.SearchResponse, error)
    ToolConfirmation() *toolconfirmation.ToolConfirmation
    RequestConfirmation(hint string, payload any) error
}
```

Note: `tool.Context` and `agent.CallbackContext` no longer exist — all callback
and tool signatures take `agent.Context`. Instructions/`InstructionProvider`
take `agent.ReadonlyContext`, and `tool.Toolset.Tools` takes it too, so toolsets
can inspect but not mutate.

## Invocation → agent call → step

```text
┌─────────────────────── invocation ──────────────────────────┐
┌──────────── llm_agent_call_1 ────────────┐ ┌─ agent_call_2 ─┐
┌──── step_1 ────────┐ ┌───── step_2 ──────┐
[call_llm] [call_tool] [call_llm] [transfer]
```

- An **invocation** starts with a user message, is handled by `runner.Run`, and
  ends with a final response. It may involve multiple agent calls.
- An **agent call** is `agent.Run`; it ends when `agent.Run` ends.
- A **step** is one LLM call plus any tool calls it requests; the summary model
  call after a tool result counts as its own step.

## Identity

`agent.Identity{UserID, AppName, SessionID}` is recovered from any plain
`context.Context` via `IdentityFromContext(ctx) (Identity, bool)`. It is read
live off the session each time (not cached) so code beneath a tool call — e.g.
our own HTTP transport — can find out who is acting without threading a typed
context. It is **not an authentication boundary**: `ok` only means the context
derives from an ADK invocation. `identityOf` reads one `Session` value and calls
the three accessors on it, so the triple is consistent.

## Constructing contexts (for tests and custom runners)

- `agent.NewContext(parent InvocationContext) Context`
- `agent.NewCallbackContext(ic, actions)` / `NewCallbackContextWithArtifactTracking`
- `agent.NewToolContext(ic, functionCallID, actions, confirmation)`
- `agent.Promote(parent InvocationContext) Context` — re-wrap a context so it
  answers identity for itself.
- `agent.PromoteWithDelta(ic, *CommonContextDelta)` and `WithDelta` /
  `WithICDelta` — cheap decorators.
- `Identity.FromContext` behavior is table-tested; see `identity_matrix_test.go`.

## Mocking contexts

`agent.StrictContextMock` implements the whole `Context` surface; embed it and
override only the methods your test uses. Unoverridden methods **panic**
("not implemented") instead of returning zero values, so unexpected calls fail
loudly. The embedded `Ctx context.Context` supplies `Deadline/Done/Err/Value`.

```go
type fakeCtx struct{ agent.StrictContextMock }
cc := &fakeCtx{agent.StrictContextMock{Ctx: context.Background()}}
var _ agent.Context = (*fakeCtx)(nil)
```

There is also a mock file (`agent/context_mock.go`) and
`agent/common_context_mock.go` for thin stubs used in tests.

## Callback short-circuit semantics (exact)

| Callback | Signature | Stops chain on | Skips the call? |
|---|---|---|---|
| `BeforeAgentCallback` | `func(Context) (*genai.Content, error)` | non-nil content; error | content: yes (agent+after agent skipped). error: surfaced, agent can still run |
| `AfterAgentCallback` | `func(Context) (*genai.Content, error)` | non-nil content or error | skips remaining after-agent callbacks; skipped entirely if invocation ended or caller stopped iterating |
| `BeforeModelCallback` | `func(Context, *model.LLMRequest) (*model.LLMResponse, error)` | non-nil response **or** error | yes — returned response/error used instead of the model call |
| `AfterModelCallback` | `func(Context, *model.LLMResponse, error) (*model.LLMResponse, error)` | non-nil response or error | replaces the response |
| `OnModelErrorCallback` | `func(Context, *model.LLMRequest, error) (*model.LLMResponse, error)` | non-nil response | recovery path for a failed model call |
| `BeforeToolCallback` | `func(Context, tool.Tool, args map[string]any) (map[string]any, error)` | non-nil result or error | yes |
| `AfterToolCallback` | `func(Context, tool.Tool, args, result map[string]any, err error) (map[string]any, error)` | non-nil result or error | replaces the tool result |
| `OnToolErrorCallback` | `func(Context, tool.Tool, args map[string]any, err error) (map[string]any, error)` | non-nil result | recovery for a failed tool |

Key asymmetry: **`BeforeAgent` does not stop the agent on a non-nil error** —
the error is yielded but the run continues if the caller keeps iterating.
Model/tool `Before*` callbacks *do* short-circuit on error.

## What a callback/tool can write

All mutation goes into `EventActions` (obtained via `ctx.Actions()`), applied by
the runner when the event is appended:

- `StateDelta map[string]any` — state changes (prefix keys `app:`/`user:`/`temp:`; bare = session).
- `ArtifactDelta map[string]int64` — artifact version updates.
- `RequestedToolConfirmations`, `RequestedAuthConfigs` — HITL / auth requests.
- `SkipSummarization bool` — do not call the model to summarize a tool result.
- `TransferToAgent string`, `Escalate bool` — delegation / loop exit.
- `Compaction *EventCompaction` — framework-owned; writes from a tool/callback
  are cleared when caller actions are copied onto an event.

## Helper wrappers

`callback_context_wrapper.go` / `tool_context_wrapper.go` wrap a context to
narrow its surface (e.g. hand a callback only what it needs). They log when a
caller reaches for a method the wrapper does not support (see
`callback_context_wrapper_test.go`) — useful to spot misuse.
