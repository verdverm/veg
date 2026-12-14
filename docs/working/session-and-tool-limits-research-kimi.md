# Session and tool limits: research

## Scope and source state

Research at `9432db4` (`(human): sketch idea and first prompt`). Relevant commits:

- `f29b483` (`feat(agent): limit tool calls and output entering the context (#30)`): introduced the existing byte/count-based tool limits.
- `cfb64d0` (`feat(agent): tool call permissions (#45)`): introduced per-agent compiled permission policies.
- `9432db4`: added the proposed session/turn/event/tool hierarchy to `schemas/agentic/agent.cue`.

The new `schemas/agentic/agent.cue` definitions are explicitly labeled `// pseudo CUE/idea`. There is no matching Go configuration type, loader, runtime state, or enforcement for this hierarchy. Existing limits remain the flat `config.ToolLimits` implementation.

Related reports:

- `docs/working/tool-call-permissions-report.md`: effective permissions architecture and behavior.
- `docs/working/tool-call-permissions-review.md`: permissions implementation findings.
- `docs/agent/tool_permissions.md`: user-facing permissions reference.

## Existing and proposed models

### Proposed schema: `schemas/agentic/agent.cue`

`Agent` now contains both optional systems:

```cue
Agent: {
    // Replaces project defaults, including with an empty map.
    permissions?: #Permissions

    // Replaces project defaults, including with an empty map.
    limits?: #Limits
}

#SessionLimits: {
    maxTurns?: int // session user/assistant pairs
}

#TurnLimits: {
    maxSteps?: int // message, thinking, or tool call/response pair
}

#UnitLimits: {
    // 0 means no limit
    maxOutputTokens?: int
    maxBatchSize?: int
    maxToolCalls?: int // call/response pairs count as one
}

#Limits: {
    session: {
        limits: #SessionLimits & #TurnLimits & #UnitLimits
        turn:   #TurnLimits & #UnitLimits
        event:  #UnitLimits
    }
    tools: {
        limits: #UnitLimits
        [string]~(tool,_): {
            limits: #UnitLimits
        }
    }
}
```

Observed semantics/questions inherent in the sketch:

| Level | Proposed fields | Notes |
| --- | --- | --- |
| Whole session | `maxTurns`, `maxSteps`, output tokens, batch size, tool calls | Session limits combine session-, turn-, and unit-shaped fields. |
| One turn | `maxSteps`, output tokens, batch size, tool calls | Current per-invocation counters are the closest existing mechanism. |
| One event | output tokens, batch size, tool calls | Event is described as message, thinking, or tool call. |
| All tools / fallback | `tools.limits` | Flat unit limits. |
| Selected tool | `tools.<selector>.limits` | Comment says "by matching patterns like permissions"; no limit-pattern type or matching semantics are defined. |

The proposed comment says `0 means no limit`. Existing Go configuration uses zero as "unset; inherit/default" and negative as "disable". These are incompatible conventions.

The proposed `Agent.limits` comment says replacement. Existing `Agent.Limits` is merged field-by-field over project limits. No pointer distinguishes absent from explicitly empty limits.

### Existing configuration: `pkg/agent/config/types.go`

```go
type Config struct {
    Limits      ToolLimits  `json:"limits"`
    Permissions Permissions `json:"permissions,omitempty"`
    Agents      map[string]Agent `json:"agents"`
}

type Agent struct {
    Limits      ToolLimits   `json:"limits"`
    Permissions *Permissions `json:"permissions,omitempty"`
}

type ToolLimits struct {
    MaxToolCalls       int            `json:"maxToolCalls"`
    MaxBatchRequests   int            `json:"maxBatchRequests"`
    MaxOutputBytes     int            `json:"maxOutputBytes"`
    MaxTurnOutputBytes int            `json:"maxTurnOutputBytes"`
    MaxReadsPerTurn    int            `json:"maxReadsPerTurn"`
    OutputLimits       map[string]int `json:"outputLimits"`
    Guidance           string         `json:"guidance"`
}
```

Built-in defaults from `DefaultToolLimits()`:

| Limit | Built-in | `.veg/limits.cue` | Effective unit/scope |
| --- | ---: | ---: | --- |
| `maxToolCalls` | 10 | 10 | Function calls in one model response; excess dropped. |
| `maxBatchRequests` | 10 | 10 | Entries in `requests` for one tool call. |
| `maxOutputBytes` | 42,000 | 100,000 | Output of one batch item unless overridden. |
| `maxTurnOutputBytes` | 250,000 | 500,000 | JSON-serialized whole tool results per ADK invocation. |
| `maxReadsPerTurn` | 10 | -1 | Whole-file reads per invocation; disabled by project config. |
| `outputLimits.fs_read` | 120,000 | 20,000 | Bytes of one read. |
| `outputLimits.exec` | 120,000 | 20,000 | Combined stdout + stderr of one exec item. |

`.veg/limits.cue` also contains comments requesting conversion from bytes to tokens and nesting output-token limits. Its `limits` value has `@agentic(limits)` so feature discovery loads it independently of whole-package decoding.

Merge behavior in `MergeToolLimits(base, override)`:

- Nonzero integer overrides replace base values.
- Zero retains the base value.
- Negative values survive merging and disable enforcement.
- `outputLimits` maps merge per key; nonzero values replace matching keys.
- Nonempty `guidance` replaces base guidance.

### Loading paths

Primary node-based path: `pkg/agent/runtime/runtime.go` (`BackfillAgentic`):

```go
case "agent":
    var m agentconfig.Agent
    a.Value.Decode(&m)
    cfg.Agents[name] = m

case "permissions":
    var p agentconfig.Permissions
    a.Value.Decode(&p)
    cfg.Permissions = p

case "limits":
    var l agentconfig.ToolLimits
    a.Value.Decode(&l)
    cfg.Limits = agentconfig.MergeToolLimits(cfg.Limits, l)
```

`BackfillAgentic` starts with `agentconfig.NewConfig()`, whose `Limits` is zero-valued; `limits.Configure` later layers the result over `DefaultToolLimits()`.

Legacy whole-package path: `pkg/agent/agents/cue.go` (`OldAgenticCUE`) loads `.veg` and decodes the complete value into `config.Config`.

Feature metadata and discovery originate at `pkg/agent/veg-node.go` and shared `pkg/runtime/`. Agent schemas use `#veg: agentic: {root: true, kind: "agent"}`; project limits use `@agentic(limits)`.

## Permissions system relevant to limits

### Construction: `pkg/agent/agents/cue.go`

Every `BuildAgent` / `BuildAgentWithSystemPrompt` call constructs a fresh ADK `llmagent`:

```go
policy, err := permissions.Compile(cfg.Permissions, agt.Permissions)
limits.Configure(config.MergeToolLimits(cfg.Limits, agt.Limits))

c := llmagent.Config{
    Model: mdl,
    GenerateContentConfig: &genai.GenerateContentConfig{
        ThinkingConfig: &genai.ThinkingConfig{IncludeThoughts: true},
    },
}
addCallbacks(..., policy, &c)
```

Permission policy is immutable and captured by the constructed agent. Limits are process-global mutable package state in `pkg/agent/tools/limits/limits.go`.

`permissions.Compile(project, agent)` in `pkg/agent/tools/permissions/permissions.go`:

- Uses project rules if the agent pointer is nil.
- Replaces the whole project ruleset if non-nil; `{}` is unrestricted.
- Validates selectors, effects, regular expressions, and globs once.
- Captures compiled selectors, exec features, and filesystem enforcement in `Policy`.

Supported permission selectors are exact built-in tool names, `fs_*`, `fs_ro`, `fs_rw`, and `*`. Current permission coverage is `fs_read`, `fs_list`, `fs_glob`, `fs_grep`, `fs_write`, `fs_edit`, `fs_del`, and `exec`; MCP and agent-as-tool authorization are not included.

### Shared callback ordering: `pkg/agent/agents/cue.go` (`addCallbacks`)

```text
user prompt
  -> runner invocation
    -> before-model: inject project context
    -> model response
    -> after-model: limits.LimitToolCalls
    -> for each surviving tool call
       -> before-tool: policy.GuardToolCall
       -> before-tool: limits.GuardBatchArgs
       -> actual built-in/MCP/agent tool
       -> after-tool: policy.MergeFilteredResults
       -> after-tool: limits.GuardToolResult
       -> function response enters session/model history
```

ADK callback contracts are in `.extern/adk/agent/llmagent/llmagent.go`:

- Non-nil before-model response/error skips the model request.
- Non-nil before-tool result/error skips the tool.
- After-model replacement retains `Partial`, `TurnComplete`, and `UsageMetadata` from the original unless replacement semantics supply them.
- After-tool can replace the model-visible result map.

