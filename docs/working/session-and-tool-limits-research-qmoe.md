# Session and tool limits: research

## Scope

Investigation only; no implementation design in this document.

Systems covered:

- Existing enforcement layer: `pkg/agent/tools/limits/` + `config.ToolLimits` (bytes-based, global).
- New sketch: `#Limits` / `#SessionLimits` / `#TurnLimits` / `#UnitLimits` in `schemas/agentic/agent.cue` (commit `9432db4`).
- The permission system it must line up with: `pkg/agent/tools/permissions/`, landed in `cfb64d0` (#45).
- Session/invocation/turn vocabulary used by both (`pkg/agent/agents/session.go`, `pkg/agent/services/session/`, `pkg/agent/runtime/prompt_execution.go`).

Read alongside:

- `docs/working/tool-call-permissions-report.md` — current permission architecture.
- `docs/working/tool-call-permissions-review.md` — known permission defects (P1/P2) that any shared plumbing must not regress.
- `docs/working/tool-call-permissions-history.md` — how the permission design evolved (flat rules → grouped selectors, bytes → `allowDefault` defaults, etc.), useful precedent for naming and semantics decisions.
- `docs/agent/tool_permissions.md` — user-facing permission behavior.

## Commits

| Commit | Content |
| --- | --- |
| `cfb64d0` | Tool permissions feature: `#Permissions`, selector maps, `[pattern, effect]` pairs, shell features, post-exec checks. Also touched `.veg/limits.cue` with TODO notes about limits. |
| `fc14271` | Chat TUI decomposition (unrelated). |
| `9432db4` | Human sketch: added `limits?: #Limits` field and the pseudo-CUE definitions to `schemas/agentic/agent.cue`; added task text to `TASKS.md`. |

## The sketch (`schemas/agentic/agent.cue`, HEAD)

```cue
Agent: {
    ...
    // Replaces the project defaults when present, including with an empty map.
    permissions?: #Permissions

    // Replaces the project defaults when present, including with an empty map.
    limits?: #Limits
    ...
}

#SessionLimits: {
    maxTurns?: int // upper limit on session user/assistant pairs
}

#TurnLimits: {
    maxSteps?: int // upper limit on (message part, thinking part, tool call/resp pairs (count as one))
}

#UnitLimits: {
    // 0 means no limit
    maxOutputTokens?: int
    maxBatchSize?: int
    maxToolCalls?: int // call/resp pairs (counted as one)
}

// pseudo CUE/idea
#Limits: {
    session: {
        // max session limits
        limits: #SessionLimits & #TurnLimits & #UnitLimits
        // per-turn limits
        turn: #TurnLimits & #UnitLimits
        // per-event limits (message,thinking,toolcall)
        event: #UnitLimits
    }
    tools: {
        // per-tool limits (default/fallback/set-all)
        limits: #UnitLimits
        [string]~(tool,_): {
            // per-tool limits (by matching patterns like permissions)
            limits: #UnitLimits
        }
    }
}
```

The sketch explicitly borrows from the permission system: per-tool keyed entries `"[string]~(tool,_)"` with a comment "by matching patterns like permissions", and the same agent-replaces-project-defaults note on `limits?`.

### Naming relationships (sketch ↔ permissions ↔ existing Go)

| Sketch field | Permission counterpart | Existing Go field today |
| --- | --- | --- |
| `maxToolCalls` | — | `ToolLimits.MaxToolCalls` |
| `maxBatchSize` | — | `ToolLimits.MaxBatchRequests` |
| `maxOutputTokens` | — | `ToolLimits.MaxOutputBytes` / `MaxTurnOutputBytes` / `OutputLimits` (bytes today; `.veg/limits.cue` comments say "needs to change to tokens") |
| per-tool keying `[string]~(tool,_)` | `#Permissions: { [string]~(tool,_): {...} }` | `ToolLimits.OutputLimits map[string]int` (exact tool names only) |
| `limits?: #Limits` replace-on-agent | `permissions?: #Permissions` pointer replace | `MergeToolLimits(cfg.Limits, agt.Limits)` field-by-field merge |

New concepts with no current implementation anywhere: `maxTurns` (session), `maxSteps` (turn), event-scoped limits, and pattern-matched tool selectors.

## Existing enforcement layer

### Configuration

Go type: `pkg/agent/config/types.go` `ToolLimits`.

```go
type ToolLimits struct {
    MaxToolCalls       int            // calls in a single model message
    MaxBatchRequests   int            // requests array of any batch tool
    MaxOutputBytes     int            // one request's output (per-tool unless overridden)
    MaxTurnOutputBytes int            // all tool output in one invocation
    MaxReadsPerTurn    int            // full-file reads (no line range) per invocation
    OutputLimits       map[string]int // per-tool overrides of MaxOutputBytes
    Guidance           string         // text appended to limit-exceeded notices
}
// DefaultToolLimits(): 10, 10, 42000, 250000, 10, {fs_read:120000, exec:120000}
// MergeToolLimits(base, override): zero keeps base; negative disables a limit;
// OutputLimits merge per key.
```

Project config: `.veg/limits.cue`, tagged `@agentic(limits)` (whole-package decode) and decoded flat:

```cue
limits: {
    @agentic(limits)
    maxToolCalls: 10
    maxBatchRequests: 10
    maxOutputBytes: 100000 // needs to change to tokens
    maxTurnOutputBytes: 500000 // needs to change to tokens
    maxReadsPerTurn: -1 // we don't really want to limit read count
    // TODO: calls: { ... }
    // TODO: remove "Limits" suffix
    outputLimits: { // needs to change to tokens, move dedicated fields here,
        fs_read: 20000   // so all token output limits are nested
        exec:    20000
    }
}
```

Those inline TODOs are the seeds of the sketch: nest the output limits (`outputLimits` → nested token fields), drop the `Limits` suffix, add a `calls`-style nested group, switch bytes → tokens.

Agent-level: `config.Agent.Limits ToolLimits` (`pkg/agent/config/types.go:68-69`), merged over project limits at agent build time.

### Enforcement points

Package: `pkg/agent/tools/limits/limits.go`.

- Global state: package-level `var limits = config.DefaultToolLimits()` behind a mutex; `Configure(l)` replaces it wholesale via `MergeToolLimits(DefaultToolLimits(), l)`.
- Turn counters: package-level `map[string]*turnState` keyed by ADK invocation ID, pruned at 128 entries.

Checks and where they run:

| Check | Location | Triggered |
| --- | --- | --- |
| `CheckBatch(toolName, n)` | `limits.go:63` | `exec` handler self-check (`pkg/agent/tools/exec/exec.go:106`); context injection truncation (`pkg/agent/agents/context.go:60`) |
| `GuardBatchArgs(toolName, args)` | `limits.go:181` | `BeforeToolCallbacks` in `pkg/agent/agents/cue.go:366` — generic backstop for tools without their own check |
| `CheckItemOutput(toolName, output)` | `limits.go:71`, `outputLimit()` at `:79` | `exec` results conversion (`exec.go:87`): clears stdout+stderr on overflow |
| `NoteFullRead(invocationID, toolName)` | `limits.go:137` | `fs_read` handler (`pkg/agent/tools/filesys/filesys.go:231`) counts whole-file reads against `MaxReadsPerTurn` |
| `GuardToolResult(invocationID, result)` | `limits.go:188` → `RecordOutput` | `AfterToolCallbacks` (`cue.go:382`): JSON-marshals the result and charges its byte size to the per-invocation budget |
| `LimitToolCalls(resp)` | `limits.go:212` | `AfterModelCallbacks` (`cue.go:393`): drops excess `FunctionCall` parts from the model response before execution |
| Wired at agent build | `pkg/agent/agents/cue.go:177` | `limits.Configure(config.MergeToolLimits(cfg.Limits, agt.Limits))` |
| Project load | `pkg/agent/runtime/runtime.go:423-429` | `case "limits":` decodes `ToolLimits` and merges; note `// limits.Configure(cfg.Limits)` is commented out at `:455` |

Semantics worth preserving or consciously changing:

- `allowed(n, max)` treats `max <= 0` as unlimited; negative *overrides* disable limits (`MaxReadsPerTurn: -1` in project config).
- Limit-exceeded responses are synthesized errors: `{status: error, error: notice}` (`withheld()`, `limits.go:166`), never partial content.
- `Guidance`/`defaultGuidance` text tells the model how to retry more narrowly.
- Counting is bytes (`len(output)`, `json.Marshal` size), not tokens.

## Tokenization infrastructure (for `maxOutputTokens`)

- `pkg/agent/models/tokenizer.go`: `Tokenizer` interface + `HTTPTokenizer` calling the provider `/tokenize` endpoint (`CountTokens(ctx, text)`).
- Wiring point exists but is commented out: `pkg/agent/runtime/runtime.go:273` `// limits.SetTokenizer(models.NewHTTPTokenizer(m.Id, m.BaseURL, headers))`. There is no `SetTokenizer` function in the limits package yet.
- `.veg/limits.cue` comments confirm tokens are the intended unit for the new fields.

## Session, invocation, and turn vocabulary

The sketch's three scopes need distinct anchors; here is what already exists.

### Session

- ADK-side persistent object: `pkg/agent/services/session/` (`Service`, `storage_session.go` events carry `InvocationID`).
- Veg wrapper: `pkg/agent/agents/session.go` `Session{Sid, StopFunc, ActivityChan, Agentic, Service, ...}`.
- A "turn" in the sketch = one user prompt → completed assistant reply. No counter exists today; nothing observes user/assistant pair count in-process.
- Runtime prompt execution: `pkg/agent/runtime/prompt_execution.go` drives prompts, tracks invocations, finalizes interrupted tool calls (`finalizeInterruptedCalls`).

### Invocation vs turn

- `limits.go` "turn" == one ADK invocation (`turnFor(invocationID)`), i.e. one prompt run including all its internal model/tool loops.
- The sketch's `#TurnLimits.maxSteps` counts within one invocation: message parts, thinking parts, and each call/resp pair as one step. This is a finer grain than the existing per-invocation `outputBytes`/`fullReads` counters.
- An invocation spans multiple model calls and tool executions; step tracking would hook `AfterModel`/`BeforeTool`/`AfterTool` callbacks plus content-part observation.

### Events

Sketch `event: #UnitLimits` covers per-event bounds (message, thinking, toolcall). ADK `session.Event` carries `Content.Parts`; `prompt_execution.go` groups parts by invocation/callID. No per-event limit hooks exist.

## The permission system (the system being unified with)

### Architecture recap (from code, `pkg/agent/tools/permissions/`)

- `Compile(project, agent)` once per agent (`permissions.go:106`): agent map replaces project map wholesale; empty agent map = unrestricted.
- Selector maps keyed by tool/group name; ordered `[pattern, effect]` pairs.
- Selectors: exact tool, `fs_*`, `fs_ro`, `fs_rw`, `exec`, `*`; evaluation order fixed least-to-most specific in `selectorsFor` (`permissions.go:250-260`): `"*", "fs_*", "fs_ro", "fs_rw", toolName`.
- Filesystem matching: doublestar globs, path-specificity tiers, strict deny wins tier, otherwise last match.
- Exec: `mvdan.cc/sh/v3/syntax` parse, feature flags, per-command regexps.
- Post-exec: Dagger changed-path enumeration, authorization against `fs_write`/`fs_edit`/`fs_del`, `currEnv` publication gating (`exec.go`, `filtered.go`).
- Effects: `allow`, `deny`/`deny-strict`, `deny-filter`. Batch outcomes: whole-batch rejection (strict) or per-item filtering with index restoration.
- Known open defects (see review doc): features-only callback bypass, cross-selector map-order nondeterminism (filesystem precedence appears fixed by `selectorsFor` ordering, exec still iterates deterministically now), filtered-exec timeout gaps.

### Structural parallels the sketch draws

| Concern | Permissions | Limits sketch |
| --- | --- | --- |
| Keyed policy map | `#Permissions: { [string]~(tool,_): {...} }` | `tools.limits: { [string]~(tool,_): { limits: #UnitLimits } }` |
| Group selectors | `*`, `fs_*`, `fs_ro`, `fs_rw` | unspecified; "default/fallback/set-all" comment implies a default selector |
| Agent replaces project | `permissions?: #Permissions` (pointer) | `limits?: #Limits` with same replacement comment |
| Ordering matters | ordered `patterns` lists | unspecified |
| Deny vs bound | allow/deny effects (binary decision) | quantitative bounds (enforcement differs: reject vs truncate/withhold) |
| Compile once per agent | `permissions.Compile` at `cue.go:173` | today: `limits.Configure` at `cue.go:177` — global package state, rebuilt per agent build, **not** per-agent stored |

Key asymmetry: permissions are compiled into an immutable per-agent `*Policy` captured by callbacks; limits resolve into one package-global variable that every agent build overwrites. With per-agent `limits?:` replacing project defaults, concurrent agents would clobber each other's resolved values under the current global-state design.

### Unified callback wiring (`pkg/agent/agents/cue.go`)

```go
policy, err := permissions.Compile(cfg.Permissions, agt.Permissions)   // :173
limits.Configure(config.MergeToolLimits(cfg.Limits, agt.Limits))        // :177

// BeforeToolCallbacks (:358):
policy.GuardToolCall(t.Name(), args)   // permissions first
limits.GuardBatchArgs(t.Name(), args)  // then limits

// AfterToolCallbacks (:374):
policy.MergeFilteredResults(...)
limits.GuardToolResult(ctx.InvocationID(), result)

// AfterModelCallbacks (:388):
limits.LimitToolCalls(res)
```

Permissions gate *whether*; limits gate *how much*. Both fire in the same callbacks, in a fixed order (permission check precedes batch guard). Any unified limits system will interact with: policy filter counts, result index restoration (`MergeFilteredResults`), exec's own in-handler checks (`exec.go:87,106`), `fs_read`'s full-read counter, and context injection accounting (`context.go:60,80`).

## Gaps between sketch and reality

1. **No Go types exist for `#Limits`**. Only the CUE pseudo-sketch. Current decoding expects flat `ToolLimits` JSON (`runtime.go:423`, `agents/cue.go:177`). The nested `session`/`turn`/`event`/`tools` shape has no decoder, no defaults, no merge.
2. **Byte units vs token units.** All existing counters are bytes; sketch fields are `*Tokens`. Tokenizer exists (`pkg/agent/models/tokenizer.go`) but is unwired (commented `SetTokenizer` at `runtime.go:273`). Error/pruning strategies differ (HTTP round-trip cost, failure fallback).
3. **Scope counters absent.** No session-turn counting, no per-turn step counting, no per-event bounding anywhere in the codebase. The existing "turn" concept is narrower (per invocation) than the sketch's session/turn/event hierarchy.
4. **Global state vs per-agent policy.** Permissions compile per agent; limits configure a process-wide singleton. Replacement semantics (`limits?:` replaces project) conflict with global accumulation.
5. **Tool-keyed lookup semantics undefined.** Old system: exact tool-name map keys (`OutputLimits map[string]int`). Sketch comment says "matching patterns like permissions" — implying selector expansion (`fs_*`, groups) and possibly regex/glob patterns, matching precedence questions the permissions system had to solve (see `selectorsFor`).
6. **`maxOutputTokens` interacts with exec's per-item check** (`exec.go:87`, currently stdout+stderr bytes) and the after-tool JSON-size guard. Per-tool nesting per the `.veg/limits.cue` TODO would replace `outputLimits` flat map.
7. **Interaction with permission filtering.** Filtered batches change result shapes (`deniedCount`, appended denied items, index restoration). A limits system measuring "one result" must decide whether measured output includes/excludes synthesized denial notices.
8. **Enforcement outcome taxonomy.** Permissions have allow/deny/filter. Limits today only *withhold* (replace result with error text, drop calls from a response, truncate context injection). The sketch introduces quantities (turns, steps) whose natural enforcement is stopping a run — no such mechanism exists (`Session.StopFunc` cancels context; nothing consults turn/step counts).
9. **MCP/subagent coverage.** Permissions scope to built-ins only; MCP and agent-as-tool bypass them. Limits similarly apply via generic callbacks, so `GuardBatchArgs`/`GuardToolResult` already touch MCP tool traffic; per-tool limits keyed by selector would need the same scoping decision.
10. **Validation gaps** from the permission work carry over: no real CUE-loading tests through `OldAgenticCUE`/`BackfillAgentic` for either system; limits have narrow tests (`config/permissions_test.go` is permissions-only; `exec_test.go:245` exercises `limits.Configure` with a temp map).

## Existing test surface

- `pkg/agent/tools/exec/exec_test.go:245-247` — swaps `limits.Configure` around an item-output test.
- `pkg/agent/agents/permissions_test.go` — callback-level permission filtering (limits not covered there).
- `pkg/agent/config/permissions_test.go` — pattern-pair JSON decoding only.
- No tests for `limits` package itself, `GuardBatchArgs`, `LimitToolCalls`, or turn-counter pruning.

## Reference map

| Path | Role |
| --- | --- |
| `schemas/agentic/agent.cue` | Sketch: `#Limits`, `#SessionLimits`, `#TurnLimits`, `#UnitLimits`; shipped `#Permissions`, `#ShellFeatures` |
| `pkg/agent/config/types.go` | `ToolLimits`, `DefaultToolLimits`, `MergeToolLimits`, `Permissions`, `Agent.Limits` |
| `pkg/agent/tools/limits/limits.go` | All current limit enforcement + per-invocation counters |
| `pkg/agent/tools/permissions/permissions.go` | Compile/authorize/callback adapters the limits system parallels |
| `pkg/agent/tools/permissions/shell.go` | Shell feature enforcement (permission side) |
| `pkg/agent/agents/cue.go:173-177,358-395` | Where both systems wire into agent construction and ADK callbacks |
| `pkg/agent/agents/session.go` | Session object, activity/status vocabulary |
| `pkg/agent/runtime/runtime.go:417-455` | `@agentic(permissions)`/`@agentic(limits)` decode paths |
| `pkg/agent/runtime/prompt_execution.go` | Invocation bookkeeping, interruption finalization |
| `pkg/agent/models/tokenizer.go` | Token counting (`HTTPTokenizer`) |
| `pkg/agent/tools/exec/exec.go`, `filtered.go` | In-handler limit checks and permission publication logic |
| `pkg/agent/tools/filesys/filesys.go` | `fs_read` full-read counting, discovered-path filtering |
| `pkg/agent/agents/context.go` | Context-injection batch/output accounting |
| `.veg/limits.cue` | Project limits config with migration TODOs |
| `.veg/agents.cue` | Agent definitions (permission example commented out) |
| `docs/agent/tool_permissions.md` | User-facing permission semantics |
| `docs/working/tool-call-permissions-{report,review,history}.md` | Permission system state, defects, evolution |
