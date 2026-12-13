# Tool-Call Permission System — Fused Design Report

## Executive summary

Add a small, ordered permission-policy layer for veg's built-in `fs_*` and `exec` tools. Project-wide rules come from the repository's `.veg` configuration and agent-specific rules are appended after them. Rules use doublestar globs for filesystem resources and Go regular expressions for exec scripts; the last matching rule wins.

The first implementation supports `allow`, `deny-strict`, and `deny-filter`; plain `deny` is an alias for `deny-strict`. Interactive `ask` is excluded rather than reserved as a partially supported effect. Missing permission configuration preserves today's allow-all behavior. Once a policy is configured, unmatched resources default to deny so an allowlist cannot accidentally become permissive and users must provide an explicit `*` catchall.

Permission checks run in ADK `BeforeToolCallbacks`, before any tool handler or Dagger mutation. `deny-strict` preserves all-or-nothing behavior: one denied request rejects the entire call. `deny-filter` applies the policy per request, removes denied items, and executes allowed items. Read-only tools additionally filter denied entries from Dagger's `list`, `grep`, and `glob` results. Denials return structured, model-visible tool results rather than panicking or terminating the session.

Exec requires a second authorization boundary. Its scripts are checked before execution, then Dagger returns the actual changed paths. The exec handler checks those paths against the resolved filesystem-mutation policy **before updating `currEnv`**. A denied result is not published to the session: `currEnv` remains unchanged and later tools continue using the previous environment. This is not a security sandbox or a rollback of external side effects; the command has already run by the time its filesystem changes are inspected.

The policy must be compiled once per agent and captured by that agent's callbacks and exec checker. It must not use package-global mutable state, so concurrently constructed agents and recursive subagents cannot overwrite one another's rules.

## 1. Scope and non-goals

### In scope

- Built-in `fs_read`, `fs_list`, `fs_glob`, `fs_grep`, `fs_edit`, `fs_write`, `fs_del`, and `exec`.
- Project defaults and per-agent overrides loaded from `$REPO/.veg`.
- Ordered `allow`, `deny-strict`, and `deny-filter` rules (`deny` means strict).
- Doublestar filesystem matching and Go regexp exec matching.
- Per-item preflight authorization of tool-call batches.
- Post-exec authorization of actual Dagger filesystem changes before session-state publication.
- Per-item strict denial or filtering at request, parallel-batch, and returned-result levels.
- Configuration, matcher, callback, exec, and environment tests.

### Out of scope for the first implementation

- Merging `$HOME/.veg` with `$REPO/.veg`.
- Interactive `ask`, saved approvals, or an approval database.
- Session-level rulesets and per-project persisted "allow always" decisions.
- Agent-as-tool, MCP, network, URL, or plugin permissions.
- Shell parsing or static prediction of paths a script might modify.
- Preventing network calls, subprocesses, secret access, mounts, or writes outside the compared directory.
- Rolling back already executed external side effects.
- Treating per-item filtering as rollback of denied exec side effects.

This is an authorization and session-publication layer, not a security boundary around arbitrary code execution.

## 2. Current implementation

### 2.1 Tool construction and callbacks

Built-in tools are constructed in `pkg/agent/agents/cue.go:buildTools` from `agt.Tools`. Filesystem handlers live in `pkg/agent/tools/filesys/filesys.go`; exec lives in `pkg/agent/tools/exec/exec.go`.

`addCallbacks` already provides the relevant interception points:

- `BeforeToolCallbacks` calls `limits.GuardBatchArgs` to bound batch size.
- `AfterToolCallbacks` calls `limits.GuardToolResult` to bound output entering the model context.
- `AfterModelCallbacks` calls `limits.LimitToolCalls` to bound calls in one model message.

The limits callback demonstrates the denial mechanism: returning a non-nil result from a before-tool callback short-circuits execution. Permission denial should use the same general result shape, for example:

```json
{
  "status": "error",
  "error": "permission denied: fs_write path .env matched deny rule .env*; choose an allowed path or ask the user to change the policy",
  "permission": "denied"
}
```

Messages should identify the tool, resource, and matched rule without including denied file contents. Guidance should help the model recover rather than repeatedly retrying the same call.

### 2.2 Request shapes

The filesystem and exec tools are batched. `BeforeToolCallbacks` receives `args` as `map[string]any`, with request entries under `args["requests"]`. Authorization therefore belongs in a common callback that understands these request shapes, not in eight independently implemented handler checks.

