# Session and tool limits: fused implementation research

## Scope and source state

Research snapshot: `9432db4` (`(human): sketch idea and first prompt`). Investigation only; the proposed hierarchy is not implemented.

| Commit | Relevant change |
| --- | --- |
| `f29b483` | `feat(agent): limit tool calls and output entering the context (#30)`; existing flat count/byte limits. |
| `cfb64d0` | `feat(agent): tool call permissions (#45)`; compiled per-agent permission policies and selector infrastructure. |
| `9432db4` | Added `limits?: #Limits` and pseudo-CUE to `schemas/agentic/agent.cue`; task notes in `TASKS.md`. |

Source reports:

- `docs/working/session-and-tool-limits-research-glmf.md`
- `docs/working/session-and-tool-limits-research-kimi.md`
- `docs/working/session-and-tool-limits-research-qmoe.md`

Permission references:

- `docs/working/tool-call-permissions-report.md`
- `docs/working/tool-call-permissions-review.md`
- `docs/working/tool-call-permissions-history.md`
- `docs/agent/tool_permissions.md`

## Systems map

| System | Current question | Configuration | Enforcement scope/state |
| --- | --- | --- | --- |
| Permissions | May this tool/resource operation proceed? | `permissions`, `Agent.Permissions *Permissions` | Immutable compiled `*Policy`, captured per agent. |
| Existing tool limits | How many calls/how much tool output enters context? | Flat `limits`, `Agent.Limits ToolLimits` | Process-global config; in-memory per-invocation counters. |
| Proposed limits | How much work/output is allowed per session/turn/event/tool? | Nested `#Limits` sketch only | No types, decode, counters, or stop enforcement. |
| ADK model-call budget | How many model calls in one invocation? | `agent.RunConfig.MaxLLMCalls` | ADK invocation; implicit default 500. |

## Proposed schema: `schemas/agentic/agent.cue`

The definitions are explicitly `// pseudo CUE/idea`.

```cue
Agent: {
    // Replaces the project defaults when present, including with an empty map.
    permissions?: #Permissions

    // Replaces the project defaults when present, including with an empty map.
    limits?: #Limits
}

#SessionLimits: {
    maxTurns?: int // upper limit on session user/assistant pairs
}

#TurnLimits: {
    maxSteps?: int // message part, thinking part, or tool call/response pair
}

#UnitLimits: {
    // 0 means no limit
    maxOutputTokens?: int
    maxBatchSize?: int
    maxToolCalls?: int // call/response pairs count as one
}

#Limits: {
    // Appended to generated, context-specific limit notices.
    guidance?: string

    session: {
        // Limits across the whole session.
        limits: #SessionLimits & #TurnLimits & #UnitLimits
        // Per turn.
        turn: #TurnLimits & #UnitLimits
        // Per event: message, thinking, tool call.
        event: #UnitLimits
    }
    tools: {
        // Default/fallback/set-all.
        limits: #UnitLimits
        [string]~(tool,_): {
            // Matching patterns like permissions.
            limits: #UnitLimits
        }
    }
}
```

No current implementation exists for:

- `#Limits`, `#SessionLimits`, `#TurnLimits`, or `#UnitLimits` in Go.
- Session `maxTurns`.
- Invocation/turn `maxSteps`.
- Event-scoped limits.
- Tool-selector-based limits.
- Token-based tool-output accounting.
- Stopping an invocation/session because a limit was reached.

Refinements to the sketch:

- `0` means unlimited for every limit at every scope. Omission/inheritance must remain distinguishable from an explicit zero; do not retain negative-disables semantics.
- Keep `guidance` in the CUE limits config, but append it to existing context-specific notices rather than replacing details such as the exceeded field, scope, tool, budget, and narrower-retry instructions.
- Output limits return the output prefix that fits the remaining token budget, with truncation metadata and composed guidance, instead of withholding the whole result. This applies to per-item and aggregate output limits.
- Do not carry `MaxReadsPerTurn`/`maxReadsPerTurn` or `NoteFullRead` into the new system. Token-bounded partial output replaces the full-file read count.
- Tokenizer selection is global to `veg`, not per agent/session/model. Default to local `tiktoken-go/tokenizer`; allow users to select the existing HTTP tokenizer.

### Proposed/current naming and semantic collisions

