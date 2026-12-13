# Tool-call permissions: system report

## Status

The branch implements a per-agent authorization layer for seven built-in filesystem tools and `exec`. It covers configuration decoding, preflight checks, selective batch filtering, discovered-result filtering, shell feature controls, and post-exec session-publication checks.

| Area | State |
| --- | --- |
| Configuration schema and Go decoding | Implemented |
| Project defaults and agent replacement | Implemented |
| Preflight path/regexp authorization | Implemented |
| Strict and filtered batch outcomes | Implemented |
| List/glob/grep discovered-path filtering | Implemented |
| Exec shell parsing and feature controls | Implemented, with a features-only interception gap documented in the review |
| Changed-path metadata and strict non-publication | Implemented |
| Filtered exec checkpoints | Implemented, with timeout/progress gaps documented in the review |
| Focused unit tests | Passing |
| Repository build validation | Passing via `veg env sync veg-cli-local` |
| Environment-level changed-path tests | Missing |
| Real Dagger/CUE/ADK/TUI integration tests | Not demonstrated by this branch |
| Interactive `ask` | Deliberately unsupported |
| MCP, agent-as-tool, network, URL, and plugin authorization | Out of scope |

## Effective architecture

```text
.veg CUE / @agentic(permissions)
            |
            v
config.Permissions + optional Agent.Permissions
            |
            v
permissions.Compile(project, agent)       once per constructed agent
            |
            +--> BeforeToolCallbacks ---> preflight resource authorization
            |                              +--> strict result, or
            |                              +--> filtered argument batch
            |
            +--> fs_list/fs_glob/fs_grep -> authorize discovered paths
            |
            +--> exec -------------------> execute in Dagger
                                           +--> enumerate actual changes
                                           +--> authorize write/edit/delete
                                           +--> publish or withhold currEnv
            |
            +--> AfterToolCallbacks ----> restore original indices/results

AfterModel/AfterTool limits continue to bound tool-call count and output size.
```

Permissions and limits are separate systems. Permissions decide whether a request or environment checkpoint may proceed; limits decide how much work or output may enter an invocation.

## Configuration model

### Shape

```cue
permissions: {
    "*": {
        patterns: [["**", "allow"]]
    }
    fs_read: {
        patterns: [
            ["docs/private/**", "deny-filter"],
            ["docs/**", "allow"],
        ]
    }
    exec: {
        enforceFSPermissions: true
        features: {
            allowDefault: false
            allowPipelines: true
            allowAndOr: true
        }
        patterns: [
            ["^git status$", "allow"],
            ["^head$", "allow"],
        ]
    }
}
```

| Element | Representation |
| --- | --- |
| Project policy | `map[selector]ToolPermissions` |
| Agent policy | Optional pointer to the same map type |
| Pattern | Ordered `[pattern, effect]` pair |
| Filesystem pattern | Doublestar glob |
| Exec pattern | Go regular expression |
| Effects | `allow`, `deny`, `deny-strict`, `deny-filter` |
| Exec additions | `features`, `enforceFSPermissions` |

`deny` is normalized internally to strict behavior. `ask` is rejected during compilation.

### Resolution

- No agent `permissions` field: use project defaults.
- Agent `permissions` present: replace the entire project map.
- Agent `permissions: {}`: construct an empty, unrestricted policy.
- No applicable selector with patterns: resource authorization is unrestricted.
- Applicable selector with patterns but no match: strict denial.
- Exec features: checked independently of pattern governance.

Replacement is intentional. Reuse requires an explicit CUE reference; there is no implicit append or field-level merge.

### Selector scope

Supported tool names:

- `fs_read`
- `fs_list`
- `fs_glob`
- `fs_grep`
- `fs_write`
- `fs_edit`
- `fs_del`
- `exec`

Supported grouping selectors:

- `fs_*`: all seven filesystem tools.
- `*`: exec plus the filesystem tools.

MCP tools and agents invoked as tools are not governed by this selector system. Each recursively built agent receives its own compiled policy.

## Authorization behavior

### Filesystem requests

Before execution, the common callback extracts:

| Tool | Preflight resource |
| --- | --- |
| `fs_read` | `requests[].path` |
| `fs_list` | `requests[].path` |
| `fs_glob` | `requests[].glob` expression |
| `fs_grep` | `requests[].path`; its `glob` remains a search filter |
| `fs_write` | `requests[].path` |
| `fs_edit` | `requests[].path` |
| `fs_del` | `requests[].path` |