Permissions return a synthetic error result rather than executing denied work. Limits use the same result-map mechanism for withheld batches/results.

## Existing enforcement details

### Tool-call count

`pkg/agent/tools/limits/limits.go` (`LimitToolCalls`):

```go
if resp == nil || resp.Partial || l.MaxToolCalls <= 0 {
    return nil
}
// Count FunctionCall parts in resp.Content.Parts.
// Keep text/thought parts and the first max calls.
// Drop later FunctionCall parts.
// Append a text part containing limit guidance.
```

Consequences:

- Dropped calls neither execute nor enter normal session history.
- Count is per model response, not cumulative across a turn/session/tool.
- Streaming partial responses bypass this check.
- The function returns a shallow response/content copy; the original response is not modified.

ADK already has a separate invocation-wide model-call budget in `.extern/adk/agent/run_config.go`:

```go
agent.RunConfig{
    MaxLLMCalls: int,
}
```

Defaults/behavior:

- Zero resolves to 500 or `ADK_MAX_LLM_CALLS`.
- Negative disables the budget.
- Exceeding it yields an error wrapping `agent.ErrLLMCallsLimitExceeded`.
- It counts model calls across agents in an invocation; nested agent-tool runs get their own same-sized budget.
- Implementation: `.extern/adk/internal/agent/runconfig/limits.go`, `.extern/adk/runner/runner.go`, `.extern/adk/runner/run_node.go`.

`pkg/agent/runtime/prompt_execution.go` currently supplies only `StreamingMode: agent.StreamingModeSSE`, so ADK's default 500-call limit is active implicitly.

### Batch size

Batch checks occur twice for built-ins:

1. Generic before-tool callback: `limits.GuardBatchArgs` inspects `args["requests"]`.
2. Tool handler: `limits.CheckBatch(name, len(input.Requests))`.

Generic guarding also covers any other ADK tool with a `requests []any` argument. A rejected batch produces:

```go
map[string]any{
    "status": "error",
    "error":  "limit exceeded (maxBatchRequests): ...",
}
```

Current `maxBatchRequests` applies to a tool call, not individual request types or resources.

### Per-item output

`limits.CheckItemOutput` checks Go string byte length (`len(output)`), using `OutputLimits[toolName]` or `MaxOutputBytes`.

Call sites in `pkg/agent/tools/filesys/filesys.go`:

- `fs_read`: file content only; over-limit item becomes an error with no content.
- `fs_list`, `fs_glob`, `fs_grep`: rendered output after permission filtering.
- `fs_edit`: returned file content; content is cleared and a note records the limit error while item status remains successful.
- `fs_write` and `fs_del`: batch checks but no meaningful per-item content output check.

Call site in `pkg/agent/tools/exec/exec.go`:

- `resultsFromResponse` checks `stdout + stderr` per script.
- Over-limit output is cleared, item status becomes error, and stderr/stdout are withheld.
- Exec work and environment changes are not undone by output withholding.

### Per-invocation output and reads

`pkg/agent/tools/limits/limits.go` holds:

```go
type turnState struct {
    lastAt      time.Time
    outputBytes int
    fullReads   int
}

var turns = map[string]*turnState{}
```

- Key: `ctx.InvocationID()`.
- Output accounting: after-tool `GuardToolResult` JSON-marshals the entire result map and records its byte length.
- If cumulative output exceeds the budget, that whole tool result is replaced by `{status,error}`.
- The output that crossed the budget is counted even though it is withheld.
- There is no explicit end-of-invocation deletion.
- Registry is capped at 128 IDs; least-recently-used pruning removes half when full.
- Pruning resets accounting if an old invocation ID is reused.
- `NoteFullRead` increments before each whole-file `fs_read` (both line bounds zero). Ranged reads do not count.
- Internal context injection uses `ReadFilesForContext(..., countFullReads=false)` in `pkg/agent/tools/filesys/filesys.go` and `pkg/agent/agents/context.go`.

## Execution and session lifecycle

### Prompt to invocation

Relevant files:

- `pkg/agent/runtime/handlers/common/chat.go`: enqueue and preparation.
- `pkg/agent/runtime/prompt.go`, `pkg/agent/runtime/prompt_execution.go`: dispatch/execution.
- `pkg/agent/services/session/prompt_queue.go`, `storage_prompt.go`: durable prompt queue.
- `pkg/agent/runtime/handlers/common/create.go`: session initialization.