| Proposed field/behavior | Existing counterpart | Difference |
| --- | --- | --- |
| `maxToolCalls` | `ToolLimits.MaxToolCalls` | Proposed call/response pairs at multiple scopes; current function calls in one complete model response. |
| `maxBatchSize` | `ToolLimits.MaxBatchRequests` | Same basic `requests` cardinality concept, different name. |
| `maxOutputTokens` | `MaxOutputBytes`, `MaxTurnOutputBytes`, `OutputLimits` | Tokens versus bytes; proposed nested scopes versus current flat fields. |
| `tools.<selector>.limits` | `OutputLimits map[string]int` | Proposed selectors/pattern matching; current exact tool names only. |
| Agent `limits` replaces project | `MergeToolLimits(cfg.Limits, agt.Limits)` | Replacement versus field-by-field merge. |
| `0 means no limit` | Zero inherits; negative disables | Incompatible zero semantics. |
| `maxSteps` | ADK `Flow.runOneStep` | Closest loop unit, but no counter/wiring exists. |
| `maxTurns` | One `runner.Run` invocation | Proposed count across session; current invocation counters do not persist across prompts. |

## Existing Go configuration

Primary file: `pkg/agent/config/types.go`.

```go
type Config struct {
    Limits      ToolLimits       `json:"limits"`
    Permissions Permissions      `json:"permissions,omitempty"`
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

Defaults and project values:

| Limit | `DefaultToolLimits()` | `.veg/limits.cue` | Current unit/scope |
| --- | ---: | ---: | --- |
| `maxToolCalls` | 10 | 10 | Function calls in one model response. |
| `maxBatchRequests` | 10 | 10 | Items in one tool call's `requests`. |
| `maxOutputBytes` | 42,000 | 100,000 | One request's output unless overridden. |
| `maxTurnOutputBytes` | 250,000 | 500,000 | JSON-serialized tool results per ADK invocation. |
| `maxReadsPerTurn` | 10 | -1 | Whole-file reads per invocation; project disables it. |
| `outputLimits.fs_read` | 120,000 | 20,000 | Bytes for one read. |
| `outputLimits.exec` | 120,000 | 20,000 | Combined stdout/stderr bytes per exec item. |

`.veg/limits.cue`:

```cue
limits: {
    @agentic(limits)
    maxToolCalls:       10
    maxBatchRequests:   10
    maxOutputBytes:     100000  // needs to change to tokens
    maxTurnOutputBytes: 500000  // needs to change to tokens
    maxReadsPerTurn:    -1
    // TODO: calls: { ... }
    // TODO: remove "Limits" suffix
    outputLimits: { // nest token output limits
        fs_read: 20000
        exec:    20000
    }
}
```

`MergeToolLimits(base, override)`:

- Nonzero integers override base.
- Zero retains base; after `Configure`, omitted/zero values inherit built-in defaults.
- Negative values survive merging and disable enforcement (`allowed(n, max)` treats `max <= 0` as unlimited).
- `OutputLimits` maps merge per key.
- Nonempty `Guidance` replaces base guidance.

## Configuration loading

### Node-based path

`pkg/agent/runtime/runtime.go`, `BackfillAgentic` (approximately lines 352–455 in the source snapshot):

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

- `BackfillAgentic` starts with `agentconfig.NewConfig()`; its `Limits` is zero-valued.
- `limits.Configure(...)` later layers merged config over `DefaultToolLimits()`.
- A runtime-level `// limits.Configure(cfg.Limits)` near `runtime.go:455` is commented out.
- Richer nested limits require changing `case "limits"` and agent decoding/types.

### Legacy path and discovery

- `pkg/agent/agents/cue.go`, `OldAgenticCUE`: loads `.veg` and decodes the complete value into `config.Config`.
- `pkg/agent/veg-node.go` and shared `pkg/runtime/`: feature metadata/discovery.
- Agent definitions: `agents.<name>` / `@agentic(agent)`; see `.veg/agents.cue`.
- Project limits: `@agentic(limits)`; see `.veg/limits.cue`.
- CUE selector validation for permissions occurs in Go during compilation, not solely in the permissive CUE map schema.

### Session configuration snapshots

