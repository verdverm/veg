# Tool-call permission changes

## Scope and recommendation

Add a small, ordered permission policy for the built-in `fs_*` and `exec` tools. Load a project-wide default from `.veg` and append agent-specific rules, with the last matching rule winning. Use `github.com/bmatcuk/doublestar/v4` for filesystem resources and Go `regexp` for exec scripts. `ask` is reserved for later; for now an `ask` result must fail closed rather than execute.

Put permission evaluation in ADK `BeforeToolCallbacks`, not separately in every tool. Exec needs a second check after execution: Dagger must return the actual changed paths, and the session must not publish the resulting environment if any changed path violates the filesystem policy.

This is a policy layer, not a security sandbox. In particular, the initial exec implementation cannot prevent a denied command from performing network or other side effects before a filesystem change is discovered. Its environment/result is withheld, not time-traveled away.

## Current implementation

### Configuration and construction

- `pkg/agent/config/types.go` defines `Config`, `Agent`, and the existing global/per-agent `ToolLimits` pattern. There is no permission configuration.
- `pkg/agent/runtime/runtime.go:ReadEnvConfig` loads the repository `.veg` package through `agents.OldAgenticCUE`. User configuration is not merged, matching the requested scope.
- `pkg/agent/agents/cue.go:LoadAgent` is the common point for applying global agent defaults. `buildAgentWithPrompt` already merges limits there.
- `pkg/agent/agents/cue.go:buildTools` constructs the relevant tools: `fs_read`, `fs_list`, `fs_glob`, `fs_grep`, `fs_edit`, `fs_write`, `fs_del`, and `exec`.
- `pkg/agent/agents/cue.go:addCallbacks` already has `BeforeToolCallbacks` for batch limits and `AfterToolCallbacks` for output limits. Permission checks belong before the batch guard or alongside it in the same callback chain.
- Subagents and agents-as-tools are constructed recursively, so a resolved policy captured by each agent's callbacks will follow that agent rather than leak through a package-global setting.

### Tool behavior

- All filesystem tools in `pkg/agent/tools/filesys/filesys.go` use batch `requests`. Paths are `path` for read/list/grep/edit/write/delete and `glob` for glob.
- `pkg/agent/tools/exec/exec.go` takes `requests[].script`, executes scripts sequentially, and writes `resp.NextUri` into `ctx.State()["currEnv"]` only after `ExecBatch` succeeds.
- `pkg/agent/services/environ/dagger_exec.go` already computes `working.Directory(".").Changes(base.Directory("."))` after exec. Its current `hasFilesystemChanges` only reduces that information to a boolean; the underlying change paths are exactly what post-exec permission checks need.
- Existing interrupted/non-publishing behavior is useful: if `currEnv` is not updated, later tools keep using the previous environment. The denied exec result should explicitly say that its changes were discarded/not published.
- `injectProjectContext` in `pkg/agent/agents/context.go` directly calls `ReadFilesForContext`; it bypasses tool callbacks. Decide explicitly whether automatic context reads are trusted internal reads (recommended for this phase) or should be authorized separately. Do not accidentally give model-selected paths a bypass through this helper.

## OpenCode findings

The checkout under `.extern/opencode` has both a legacy config shape and a newer internal representation:

- Legacy config supports `allow`, `deny`, and `ask`, either as one action or per-resource patterns (`packages/core/src/v1/config/permission.ts`).
- Migration converts these to ordered `{ action, resource, effect }` rules (`packages/core/src/v1/config/migrate.ts`).
- Evaluation is last-match-wins, with layered overrides; absent rules default to `ask` (`packages/core/src/permission/policy.ts`). Multiple resources combine as `deny > ask > allow`.
- The service separates configured policy, saved approvals, pending asks, and replies (`packages/core/src/permission.ts`). That machinery is unnecessary for allow/deny-only scope.
- OpenCode's shell permissions also analyze paths touched by shell commands. The proposed Dagger change-set check is simpler and observes actual changes, but it is necessarily after execution.

Adopt the small ordered-rule core, not OpenCode's database, event bus, pending-request lifecycle, or wildcard language.

## Proposed configuration

Use slices rather than CUE objects for rules. Rule order is semantic, and map/object ordering should not be relied upon.

```cue
package veg

// Project defaults for every agent.
permissions: [
  { tool: "fs_read",  pattern: "**",          effect: "allow" },
  { tool: "fs_*",    pattern: ".env*",       effect: "deny" },
  { tool: "fs_*",    pattern: ".git/**",     effect: "deny" },
  { tool: "fs_write", pattern: "docs/**",     effect: "allow" },
  { tool: "exec",    pattern: `^(go test|veg )`, effect: "allow" },
  { tool: "exec",    pattern: `(?s).*`,       effect: "deny" },
]

agents: {
  reviewer: {
    // Appended after project rules; last match wins.
    permissions: [
      { tool: "exec", pattern: `^git diff`, effect: "allow" },
    ]
  }
}
```