Resources are:

| Tool | Authorization resource |
| --- | --- |
| `fs_read` | each `requests[].path` |
| `fs_list` | each `requests[].path` |
| `fs_grep` | each `requests[].path` |
| `fs_glob` | each `requests[].glob` expression |
| `fs_edit` | each `requests[].path` |
| `fs_write` | each `requests[].path` |
| `fs_del` | each `requests[].path` |
| `exec` | each complete `requests[].script` |

For grep, `path` is the searched resource. `glob` is only a filter and must not grant or revoke access outside `path`.

`fs_glob` has no independent base path in its current API. Preflight matching against its glob expression remains necessary, but it is not sufficient: Dagger's returned paths must also be authorized and filtered. A future API with a static search root can make preflight authorization more precise.

Malformed or unexpected request shapes must fail closed in the permission layer. Normal function-tool validation remains authoritative for argument validity.

### 2.3 Configuration loading

`pkg/agent/config/types.go` contains `Config`, `Agent`, `ToolLimits`, and `MergeToolLimits`. Project configuration is loaded from the repository `.veg` package by `pkg/agent/runtime/runtime.go:ReadEnvConfig` through `agents.OldAgenticCUE`; newer `@agentic` values are handled by `BackfillAgentic`.

Permissions should follow the same project-configuration paths as limits. The common agent-construction path is `LoadAgent` / `buildAgentWithPrompt`, where both project config and the selected agent are available. Resolve the policy there and pass it into tool/callback construction.

Subagents and agents-as-tools are built recursively. Capturing an immutable resolved policy in each agent's closures ensures the correct policy follows each agent.

### 2.4 Environment versioning and exec

Environment mutations produce versioned environment URIs. The exec handler currently:

1. Reads `currEnv` from session state.
2. Calls `environ.Client().ExecBatch`.
3. Returns early on interruption or infrastructure error without changing `currEnv`.
4. Sets `currEnv` to `resp.NextUri` after success.

This existing commit point is the correct place for post-exec authorization.

`pkg/agent/services/environ/dagger_exec.go` already computes:

```go
working.Directory(".").Changes(base.Directory("."))
```

The current `hasFilesystemChanges` helper reduces added, modified, and removed paths to a boolean and excludes `stdout.txt` / `stderr.txt`, which are output transport rather than user edits. The underlying Dagger change set already contains exactly the information the exec authorization check needs.

### 2.5 Trusted internal reads

`injectProjectContext` directly invokes `ReadFilesForContext`, bypassing tool callbacks. For this phase these are trusted veg-internal reads of project-selected context, not model-selected tool calls. Keep them outside the tool-permission path, but do not route model-selected paths through this helper.

## 3. OpenCode reference and what to adopt

The OpenCode checkout under `.extern/opencode` separates configured policy, pending asks, replies, and saved approvals. Its newer internal representation uses ordered rules with an action, resource, and effect, with layered overrides and last-match-wins evaluation. Multiple resources resolve conservatively when combined.

Adopt only the small useful core:

- Ordered rule lists.
- Project and agent layers.
- Last matching rule wins.
- Filesystem resources and exec scripts use distinct matchers.
- Denials become ordinary tool failures with actionable reasons.
- Unverifiable authorization fails closed.

Do not port OpenCode's database, event bus, pending-request lifecycle, saved-always persistence, shell parser, wildcard language, or unrelated resource types in this pass.

OpenCode parses shell commands to infer touched resources. The Dagger change-set approach instead observes actual filesystem outcomes. It catches indirect writes, heredocs, and shell constructs without parsing, but necessarily detects changes after execution.

## 4. Configuration design

### 4.1 Ordered rules

Use slices, not CUE objects keyed by tool name. Rule order is semantic and must be represented directly.

```cue
package veg

// Applied to every agent.
permissions: [
  {tool: "fs_read",  pattern: "**",             effect: "allow"},
  {tool: "fs_*",    pattern: ".env*",          effect: "deny"},
  {tool: "fs_*",    pattern: ".git/**",        effect: "deny"},
  {tool: "fs_write", pattern: "docs/**",        effect: "allow"},
  {tool: "fs_edit",  pattern: "docs/**",        effect: "allow"},
  {tool: "exec",    pattern: `^(go test|veg )`, effect: "allow"},
  {tool: "exec",    pattern: `(?s).*`,          effect: "deny"},
]

agents: {
  reviewer: {
    // Appended after project rules; these win when both match.
    permissions: [
      {tool: "exec", pattern: `^git diff`, effect: "allow"},
    ]
  }
}
```

