# Tool permissions

Veg can restrict the filesystem resources an agent may access, the shell commands it may run, and the shell features those commands may use. Policies are written in CUE and evaluated before tool execution whenever possible. Changes made by shell commands require an additional check after execution, before Veg publishes them to the session.

Start with resource rules, then add shell feature restrictions as needed. An omitted or empty policy preserves unrestricted behavior; a configured selector denies resources that do not match one of its rules.

## A minimal filesystem policy

Permissions are grouped by tool selector. Each selector contains an ordered `patterns` list whose entries are `[pattern, effect]` pairs.

```cue
agents: coding: {
	permissions: {
		fs_read: {
			patterns: [
				["docs/**", "allow"],
			]
		}
	}
}
```

This agent may read files under `docs`. Other paths passed to `fs_read` are denied because the selector is configured but they have no matching allow. Other tools remain unrestricted: a rule for `fs_read` does not implicitly govern writes, listings, or shell execution.

Add a fallback when several paths are allowed and everything else should be explicitly denied:

```cue
fs_read: {
	patterns: [
		["docs/**", "allow"],
		["src/**/*.go", "allow"],
		["**", "deny"],
	]
}
```

The fallback documents the boundary, although an unmatched resource would also be denied. Use `**` when a pattern should cross directory boundaries; `*` matches only within one path component. Paths are cleaned before matching, so `./docs/../docs/index.md` is evaluated as `docs/index.md`.

### Rule effects

Three effects are available:

| Effect | Behavior |
| --- | --- |
| `allow` | Permit the matching resource. |
| `deny` / `deny-strict` | Reject the request. In a batch, reject the entire batch before execution. |
| `deny-filter` | Omit the matching request from a batch when filtering is supported. |

Use strict denial for resources that must never be accessed. Use filtering when unrelated requests in the same batch can safely continue. For example:

```cue
fs_read: {
	patterns: [
		["**/.env*", "deny-filter"],
		["docs/private/**", "deny"],
		["**", "allow"],
	]
}
```

A batch containing `README.md` and `.env` returns the allowed file and a denied result for `.env`. If it also contains `docs/private/key`, the whole batch is rejected before any request runs.

## Selectors

Selectors let a policy cover one tool, a category of tools, or every supported tool.

| Selector | Applies to |
| --- | --- |
| `*` | Every supported filesystem tool and `exec`. |
| `fs_*` | All filesystem tools. |
| `fs_ro` | `fs_read`, `fs_list`, `fs_glob`, `fs_grep`. |
| `fs_rw` | `fs_write`, `fs_edit`, `fs_del`. |
| `exec` | Shell execution. |
| `fs_read`, `fs_list`, `fs_glob`, `fs_grep`, `fs_write`, `fs_edit`, `fs_del` | The named tool only. |

A read-oriented agent can allow public source files while denying all modifications:

```cue
permissions: {
	fs_ro: {
		patterns: [["**", "allow"]]
	}
	fs_rw: {
		patterns: [["**", "deny"]]
	}
}
```

`fs_ro` and `fs_rw` are fixed tool groups, not per-request access modes. Configuring `fs_ro` governs only the four read-oriented tools; configuring `fs_rw` governs only the three modifying tools. Each group uses the same glob matching and unmatched-resource denial as an exact tool selector. Consequently, a policy containing only `fs_ro` leaves modifying tools unrestricted, while a policy containing both groups can grant reads and deny modifications as above.

Neither group governs `exec`. To constrain shell commands, configure `exec.patterns` or `exec.features`. `fs_rw` can additionally reject filesystem changes after shell execution because those changes are checked against the write, edit, and delete selectors before publication.

The selector groups compose with wildcard and exact-tool rules. At equal path specificity, `fs_ro` overrides `*` and `fs_*` for read tools, `fs_rw` does the same for modifying tools, and an exact tool selector overrides its group.

The `*` pattern is interpreted as a filesystem glob for filesystem tools and as a Go regular expression for `exec`. Consequently, one wildcard pattern need not match both kinds of resource. Prefer separate `fs_*` and `exec` selectors when shared syntax would be confusing.

## Filesystem precedence

Filesystem matching considers all applicable selectors. The decision algorithm is:

