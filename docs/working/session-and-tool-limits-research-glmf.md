# Session and tool limits: research report

## Purpose and scope

Investigation only — no implementation design for limits in this document. It
records (1) the new tool-permission system from `cfb64d0`, (2) the existing
tool-output limit system it must coexist with, (3) the ADK execution machinery
where session/turn limits must land, and (4) the schema sketch in the current
HEAD (`9432db4`) that motivates the work.

Two commits matter:

- `cfb64d0` (feat): tool call permissions — landed system.
- `9432db4` (human): sketch idea and first prompt — added `limits?: #Limits` and
  a pseudo-CUE sketch to `schemas/agentic/agent.cue`.

## Current schema sketch (HEAD, not yet wired)

`schemas/agentic/agent.cue` (added in `9432db4`, after the permissions block):

```cue
// Replaces the project defaults when present, including with an empty map.
limits?: #Limits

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

		// per-event limits (message, thinking, toolcall)
		event: #UnitLimits
	}

	// tool limits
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

The `[string]~(tool,_)` selector syntax matches the `#Permissions` map shape in
the same file — the human intends limits selectors to mirror permission
selectors. Open textual notes already in the tree: values are bytes today and
"need to change to tokens"; `outputLimits` key naming; `TODO: calls: { ... }`.

```cue
// existing permissions, same file, for reference
#PermissionEffect: "allow" | "deny" | "deny-strict" | "deny-filter"
#Permissions: {
	[string]~(tool,_): { patterns: [...[string, #PermissionEffect]] }
	exec: {
		features?:             #ShellFeatures
		enforceFSPermissions?: bool
	}
}
```

## Permission system (landed, cfb64d0)

### Files

| File | Role |
| --- | --- |
| `pkg/agent/config/types.go` | `Permissions`, `ToolPermissions`, `PermissionPattern`, `ExecFeatures`, `ToolLimits`, `MergeToolLimits`, `DefaultToolLimits` |
| `schemas/agentic/agent.cue` | `#Permissions`, `#PermissionEffect`, `#ShellFeatures` |
| `pkg/agent/tools/permissions/permissions.go` | `Compile`, `Policy.Authorize`, `GuardToolCall`, `MergeFilteredResults`, `FilterPaths`, `AuthorizeExecPaths` |
| `pkg/agent/tools/permissions/shell.go` | shell parse via `mvdan.cc/sh/v3/syntax`, feature enforcement, command decomposition |
| `pkg/agent/agents/cue.go` | per-agent compile + ADK callback wiring (`addCallbacks`, lines ~316-401) |
| `pkg/agent/tools/exec/{exec,filtered}.go` | post-exec changed-path authorization before `currEnv` publication |
| `pkg/agent/tools/filesys/filesys.go` | list/glob/grep discovered-path filtering |
| `.veg/agents.cue`, `.veg/limits.cue` | project config examples |

Docs: `docs/agent/tool_permissions.md` (user semantics),
`docs/working/tool-call-permissions-{history,report,review}.md`.

### Shape and mechanics

- Project-level: `permissions` map decoded from `@agentic(permissions)` nodes in
  `pkg/agent/runtime/runtime.go:420-424` into `config.Config.Permissions`.
- Agent-level: `Agent.Permissions *Permissions` replaces project defaults
  wholesale when present (including empty = unrestricted). No merge.
- `permissions.Compile(project, agent) (*Policy, error)` runs once per agent
  build in `buildAgentWithPrompt` (`pkg/agent/agents/cue.go:177-181`).
- Selectors: exact tool names, `*`, `fs_*`, `fs_ro`, `fs_rw`, `exec`. Patterns
  are `[pattern, effect]` pairs; fs globs are doublestar, exec patterns are Go
  regex. Effects: `allow`, `deny` (normalized to strict), `deny-strict`,
  `deny-filter`. `ask` is rejected at compile.
- Authorization is scoped: a tool with no applicable selector-with-patterns is
  unrestricted (`Policy.governed`). Exec features apply regardless of patterns.
- Batch tools: `BeforeToolCallback` → `policy.GuardToolCall(tool, args)` splits
  `requests` into kept/denied, stashes `permissionOriginalIndex`, then
  `AfterToolCallback` → `MergeFilteredResults` restores ordering and appends
  denied entries.