Paths are normalized by converting backslashes to slashes and applying `path.Clean`. Empty paths and NUL-containing paths are rejected for governed tools.

Rule precedence:

1. Applicable exact, `fs_*`, and `*` rules participate together.
2. Specificity is the number of pattern components other than `**`.
3. Only the deepest matching tier controls the result.
4. A strict deny beats other effects in that tier.
5. Otherwise the last matching allow or `deny-filter` wins.
6. No match means `<unmatched>` strict denial for a governed tool.

Example:

```cue
patterns: [
    ["**", "deny"],
    ["docs/**", "allow"],
    ["docs/private/**", "deny-filter"],
]
```

| Path | Result |
| --- | --- |
| `docs/guide.md` | Allowed by `docs/**`. |
| `docs/private/key` | Filtered by the deeper `docs/private/**`. |
| `src/main.go` | Strictly denied by `**`. |

The `*` selector uses one textual pattern in two matching contexts: regexp for exec and glob for filesystem paths. A pattern valid in only one language can therefore govern one context while not matching the other.

### Batch decisions

| Decision | Behavior |
| --- | --- |
| All allowed | Original batch proceeds. |
| Any strict denial | Entire batch is rejected before execution. |
| Filter denial | Denied items become per-item error results; allowed items execute. |
| Every item filtered | Dagger/tool handler is not invoked. |
| Mixed filtered results | Allowed result indices are restored to original request indices; denied results are appended. |

Filtered metadata includes `permission: "filtered"`, `deniedCount`, and `allowedCount`. Strict denials identify tool, normalized resource, effect, and matched pattern without returning denied file contents.

### Discovered paths

Preflight alone is insufficient for recursive/read-only searches:

- `fs_list`: joins each returned entry name to the requested base directory and filters the full path.
- `fs_glob`: filters every returned matching path.
- `fs_grep`: authorizes every match's file path before reading line number/text into output.

A strict denial in discovered results withholds that request's complete result. Filter denial removes only denied entries/matches and records a filtered-count error on the otherwise successful item.

`fs_read` does not require discovered-result filtering because output maps directly to its preflight path. Internal project-context reads use `ReadFilesForContext` outside model tool callbacks and remain trusted internal reads.

## Exec behavior

### Shell analysis

`mvdan.cc/sh/v3/syntax` parses the full script before resource matching. Invalid syntax or a disabled shell feature rejects the script.

Pipelines (`|`, `|&`) and AND/OR lists (`&&`, `||`) are recursively decomposed. Each printed subcommand must independently pass exec patterns. Other constructs remain intact for regexp matching and feature inspection.

Feature defaults are resolved in CUE:

```cue
features: {
    allowDefault: false
    allowPipelines: true
    allowOutputRedirects: true
}
```

This enables only pipelines and output redirections among the feature-controlled constructs. It does not itself create an exec allowlist.

| Flag | Controlled syntax |
| --- | --- |
| `allowHeredocs` | `<<`, `<<-` |
| `allowCommandSubstitution` | `$(...)`, backticks |
| `allowProcessSubstitution` | `<(...)`, `>(...)` |
| `allowSubshells` | Parenthesized subshells and brace groups, except recognized function bodies |
| `allowControlFlow` | `if`, `for`, `while`, `case` |
| `allowFunctions` | Function declarations |
| `allowBackground` | `&` background jobs |
| `allowPipelines` | `|`, `|&` |
| `allowAndOr` | `&&`, `||` |
| `allowSequences` | Multiple statements separated by semicolons/newlines |
| `allowArithmetic` | `$((...))` |
| `allowRedirections` | Convenience input/output enable |
| `allowInputRedirects` | `<`, `<>` |
| `allowOutputRedirects` | `>`, `>>`, and related output redirects |
| `allowExpansions` | `$VAR`, `${...}` |
| `allowEvaluation` | Literal `eval`, `exec`, `source`, `.` command names |

A matching regexp never overrides a disabled feature. An allowed feature never bypasses an unmatched command regexp.

### Changed paths

After each script, Dagger compares `working.Directory(".")` with the pre-script container directory and reports:

- Added paths.
- Modified paths.
- Removed paths.

Paths are slash-normalized, rooted with `/`, deduplicated, and sorted. Root-level `stdout.txt` and `stderr.txt` are excluded because exec uses them for output transport. The response contains both per-script `ChangedPaths`/`NextUri` and aggregate batch metadata.