1. Normalize the requested path.
2. Find matching globs in every selector that applies to the tool.
3. Keep only rules in the deepest path-specificity tier. Each component other than `**` contributes one level.
4. Within that tier, a matching strict deny wins.
5. Otherwise, the last matching allow or filter rule wins. Selectors are evaluated as `*`, then `fs_*`, then `fs_ro` or `fs_rw`, then the exact tool.
6. If nothing matches and at least one selector governs the tool, deny the request. A tool with no applicable patterns is unrestricted.

Path specificity is considered before selector order. A broad selector can therefore define a default without overriding a more precise path elsewhere:

```cue
permissions: {
	fs_*: {
		patterns: [
			["**", "allow"],
			["secrets/**", "deny"],
		]
	}
	fs_read: {
		patterns: [["docs/internal/**", "deny-filter"]]
	}
}
```

Here `secrets/key` is denied for every filesystem tool. Reading `docs/internal/design.md` is filtered, but writing that path remains allowed because the `fs_read` selector does not apply to `fs_write`.

Selector order matters only among allow and filter rules at the same path depth:

```cue
permissions: {
	fs_ro: {
		patterns: [["docs/**", "deny-filter"]]
	}
	fs_read: {
		patterns: [["docs/**", "allow"]]
	}
}
```

`fs_read` wins for reads because the exact selector is evaluated later. A strict deny at the same path depth would still win regardless of selector order.

## Project defaults and agent overrides

Project-level `permissions` apply to agents that omit their own policy. An agent-level `permissions` map replaces the entire project map; pattern lists and feature fields are not merged.

```cue
permissions: {
	fs_ro: {patterns: [["docs/**", "allow"]]}
	exec: {patterns: [["^git status$", "allow"]]}
}

agents: coding: {
	permissions: {
		fs_ro: {patterns: [["src/**", "allow"]]}
	}
}
```

The coding agent can read `src`, not the project-level `docs`, and has no configured exec patterns. Omitting `permissions` would inherit both project selectors. Setting `permissions: {}` explicitly replaces the project policy with an unrestricted one; it does not mean deny everything.

Use CUE references when sharing a complete policy is useful:

```cue
let readOnly = {
	fs_ro: {patterns: [["**", "allow"]]}
	fs_rw: {patterns: [["**", "deny"]]}
}

agents: reviewer: permissions: readOnly
```

## Shell command policies

The `exec` selector uses Go regular expressions rather than filesystem globs. A basic allowlist might be:

```cue
exec: {
	patterns: [
		["^git status$", "allow"],
		["^git diff", "allow"],
		["^go test", "allow"],
	]
}
```

Only matching commands are allowed. Anchor expressions with `^` and `$` when the whole command must match. Without an end anchor, `^git diff` also permits commands with additional arguments.

Exec rules have no path-depth specificity. A matching strict deny wins immediately; otherwise the last matching allow or filter rule wins, with `*` evaluated before `exec`. No match is denied when either selector governs exec.

```cue
exec: {
	patterns: [
		["^git ", "allow"],
		["^git push", "deny"],
		["^go test", "deny-filter"],
	]
}
```

`git status` is allowed, `git push origin main` is strictly denied, and a `go test` request is filtered from a batch.

### Command decomposition

Veg parses scripts with `mvdan.cc/sh/v3/syntax`. Invalid shell syntax is denied. Pipelines and AND/OR lists are split into individual commands, and every part must pass authorization.

```cue
exec: {
	features: {
		allowPipelines: true
		allowAndOr: true
	}
	patterns: [
		["^git status$", "allow"],
		["^head$", "allow"],
		["^echo ", "allow"],
	]
}
```

This permits `git status | head && echo done`. Replacing `head` with an unlisted command denies the script even though the other commands match. Pattern matching sees the parsed and printed command, not a raw substring search over the original script.

## Shell features

Command patterns control which commands may run. Feature flags control which shell constructs may appear. Both checks must pass, so an allow pattern cannot enable a disabled feature.

A features-only policy is useful when commands should remain unrestricted but complex shell behavior should not:

```cue
exec: {
	features: {
		allowDefault: false
		allowPipelines: true
	}
}
```

Plain commands and pipelines are allowed, subject to any applicable patterns. Redirection, substitutions, control flow, functions, background jobs, and other omitted features are denied. `allowDefault` defaults to `true`, so omitting `features` preserves normal shell behavior.

Features do not arm pattern matching. The example above does not turn exec into an allowlist; it only disables the selected syntax.

### Feature reference