- exec: scripts parsed + feature-checked (`execCommands`), then per-command
  regex match. After execution, `resp.ChangedPaths` (enumerated in
  `pkg/agent/services/environ/dagger_exec.go`, `filesystemChanges`) are checked
  against `fs_write`/`fs_edit`/`fs_del` selectors (`AuthorizeExecPaths`);
  denial withholds `currEnv` publication.

### Enforcement points (ADK callbacks)

`pkg/agent/agents/cue.go`, `addCallbacks`:

```go
c.BeforeToolCallbacks  // policy.GuardToolCall + limits.GuardBatchArgs
c.AfterToolCallbacks   // policy.MergeFilteredResults + limits.GuardToolResult
c.AfterModelCallbacks  // limits.LimitToolCalls (drop excess calls)
c.Before/AfterAgentCallbacks // currently stubs (return nil, nil)
```

## Existing limits system (landed, older)

`pkg/agent/tools/limits/limits.go` — output/context bounding, global mutable
state, keyed by invocation.

```go
// config.ToolLimits
MaxToolCalls       int  // tool calls per model message (AfterModel drops excess)
MaxBatchRequests   int  // requests array size (BeforeTool)
MaxOutputBytes     int  // per-request output; overridden per tool by OutputLimits
MaxTurnOutputBytes int  // total tool output per invocation
MaxReadsPerTurn    int  // whole-file reads per invocation
OutputLimits       map[string]int  // per-tool override of MaxOutputBytes
Guidance           string          // appended to limit-exceeded notices
```

- Defaults: `config.DefaultToolLimits()` = 10 calls, 10 batch, 42000 bytes,
  250000 turn bytes, 10 reads, fs_read/exec 120000.
- Merge semantics: `MergeToolLimits(base, override)` — zero means unset (keeps
  base), negative disables, maps merge per key. Contrast with permissions:
  permissions replace, limits merge.
- Global resolution: `limits.Configure(config.MergeToolLimits(cfg.Limits,
  agt.Limits))` in `pkg/agent/agents/cue.go:177` and the commented
  `limits.Configure(cfg.Limits)` in `pkg/agent/runtime/runtime.go:455`.
  **Global process-wide mutex state** (`var limits`), not per-agent — a real
  constraint when two agents with different limits run concurrently.
- Turn counters: `turnFor(invocationID)` with LRU-ish pruning
  (`maxTrackedTurns = 128`, prune half). Keyed on ADK `ctx.InvocationID()`.
- Counting is byte-based (`len(output)`, JSON-marshaled result size). No token
  counting is wired; tokenizer exists but is disabled:
  `pkg/agent/models/tokenizer.go` (`HTTPTokenizer`, provider `/tokenize`
  endpoint) — the wiring call is commented out at
  `pkg/agent/runtime/runtime.go:273` and `limits.SetTokenizer` does not exist.
- Enforcement: tools call `limits.CheckBatch`, `limits.CheckItemOutput`,
  `limits.NoteFullRead` inline (e.g. `pkg/agent/tools/filesys/filesys.go:231,243,258,...`
  and `pkg/agent/tools/exec/exec.go` `execResultsFromResponse`). Callbacks call
  `limits.GuardBatchArgs` / `GuardToolResult` / `LimitToolCalls`.
- Overrun response shape: `map[string]any{"status": "error", "error": notice}`;
  the model never sees withheld content.

Project config: `.veg/limits.cue` with `@agentic(limits)` tag, decoded in
`pkg/agent/runtime/runtime.go:423-429` (`case "limits"`), merged into
`cfg.Limits`. `Agent.Limits ToolLimits` exists in `pkg/agent/config/types.go`.

## ADK execution machinery (what session/turn limits must hook)

ADK v2 source: `.extern/adk/` (module `google.golang.org/adk/v2`, replace
`./.extern/adk` in `go.mod`).

### Invocation and budget

- `runner.Runner.Run` is called at `pkg/agent/runtime/prompt_execution.go:131`
  with `agent.RunConfig{StreamingMode: agent.StreamingModeSSE}`. One `Run` call
  = one **invocation** = one user prompt processed to completion (possibly many
  model calls and tool loops).