- `pkg/agent/runtime/handlers/common/create.go`: initial session state/config snapshot.
- `pkg/agent/runtime/prompt_execution.go`, `PreparePrompt`: prefers the in-memory session's copied `Agentic` config, agent, model, and system prompt.
- `pkg/agent/agents/session.go`: process-local `Session` includes `Sid`, cancellation, copied `config.Config`, environment state, execution flags, and activity stream.
- Global config edits are not uniformly live for existing sessions.

## Agent construction and shared callbacks

Primary file: `pkg/agent/agents/cue.go`.

Construction in `buildAgentWithPrompt` (approximately lines 173–181):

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

State asymmetry:

- `permissions.Compile` validates once and returns an immutable per-agent `*Policy` captured by callbacks.
- `limits.Configure` replaces package-global mutable state on every agent build.
- `buildTools` recursively builds `@agent` subagents; each build can overwrite global limits.
- Concurrent agents/sessions/subagents with different limits can clobber one another.

Callback order in `addCallbacks` (approximately lines 316–401):

```text
user prompt
  -> runner invocation
    -> BeforeModel: project context injection
    -> model response
    -> AfterModel: limits.LimitToolCalls
    -> for each surviving tool call
       -> BeforeTool: policy.GuardToolCall
       -> BeforeTool: limits.GuardBatchArgs
       -> actual built-in/MCP/agent tool
       -> AfterTool: policy.MergeFilteredResults
       -> AfterTool: limits.GuardToolResult
       -> function response enters session/model history
```

`BeforeAgentCallbacks` and `AfterAgentCallbacks` exist on `llmagent.Config` but are currently no-ops. `AfterAgent` receives `*genai.Content` and can inject a final message.

Callback contracts: `.extern/adk/agent/llmagent/llmagent.go`.

- Non-nil before-model response/error skips the model request.
- Non-nil before-tool result/error skips tool execution.
- After-model can replace `model.LLMResponse`; streaming metadata preservation follows ADK replacement semantics.
- After-tool can replace the model-visible result map.

## Existing limit enforcement

Primary file: `pkg/agent/tools/limits/limits.go`.

Global state, simplified:

```go
var limits = config.DefaultToolLimits() // mutex-protected

type turnState struct {
    lastAt      time.Time
    outputBytes int
    fullReads   int
}

var turns = map[string]*turnState{} // keyed by ADK invocation ID
```

Registry behavior:

- Key: `ctx.InvocationID()`.
- `maxTrackedTurns = 128`; when full, LRU-ish pruning removes half.
- No explicit end-of-invocation deletion.
- Reusing a pruned invocation ID resets its accounting.

### Tool-call count: `LimitToolCalls`

Wired to `AfterModelCallbacks` in `pkg/agent/agents/cue.go`.

```go
if resp == nil || resp.Partial || l.MaxToolCalls <= 0 {
    return nil
}
// Count FunctionCall parts in resp.Content.Parts.
// Preserve text/thought parts and the first max calls.
// Drop later FunctionCall parts.
// Append text containing limit guidance.
```

Consequences:

- Count is per complete model response, not cumulative across invocation/session/tool.
- Streaming partial responses bypass the check.
- Dropped calls do not execute or enter normal session history.
- Returns a shallow response/content copy rather than mutating the original.

### Batch size

Checks:

1. Generic `limits.GuardBatchArgs(toolName, args)` in `BeforeToolCallbacks`; inspects `args["requests"]`.
2. Built-in handlers call `limits.CheckBatch(name, len(input.Requests))`.

Relevant call sites:

- `pkg/agent/tools/exec/exec.go` (handler self-check around line 106).
- `pkg/agent/tools/filesys/filesys.go` (built-in batch handlers).
- `pkg/agent/agents/context.go` (context injection truncation/accounting).

Generic guarding also reaches non-built-in ADK tools with compatible `requests []any` arguments. Rejected batches return:

```go
map[string]any{
    "status": "error",
    "error":  "limit exceeded (maxBatchRequests): ...",
}
```

### Per-item output

`limits.CheckItemOutput(toolName, output)` uses `len(output)` (bytes), selecting `OutputLimits[toolName]` before `MaxOutputBytes`.

`pkg/agent/tools/filesys/filesys.go`:

- `fs_read`: file content only; over-limit item becomes an error without content.
- `fs_list`, `fs_glob`, `fs_grep`: rendered output after permission filtering.
- `fs_edit`: returned file content is cleared and a limit note recorded; item status can remain successful.
- `fs_write`, `fs_del`: batch checks; no meaningful per-item content output check.