| Field | Controls |
| --- | --- |
| `allowHeredocs` | `<<` and `<<-` inline documents. |
| `allowCommandSubstitution` | `$(...)` and backtick substitution. |
| `allowProcessSubstitution` | `<(...)` and `>(...)`. |
| `allowSubshells` | Parenthesized subshells and brace groups. |
| `allowControlFlow` | `if`, `for`, `while`, and `case`. |
| `allowFunctions` | Shell function declarations. |
| `allowBackground` | Commands ending in `&`. |
| `allowPipelines` | `\|` and `\|&`. |
| `allowAndOr` | `&&` and `\|\|`. |
| `allowSequences` | Multiple commands separated by semicolons or newlines. |
| `allowArithmetic` | `$((...))`. |
| `allowRedirections` | Input and output redirection together. |
| `allowInputRedirects` | `<` and `<>` independently. |
| `allowOutputRedirects` | `>`, `>>`, and related output redirects independently. |
| `allowExpansions` | `$VAR` and `${...}`. |
| `allowEvaluation` | `eval`, `exec`, `source`, and `.`. |

Pipelines and output redirection are independent. Enabling one does not enable the other:

```cue
features: {
	allowDefault: false
	allowPipelines: true
	allowOutputRedirects: true
}
```

This enables `cmd | head` and `cmd > result.txt`, but not input redirects or command substitution. For multiline commands and heredocs, use the Go regexp flag `(?s)` when `.` must match newline characters.

Dynamic features deserve particular scrutiny. Command substitution, functions, expansions, and evaluation can hide commands or construct them at runtime. Prefer a restrictive feature set when command patterns are intended as a strong allowlist.

## Filesystem changes made by exec

Shell commands can bypass the resource arguments used by filesystem tools. To cover this path, Veg compares the working directory before and after execution and checks changed paths against `fs_write`, `fs_edit`, and `fs_del`. A changed path is allowed only if all three checks allow it.

```cue
permissions: {
	fs_rw: {
		patterns: [
			["**/tmp/**", "allow"],
			["**", "deny"],
		]
	}
	exec: {
		patterns: [["^echo ", "allow"]]
		features: {
			allowOutputRedirects: true
		}
	}
}
```

`echo ok > tmp/result.txt` can be published because its absolute changed path matches `**/tmp/**`. `echo secret > src/config.txt` matches the exec command rule but its changed path is denied by `fs_rw`, so the candidate environment is not published.

Set `exec.enforceFSPermissions: false` only when this post-exec filesystem check should be disabled. It defaults to `true`.

## Batches, filtering, and timeouts

Most tools accept a `requests` batch. Strict denial rejects the entire batch before execution. Filter denial removes only matching requests, records denied results, and merges them with allowed results in original request order. Original indices are preserved. If every request is filtered, the tool is not executed.

Post-exec filtering needs separate execution candidates. When a policy contains filter rules, Veg runs exec scripts one at a time and publishes only candidates whose changes are allowed. It stops after a denied candidate, leaving later requests as `not_run`. The last allowed environment remains current.

The exec batch timeout applies across the whole batch, including filtered one-at-a-time execution. `timeoutSeconds` overrides the five-minute default. Cancellation or timeout returns interrupted results and does not publish the interrupted candidate. A runner error emits a terminal `error` progress event; a malformed single-item response, including an empty result list, is also an error rather than a panic. Requests left unexecuted remain `not_run`.

## Security boundaries

Preflight filesystem and exec-pattern checks happen before execution. Post-exec filesystem checks cannot have that property: Veg must observe the changes before deciding whether to publish them.

Denied changes have therefore already happened inside a candidate Dagger environment. Non-publication is not rollback. Network activity, spawned processes, secret access, mounts, and external side effects are not undone. Only changes under the compared `working.Directory(".")` are observed; writes outside that directory are not covered by the changed-path check. Internal candidate environment tags may exist even when session `currEnv` does not advance.

Permissions are a tool-use control, not a general-purpose sandbox. For a restrictive starting point:

- Use narrow resource patterns and explicit strict denies for sensitive paths.
- Set `allowDefault: false` and enable only required shell features.
- Anchor command regexes and decompose complex scripts mentally into the commands Veg will authorize.
- Keep dynamic evaluation and substitution disabled unless their behavior is separately constrained.
- Keep `enforceFSPermissions` enabled when shell commands may modify the workspace.