Suggested Go types in `pkg/agent/config/types.go`:

```go
type PermissionRule struct {
    Tool    string `json:"tool"`
    Pattern string `json:"pattern"`
    Effect  string `json:"effect"` // "allow" or "deny" now
}

type Config struct {
    // ...
    Permissions []PermissionRule `json:"permissions"`
}

type Agent struct {
    // ...
    Permissions []PermissionRule `json:"permissions"`
}
```

`LoadAgent` should resolve `append(copyOfGlobal, agt.Permissions...)` into a separate runtime field or pass the resolved slice into callback construction. Avoid mutating shared backing arrays. Do not use a package-global active policy: concurrent agents/sessions must remain isolated.

An optional shorthand such as `permissions: { exec: "deny" }` can be added later, but it should not complicate the first implementation. Likewise `ask` should be rejected during validation until interactive approval exists, or treated as deny if accepted for forward compatibility.

### Rule semantics

1. Only configured built-ins are governed. Agent-as-tool and MCP permissions are out of scope.
2. Concatenate project then agent rules and scan from the end. First match while scanning backward determines the result.
3. `tool` is either an exact built-in name or `fs_*` (optionally `*` for all supported built-ins). Keep this matching separate from resource matching.
4. For `fs_*`, call `doublestar.Match(pattern, resource)` with slash-separated paths. Validate patterns once when constructing the policy. `doublestar` v4 is already a direct dependency.
5. For `exec`, compile every pattern with `regexp.Compile` during policy construction and use `MatchString` on the complete script. Go regexp is unanchored by default; users can write `^...$`. Use `(?s)` when a pattern should span newlines. Invalid patterns are configuration errors, not per-call errors.
6. Missing policy should preserve current behavior (`allow`) for this rollout. Once a policy is configured, unmatched resources should default to `deny`; this avoids an allowlist accidentally becoming permissive. An alternative compatibility-first rollout can default unmatched to allow, but that should be an explicit product decision.
7. Do not silently fall back to another matcher. An fs rule uses only doublestar and an exec rule uses only regexp.
8. A batch is not partially executed when a preflight item is denied. Return an error/result before any Dagger mutation. Denial responses should identify the tool and resource and may include the matched rule, but must not dump denied file contents.

### Filesystem resources

Normalize only for matching, without resolving against the host filesystem:

- use `path.Clean` for Dagger's slash-separated environment paths;
- remove a leading `./`;
- preserve a leading `/` if absolute environment paths are supported;
- reject empty paths where the underlying tool would reject them.

Use these request resources:

| Tool | Preflight resource |
| --- | --- |
| `fs_read` | each `requests[].path` |
| `fs_list` | each `requests[].path` |
| `fs_grep` | each `requests[].path`; `glob` is a filter, not a path to authorize |
| `fs_edit`, `fs_write`, `fs_del` | each `requests[].path` |
| `fs_glob` | requires an explicit scope decision (below) |

`fs_glob` has no independent base path. Matching permission rules against the glob expression is simple but conflates a search pattern with a resource. Prefer adding/interpreting a static base directory for authorization and deny when it cannot be determined safely; alternatively document that `pattern` matches the glob expression itself. Do not authorize every returned path only after execution while claiming all fs checks are preflight.

For grep, a denied `glob` filter should not grant or revoke access outside `path`; path permission controls access, while the filter only narrows search.

## Exec and post-exec edit enforcement

### Preflight

Every script in `exec.requests` is checked with the compiled Go regexes before calling `environ.Client().ExecBatch`. A single denied script rejects the whole batch before execution. This preserves the tool's sequential, single-publication model.

### Changed-path API

Extend the environment API so exec returns change metadata, rather than exposing only `hasFilesystemChanges`:

```go
type ExecBatchResponse struct {
    // existing fields ...
    ChangedPaths []string
}
```

In `pkg/agent/services/environ/dagger_exec.go`, collect paths from the Dagger change set for `working.Directory(".").Changes(base.Directory("."))`. Keep the existing redirect-file exclusions used by `hasFilesystemChanges`; generated stdout/stderr bookkeeping must not be treated as user edits. Normalize the returned paths once and add focused tests for added, modified, deleted, and redirected-output-only changes.

Keep `ChangedPaths` internal to the Go response unless the model needs a concise summary. Do not return file contents merely to perform authorization.

### After-exec gate

After `ExecBatch` returns and before `ctx.State().Set("currEnv", resp.NextUri)`:

1. Evaluate every `resp.ChangedPaths` entry against the resolved fs permission policy.
2. If all are allowed, publish `NextUri` and return the normal result.
3. If any is denied, do not update `currEnv`; return a tool-level denial result naming the offending path(s).
4. Treat inability to enumerate changes as an error and do not publish when fs edit policy is enforced. Fail closed; never equate "could not inspect" with "no changes".

This check must run for exec regardless of whether the agent's `tools` list contains `fs_write`/`fs_edit`; exec can edit independently of exposed tools. Use the agent's fs policy directly, not the currently registered tool set.

The check belongs in the exec handler or an injected exec postprocessor, not generic `AfterToolCallbacks`: by then the handler has already committed `currEnv`. A callback could inspect and roll back state, but that is more fragile and does not prevent other commit side effects. Prefer an explicit pre-commit authorization hook passed to `exec.Exec`.

A denied batch must be all-or-nothing at session level: no earlier script's `NextUri` may be retained if a later script creates a denied edit. The current batch-level `NextUri` commit point supports this.

### Limits of the first version

- The command still runs inside Dagger before denied edits are rejected. This does not stop network calls, processes, external mounts, secrets access, or writes outside the compared directory.
- `ChangedPaths` must cover the full writable workspace boundary. If exec can modify files outside `working.Directory(".")`, those locations are not protected by this check and should be documented or added to the diff boundary.
- This detects actual changes, not attempted writes that fail or writes that restore identical content. That is acceptable for "honor edit by checking with Dagger after".
- If interactive `ask` is added later, a post-exec ask cannot safely happen while allowing continued execution/publication. It must hold the uncommitted result until approval and discard it on rejection/interruption.

## Suggested code layout

- `pkg/agent/tools/permissions/permissions.go`: rule compilation, path normalization, matching, and request-resource extraction.
- `pkg/agent/tools/permissions/permissions_test.go`: table-driven matcher and preflight tests.
- `pkg/agent/config/types.go`: configuration fields and rule type.
- `pkg/agent/agents/cue.go`: resolve global + agent rules, construct the policy once per agent, and add the preflight callback. Pass the post-exec checker into the exec constructor.
- `pkg/agent/tools/exec/exec.go`: call the post-exec checker after `ExecBatch` and before publishing `currEnv`.
- `pkg/agent/services/environ/dagger_exec.go` and `dagger_exec_test.go`: return and test changed paths.

A generic preflight callback avoids duplicating policy logic across seven filesystem constructors. Keep typed argument decoding careful: callback `args` is `map[string]any`, so reuse a small JSON round-trip helper or decode only `requests` into tool-specific request structs. Return an error for malformed arguments and let normal function-tool validation remain authoritative.

The callback can return a structured model-visible result instead of an error, but consistency matters: batch-limit violations currently return errors. Errors are appropriate for configuration/denial failures, provided the ADK produces a useful tool response and the session continues. Verify this behavior before choosing the response shape.

## Test plan

### Policy unit tests

- Global allow, agent override, and last-match-wins in both directions.
- Unmatched behavior, empty policy, exact tool name, `fs_*`, and unsupported tools.
- Doublestar cases: `docs/**`, `**/*.go`, `.env*`, nested paths, `./` normalization, malformed patterns.
- Exec regexp cases: anchors, alternation, multiline scripts, invalid regexp, and ensuring glob syntax is not treated as regexp syntax.
- Every fs request type, mixed allow/deny batches, and no execution on preflight denial.
- Independent policies for two agents built in the same process.

### Exec/environment tests

- Allowed command with no changes remains allowed.
- Allowed command making allowed changes publishes `NextUri`.
- Allowed command making a denied edit leaves `currEnv` unchanged and returns denial.
- Multiple scripts where a later script makes a denied edit publish none of the batch.
- Added/modified/deleted paths, normalization, redirect-file exclusion, and change-enumeration failure.
- Exec edit checks still apply when no fs mutation tools are registered.
- Context-cancellation behavior remains unchanged.

Run focused Go tests for permissions, exec, and environment, then validate the repository with:

```sh
veg env sync veg-cli-local
```

Also manually verify a `.veg` configuration through `veg agent chat`, since CUE decoding and callback behavior are integration boundaries not covered by matcher unit tests.

## Implementation order

1. Add config types, policy compiler/matcher, and unit tests.
2. Resolve project + agent rules and add preflight callback tests.
3. Expose Dagger exec changed paths with tests.
4. Add the exec pre-commit fs check and denial/no-publication tests.
5. Document configuration and limitations, then run focused tests and `veg env sync veg-cli-local`.

## Decisions to confirm before coding

1. Should unmatched requests deny when any policy exists (recommended), or preserve allow-by-default everywhere?
2. For `fs_glob`, should permission match the glob expression or a derived/static base directory? The latter is a better resource model but needs a precise scope rule.
3. Should invalid future `ask` values be rejected at config load (recommended) or accepted and treated as deny until implemented?