`pkg/agent/tools/exec/exec.go`, result conversion (`execResultsFromResponse`/`resultsFromResponse`):

- Checks combined `stdout + stderr` per script.
- Over-limit output is cleared; item status becomes error.
- Tool work and environment changes are not rolled back.

### Per-invocation output

`limits.GuardToolResult(invocationID, result)` in `AfterToolCallbacks`:

- JSON-marshals the entire result map.
- Charges byte length to `turnState.outputBytes`.
- Replaces the whole crossing result with `{status: "error", error: notice}` when over budget.
- Counts the crossing output even though it is withheld.
- Runs after permission result merging, so synthesized denied/filter results can consume budget.

### Whole-file reads

`limits.NoteFullRead(invocationID, toolName)` in `fs_read`:

- Counts only whole-file reads (both line bounds zero).
- Ranged reads do not count.
- Internal context injection uses `ReadFilesForContext(..., countFullReads=false)` in `pkg/agent/tools/filesys/filesys.go` and `pkg/agent/agents/context.go`.
- Remove this counter and its configuration from the new limits system; token-bounded partial output supersedes it.

### Error/retry behavior

- Withheld results use `map[string]any{"status": "error", "error": notice}`.
- No partial withheld content is returned to the model.
- `Guidance`/`defaultGuidance` tells the model how to retry narrowly. Preserve these generated details when adding CUE-configured guidance; configured text supplements rather than replaces them.
- Desired output behavior differs from the current error-only response: return the token-bounded output prefix plus truncation metadata and composed guidance.
- Most existing limits permit the model to continue/retry.
- Output/count limits are context protections, not execution rollback or sandbox boundaries.

Tests: `pkg/agent/tools/limits/limits_test.go` covers defaults, overrides, negative disabling, invocation counters, call dropping, and callback guards.

## Permissions architecture relevant to limits

Primary files:

- `pkg/agent/tools/permissions/permissions.go`: `Compile`, `Policy.Authorize`, `GuardToolCall`, `MergeFilteredResults`, `FilterPaths`, `AuthorizeExecPaths`, ordered `selectorsFor`.
- `pkg/agent/tools/permissions/shell.go`: shell parsing/features/command decomposition via `mvdan.cc/sh/v3/syntax`.
- `schemas/agentic/agent.cue`: `#Permissions`, `#PermissionEffect`, `#ShellFeatures`.
- `pkg/agent/tools/exec/exec.go`, `pkg/agent/tools/exec/filtered.go`: post-exec changed-path authorization/publication.
- `pkg/agent/tools/filesys/filesys.go`: discovered-path filtering.

Schema shape:

```cue
#PermissionEffect: "allow" | "deny" | "deny-strict" | "deny-filter"
#Permissions: {
    [string]~(tool,_): {
        patterns: [...[string, #PermissionEffect]]
    }
    exec: {
        features?:             #ShellFeatures
        enforceFSPermissions?: bool
    }
}
```

Mechanics:

- Agent `Permissions == nil`: use project rules.
- Agent `Permissions != nil`: replace project rules wholesale; `{}` is unrestricted.
- Selectors: exact tool names, `*`, `fs_*`, `fs_ro`, `fs_rw`, `exec`.
- Fixed selector order in `selectorsFor`: `*`, `fs_*`, `fs_ro`, `fs_rw`, exact tool.
- Filesystem resources: doublestar globs and path-specificity precedence.
- Exec resources: shell parse, feature checks, per-command Go regular expressions.
- Effects: `allow`, `deny` normalized to strict, `deny-strict`, `deny-filter`; `ask` rejected at compile.
- No applicable selector-with-patterns means the tool is unrestricted; exec features still apply.
- Batch strict denial rejects the whole call; filtering splits `requests`, records original indices, and restores ordering/results afterward.
- Post-exec Dagger `ChangedPaths` are authorized against `fs_write`/`fs_edit`/`fs_del`; denial withholds `currEnv` publication.
- Current built-in coverage: `fs_read`, `fs_list`, `fs_glob`, `fs_grep`, `fs_write`, `fs_edit`, `fs_del`, `exec`. MCP and agent-as-tool authorization are outside permission scope.

Reusable precedent for limits:

- Compile selectors once per agent.
- Return per-rule validation errors with index/reason.
- Keep deterministic selector precedence.
- Test behavior through callbacks, not only policy methods.
- Distinguish policy filtering from quantitative output accounting.

Known historical defects from `docs/working/tool-call-permissions-review.md`:

- Features-only exec policy initially bypassed `Authorize` at callback boundaries.
- Map iteration made selector matching nondeterministic before ordered selectors.
- Filtered-exec timeout gaps were identified; consult the review/current code before sharing plumbing.

## ADK invocation and execution machinery

ADK source: `.extern/adk/`; `go.mod` replaces `google.golang.org/adk/v2` with `./.extern/adk`.

### Prompt-to-invocation flow

Relevant files:

- `pkg/agent/runtime/handlers/common/chat.go`
- `pkg/agent/runtime/prompt.go`
- `pkg/agent/runtime/prompt_execution.go`
- `pkg/agent/services/session/prompt_queue.go`
- `pkg/agent/services/session/storage_prompt.go`

```text
SessionChat
  -> EnqueuePrompt
  -> runtime dispatcher
  -> executePrompt(batch of queued prompts)
       - concatenate queued prompt texts with "\n\n"
       - create one cancellable run context
  -> PreparePrompt
       - load persisted ADK session/state
       - select session-captured config/agent/model/system prompt
       - lazily create environment
  -> BuildAgentWithSystemPrompt
  -> runner.New
  -> runner.Run(... StreamingModeSSE ...)
  -> publish events; complete/fail queued prompts
```

`pkg/agent/runtime/prompt_execution.go:131` approximately:

```go
runner.Run(..., agent.RunConfig{
    StreamingMode: agent.StreamingModeSSE,
})
```

One `runner.Run` = one ADK invocation = the current closest unit to a prompt turn. Multiple queued prompts can coalesce into one invocation. Existing `turnState` therefore tracks invocation IDs, not necessarily individual submitted prompts.

### Existing model-call budget

Files:

- `.extern/adk/agent/run_config.go`: `RunConfig.MaxLLMCalls` (around line 67).
- `.extern/adk/internal/agent/runconfig/limits.go`: default and context counter.
- `.extern/adk/internal/llminternal/base_flow.go`: enforcement around line 1157.
- `.extern/adk/runner/runner.go`, `.extern/adk/runner/run_node.go`: run setup.
- `.extern/adk/runner/max_llm_calls_test.go`: behavior tests.

Behavior:

- Zero resolves to `DefaultMaxLLMCalls = 500` or `ADK_MAX_LLM_CALLS`.
- Negative disables the limit.
- `runconfig.FromContext(ctx).IncrementAndEnforceLLMCallsLimit()` enforces it.
- Exceeding it returns an error wrapping `agent.ErrLLMCallsLimitExceeded`.
- Counts model calls across agents in an invocation; nested agent-tool runs receive their own same-sized budget.
- Veg does not set `MaxLLMCalls`; default 500 is implicitly active.
- Iterator error causes `executePrompt` to fail queued prompts, unlike model-visible tool-limit errors.

### Model/tool loop and step anchor

`.extern/adk/internal/llminternal/base_flow.go`:

- `Flow.Run` around line 136 loops `f.runOneStep(ctx)` until `lastEvent.IsFinalResponse()`.
- One iteration is the closest existing anchor for proposed `maxSteps`: model response text/thought/function calls followed by tool execution.
- `maxConsecutiveThoughtOnlyTurns = 10` around line 134 is a hardcoded anti-spin precedent.
- Current veg callbacks can observe/replace model and tool traffic, but no step counter exists.

### Invocation identity and interruption

- `executeAgent` collects `event.InvocationID` in `pkg/agent/runtime/prompt_execution.go` (approximately lines 136–139).
- `runCtx` cancellation (TUI stop) invokes `finalizeInterruptedPartials` and `finalizeInterruptedCalls` (approximately lines 167 and 254).
- Interrupted tool responses are synthesized and persisted.
- Any limit that terminates a run must reconcile partial/interrupted finalization and prompt completion/failure.

## Durable sessions, events, and usage

Files:

- `pkg/agent/services/session/service.go`: ADK-backed service; `AppendEvent` around line 712.
- `pkg/agent/services/session/session.go`: ordered `Session.Events()` and mutable `State()`.
- `pkg/agent/services/session/storage_session.go`: persisted session/event representation.
- `pkg/agent/services/session/gorm_datatypes.go`: GORM data types.
- `pkg/agent/runtime/handlers/common/session_ops.go`: clone/splice history operations.
- `pkg/agent/agents/session.go`: separate runtime-only session wrapper.

