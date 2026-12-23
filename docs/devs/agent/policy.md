# Agent policy internals

This document describes the implementation of `pkg/agent/policy`, its configuration and accounting boundaries, and its integration with ADK callbacks and tools. It describes the current code, not the earlier proposals in `docs/working/session-and-tool-*.md`.

For configuration examples and user-visible behavior, see [the user guide](../../user/agent/policy.md). For a package-oriented file map, see [`pkg/agent/policy/AGENTS.md`](../../../pkg/agent/policy/AGENTS.md).

## Contents

- [1. Architecture](#1-architecture)
- [2. Configuration and compilation](#2-configuration-and-compilation)
- [3. Verdicts and effect ownership](#3-verdicts-and-effect-ownership)
- [4. Enforcement flow](#4-enforcement-flow)
- [5. Limits](#5-limits)
- [6. Accounting](#6-accounting)
- [7. Permissions](#7-permissions)
- [8. Shell authorization](#8-shell-authorization)
- [9. Output trimming](#9-output-trimming)
- [10. Tokenizer](#10-tokenizer)
- [11. Invariants and edge cases](#11-invariants-and-edge-cases)
- [12. Changing the policy system](#12-changing-the-policy-system)
- [13. Source map](#13-source-map)

## 1. Architecture

The policy system consolidates limits, permissions, guidance, and trimming into one compiled rule set per agent. Its core design constraints are:

- **Compiled rules are immutable.** `policy.Compile` validates and compiles configuration before an agent runs. The resulting `*policy.Policy` has no runtime counters, session handle, database access, or policy mutex.
- **Checks are pure and idempotent.** A check consumes rules, a payload, and sometimes a `policy.Usage` snapshot. It returns a decision without fetching history, persisting events, or mutating the caller's payload.
- **Accounting has one owner.** The canonical session handle owns a `policy.Account`. It observes each event accepted by `AppendEvent` and rebuilds when the event set is replaced.
- **Effects live at integration boundaries.** ADK callback adapters, tool handlers, and the exec publication path apply denials, filtering, trimming, stopping, and environment publication. The check itself does not perform those effects.
- **Scopes stay separate.** Session, turn, step, tool call, and batch element have distinct meanings and limits. Tool result checks do not derive a remaining session budget by scanning history.

The package lives at `pkg/agent/policy`, rather than under `tools`, because it governs model and session activity as well as tool activity.

### Request and accounting flow

```text
CUE
  @agentic(policy) / Agent.policy
       |
       v
runtime.decodeAgentics -> config.Config / config.Agent
       |
       v
config.ResolvePolicy(project, agent)
  whole-policy selection + built-in limit defaults
       |
       v
policy.Compile(config.Policy, policy.Tokenizer())
  immutable limits + permissions + guidance + trim
       |
       v
agents.buildAgentWithPrompt
  one compiled pointer -> callbacks + filesystem tools + exec

session events --------------------------------------+
       |                                             |
       v                                             v
services/session.AppendEvent                 agents.Session.Usage
  accepted event -> Account.Observe              Account.Snapshot
  replaced history -> Account.Rebuild                  |
                                                      v
                                               pure limit checks
```

ADK callback contexts deliberately do not expose the session through `ctx.Session()`. Veg retains the canonical `session.Session` on `agents.Session.CanonicalSession` during prompt preparation. Callbacks close over the application session and read usage through that retained handle; they do not re-fetch the session by identity.

## 2. Configuration and compilation

### 2.1 CUE surface

`schemas/agentic/policy.cue` defines four peer groups:

```cue
#Policy: {
	limits:      #Limits
	permissions: #Permissions
	guidance:    #Guidance
	trim:        #Trim
}
```

The project block is tagged `@agentic(policy)`. `Agent.policy` in `schemas/agentic/agent.cue` uses the same definition. The runtime-wide tokenizer remains a separate top-level `@agentic(tokenizer)` block.

`runtime.decodeAgentics` decodes `policy` into `config.Config.Policy` and agent policy into `config.Agent.Policy`. Legacy `limits`, `guidance`, and `permissions` node kinds are errors; silently dropping them could turn a deny policy into unrestricted behavior.

### 2.2 Resolution

`config.ResolvePolicy(project, agent)` performs two distinct operations:

1. Select the project policy, or the agent policy when its pointer is non-nil. Agent policy replaces the complete project policy, including permissions, guidance, and trim.
2. Merge built-in limit defaults beneath the selected policy.

An explicitly empty agent policy therefore does not inherit project permissions. It receives built-in limit defaults and has no permission restrictions.

`config.MergeLimits` is field-based for limits only. Tool selector maps are copied and matching selector rules are merged per field. Default values are defined in `config.DefaultLimits`.

### 2.3 Validation and compiled representation

`policy.Compile` calls `config.ValidatePolicy`, compiles permissions, resolves trim inheritance, and builds limit and guidance selector maps. Invalid selectors, patterns, regular expressions, effects, and trim values fail agent construction.

The compiled object is:

```go
type Policy struct {
	truncator   Truncator
	limits      compiledLimits
	permissions compiledPermissions
	guidance    compiledGuidance
	trim        compiledTrim
}
```

The tokenizer may be nil. Permission checks remain operational without one; token-dependent checks skip trimming.

`ToolLimitConfig` and `ToolGuidanceConfig` use custom JSON codecs because their CUE representation is flat: default fields such as `maxOutputTokens` are siblings of selector fields such as `fs_read`. The codecs split those into `Limits`/`Guidance` and `Rules`. Malformed scalar values are errors, not omitted limits.

### 2.4 Selector order

`config.OrderedToolSelectors` supplies the shared order for limits and guidance:

```text
* -> fs_* -> fs_ro or fs_rw -> exact tool
```

Permission authorization uses the same broad-to-specific selector order but adds filesystem path specificity and strict-deny rules. Shell matching uses only `*` and `exec`.

Supported selectors are `*`, `fs_*`, `fs_ro`, `fs_rw`, `exec`, and the seven exact filesystem tool names. No arbitrary glob-like tool selector is accepted.

## 3. Verdicts and effect ownership

### 3.1 Vocabulary

`verdict.go` defines the common outcome vocabulary:

| Kind | Meaning | Typical consumer behavior |
| --- | --- | --- |
| `Allow` | Input is permitted. | Continue. |
| `Deny` | Input is refused. | Return a denied or limited tool outcome without executing it. |
| `Trim` | Input may be used after reduction. | Keep a token prefix or the first N requested calls. |
| `Stop` | The invocation should end. | Return a terminal model response containing the notice. |

A `Verdict` carries scope, limit, tool, resource, human-readable detail, composed notice, and trim paging fields. `Keep` is the retained token or call count; `Remaining` is the discarded count; `Offset` is the start of the next token or call page. `-1` means unchanged or unknown where applicable.

Permission decisions also have a resource-local `Decision` type with `Allowed`, `Filter`, and the matched rule. `BatchPlan` translates those decisions into kept indices, filtered requests, or whole-batch denial. It is a plan, not an applied mutation.

### 3.2 Boundary responsibilities

The division of responsibility is deliberate:

| Boundary | Owns |
| --- | --- |
| `BeforeAgent` | Turn admission result into model-visible stop content. |
| `AfterModel` | Terminal responses, response-part trimming, and dropping excess calls before execution. |
| `BeforeTool` | Verdict result maps and applying a filtered argument plan. |
| `AfterTool` | Merging filtered results and replacing oversized output with bounded output. |
| Tool handlers | Defense-in-depth batch checks and authorization of discovered paths. |
| Exec runner | Candidate environment execution, changed-path checks, and publication decisions. |
| Session service | Event acceptance, persistence, and accounting. |

The current architecture does not route every outcome through `AppendEvent`. Callback adapters shape model/tool outcomes before persistence; the session boundary owns the canonical event set and its accounting. This distinction matters when modifying the system: a check should still not persist or mutate payloads itself.

`agents.verdictResult` exposes `status: "denied"` for permissions and `status: "limited"` for limits, with scope, limit, tool, resource, and notice where available. `terminalResponse` sets `TurnComplete: true`.

## 4. Enforcement flow

`agents.buildAgentWithPrompt` compiles one policy and passes it to `buildTools` and `addCallbacks`.

### 4.1 BeforeAgent

`BeforeAgent` calls `CheckSession(sessionUsage(sess))`. The ordinary runner path has already appended the user event, so the current invocation is visible in usage. A non-Allow verdict becomes model-role content containing the notice.

`CheckSession` checks session turns, session steps, and session output tokens already consumed. Turn and pending response deltas are checked at model response time.

### 4.2 BeforeModel

`BeforeModel` injects project context; it is not a cumulative-limit check.

`injectProjectContext` selects relevant instruction files from the latest tool response, caps the read batch with `BatchSize`, reads through the normal filesystem policy, trims output, and appends a synthetic function call/response pair. Both events carry `CustomMetadata[policy.InjectedContextKey]` so accounting excludes them.

The injection uses `sess.CanonicalSession` and `sess.Service.AppendEvent`, not a fresh session lookup. It also appends the same pair to the already-assembled model request. Files beyond the batch cap produce `droppedCount` and an explanatory note.

### 4.3 AfterModel

The callback runs three operations in order:

1. `CheckModelResponse(res, usage)` checks complete-response session and turn aggregates. `Stop` returns a terminal response immediately.
2. `trimResponseParts` applies `step.maxOutputTokens` to each text part and inserts a notice after each shortened part.
3. `CheckParallelCalls` applies `step.maxToolCalls`; `trimResponseCalls` retains the first N calls and appends a notice. Dropped calls neither run nor enter normal history.

Partial responses bypass `CheckModelResponse`; finalized responses are checked once. Text and call trimmers copy the response/content structures rather than mutating the input in place.

### 4.4 BeforeTool

`CheckToolCall(tool, args, usage)` first evaluates batch size and cumulative tool-call limits, then builds a permission plan for the batch.

- Non-Allow verdicts return `verdictResult`; the tool does not execute.
- A strict permission denial rejects the entire batch.
- Filtered requests are removed using `ApplyBatchPlan`, with original indices and denied results recorded in arguments.
- If all requests are filtered, `BeforeTool` returns the complete filtered result immediately.

This argument-map mutation belongs to the callback, not to `planBatch`.

### 4.5 AfterTool

The callback first calls `MergeFilteredResults`, restoring denied entries and original indices. It then calls `trimToolResult`, the final output bound before the result enters model history.

Tool errors propagate without permission merging or trimming.

## 5. Limits

### 5.1 Scope semantics

| Scope | Configuration | Enforcement |
| --- | --- | --- |
| Session | Turns, steps, output tokens, completed call/response pairs | `CheckSession`, `CheckModelResponse` |
| Turn | Steps, output tokens, completed call/response pairs | `CheckModelResponse`, `CheckToolLimits` |
| Step | Parallel calls per response, tokens per text part | `CheckParallelCalls`, `LimitText` |
| Tools | Calls per tool per turn, batch cardinality, result tokens | `CheckToolLimits`, `CheckToolResult`, tool-local helpers |

`allowed(n, max)` treats nil and negative values as unlimited. Validation permits only `-1` or greater. Consequently `0` is an actual zero cap.

Session and turn output tokens use provider metadata. Step and tool output limits use the configured `Truncator`; these are separate measurements and are not subtracted from each other.

### 5.2 Tool selector resolution

`toolLimits` begins with the tools-scope default fields, then overlays configured selectors from broad to specific. Only non-nil fields override inherited values. This is field inheritance, not the permission algorithm's matched-pattern competition.

`BatchSize` returns the permitted prefix length for context injection. `CheckBatch(tool, n, usage)` delegates to `CheckToolLimits(tool, n, usage)` and returns a `Verdict`; batch handlers pass their session usage snapshot and return a `*policy.VerdictError` (recoverable with `errors.As`) when refused, while `BeforeTool` returns `CheckToolCall` verdicts through `verdictResult`.

### 5.3 Response admission

`ResponseUsage` computes the not-yet-committed response delta:

- nil and partial responses contribute zero;
- every other response contributes one step;
- candidate plus thought tokens come from `UsageMetadata`.

`CheckModelResponse` adds this delta to committed session/turn usage. It separately counts pending function calls in the response for the session call cap because pending calls have no function responses yet.

### 5.4 Tool-call checks

`CheckToolLimits` evaluates:

1. Batch length against the resolved `maxBatchSize`.
2. `u.Turn.ToolCalls[tool] + 1` against per-tool `maxToolCalls`.
3. `u.Turn.Calls + 1` against `turn.maxToolCalls`.

The plus-one is required because the current call has not completed and therefore is absent from accounting.

Parallel calls in one response see the same completed-pair snapshot. A burst can overshoot per-tool and turn pair caps until the next response; `step.maxToolCalls` is the actual burst bound.

## 6. Accounting

### 6.1 Ownership and concurrency

`services/session.localSession` owns `*policy.Account`. `appendEvent` observes an event after local acceptance at the `AppendEvent` boundary. On first use it rebuilds from existing events before observing the new event, avoiding double counting.

`replace` rebuilds the account when a complete event set is loaded, cloned, or spliced. A nil event slice means events were not loaded and leaves existing accounting intact.

`Account` has its own mutex; `localSession` separately protects its account pointer and session fields. `Snapshot` deep-copies per-tool maps. `sessionView.Usage` forwards to the canonical session so filtered event views do not produce different usage.

Compile-time assertions require both `localSession` and `sessionView` to implement the internal `usageReader` interface. `agents.UsageReader` is the cross-package read interface.

### 6.2 Event folding

`EventDelta` is a pure event-to-`ScopeUsage` function. `FoldEvent` adds invocation context and returns a new usage value without aliasing caller maps.

| Event | Contribution |
| --- | --- |
| Nil, partial, or injected context | Nothing. |
| First user text event in an invocation | One turn in session and current-turn usage; no step. |
| Non-user model content with text, thinking, or function calls | One step per event/model round trip. |
| Function response | One completed call and one per-tool call; no step. |
| Usage metadata | Candidate tokens plus thought tokens. |

Function calls are counted only when their responses arrive. A model response containing text and multiple calls is still one step.

`FoldState` tracks the current invocation and whether its user turn has been counted. A new non-empty invocation ID resets turn-scoped usage but retains session usage. Multiple stored user text events for one invocation count as one turn.

`Rebuild(events)` and repeated `Observe(event)` must produce the same snapshot for the same ordered event set. The accounting invariant tests explicitly compare these paths.

### 6.3 Injected context

`InjectedContextKey` is `"veg.injectedContext"`. The tag survives persistence in event custom metadata. `IsInjectedContextEvent` deliberately accepts boolean true, case-insensitive string `"true"`, and nonzero integer/float forms to avoid silently billing injected reads after different JSON encodings.

A missing or unrecognized tag would count Veg's synthetic call as a model step and its response as a tool call, so this is a load-bearing accounting boundary.

## 7. Permissions

### 7.1 Governed versus unrestricted tools

A permission selector participates only when it has patterns. `compiledPermissions.governed(tool)` asks whether any applicable selector has patterns.

- Ungoverned tools are allowed, regardless of unrelated selectors.
- Governed tools deny unmatched resources.
- Exec features are checked even when exec has no patterns, but features alone do not arm command-pattern matching.

An empty selector with no patterns therefore does not deny its tool.

### 7.2 Filesystem algorithm

`Authorize` normalizes a filesystem resource with `NormalizePath`: backslashes become slashes and `path.Clean` is applied. Empty and NUL-containing paths are rejected.

Applicable selectors are visited broad to specific. For each match:

1. Compute specificity as the number of path components other than `**`.
2. Discard all lower-specificity matches when a deeper match is found.
3. In the selected tier, strict deny dominates.
4. Otherwise the later allow/filter match wins, giving selector order and pattern order their effect.
5. If nothing matched, apply the synthetic `<unmatched>` strict denial.

`deny` is normalized to `deny-strict` during compilation. `deny-filter` sets both `Allowed=false` and `Filter=true`.

`FilterPaths` handles paths discovered by list, glob, and grep. Filterable denials are omitted and recorded; a strict denial rejects the operation.

### 7.3 Batch planning and transport

`planBatch` requires `requests []any` for governed built-in tools and selects the resource field by tool:

| Tool | Field |
| --- | --- |
| `exec` | `script` |
| `fs_glob` | `glob` |
| Other governed filesystem tools | `path` |

Malformed request locations become strict permission denials rather than being ignored.

`ApplyBatchPlan` keeps allowed requests, records `permissionOriginalIndex`, and stashes denied request maps on the first retained request. `MergeFilteredResults` later restores original indices, appends denied results, insertion-sorts by index, and sets counts and `permission: "filtered"`.

The stash passes through ADK JSON conversion, so indices can return as `float64`. `asInt` and `deniedRequests` normalize both original Go shapes and JSON-decoded shapes. Preserve this tolerance when changing batch transport.

### 7.4 Post-exec filesystem authorization

`AuthorizeExecPaths` checks every changed path against `fs_write`, `fs_edit`, and `fs_del`, stopping at the first denial for a path. All three must allow publication. The reported decision is relabeled as tool `exec`.

The normal exec path runs the whole batch in a candidate environment and denies publication of all changes if any changed path is denied. If any filter rule exists anywhere in the permission policy, `execFiltered` runs scripts one at a time, publishes allowed candidates, and stops on the first denied change. Later requests remain `not_run`.

`EnforceFSPermissions` defaults true; `exec.enforceFSPermissions: false` bypasses these changed-path checks.

## 8. Shell authorization

`shell.go` parses scripts using `mvdan.cc/sh/v3/syntax`. Parse errors and disabled features are returned as errors to `Authorize`, which turns them into strict denials with the synthetic `<invalid shell script>` rule.

Feature validation walks the syntax tree before command authorization. It covers redirects, heredocs, pipelines, AND/OR lists, substitutions, subshells/groups, control flow, functions, arithmetic, parameter expansion, evaluation commands, background statements, and multi-statement sequences. Function body blocks are tracked separately so `allowFunctions` does not accidentally require `allowSubshells` for the function's brace body.

After validation, binary pipeline and AND/OR expressions are recursively split. Each printable command must independently pass `authorizeExec`. Other constructs remain intact for matching.

Exec precedence has no path specificity:

1. Visit `*`, then `exec`.
2. Any matching strict deny returns immediately.
3. Otherwise the last matching allow/filter rule wins.
4. No match under a governed policy is denied.

Patterns match the printer's normalized command string, not necessarily the original source bytes.

## 9. Output trimming

### 9.1 Pure policy checks

`CheckToolResult` evaluates two possible token prefixes:

- resolved `tools.maxOutputTokens`;
- resolved `TrimSpec("tools").First`.

The smaller retained token count wins when both trim the text. It returns `Trim` with `Keep`, `Remaining`, `Offset`, detail, and notice. It does not change the text.

`resolveTrim` visits session, turn, step, tools and carries the latest configured spec downward. `TrimSpec` exposes the inherited result. Only the tools trim spec is consumed by `CheckToolResult`; turn and session do not independently trim aggregate history.

`TrimTokens` applies a verdict's prefix through the truncator. Nil truncators, negative keep counts, and truncation errors return the original text.

`LimitItemOutput` and `LimitText` are convenience APIs returning `OutputResult{Content, Notice, Original, Kept}`. `LimitText` uses `step.maxOutputTokens` directly and does not consult the tools trim spec.

### 9.2 Structured tool results

`agents.trimToolResult` owns result shaping:

- For `results` items, inspect `content`, `output`, `stdout`, and `stderr` independently.
- Copy each item before modifying it.
- Apply `CheckToolResult` and `TrimTokens`, adding `truncated` and `note`.
- Run `boundItemAggregate` so multiple fields cannot each retain a full cap.
- For flat results without `results`, measure the JSON encoding and apply `applyResultTrim`.

The aggregate field pass shares one token budget in field order. Once a field exceeds the remaining budget, it is trimmed and the budget becomes zero.

A flat trimmed JSON string is decoded back into a map only if it remains valid JSON. Otherwise the original map is copied and the trimmed text is placed in `content`.

For trimmed `content`, `markTruncatedAtLine` computes `startLine + keptLines - 1`, stores `truncatedAtLine`, and appends the next `startLine` to the note. `startLine` is read with JSON-number-tolerant `asInt`.

### 9.3 Notices

`policy.notice` is the single limit notice formatter:

```text
limit exceeded (<limit>): <detail>. <configured guidance>
```

Guidance is configuration, not a built-in fallback sentence. Session/turn special fields resolve directly; tool guidance starts with tools defaults and overlays broad-to-specific selectors.

Permission text is separate: `DenialMessage` includes tool, resource, matched effect/pattern, optional detail, and recovery guidance.

## 10. Tokenizer

`tokenizer.go` owns a process-wide `Truncator` behind an RW mutex. This singleton is separate from immutable per-agent policy state. `buildAgentWithPrompt` passes `policy.Tokenizer()` to each compile.

Providers:

- `local` constructs `models.NewLocalTokenizer` with an optional explicit encoding; default configuration uses `o200k_base`.
- `http` resolves a configured model, uses its ID, base URL or explicit endpoint, and header configuration.

Unknown providers and unresolved HTTP models fail configuration. Token counting failures produce zero from `CountTokens`; truncation failures leave output unchanged. Token limits therefore depend on a functioning truncator and are not a byte-based hard security boundary.

## 11. Invariants and edge cases

Preserve these behaviors when changing the implementation:

- The first prompt under `session.maxTurns: 1` is admitted; the next is stopped.
- A complete model response contributes one step regardless of text/thinking/call part count.
- A function response contributes one completed pair and no additional step.
- Pending calls count toward session call admission before execution; completed pairs count afterward, not both for the same committed usage state.
- Partial events and responses do not contribute usage.
- Injected project context contributes no turns, steps, calls, or tokens.
- Turn counters reset on invocation change; session counters do not.
- Rebuilding from persisted history matches observing the same events live.
- Usage snapshots and folded values do not alias internal per-tool maps.
- A permission selector for one tool does not govern another.
- Features-only exec configuration checks syntax without creating a command allowlist.
- Strict permission denial does not partially mutate or execute a batch.
- Filtered results retain original order and indices after JSON round trips.
- Every decomposed shell command must pass independently.
- Post-exec non-publication is not rollback and does not undo external effects.
- Only changes under the compared working directory participate in post-exec checks.
- Sub-agents and agents used as tools are currently built without the parent's session handle. Their callback usage reads zero; they still receive compiled rules and tool-local checks.

## 12. Changing the policy system

### 12.1 Configuration changes

Update together:

1. `schemas/agentic/policy.cue` and any consuming `.veg` configuration.
2. `pkg/agent/config/policy.go` types, validation, resolution, and flat-map JSON codecs.
3. `pkg/agent/policy/compile.go` for new compiled state or inheritance.
4. Relevant checks and their boundary adapters.
5. User and developer documentation.

Keep scope order `session`, `turn`, `step`, `tools` consistent across schema, Go types, and docs. Preserve the distinction between omission/inheritance, `-1` unlimited, and `0` zero cap.

### 12.2 Check changes

Checks should remain functions of compiled rules and explicit inputs. Do not add a session service, `agent.Context`, mutable invocation counters, or payload shaping to `Policy`.

If an outcome needs a new effect, add the verdict data required to describe it and apply the effect in the appropriate callback/tool/session boundary. Keep input mutation out of the check.

When changing accounting, update both `ResponseUsage` for pending responses and `EventDelta`/`FoldEvent` for committed events. Test the boundary between them to prevent gaps and double counting.

### 12.3 Tests

Package tests are organized by behavior:

| Test file | Focus |
| --- | --- |
| `limits_test.go` | Scope checks, selectors, notices, output prefixes, parallel-call behavior. |
| `permissions_test.go` | Compilation, overrides, batch plans, filtering, result merging. |
| `precedence_test.go` | Path specificity, selector order, normalization, strict denial. |
| `scope_test.go` | Tool isolation and features-only behavior. |
| `shell_test.go` | Shell parsing, features, decomposition, command precedence. |
| `accounting_test.go` | Event deltas, folding, account behavior, tokenizer integration. |
| `accounting_invariants_test.go` | Turn deduplication/reset, injected tags, rebuild equivalence. |
| `trim_test.go` | Token trimming and passthrough cases. |

Callback and result-shape tests live under `pkg/agent/agents`; exec publication tests under `pkg/agent/tools/exec`; session accounting boundary tests under `pkg/agent/services/session`.

Use the repository's primary validation command after changes:

```sh
veg env sync veg-cli-local
```

For focused iteration, run the relevant Go package tests before full validation. Race coverage is especially important when changing `Account`, `localSession`, or the process-wide tokenizer.

## 13. Source map

| Path | Responsibility |
| --- | --- |
| `schemas/agentic/policy.cue` | Canonical CUE configuration schema. |
| `pkg/agent/config/policy.go` | Go config types, defaults, resolution, JSON codecs, validation. |
| `pkg/agent/config/types.go` | Config/agent ownership, permission config types. |
| `pkg/agent/runtime/backfill.go` | `@agentic` decoding and legacy-kind rejection. |
| `pkg/agent/policy/compile.go` | Immutable compiled policy and trim inheritance. |
| `pkg/agent/policy/verdict.go` | Verdict and usage data model. |
| `pkg/agent/policy/limits.go` | Pure limit checks and tool-local output helpers. |
| `pkg/agent/policy/permissions.go` | Permission compilation, authorization, batch planning/merging. |
| `pkg/agent/policy/shell.go` | Shell feature validation and command decomposition. |
| `pkg/agent/policy/guidance.go` | Guidance resolution, notice formatting, token trim application. |
| `pkg/agent/policy/accounting.go` | Event fold and concurrency-safe account. |
| `pkg/agent/policy/tokenizer.go` | Runtime-wide tokenizer selection. |
| `pkg/agent/agents/cue.go` | Per-agent compile, tool wiring, ADK callback adapters. |
| `pkg/agent/agents/outcomes.go` | Verdict result shaping and output/call trimming effects. |
| `pkg/agent/agents/context.go` | Policy-aware project context injection. |
| `pkg/agent/agents/session.go` | Retained canonical handle and usage reader. |
| `pkg/agent/services/session/session.go` | Account ownership on accepted/replaced event history. |
| `pkg/agent/tools/filesys/filesys.go` | Handler batch checks and discovered-path permission checks. |
| `pkg/agent/tools/exec/exec.go` | Exec execution and candidate publication. |
| `pkg/agent/tools/exec/filtered.go` | One-at-a-time filtered exec publication. |
