# Session, State, Events, and Compaction

Source: `session/`. Import `google.golang.org/adk/v2/session`. Paths are
relative to the ADK repo root.

A session is an append-only event list plus scoped key-value state, served by a
pluggable `session.Service`. This doc covers the `Session`/`State`/`Events`
interfaces, the `Event` and `EventActions` shapes, the service contract and its
backends, context compaction, and the pause/resume (`RequestInput`) mechanism.

## Session / State / Events

```go
type Session interface {
    ID() string
    AppName() string
    UserID() string
    State() State
    Events() Events
    LastUpdateTime() time.Time
}

type State interface {
    Get(string) (any, error)     // ErrStateKeyNotExist when missing
    Set(string, any) error
    All() iter.Seq2[string, any]
}
type ReadonlyState interface { Get(string) (any, error); All() iter.Seq2[string, any] }

type Events interface {
    All() iter.Seq[*Event]
    Len() int
    At(i int) *Event
}
```

**State key prefixes**: `app:` (app-wide), `user:` (per user), `temp:` (per
invocation; stripped by `AppendEvent`), bare = session. Services merge these
scopes when loading a session.

## Event

`Event` embeds `model.LLMResponse` and adds: `ID`, `Timestamp` (both set via
`platform` — `session.NewEvent(ctx, invocationID)`), `InvocationID`, `Branch`,
`IsolationScope`, `Author`, `Actions EventActions`, `LongRunningToolIDs`,
`Routes []string` (workflow routing), `RequestedInput *RequestInput` (HITL
pause), `Output any` (workflow node output), `NodeInfo *NodeInfo`.

`Event.IsFinalResponse()` decides whether an event ends a turn: false for
compaction events; true for `SkipSummarization` or long-running tool events; a
complete error event ends the turn unless it carries function calls; otherwise
it is final when it has no function calls, no function responses, is not
partial, and has no trailing code-execution result.

`EventActions` (written by tools/callbacks, applied by the runner):
- `StateDelta map[string]any`, `ArtifactDelta map[string]int64`
- `RequestedToolConfirmations`, `RequestedAuthConfigs`
- `SkipSummarization`, `TransferToAgent`, `Escalate`
- `Compaction *EventCompaction` (framework-owned)

`EventActions.MarshalJSON` encodes allocated-but-empty maps as `{}` and nil as
absent (not `null`) — needed for round-trip compatibility with adk-python.

`NodeInfo{Path, MessageAsOutput, OutputFor}` carries workflow-node metadata;
`RequestInput{InterruptID, Message, ResponseSchema, Payload}` is a HITL prompt
persisted in state across pause/resume. Default `InterruptID` is a fresh UUID.

## session.Service

```go
type Service interface {
    Create(context.Context, *CreateRequest) (*CreateResponse, error)
    Get(context.Context, *GetRequest) (*GetResponse, error)
    List(context.Context, *ListRequest) (*ListResponse, error)
    Delete(context.Context, *DeleteRequest) error
    AppendEvent(context.Context, Session, *Event) error

    // extras in this checkout — see local-extensions.md
    Clone(context.Context, Session) (Session, error)
    Splice(ctx context.Context, sess Session, start, count int, fill Events) (Session, error)
}
```

- `GetRequest`: `NumRecentEvents` (0 = all), `After time.Time`, `ExcludeEvents`
  (return state only, ignore the other filters).
- `List`: ordered by last-update ascending (last = most recent), ties by user
  then session ID.
- `ErrNotFound` sentinel: a missing **or** other-user session reports it via
  `Get`/`AppendEvent`; `Delete` is a no-op on one and `List` just omits it.
  Validation/backend errors stay ordinary errors so `errors.Is` never
  confuses them.
- `AppendEvent` obligations (enforced by the conformance suite): an event with
  no ID gets one (in place where the impl assigns it); `EventActions.Compaction`
  must survive the round trip; `temp:` state keys are removed.

Backends: `session.InMemoryService()` (beside the interface),
`session/database` (relational, gorm), `session/vertexai` (Vertex AI Session
Service). `session/sessiontestsuite` holds the reusable conformance suite
(`ServiceSuite`) every backend runs.

## Context compaction (`session/compaction`)

`Config` (validated; at least one strategy must be enabled):
- **Sliding window**: `CompactionInterval` (number of new user invocations
  before a compaction; also bounds the window), `OverlapSize` (pull back
  already-compacted invocations for continuity; costs duplicated text).
- **Tail retention**: `TokenThreshold` (prompt tokens at which it fires before
  a model call), `EventRetentionSize` (recent events kept raw; required with
  the threshold).
- `Summarizer` — nil means the runner installs an `LLMSummarizer` over the root
  agent's model.

Both strategies can be on but compose poorly: a short interval with a large
retention size leaves tail retention permanently idle.

`Summarizer` interface: `SummarizeEvents(ctx, events) (SummarizeResult, error)`.
`LLMSummarizerConfig`: `Model` (required), `PromptTemplate` (must contain
`ConversationHistoryPlaceholder`), `MaxToolContentChars` (default 2000,
negative disables), `MaxTranscriptChars` (default 200000, negative disables;
exceeding errors instead of silently dropping), `Timeout`, `GenerateContentConfig`
(only SafetySettings, Temperature, TopP, TopK, Seed, HTTPOptions, Labels are
carried).

`ErrCompaction`: compaction is bookkeeping — the turn's events are committed
first, so a caller may `errors.Is(err, compaction.ErrCompaction)` and log
instead of failing the turn. Sliding-window summaries pass through the plugin
pipeline; tail-retention summaries append directly (plugins do not see them).
Compaction includes thoughts and tool traffic (with truncation); it does not
run for a failed invocation, and `MaxLLMCalls` does not count summarizer calls.

## Pause / resume (HITL in workflows)

A workflow node asks for human input by emitting an event with
`RequestedInput` (see `workflow.NewRequestInputEvent` and
`workflow.ResumeOrRequestInput` in [workflows.md](workflows.md)). The matching
response is routed back by `InterruptID` via `agent.Context.ResumedInput`.

## Events serialization

`Event.UnmarshalJSON` reverses the wire format; `EventRef` and
`EventCompaction` (with `clone`) have their own shapes. Sessions store events in
arrival order; `EventRef` references events by ID for large payloads.