Flow:

```text
SessionChat
  -> EnqueuePrompt
  -> runtime dispatcher
  -> executePrompt(batch of queued prompts)
       - concatenates queued prompt texts with "\n\n"
       - creates one cancellable run context
  -> PreparePrompt
       - loads persisted ADK session/state
       - selects session-captured config, agent, model, system prompt
       - lazily creates environment if needed
  -> BuildAgentWithSystemPrompt
  -> runner.New
  -> runner.Run(... StreamingModeSSE ...)
  -> publish events / complete or fail queued prompts
```

One `runner.Run` is the closest current definition of a turn/invocation. Multiple queued user prompts coalesced by the dispatcher become one invocation. The existing per-invocation counters therefore follow ADK invocation IDs, not necessarily a single originally submitted prompt.

`agents.Session` in `pkg/agent/agents/session.go` contains runtime-only state (`Sid`, cancel function, copied `config.Config`, pending environment, prompt execution flags, activity stream). Durable ADK session state/events are separate.

### Durable history and counters

`pkg/agent/services/session/storage_session.go` persists:

- Session state, create/update timestamps.
- Event `InvocationID`, author, branch, timestamp.
- Content and function call/response parts inside JSON content.
- `Partial`, `TurnComplete`, `Interrupted`, error fields.
- `UsageMetadata` (`genai.GenerateContentResponseUsageMetadata`).

`pkg/agent/services/session/session.go` exposes ordered `Session.Events()` and mutable session `State()`. `pkg/agent/runtime/handlers/common/session_ops.go` supports clone and splice, so history-derived limits must account for modified/forked histories rather than assuming append-only monotonic counts.

`pkg/agent/runtime/prompt_execution.go` also synthesizes terminal interrupted tool responses after cancellation. These are persisted events and can affect event/step/tool-call counting.

There are no persisted aggregate counters for turns, steps, tool calls, or token budgets. Existing counters are memory-only.

### Usage/token data already available

ADK `model.LLMResponse` in `.extern/adk/model/llm.go` includes `UsageMetadata`. Persisted session events retain it. TUI readers:

- `pkg/agent/cmd/tui/views/stream.go`: tracks latest usage and sums prompt, cached-content, candidates, and related token counts across streamed events.
- `pkg/agent/cmd/tui/views/costs.go`: computes turn/session cost from event usage.
- `pkg/agent/cmd/tui/components/messages/agent_message.go`: displays per-response token/cache details.

Model generation config already has a provider-level output cap available through `genai.GenerateContentConfig.MaxOutputTokens`; agent construction currently sets only `ThinkingConfig`.

Current tool-output accounting does not tokenize. `pkg/agent/models/tokenizer.go` defines `Tokenizer` and `HTTPTokenizer.CountTokens(ctx, text)`, which POSTs `{model,prompt,add_special_tokens:false}` to the upstream `/tokenize` endpoint with resolved model auth headers and a 30-second client timeout. `pkg/agent/runtime/runtime.go` contains a commented `limits.SetTokenizer(models.NewHTTPTokenizer(...))` call, but no active limits/tokenizer wiring exists. `pkg/agent/models/tokenizer_test.go` covers the HTTP request/response contract.

## Important differences and hazards