`ExecBatch` persists internal candidate tags as it executes. Session trust is separate: the exec tool decides whether `ctx.State().currEnv` advances to those candidates.

### Strict publication

When no filter rule exists anywhere in the policy:

1. Execute the complete batch under one timeout.
2. Authorize every changed path against `fs_write`, `fs_edit`, and `fs_del` in that order.
3. If any change is denied, leave `currEnv` unchanged and return a permission error.
4. Otherwise publish `resp.NextUri`.

A change is denied if the mutation-policy union denies it. Filesystem tool registration does not affect this check.

### Filtered publication

When any `deny-filter` rule exists anywhere in the policy, exec changes batch strategy:

1. Execute each script separately against the last published URI.
2. Authorize that script's changed paths.
3. Publish an allowed script's candidate URI immediately.
4. Stop at the first denied script; leave later scripts `not_run`.
5. Never execute later work on a denied candidate.

This preserves per-item session-state semantics even though Dagger may already have persisted the denied candidate internally.

### Security boundary

This system is an authorization/session-publication layer, not a sandbox or rollback mechanism.

Denied exec may already have:

- Issued network requests or modified external systems.
- Started/signaled processes or accessed available secrets.
- Modified mounts or locations outside `working.Directory(".")`.
- Produced stdout/stderr returned with the permission error.
- Persisted internal Dagger versions not referenced by session `currEnv`.

The diff detects actual content membership changes, not failed writes or writes restoring identical content. `enforceFSPermissions: false` skips only the changed-path gate.

## Documentation state

| Document | Authority | Notes |
| --- | --- | --- |
| `docs/agent/tool_permissions.md` | Current behavior | Correctly covers map replacement, selectors, feature controls, pairs, precedence, batches, and exec checks. Omits detailed post-exec security limitations beyond the publication statement. |
| `pkg/agent/tools/AGENTS.md` | Subsystem overview | Mostly current; first permissions sentence still says ordered flat `{tool, pattern, effect}` rules. |
| `docs/working/tool-call-changes-report-fusion.md` | Historical design | Major boundaries match; flat rules, append inheritance, and some proposed tests do not. |
| Other `tool-call-changes-report-*` | Investigations | Useful rationale; not configuration references. |
| `.veg/agents.cue` | Actual project configuration | Permission example is commented out, so the current coding agent has no active restrictions from this file. |

## Progress against the original plan

| Planned capability | Outcome |
| --- | --- |
| Immutable policy per agent | Complete |
| Project plus agent configuration | Complete, using replacement rather than append |
| Built-in fs/exec preflight | Complete |
| Strict/filter batch semantics | Complete |
| Discovered-path filtering | Complete |
| Changed-path enumeration | Complete, without dedicated environment tests |
| Strict pre-commit authorization | Complete with fake-runner coverage |
| Filtered per-item checkpoints | Complete with fake-runner coverage |
| Documentation | Substantially complete; final review findings remain |
| Focused tests | Passing |
| Full repository validation | Build sync passing |
| Real integration verification | Outstanding |
| Interactive approvals | Deferred |
| User-level config hierarchy | Deferred |

## Verification record

Executed on the final branch head before creating these documents:

```sh
veg env sync veg-cli-local
```

Result: passed; exported/synced `./bins/veg-local`.

```sh
go test ./pkg/agent/tools/permissions ./pkg/agent/tools/exec ./pkg/agent/agents ./pkg/agent/config
```

Result: all four packages passed.

Additional targeted runtime probes reproduced:

- A features-only exec policy returning no callback denial for a disabled pipeline.
- Alternating allow/filter decisions for matching wildcard and exact selectors across repeated authorizations.

## Remaining work

Code findings are detailed in `tool-call-permissions-review.md`. Validation gaps independent of those findings:

- Unit-test `filesystemChanges` with added, modified, removed, duplicate, nested, and redirect-only Dagger change sets.
- Exercise real CUE loading through both `OldAgenticCUE` and `BackfillAgentic`.
- Verify ADK short-circuit and after-callback result shapes with actual function tools.
- Exercise real Dagger strict and filtered exec, including interruption and state non-publication.
- Manually verify model-visible errors and activity state through `veg agent chat`.
- Add direct tests for list/glob/grep discovered-path filtering; current coverage is largely indirect through pure authorization helpers.