Persisted event data includes:

- `InvocationID`, author, branch, timestamp.
- Content and function call/response parts in JSON.
- `Partial`, `TurnComplete`, `Interrupted`, error fields.
- `UsageMetadata` (`genai.GenerateContentResponseUsageMetadata`).

Current aggregate state:

- No persisted counters for turns, steps, tool calls, or token budgets.
- Existing tool-limit counters are memory-only.
- Session identity is `(AppName, UserID, SessionID)`.
- History-derived limits must account for clone/splice/forked histories, not assume append-only monotonic counts.
- Cancellation-generated events can affect event/step/tool-call counting.

Candidate observation points, not an implementation prescription:

- Invocation event loop: `pkg/agent/runtime/prompt_execution.go`.
- Durable append: `pkg/agent/services/session/service.go`.
- Agent/model/tool callbacks keyed by ADK session/invocation IDs.

## Token-counting infrastructure

### HTTP tokenizer

`pkg/agent/models/tokenizer.go`:

```go
type Tokenizer interface {
    CountTokens(ctx context.Context, text string) (int, error)
}
```

`HTTPTokenizer`:

- POSTs `{model, prompt, add_special_tokens: false}` to provider `/tokenize`.
- Uses resolved model auth headers.
- HTTP client timeout: 30 seconds.
- Contract tests: `pkg/agent/models/tokenizer_test.go`.

Wiring is absent:

- `pkg/agent/runtime/runtime.go:273` contains commented `// limits.SetTokenizer(models.NewHTTPTokenizer(...))`.
- No active `limits.SetTokenizer` implementation/consumer exists.
- Existing tool-output accounting does not tokenize.
- Token-based enforcement needs explicit latency/failure/fallback semantics; none are defined.
- Retain this implementation as the user-selectable HTTP option.

### Pure Go tokenizer: `github.com/tiktoken-go/tokenizer`