| Topic | Current behavior |
| --- | --- |
| Global limit state | `limits.Configure` overwrites package-global config on every agent build. Concurrent agents/sessions and recursively built subagents can overwrite one another's resolved limits. Permission policy does not have this issue because it is captured per agent. |
| Subagents | `buildTools` recursively calls `BuildAgent` for `@agent`; each build calls `limits.Configure`. Subagent/subagent-as-tool invocation accounting is separate at ADK boundaries, while current global configuration is shared. |
| Agent replacement vs merge | Permissions support explicit replacement via pointer. Limits currently merge and cannot distinguish omitted from `{}`. |
| Units | Existing per-item and per-turn tool limits are bytes, including JSON envelope for turn totals; proposed limits are output tokens. Model usage counts are provider metadata, not interchangeable with tool JSON bytes. |
| Zero | Existing zero inherits/default; proposed zero disables. Existing negative disables. |
| Turn scope | Existing `MaxTurnOutputBytes` and `MaxReadsPerTurn` are per ADK invocation. No `maxSteps` exists. `MaxToolCalls` is per model response. ADK `MaxLLMCalls` is per invocation. |
| Session scope | No turn, step, call, or token ceiling exists across durable session history. |
| Event scope | No per-message/thinking/tool-response output-token limiter exists. Tool call count is applied to a complete non-partial model response. |
| Tool patterns | Permissions match path/script resources. Existing tool limits only have exact-name `OutputLimits`; no resource-pattern-based limits exist. |
| Permission/limit ordering | Permission preflight runs before batch limit; permission result merging runs before turn-output accounting. Denied/filtered synthetic results can therefore consume the invocation output budget. |
| Side effects | Output/count limits do not roll back tool work. This parallels exec permission publication not being a sandbox/rollback boundary. |
| Error handling | Most limits return model-visible error results, allowing the model to retry with narrower input. ADK `MaxLLMCalls` terminates the run with an iterator error; `executePrompt` marks the queued prompt failed. |
| Streaming | `LimitToolCalls` ignores partial responses. Partial/final event handling and interrupted-event repair are in `pkg/agent/runtime/prompt_execution.go`. |
| Configuration snapshots | `PreparePrompt` prefers the in-memory session's copied `Agentic` config. `SessionCreate` snapshots global config and selected agent. Changes to global config are not uniformly live for existing sessions. |

## Test/reference map

Existing tests most relevant to limits and integration:

- `pkg/agent/tools/limits/limits_test.go`: defaults, overrides, negative disabling, per-invocation counters, tool-call dropping, generic callback guards.
- `pkg/agent/tools/exec/exec_test.go`: exec behavior plus per-item output limits and permission interactions.
- `pkg/agent/agents/permissions_test.go`, `pkg/agent/config/permissions_test.go`: agent/project policy loading behavior.
- `pkg/agent/tools/permissions/*_test.go`: policy precedence, selector scope, shell behavior, strict/filter semantics.
- `pkg/agent/runtime/prompt_execution_test.go`: prompt execution behavior.
- `pkg/agent/services/session/*_test.go`: canonical session storage, cancellation, and writer behavior.
- `.extern/adk/runner/max_llm_calls_test.go`: invocation model-call budget behavior.
- `.extern/adk/agent/llmagent/llmagent_test.go`: model callback replacement and streaming metadata behavior.

Primary validation command used by this repository:

```sh
veg env sync veg-cli-local
```

Focused existing limit tests:

```sh
go test ./pkg/agent/tools/limits ./pkg/agent/tools/exec ./pkg/agent/agents ./pkg/agent/config
```

## Compact file index

| Path | Role |
| --- | --- |
| `schemas/agentic/agent.cue` | Canonical agent schema, permissions, proposed limits hierarchy. |
| `.veg/limits.cue` | Actual project tool-limit values and migration notes. |
| `.veg/agents.cue` | Actual agent definitions and permission examples. |
| `pkg/agent/config/types.go` | Flat runtime config types, defaults, merge semantics. |
| `pkg/agent/agents/cue.go` | CUE decoding, agent/tool construction, global limit configuration, callback ordering. |
| `pkg/agent/tools/limits/limits.go` | Current count/byte enforcement and per-invocation registry. |
| `pkg/agent/tools/permissions/permissions.go` | Compiled per-agent policy and tool guards. |
| `pkg/agent/tools/filesys/filesys.go` | Built-in batch, read, output, and permission enforcement. |
| `pkg/agent/tools/exec/exec.go` | Exec batch/output limits and permission-aware environment publication. |
| `pkg/agent/runtime/runtime.go` | Agentic backfill, model setup, runtime services. |
| `pkg/agent/runtime/prompt_execution.go` | Runner configuration, invocation event stream, interruption finalization. |
| `pkg/agent/runtime/handlers/common/chat.go` | Prompt preparation and session-captured settings. |
| `pkg/agent/runtime/handlers/common/create.go` | Initial state and per-session config snapshot. |
| `pkg/agent/agents/session.go` | Process-local session state. |
| `pkg/agent/services/session/session.go` | Durable session/events/state implementation. |
| `pkg/agent/services/session/storage_session.go` | Persisted event and token-usage representation. |
| `.extern/adk/agent/run_config.go` | Existing per-invocation LLM-call budget. |
| `.extern/adk/agent/llmagent/llmagent.go` | Agent/model/tool callback contracts. |
| `.extern/adk/model/llm.go` | Model request/response and usage metadata. |