Suggested Go types in `pkg/agent/config/types.go`:

```go
type PermissionEffect string

const (
  PermissionAllow      PermissionEffect = "allow"
  PermissionDeny       PermissionEffect = "deny"        // alias for deny-strict
  PermissionDenyStrict PermissionEffect = "deny-strict"
  PermissionDenyFilter PermissionEffect = "deny-filter"
)

type PermissionRule struct {
  Tool    string          `json:"tool"`
  Pattern string          `json:"pattern"`
  Effect  PermissionEffect `json:"effect"`
}

type Config struct {
  // Existing fields...
  Permissions []PermissionRule `json:"permissions,omitempty"`
}

type Agent struct {
  // Existing fields...
  Permissions []PermissionRule `json:"permissions,omitempty"`
}
```

Project rules come first and agent rules are appended. Scan backward and stop at the first match. Agent rules therefore refine or override project rules without making list order ambiguous.

Construct the appended slice using fresh storage; do not append into a shared project backing array. The resolved runtime policy belongs in a callback/tool closure or dedicated runtime field, not in package-global state.

No shorthand config is needed initially. In particular, avoid parallel map-based and list-based representations with different precedence rules.

### 4.2 Defaults

- No project or agent permission rules: allow, preserving current behavior.
- At least one configured rule: an unmatched tool/resource pair denies.
- Unsupported tool types: unaffected; only the listed built-ins are governed.
- Invalid glob, regexp, tool selector, or effect: configuration error at policy construction.
- `ask`: rejected during validation; interactive approval is intentionally out of scope.
- `deny` is normalized to `deny-strict`; `deny-filter` is an explicit opt-in to per-item behavior.
- A configured policy should normally end with an explicit `{tool: "*", pattern: "*", effect: "deny-strict"}` catchall (with the appropriate exec regexp), even though unmatched resources already deny.

This gives existing projects a compatible rollout while making an explicitly configured policy safe by default.

### 4.3 Tool selectors

A rule's `tool` field supports:

- An exact built-in name such as `fs_write` or `exec`.
- `fs_*` for all supported filesystem tools.
- `*` for all supported built-ins; use `**` for a filesystem catchall and `(?s).*` for an exec catchall because the resource matchers differ.

Tool selection is separate from resource matching. An `fs_*` rule uses only doublestar against the filesystem resource; an `exec` rule uses only Go regexp against the script. Never silently apply a different matcher.

### 4.4 Filesystem matching and normalization

`github.com/bmatcuk/doublestar/v4` is already a direct dependency. Validate patterns during policy construction and use slash-separated matching at call time.

Normalize paths for matching only; do not resolve them against the host filesystem:

- Use `path.Clean` for environment paths.
- Remove a leading `./` through cleaning.
- Preserve absolute environment paths if the tools support them.
- Reject empty or malformed resources consistently with the underlying tools.
- Match repository/workspace-relative rules against normalized environment paths.

Examples include `docs/**`, `**/*.go`, `.env*`, and `.git/**`. Directory prefix behavior must be written explicitly as `dir/**`.

### 4.5 Exec matching

Compile every exec pattern with `regexp.Compile` when the policy is constructed. Match the complete script string with `MatchString`.

Go regexps are unanchored by default; users can write `^...$`. Scripts are multiline, so patterns intended to span newlines need `(?s)`, and line-oriented anchors need `(?m)`. Invalid patterns are configuration errors, not per-call failures. Glob syntax must never be interpreted as regexp syntax.

## 5. Runtime architecture

### 5.1 Policy package

Create `pkg/agent/tools/permissions` with no dependency on Cobra or the TUI. Its responsibilities are:

- Validate and compile project + agent rules once per agent.
- Normalize filesystem resources.
- Match exact tool names and `fs_*` selectors.
- Extract resources from callback argument maps.
- Return an allow/deny decision with the matched rule and offending resource.
- Authorize post-exec changed paths using the resolved filesystem policy.

Keep configuration decoding, matching, and ADK response formatting separable so the matcher can be tested without running agents or Dagger.

### 5.2 Preflight callback

Wire permission checking into `addCallbacks` before batch-limit checking:

```go
func(ctx agent.Context, t tool.Tool, args map[string]any) (map[string]any, error) {
  if result := policy.GuardToolCall(t.Name(), args); result != nil {
    return result, nil
  }
  return limits.GuardBatchArgs(t.Name(), args), nil
}
```

The actual implementation can use an interface or closure rather than this exact method signature. The important properties are:

- Evaluation occurs before the handler.
- Every request item is inspected before any item executes.
- Strict denial or malformed input rejects the whole batch; filter denial removes only that item.
- The model receives normal structured per-item outcomes and any strict denial.
- Configuration/authorization errors are distinguishable from ordinary tool output limits.

The common callback avoids duplicating policy across filesystem constructors. Typed extraction can decode only `requests` into small request structs or use careful map access; avoid lossy whole-argument conversions that hide malformed input.

### 5.3 Strict and filtered batches

Evaluate every request independently and retain its index and decision. Apply the strictest decision reached anywhere in the batch:

- Any `deny-strict` match rejects the entire call before execution, even if another item would be filterable or allowed.
- Otherwise, `deny-filter` removes only the denied request. Allowed requests keep their original order.
- If filtering removes every request, return a normal empty/filtered result with denied-resource metadata; do not invoke Dagger with an empty batch unless its contract explicitly supports that.
- Mixed results should report allowed and denied counts without exposing denied contents. Existing per-item result status conventions remain authoritative.

This per-item rule applies to the outer tool's `requests` batch and to any internal parallel execution. Do not reduce a parallel group to one allow/deny decision. Filter before scheduling work, and associate each result with its original request so filtering cannot reorder or misattribute output. Allowed mutations still use the existing single final environment publication for that tool call.

### 5.4 Read-result filtering

Request filtering alone cannot enforce rules on paths discovered by read-only operations. After Dagger returns, apply the same resolved policy to every returned resource:

- `fs_list`: filter denied directory entries by their full normalized path, not only the requested base path.
- `fs_grep`: filter matches by matched file path. Preserve the `path:line:match` association and apply result limits after permission filtering where practical.
- `fs_glob`: filter each matched path after Dagger evaluates the expression.
- `fs_read`: preflight path authorization is sufficient because results correspond directly to requested paths.

A `deny-strict` decision discovered in returned read results rejects the affected request's entire result without leaking any entries; a `deny-filter` decision removes only the denied entries. Implementation should use one shared result-path evaluator so list, grep, and glob cannot drift. Output filtering is an enforcement layer in addition to preflight, not a substitute for it.

### 5.5 No global active policy

Unlike the interim package-global limits configuration, permissions are greenfield and should start isolated. Compile the resolved policy once in `buildAgentWithPrompt`, pass it to `addCallbacks`, and pass a post-exec checker into `buildTools` / `exec.Exec`.

This prevents last-build-wins behavior when two agents with different policies share a process and ensures recursive agents use their own resolved configuration.

## 6. Exec post-execution edit enforcement

### 6.1 Return actual change metadata

Extend the internal environment response:

```go
type ExecBatchResponse struct {
  Results      []ExecResponse
  NextUri      string
  ChangedPaths []string
}
```

Refactor `hasFilesystemChanges` into a helper that enumerates added, modified, and removed paths, excludes exec redirect files, normalizes slash forms, and returns the complete set. `ExecBatch` can derive its existing boolean publication behavior from `len(ChangedPaths)`.

Keep this metadata internal to the Go response unless a concise summary is useful to the model. Authorization needs paths, not file contents.

If change enumeration fails, return an error. When filesystem mutation policy is enforced, never interpret "could not inspect" as "no changes" and never update `currEnv`.

### 6.2 Check before the session commit

After strict `ExecBatch` succeeds and before `ctx.State().Set("currEnv", resp.NextUri)`:

1. If there are no changed paths, continue normally.
2. Evaluate every changed path against the agent's resolved filesystem-mutation policy.
3. If all changes are allowed, update `currEnv` and return the normal exec result.
4. If any path is denied, leave `currEnv` unchanged and return a tool-level denial naming the offending paths.
5. If authorization or change inspection fails, leave `currEnv` unchanged and fail closed.

The checker must apply regardless of whether `fs_write`, `fs_edit`, or `fs_del` appears in the agent's exposed `tools` list. Exec can mutate independently of registered filesystem tools.