Upstream research: [repository](https://github.com/tiktoken-go/tokenizer), [README](https://github.com/tiktoken-go/tokenizer/blob/main/README.md), [API source](https://github.com/tiktoken-go/tokenizer/blob/main/tokenizer.go), and [Go module metadata](https://proxy.golang.org/github.com/tiktoken-go/tokenizer/@latest).

- Module: `github.com/tiktoken-go/tokenizer`; latest tagged version at research time: `v0.10.0`; MIT license.
- Pure Go port of OpenAI `tiktoken`; no runtime vocabulary download or provider HTTP request.
- Encodings: `o200k_base`, `cl100k_base`, `r50k_base`, `p50k_base`, `p50k_edit`, and `gpt2` in current source.
- `ForModel` maps supported OpenAI model names/prefixes to codecs; unsupported models return `ErrModelNotSupported`.
- `Get` selects an encoding directly.
- `Codec.Count`, `Codec.Encode`, and `Codec.Decode` support local counting and token-prefix truncation.
- Invalid UTF-8 behavior is selectable through `ErrorModeNone`, `ErrorModeReplace`, `ErrorModeIgnore`, and `ErrorModeStrict`.
- Embedded vocabularies add approximately 4 MB; special-token handling remains unsupported in the upstream README.
- Runtime dependency: `github.com/dlclark/regexp2/v2`; module declares Go 1.26, compatible with this repository's Go 1.27.4.
- Not currently a `go.mod` dependency.

Adapter for the existing interface in `pkg/agent/models/tokenizer.go`:

```go
import tiktoken "github.com/tiktoken-go/tokenizer"

type LocalTokenizer struct {
    Codec tiktoken.Codec
}

func (t *LocalTokenizer) CountTokens(_ context.Context, text string) (int, error) {
    return t.Codec.Count(text)
}

// Partial output uses the same codec for encoding and decoding:
ids, _, err := codec.Encode(output)
if maxTokens > 0 && len(ids) > maxTokens {
    output, err = codec.Decode(ids[:maxTokens])
}
```

Global selection, schematically:

```cue
// One veg-wide selection; not configured per agent/session/model.
tokenizer: {
    provider: "local" | "http"
    local: {
        encoding?: "o200k_base" | "cl100k_base" // explicit fallback
    }
    http: {
        endpoint?: string // otherwise reuse model BaseURL/auth resolution
    }
}
```

Integration notes:

- Initialize and cache the selected implementation/codecs during `veg` runtime initialization.
- Local mode uses `ForModel` when supported, then the configured/default encoding fallback. HTTP mode retains provider-specific counting through `/tokenize`.
- Use the same local codec for counting and truncation; non-OpenAI models must not silently imply exact provider token counts.
- Keep the HTTP implementation and `pkg/agent/models/tokenizer_test.go`.
- Define invalid UTF-8 behavior and aggregate-budget truncation behavior during implementation.

### Provider usage metadata

- `.extern/adk/model/llm.go`: `model.LLMResponse.UsageMetadata`.
- Session events persist usage metadata.
- `pkg/agent/cmd/tui/views/stream.go`: aggregates streamed usage.
- `pkg/agent/cmd/tui/views/costs.go`: turn/session cost from event usage.
- `pkg/agent/cmd/tui/components/messages/agent_message.go`: response token/cache display.

Provider token usage and tool JSON token counts are distinct measures. `genai.GenerateContentConfig.MaxOutputTokens` is available as a provider generation cap, but agent construction currently sets only `ThinkingConfig`.

## Integration hazards and unresolved semantics

| Topic | Current fact / implementation constraint |
| --- | --- |
| Global state | `limits.Configure` is process-wide; concurrent agents and recursive subagent builds overwrite resolved limits. |
| Replacement | Existing value-typed `Agent.Limits` merges and cannot distinguish omitted from explicit `{}`; proposed replacement requires presence semantics. |
| Zero/negative | Existing zero inherits and negative disables; desired semantics are zero-unlimited for all new limits, with separate presence tracking for inheritance and no negative-disables convention. ADK's independent `MaxLLMCalls` retains upstream semantics. |
| Counting units | Existing `MaxToolCalls`: per model response. ADK `MaxLLMCalls`: model calls per invocation. Proposed `maxToolCalls`: call/response pairs across selectable scopes. |
| Turn definition | Existing "turn" is one ADK invocation; queued prompts can coalesce. Proposed session turn is user/assistant pair. |
| Step definition | `Flow.runOneStep` is closest loop unit; message/thought/tool-pair part counting needs precise streaming/final-event semantics. |
| Session history | Durable events can be cloned/spliced; no aggregate counters exist. |
| Tokens | Byte length, provider usage metadata, generation max tokens, and tokenizer results are not interchangeable. Use a veg-global tokenizer selection: local `tiktoken-go/tokenizer` normally, with the existing HTTP tokenizer available as a user option. |
| Tool selectors | Existing limits use exact names; permissions use deterministic groups/exact names and resource patterns. Proposed selector/default precedence is undefined. |
| Permission ordering | Permission preflight precedes batch limit; permission merge precedes invocation-output accounting. Denial notices can consume budget. |
| Filtered results | Index restoration and synthesized denied items affect what constitutes one result and its measured output. |
| Output behavior | Desired behavior returns a token-bounded prefix plus truncation metadata/guidance for item and aggregate output limits rather than discarding all output. |
| Read counts | Omit `maxReadsPerTurn`/`NoteFullRead` from the new system; partial token-bounded output replaces this mechanism. |
| Guidance | CUE-configured guidance supplements generated context-specific retry details. |
| Exec side effects | Output truncation does not undo execution or environment changes. |
| Enforcement outcome | Existing limits withhold/drop/truncate; new output limits partially return. Session/step limits naturally require run/session stopping, which does not exist. |
| Interruption | Limit-triggered termination must use/reconcile cancellation and partial-call finalization. |
| Streaming | `LimitToolCalls` ignores partial responses; event/token limits need explicit partial/final handling. |
| MCP/subagents | Generic batch/result guards can touch MCP traffic; permission selectors cover built-ins only. Subagents have separate ADK invocation accounting but shared global limit config. |
| Configuration lifetime | Sessions capture config; global edits are not uniformly live. |
| Validation | Selector matching needs callback-level tests and deterministic precedence; CUE loading has limited end-to-end coverage for both systems. |

## Implementation touchpoint index

| Path | Role |
| --- | --- |
| `schemas/agentic/agent.cue` | Canonical agent schema, permissions, proposed limits hierarchy. |
| `.veg/limits.cue` | Current project values and byte-to-token/nesting TODOs. |
| `.veg/agents.cue` | Agent definitions and permission examples. |
| `TASKS.md` | Human task/sketch context. |
| `pkg/agent/config/types.go` | Flat limits types/defaults/merge; permission types; `Agent.Limits`. |
| `pkg/agent/runtime/runtime.go` | Agentic backfill/decode and model/tokenizer setup. |
| `pkg/agent/veg-node.go` | Agentic feature metadata entry point. |
| `pkg/agent/agents/cue.go` | Agent/tool construction, global limit configuration, callback ordering. |
| `pkg/agent/agents/context.go` | Context injection and related output/read accounting. |
| `pkg/agent/agents/session.go` | Runtime session state. |
| `pkg/agent/tools/limits/limits.go` | Current count/byte enforcement and invocation registry. |
| `pkg/agent/tools/permissions/permissions.go` | Compiled per-agent selectors/guards/result merging. |
| `pkg/agent/tools/permissions/shell.go` | Exec shell features and command parsing. |
| `pkg/agent/tools/filesys/filesys.go` | Built-in batch/read/output checks and path filtering. |
| `pkg/agent/tools/exec/exec.go` | Exec batch/output checks and environment publication. |
| `pkg/agent/tools/exec/filtered.go` | Filtered exec behavior. |
| `pkg/agent/services/environ/dagger_exec.go` | Exec changed-path enumeration. |
| `pkg/agent/models/tokenizer.go` | Existing HTTP tokenizer and shared interface; add the local `tiktoken-go/tokenizer` adapter and veg-global selection path. |
| `go.mod`, `go.sum` | Add `github.com/tiktoken-go/tokenizer` and its runtime dependency during implementation. |
| `pkg/agent/runtime/prompt_execution.go` | Prompt/invocation lifecycle, runner config, interruption finalization. |
| `pkg/agent/runtime/handlers/common/chat.go` | Prompt enqueue/preparation. |
| `pkg/agent/runtime/handlers/common/create.go` | Session initialization/config snapshot. |
| `pkg/agent/runtime/handlers/common/session_ops.go` | Clone/splice history operations. |
| `pkg/agent/services/session/service.go` | Durable session service/event append. |
| `pkg/agent/services/session/session.go` | Ordered events and session state. |
| `pkg/agent/services/session/storage_session.go` | Persisted events and usage metadata. |
| `pkg/agent/services/session/prompt_queue.go` | Prompt completion/failure lifecycle. |
| `.extern/adk/agent/run_config.go` | Invocation model-call budget config. |
| `.extern/adk/agent/llmagent/llmagent.go` | Agent/model/tool callback contracts. |
| `.extern/adk/internal/llminternal/base_flow.go` | Model/tool loop and model-call budget enforcement. |
| `.extern/adk/internal/agent/runconfig/limits.go` | Default LLM-call limit/counter. |
| `.extern/adk/model/llm.go` | Model response and usage metadata. |

## Test surface

Existing tests:

- `pkg/agent/tools/limits/limits_test.go`: defaults, merging/overrides, negative disabling, invocation counters, call dropping, generic callback guards.
- `pkg/agent/tools/exec/exec_test.go`: exec behavior, item-output limits, permission interactions; runner faked through `batchRunner`.
- `pkg/agent/agents/permissions_test.go`: callback-level permission filtering.
- `pkg/agent/config/permissions_test.go`: permission JSON/pattern-pair decoding.
- `pkg/agent/tools/permissions/*_test.go`: precedence, selector scope, shell behavior, strict/filter semantics.
- `pkg/agent/models/tokenizer_test.go`: HTTP tokenizer contract.
- `pkg/agent/runtime/prompt_execution_test.go`: prompt execution.
- `pkg/agent/services/session/*_test.go`: session storage, cancellation, writers.
- `.extern/adk/runner/max_llm_calls_test.go`: model-call budget.
- `.extern/adk/agent/llmagent/llmagent_test.go`: callback replacement and streaming metadata.

Primary repository validation:

```sh
veg env sync veg-cli-local
```

Focused existing Go tests:

```sh
go test ./pkg/agent/tools/limits ./pkg/agent/tools/exec ./pkg/agent/agents ./pkg/agent/config
```