- Model-call budget already exists in ADK:
  - `agent.RunConfig.MaxLLMCalls` (`.extern/adk/agent/run_config.go:67`) —
    default 500 (`DefaultMaxLLMCalls`,
    `.extern/adk/internal/agent/runconfig/limits.go:28`), env override
    `ADK_MAX_LLM_CALLS`, negative = unlimited, error is
    `agent.ErrLLMCallsLimitExceeded`.
  - Enforced at `.extern/adk/internal/llminternal/base_flow.go:1157` via
    `runconfig.FromContext(ctx).IncrementAndEnforceLLMCallsLimit()`.
  - veg does **not** set MaxLLMCalls today (`prompt_execution.go:131` passes
    only StreamingMode).
- Veg-specific invocation identity: `event.InvocationID` is collected in
  `executeAgent` (`prompt_execution.go:136-139`) and used as the limits turn
  key.

### Flow loop (the "step" unit)

`.extern/adk/internal/llminternal/base_flow.go`:

- `Flow.Run` (line 136) loops `f.runOneStep(ctx)` until a final response
  (`lastEvent.IsFinalResponse()`). This is the per-invocation
  model-call/tool-call loop. A "turn" in the sketch's sense maps to one
  iteration of this loop: one model response containing text parts, thinking
  parts, and function calls; tool call/resp pairs counted once.
- `maxConsecutiveThoughtOnlyTurns = 10` (line 134) is a hardcoded anti-spin
  guard for degenerate models — precedent for non-configurable safety limits.
- One-shot replacement hooks already exercised by veg:
  `BeforeModelCallbacks` (replace request), `AfterModelCallbacks` (replace
  `model.LLMResponse` — used by `LimitToolCalls`), `BeforeToolCallbacks`
  (replace args or short-circuit result), `AfterToolCallbacks` (replace
  result).
- `BeforeAgentCallbacks` / `AfterAgentCallbacks` exist on
  `llmagent.Config` (`pkg/agent/agents/cue.go:326,397`) and are currently
  no-ops. AfterAgent receives `*genai.Content` and can inject a final message.

### Session persistence

- Events are appended by the ADK runner into the veg session service:
  `pkg/agent/services/session/service.go:712` (`AppendEvent`), GORM-backed
  (`pkg/agent/services/session/gorm_datatypes.go`). Session records live per
  `(AppName, UserID, SessionID)`.
- Prompt queue: `pkg/agent/services/session/prompt_queue.go`
  (`CompletePrompt`, `FailPrompt`); runtime side in
  `pkg/agent/runtime/prompt_execution.go` (`executePrompt`, `executeAgent`).
- A session-level limit (maxTurns = user/assistant pairs) has no existing
  hook: nothing counts turns per session today. Candidate observation points:
  `executeAgent`'s event loop (`prompt_execution.go:131-163`), the session
  service (`pkg/agent/services/session/service.go`), or a
  Before/AfterAgent/BeforeModel callback keyed on `ctx.SessionID()`.

### Interrupt semantics

- `runCtx` cancellation (TUI stop) → `finalizeInterruptedPartials` /
  `finalizeInterruptedCalls` (`prompt_execution.go:167,254`). Any limit that
  aborts a run should reconcile with these paths so partial events are
  finalized rather than orphaned.

## Relationship: permissions vs limits vs new limits