Apply the union of the mutation policies: a change is denied if the relevant resolved rules deny it for `fs_write`, `fs_edit`, or `fs_del`. This prevents configuring a write or delete denial while leaving exec as a bypass. There is no separate `guardEditPaths` list and no need to derive or snapshot guarded subtrees.

The check belongs in the exec handler through an injected pre-commit authorization hook, not generic `AfterToolCallbacks`: by the after-callback stage the handler has already committed `currEnv`.

### 6.3 Batch atomicity and filtered progression

`ExecBatch` executes scripts sequentially and currently returns one final `NextUri`. Strict post-exec denial retains the existing behavior: if any script creates a denied edit, no earlier script's environment result is retained by the session either, and the denial explicitly states that the batch's filesystem changes were not published.

Filtered exec requires per-item checkpoints. Extend the internal environment execution contract to return each executed request's result, changed paths, and candidate `NextUri`. After inspecting each item, advance `currEnv` only to the latest allowed candidate; denied candidates are never published. A denied item must not cause a later allowed item to execute on top of that denied candidate, because doing so would indirectly publish the denied changes.

Consequently, filtered exec executes allowed items while their post-exec changes are allowed, skips preflight-denied items, and stops scheduling subsequent scripts when an executed item is denied. Return per-item status and identify the last published environment. If the underlying batch API cannot expose per-item checkpoints, execute filtered requests as sequential single-item `ExecBatch` calls rather than claiming per-item filtering with only a final URI. Strict exec can continue using one batch and its final checkpoint.

### 6.4 What denial does and does not mean

Dagger may already have created an internal version by the time `ExecBatch` returns. Leaving `currEnv` unchanged withholds that version from subsequent session operations; it does not undo command execution.

A denied exec may already have:

- Made network requests.
- Started or signaled processes.
- Accessed available secrets.
- Written outside the compared directory.
- Modified external systems or mounts.

The check also detects actual content changes, not failed write attempts or writes that restore identical content. These are acceptable limits for outcome-based Dagger verification, but they must be documented. If exec can write outside `working.Directory(".")`, expand the diff boundary or explicitly document that gap.

## 7. Deferred interactive `ask`

`ask` is not accepted by configuration validation and has no runtime representation. Its approval lifecycle works differently from strict/filter authorization and is intentionally excluded; do not add partial callback, UI, persistence, or post-exec approval machinery for it.

## 8. File changes

| File | Change |
| --- | --- |
| `schemas/agentic/agent.cue` | Add optional ordered agent permission rules and schema definitions. |
| Project `.veg` CUE, optionally `.veg/permissions.cue` | Define project defaults and examples; use `@agentic(permissions)` where that loading path is supported. |
| `pkg/agent/config/types.go` | Add `PermissionRule`, effect type/constants, and project/agent fields. |
| `pkg/agent/runtime/runtime.go` | Add `permissions` to `BackfillAgentic` if tagged permission loading is included. |
| `pkg/agent/tools/permissions/permissions.go` | Compile, normalize, match, extract resources, and guard calls/changes. |
| `pkg/agent/tools/permissions/permissions_test.go` | Table-driven policy and preflight tests. |
| `pkg/agent/agents/cue.go` | Resolve project + agent policy per agent; wire per-item preflight, read-result filtering, and exec pre-commit checks. |
| `pkg/agent/tools/filesys/filesys.go` | Filter Dagger list/grep/glob results by discovered path while preserving result indices and metadata. |
| `pkg/agent/tools/exec/exec.go` | Authorize `ChangedPaths` before setting `currEnv`; support strict non-publication and filtered per-item checkpoints. |
| `pkg/agent/services/environ/dagger_exec.go` | Return normalized changed paths and per-item candidate environment URIs; fail on enumeration errors. |
| `pkg/agent/services/environ/dagger_exec_test.go` | Test change metadata and redirect exclusions. |
| `pkg/agent/tools/AGENTS.md` or relevant subsystem docs | Document configuration, semantics, and limitations. |

No TUI or session changes are needed until `ask` is implemented.

## 9. Test plan

### 9.1 Policy unit tests

- Empty policy preserves allow-all behavior.
- Configured unmatched resources deny.
- Project allow with agent deny override, and project deny with agent allow override.
- Last-match-wins in both directions.
- Exact tool selectors, `fs_*`, unsupported tools, invalid selectors, and invalid effects.
- Doublestar cases: `docs/**`, `**/*.go`, `.env*`, nested paths, `./` normalization, absolute paths, and malformed patterns.
- Exec regex cases: anchors, alternation, multiline scripts, `(?s)` / `(?m)`, invalid regex, and ensuring glob syntax is not treated as regexp syntax.
- Every filesystem request type, including grep path versus glob filter and glob-expression authorization.
- Mixed strict batches reject before execution; mixed filtered batches preserve allowed items and report denied items individually.
- Filtering every item avoids an empty Dagger invocation and returns explicit filtered outcomes.
- List, grep, and glob remove denied discovered paths; strict result denial leaks no entries.
- Result limits and original request/result indices remain correct after filtering.
- `ask` is rejected as an invalid effect.
- Malformed argument shapes fail closed.
- Denial results contain tool/resource/rule guidance without denied contents.
- Two agents built in one process retain independent policies.

### 9.2 Exec and environment tests

- Allowed command with no changes remains allowed.
- Allowed command making allowed changes updates `currEnv`.
- Allowed script making a denied filesystem change leaves `currEnv` unchanged.
- Denial result explicitly says changes were not published.
- Multiple strict scripts where a later script makes a denied edit publish none of the batch to the session.
- Filtered exec skips preflight-denied scripts and advances `currEnv` through allowed per-item checkpoints.
- A post-exec filtered denial publishes only earlier allowed checkpoints and never executes later scripts on denied state.
- Added, modified, and deleted paths are returned and normalized.
- Redirect-output-only changes are excluded.
- Change-enumeration failure does not publish.
- Exec mutation checks still apply when no filesystem mutation tools are registered.
- Interruption and cancellation retain their existing no-publication behavior.

### 9.3 Integration validation

Run focused Go tests for permissions, exec, and environment, then validate the repository with:

```sh
veg env sync veg-cli-local
```

Manually exercise a real `.veg` configuration through `veg agent chat`. CUE decoding, ADK callback short-circuit behavior, model-visible denial results, and session-state non-publication are integration boundaries not covered by matcher tests alone.

## 10. Implementation order

1. Add configuration types/schema/loading and ordered project + agent resolution.
2. Implement the pure compiled matcher and request-resource extraction with unit tests.
3. Wire per-agent preflight filtering and structured outcomes; add callback tests.
4. Add Dagger list/grep/glob discovered-path filtering and read-only tests.
5. Expose complete Dagger exec changed paths and per-item candidate environment URIs with focused environment tests.
6. Add the injected exec pre-commit filesystem check, strict no-publication tests, and filtered progression tests.
7. Document configuration and security limitations.
8. Run focused tests, manual TUI integration checks, and `veg env sync veg-cli-local`.

## 11. Resolved decisions

This fusion resolves the reports' main differences as follows:

| Question | Decision |
| --- | --- |
| Rule representation | Ordered `{tool, pattern, effect}` slices. |
| Agent override semantics | Append agent rules after project rules; last match wins. |
| Policy storage | Immutable per-agent closures, never a package-global active policy. |
| Initial effects | `allow`, `deny-strict`, and `deny-filter`; `deny` aliases strict; `ask` rejected and deferred entirely. |
| Empty-policy default | Allow for backward compatibility. |
| Configured-policy unmatched default | Deny; users should write an explicit `*` catchall and cannot opt into unmatched-allow. |
| Batch behavior | Strict batches reject as a group; filtered batches authorize and execute per item. |
| Read-only discovered paths | Filter Dagger list/grep/glob results as well as preflight requests. |
| Filtered exec progression | Publish only allowed per-item checkpoints; never build later work on denied state. |
| `fs_glob` resource | The current request's glob expression; a future search-root API can improve this. |
| `fs_grep` resource | Search `path`; `glob` is only a filter. |
| Exec edit protection | Actual Dagger changed paths, checked before `currEnv` publication. |
| Exec violation handling | Withhold the result from session state; do not claim rollback. |
| Guarded-path configuration | None; use the resolved write/edit/delete policy directly. |
| Internal project-context reads | Trusted internal reads, outside model tool authorization. |
| User-level config | Deferred; repository `.veg` only. |

## 12. Product decisions

Both former open decisions are resolved: `ask` is excluded because its lifecycle works differently and is not worth the initial complexity, and unmatched resources deny. There is no unmatched-allow compatibility option once a policy is configured. Users should deliberately add `*` catchall rules rather than being able to forget the fallback.

Strict versus filtered denial is explicit per rule, including per-item behavior in batches and read-result filtering. These semantics can proceed without further product decisions.