| System | Question answered | Config | Scope | Merge semantics |
| --- | --- | --- | --- | --- |
| permissions | may this request/resource proceed | `permissions` | per tool/resource, per agent | agent replaces project |
| tool limits (existing) | how much output enters context | `limits` (ToolLimits) | per request/turn, global process state | agent merges over project, zero=unset, negative=off |
| session/turn limits (sketch) | how much work may happen | `limits` (#Limits) | per session / per turn / per event / per tool | undefined (new) |

Overlap to be resolved by the implementation:

- `maxToolCalls` exists in **both** `ToolLimits` (per message, AfterModel drop)
  and `#UnitLimits` (sketch, call/resp pairs). Same name, different counting
  unit.
- `maxBatchSize` (sketch) vs `MaxBatchRequests` (existing).
- `maxOutputTokens` (sketch) vs byte-based `MaxOutputBytes`/`OutputLimits` —
  the tokenizer (`pkg/agent/models/tokenizer.go`, `HTTPTokenizer.CountTokens`)
  is built but unwired (`pkg/agent/runtime/runtime.go:273` comment).
- Sketch has `tools.<selector>.limits` mirroring permission selectors
  (`*`, `fs_*`, `fs_ro`, `fs_rw`, `exec`, exact names) — existing per-tool
  output limits are only `OutputLimits map[string]int` keyed by exact tool
  name.

## Selector / decode infrastructure to reuse

- `@agentic(...)` tagged nodes: loaded as `r.Agentics` (value +
  `a.Veg.Agentic.Kind`/`.Name`), decoded per kind in
  `pkg/agent/runtime/runtime.go` (`BackfillAgentic`, switch at line ~352;
  `case "permissions"` at ~420, `case "limits"` at ~423). Adding a richer
  limits decode is a change inside `case "limits"`.
- Agent decode: `case "agent"` → `agentconfig.Agent` → `cfg.Agents[name]`.
- Compilation point mirrors permissions: `buildAgentWithPrompt` already calls
  `permissions.Compile` then `limits.Configure` — the natural site where a
  compiled limits policy would be created and passed into `addCallbacks` and
  tool constructors (tools currently pull limits via the global package state,
  not arguments).
- CUE validation of selectors/effects/patterns happens in Go
  (`permissions.Compile` returns per-rule errors with index and reason). The
  schema alone is permissive (`[string]~(tool,_)` is an open map).

## Test infrastructure

- Permissions: table-driven unit tests only, no ADK/Dagger integration.
  `pkg/agent/tools/permissions/{permissions,precedence,scope,shell}_test.go`,
  `pkg/agent/agents/permissions_test.go` (tests callbacks directly),
  `pkg/agent/config/permissions_test.go` (JSON decode). Exec runner is faked
  (`pkg/agent/tools/exec/exec_test.go` via `batchRunner`).
- Limits: `pkg/agent/tools/limits/limits_test.go`.
- Build validation: `veg env sync veg-cli-local` (see repo AGENTS.md).

## Known review findings on the landed permissions code

`docs/working/tool-call-permissions-review.md` (P1s, both since fixed per
commit log; worth reading for failure modes):

- features-only exec policy never reached `Authorize` through the callback —
  guard conditions at callback boundaries must be tested at the callback, not
  the method.
- map-order iteration made selector matching nondeterministic — fixed by
  ordered `selectorsFor` (`*` → `fs_*` → `fs_ro`/`fs_rw` → exact tool).

Any limits selector machinery will face the same two hazards.

## Hard facts summary for implementers

- Entry config: `.veg/*.cue` via `@agentic(limits)` / agent entries under
  `agents.<name>.limits`; schema lives in `schemas/agentic/agent.cue`.
- Go config types: `pkg/agent/config/types.go` (add alongside `ToolLimits`).
- Decode: `pkg/agent/runtime/runtime.go` `BackfillAgentic`.
- Compile/wire: `pkg/agent/agents/cue.go` (`buildAgentWithPrompt`,
  `addCallbacks`, `buildTools`).
- Global mutable limit state: `pkg/agent/tools/limits/limits.go` — turn
  counters keyed only by `ctx.InvocationID()`.
- Invocation loop and existing model-call budget: `.extern/adk/runner/runner.go`,
  `.extern/adk/internal/llminternal/base_flow.go` (`Flow.Run`, line 136;
  budget check line 1157), `.extern/adk/agent/run_config.go`
  (`MaxLLMCalls`, unset by veg at `pkg/agent/runtime/prompt_execution.go:131`).
- Session/event persistence: `pkg/agent/services/session/service.go`
  (`AppendEvent` line 712); prompt lifecycle in
  `pkg/agent/runtime/prompt_execution.go`.
- Byte→token: `pkg/agent/models/tokenizer.go` exists; no limits-side consumer.
- Callback hook inventory (all currently used as listed):
  BeforeModel (context injection), AfterModel (`LimitToolCalls`),
  BeforeTool (`GuardToolCall` + `GuardBatchArgs`), AfterTool
  (`MergeFilteredResults` + `GuardToolResult`), Before/AfterAgent (empty).
