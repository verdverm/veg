# Agent policy

An agent policy controls what an agent may do and how much work it may do. It combines four concerns in one CUE block:

| Group | Controls |
| --- | --- |
| `permissions` | Filesystem resources, shell commands, and shell features. |
| `limits` | Turns, model steps, tool calls, batch sizes, and output tokens. |
| `trim` | How many tokens to retain when tool output is shortened. |
| `guidance` | Instructions appended to a limit notice for the model. |

Permissions are evaluated before tool execution whenever possible. Filesystem changes made by shell commands require an additional check after execution, before Veg publishes them to the session. Limits and trimming keep the session and the model's context within useful bounds; they do not undo work that has already run.

## Policy scopes

The limit scopes mirror the agent loop:

```text
session            — the whole conversation
  turn             — one user prompt, one ADK invocation
    step           — one model round trip
      tool call    — one call requested by a model response
        element    — one entry in the tool call's requests batch
```

A model response may contain text, thinking, and several tool calls. Those calls may run in parallel. Tools such as `fs_read` and `exec` also accept a `requests` array, so one tool call can contain several independent resource accesses and outputs.

Limits mean **per-scope caps**, not one shared pool of budget:

- `session` limits accumulate across the conversation.
- `turn` limits accumulate within one prompt and reset on the next prompt.
- `step` limits bound one model response.
- `tools` limits bound each call or batch element, apart from `maxToolCalls`, which counts calls within the current turn.

## Configure a policy

Project policy lives in `.veg/policy.cue`. Mark the block `@agentic(policy)` and conform it to `agentic.#Policy`:

```cue
package config

import "github.com/verdverm/veg/schemas/agentic"

policy: agentic.#Policy & {
	@agentic(policy)

	limits: {
		session: {
			maxTurns: 100
			maxSteps: 1000
		}
		turn: {
			maxSteps:        100
			maxToolCalls:    200
			maxOutputTokens: 62500
		}
		step: {
			maxToolCalls:    10
			maxOutputTokens: 4000
		}
		tools: {
			maxOutputTokens: 5000
			maxBatchSize:    10

			fs_read: maxOutputTokens: 10000
			exec: {
				maxOutputTokens: 8000
				maxToolCalls:    20
			}
		}
	}

	trim: session: first: 4000

	guidance: {
		turn: maxSteps: "Finish with the information already available."
		tools: maxOutputTokens: "Request a narrower path, glob, or line range."
	}

	permissions: {
		fs_ro: patterns: [["**", "allow"]]
		fs_rw: patterns: [
			["**", "allow"],
			[".git/**", "deny"],
		]
		exec: features: {
			allowBackground:          false
			allowEvaluation:          false
			allowCommandSubstitution: false
		}
	}
}
```

This example grants unrestricted reads, permits modifications except under `.git`, disables selected shell features, and applies work and output limits. Empty `session` or `turn` objects are not required; include only scopes you configure.

### Limits reference

| Scope | Fields | Meaning when reached |
| --- | --- | --- |
| `session` | `maxTurns`, `maxSteps`, `maxToolCalls`, `maxOutputTokens` | Stop before or after a model response, depending on the check. |
| `turn` | `maxSteps`, `maxToolCalls`, `maxOutputTokens` | Stop the current invocation or refuse another tool call. |
| `step` | `maxToolCalls`, `maxOutputTokens` | Drop excess requested calls; shorten oversized response text parts. |
| `tools` | `maxToolCalls`, `maxBatchSize`, `maxOutputTokens` | Refuse a call or batch; shorten tool output. |

The fields count different things:

- `maxTurns` counts user/assistant turns, once per invocation.
- `maxSteps` counts model round trips, not persisted events or tool call/response pairs.
- `maxToolCalls` counts function calls at the step scope and completed call/response pairs at cumulative scopes.
- `maxOutputTokens` at session and turn scopes uses provider usage metadata: candidate tokens plus thought tokens.
- `step.maxOutputTokens` bounds each model response text part independently.
- `tools.maxOutputTokens` bounds tool result text. Structured batch items are checked per text field and again as an aggregate.
- `tools.maxBatchSize` applies only to a single tool call's `requests` list. It is not a session- or turn-wide batch total.

Set a limit to `-1` for unlimited. Omission inherits a default; `0` permits none of that unit. Values below `-1` are invalid.

Built-in defaults are:

| Limit | Default |
| --- | ---: |
| `turn.maxSteps` | 100 |
| `turn.maxOutputTokens` | 62500 |
| `step.maxToolCalls` | 10 |
| `tools.maxOutputTokens` | 10500 |
| `tools.maxBatchSize` | 10 |

All other limits default to unlimited. Project configuration overrides these values, and an agent policy can override them again.

Tool selectors resolve from broad to specific: `*`, `fs_*`, `fs_ro` or `fs_rw`, then the exact tool. Fields set by a more specific selector replace that field only; other fields continue to inherit. This differs from permission precedence, which also considers path specificity.

### Project defaults and agent overrides

An agent without `policy` inherits the project policy. An agent-level `policy` **replaces the entire project policy**, including permissions, guidance, and trim. Built-in limit defaults are then merged underneath the agent policy.

```cue
agents: reviewer: {
	// ... model, promptFiles, tools ...
	policy: agentic.#Policy & {
		limits: {
			session: {}
			turn:    {}
			step:   {}
			tools: maxOutputTokens: 3000
		}
		guidance: {
			session: {}
			turn:    {}
			step:   {}
			tools:   {}
		}
		permissions: {
			fs_ro: patterns: [["**", "allow"]]
			fs_rw: patterns: [["**", "deny"]]
			exec:  patterns: [[".*", "deny"]]
		}
	}
}
```

The reviewer does not inherit project permissions or guidance. Setting only `limits` in an agent policy also drops project permissions. Use CUE references when agents should share a complete policy:

```cue
let readOnly = agentic.#Policy & {
	limits: {
		session: {}
		turn:    {}
		step:   {}
		tools:   {}
	}
	guidance: {
		session: {}
		turn:    {}
		step:   {}
		tools:   {}
	}
	trim: session: first: 2000
	permissions: {
		fs_ro: patterns: [["**", "allow"]]
		fs_rw: patterns: [["**", "deny"]]
		exec:  patterns: [[".*", "deny"]]
	}
}

agents: reviewer: policy: readOnly
```

An explicitly empty agent `policy` means built-in limit defaults and unrestricted permissions; it does not mean deny everything or inherit the project.

## Permissions

Permissions are grouped by tool selector. Each selector contains an ordered `patterns` list whose entries are `[pattern, effect]` pairs. Start with resource rules, then add shell feature restrictions as needed.

A tool with no applicable patterns is unrestricted. Once any applicable selector has patterns, unmatched resources for that tool are denied. Configuring one tool does not implicitly restrict another.

### A minimal filesystem policy

```cue
permissions: fs_read: {
	patterns: [
		["docs/**", "allow"],
		["src/**/*.go", "allow"],
		["**", "deny"],
	]
}
```

This agent may read matching files under `docs` and Go files under `src`. Other read paths are denied. Writes, listings, and shell execution remain unrestricted unless separately configured.

Paths are cleaned before matching, so `./docs/../docs/index.md` is evaluated as `docs/index.md`. Backslashes become slashes. Use `**` to cross directory boundaries; `*` matches only within one component. A directory name such as `docs/` is not itself a recursive pattern.

### Rule effects

| Effect | Behavior |
| --- | --- |
| `allow` | Permit the matching resource. |
| `deny` / `deny-strict` | Reject the request. In a batch, reject the entire batch before execution. |
| `deny-filter` | Omit the matching request when filtering is supported. |

```cue
permissions: fs_read: {
	patterns: [
		["**/.env*", "deny-filter"],
		["docs/private/**", "deny"],
		["**", "allow"],
	]
}
```

A batch containing `README.md` and `.env` returns the allowed file and a denied result for `.env`. If it also contains `docs/private/key`, the whole batch is rejected before any request runs. If every element is filtered, the tool is not executed.

### Selectors

| Selector | Applies to |
| --- | --- |
| `*` | Every supported filesystem tool and `exec`. |
| `fs_*` | All filesystem tools. |
| `fs_ro` | `fs_read`, `fs_list`, `fs_glob`, `fs_grep`. |
| `fs_rw` | `fs_write`, `fs_edit`, `fs_del`. |
| `exec` | Shell execution. |
| Exact tool name | The named filesystem tool or `exec` only. |

`fs_ro` and `fs_rw` are fixed tool groups, not per-request access modes. A policy containing only `fs_ro` leaves modifying tools unrestricted. Neither group governs `exec`.

The `*` selector is interpreted as a filesystem glob for filesystem tools and as a Go regular expression for `exec`. One wildcard pattern need not be valid or useful for both. Prefer separate `fs_*` and `exec` selectors when shared syntax would be confusing.

### Filesystem precedence

Filesystem matching considers all applicable selectors:

1. Normalize the requested path.
2. Find matching globs in every applicable selector.
3. Keep rules in the deepest path-specificity tier. Each component other than `**` contributes one level.
4. Within that tier, a matching strict deny wins.
5. Otherwise, the last matching allow or filter rule wins. Selectors are evaluated as `*`, `fs_*`, `fs_ro` or `fs_rw`, then the exact tool.
6. If nothing matches and at least one selector governs the tool, deny the request.

Path specificity comes before selector order, so a broad selector can define a default without overriding a precise path elsewhere:

```cue
permissions: {
	fs_*: patterns: [
		["**", "allow"],
		["secrets/**", "deny"],
	]
	fs_read: patterns: [["docs/internal/**", "deny-filter"]]
}
```

`secrets/key` is denied for every filesystem tool. Reading `docs/internal/design.md` is filtered, but writing that path remains allowed because `fs_read` does not govern `fs_write`.

List, glob, and grep also apply permissions to paths discovered during execution, preventing denied files from leaking through derived results.

## Shell command policies

The `exec` selector uses Go regular expressions rather than filesystem globs:

```cue
permissions: exec: {
	patterns: [
		["^git status$", "allow"],
		["^git diff", "allow"],
		["^go test", "allow"],
	]
}
```

Only matching commands are allowed. Anchor expressions with `^` and `$` when the whole command must match. Without an end anchor, `^git diff` also permits additional arguments.

A matching strict deny wins immediately. Otherwise the last matching allow or filter rule wins, with `*` evaluated before `exec`. No match is denied when either selector governs exec. There is no filesystem-style path-depth specificity for commands.

### Command decomposition

Veg parses scripts with `mvdan.cc/sh/v3/syntax`. Invalid shell syntax is denied. Pipelines and AND/OR lists are split into individual commands, and every part must pass authorization.

```cue
permissions: exec: {
	features: {
		allowPipelines: true
		allowAndOr:     true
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
permissions: exec: {
	features: {
		allowDefault:   false
		allowPipelines: true
	}
}
```

Plain commands and pipelines are allowed, subject to any applicable patterns. Redirection, substitutions, control flow, functions, background jobs, and other omitted features are denied. `allowDefault` defaults to `true`, so omitting `features` preserves normal shell behavior.

Features do not arm pattern matching. The example above does not turn exec into an allowlist; it only disables selected syntax.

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
| `allowPipelines` | `|` and `|&`. |
| `allowAndOr` | `&&` and `||`. |
| `allowSequences` | Multiple commands separated by semicolons or newlines. |
| `allowArithmetic` | `$((...))`. |
| `allowRedirections` | Input and output redirection together. |
| `allowInputRedirects` | `<` and `<>` independently. |
| `allowOutputRedirects` | `>`, `>>`, and related output redirects independently. |
| `allowExpansions` | `$VAR` and `${...}`. |
| `allowEvaluation` | `eval`, `exec`, `source`, and `.`. |

Pipelines and output redirection are independent. Enabling one does not enable the other. For multiline commands and heredocs, use the Go regexp flag `(?s)` when `.` must match newline characters.

Dynamic features deserve particular scrutiny. Command substitution, functions, expansions, and evaluation can hide commands or construct them at runtime. Prefer a restrictive feature set when command patterns are intended as a strong allowlist.

## Filesystem changes made by exec

Shell commands can bypass the resource arguments used by filesystem tools. To cover this path, Veg compares the working directory before and after execution and checks changed paths against `fs_write`, `fs_edit`, and `fs_del`. A changed path is allowed only if all three checks allow it.

```cue
permissions: {
	fs_rw: patterns: [
		["**/tmp/**", "allow"],
		["**", "deny"],
	]
	exec: {
		patterns: [["^echo ", "allow"]]
		features: allowOutputRedirects: true
	}
}
```

`echo ok > tmp/result.txt` can be published because its changed path matches `**/tmp/**`. `echo secret > src/config.txt` matches the exec command rule but its changed path is denied by `fs_rw`, so the candidate environment is not published.

Set `exec.enforceFSPermissions: false` only when this post-exec filesystem check should be disabled. It defaults to `true`.

When a policy contains filter rules, Veg runs exec scripts one at a time and publishes only candidates whose changes are allowed. It stops after a denied candidate, leaving later requests as `not_run`. The last allowed environment remains current.

## Trimming and guidance

`trim` keeps a prefix rather than discarding an entire over-limit tool result:

```cue
trim: {
	session: first: 4000
	tools:   first: 2000
}
```

Trim configuration inherits from `session` to `turn` to `step` to `tools`. Tool-result trimming currently consumes the resolved `tools` specification; session, turn, and step entries provide inheritance, not separate aggregate trim operations. Both `tools.maxOutputTokens` and the trim prefix can apply, and the smaller retained prefix wins. `first` must be greater than zero.

Trimmed structured results receive `truncated: true` and a `note`. A trimmed file read also includes `truncatedAtLine` and a suggested `startLine` for continuation.

Guidance appends project-authored recovery instructions to generated limit details:

```cue
guidance: {
	session: maxTurns: "The session turn budget is spent; summarize what remains."
	turn: maxSteps: "This turn reached its step budget; summarize and stop."
	step: maxToolCalls: "Request fewer calls in one response."
	tools: {
		maxBatchSize: "Split this into smaller batches."
		maxOutputTokens: "Narrow the request or read a line range."
		exec: maxOutputTokens: "Filter or page the command output."
	}
}
```

Guidance does not replace the generated explanation. For tool limits, selector-specific guidance overrides broader guidance for that limit. There is no built-in guidance suffix beyond the fixed limit detail.

## Tokenizer

Token-based limits use one runtime-wide tokenizer, configured separately from per-agent policy:

```cue
tokenizer: agentic.#Tokenizer & {
	@agentic(tokenizer)
	provider: "local"
	local: encoding: "o200k_base"
}
```

The default is the local tokenizer with `o200k_base`. Supported local encodings are `o200k_base`, `cl100k_base`, `r50k_base`, `p50k_base`, `p50k_edit`, and `gpt2`.

Select `provider: "http"` to use a configured model's tokenizer endpoint and authentication:

```cue
tokenizer: agentic.#Tokenizer & {
	@agentic(tokenizer)
	provider: "http"
	http: {
		model: "my-model"
		// endpoint: "https://gateway.example.com" // optional; defaults to the model base URL
	}
}
```

Local token counts are estimates when a provider uses another tokenizer. If token counting or truncation fails, the affected output check leaves the text unchanged rather than failing the tool call.

## Batches, limits, and timeouts

Most tools accept a `requests` batch. Strict denial rejects the entire batch before execution. Filter denial removes only matching requests, records denied results, and merges them with allowed results in original request order. Original indices are preserved.

The exec batch timeout applies across the whole batch, including filtered one-at-a-time execution. `timeoutSeconds` overrides the five-minute default. Cancellation or timeout returns interrupted results and does not publish the interrupted candidate. Requests left unexecuted remain `not_run`.

Completed call accounting lags a parallel burst: calls requested by one model response all see the same usage snapshot, so they can temporarily exceed a per-tool or turn call cap. `step.maxToolCalls` is the bound for a parallel burst; completed-pair caps take effect again on the next response.

## Security boundaries

Preflight filesystem and exec-pattern checks happen before execution. Post-exec filesystem checks cannot have that property: Veg must observe the changes before deciding whether to publish them.

Denied changes have therefore already happened inside a candidate Dagger environment. Non-publication is not rollback. Network activity, spawned processes, secret access, mounts, and external side effects are not undone. Only changes under the compared `working.Directory(".")` are observed; writes outside that directory are not covered by the changed-path check. Internal candidate environment tags may exist even when session `currEnv` does not advance.

Permissions are a tool-use control, not a general-purpose sandbox. Limits protect work and context size, not security. For a restrictive starting point:

- Use narrow resource patterns and explicit strict denies for sensitive paths.
- Set `allowDefault: false` and enable only required shell features.
- Anchor command regexes and account for every command in pipelines and AND/OR lists.
- Keep dynamic evaluation and substitution disabled unless separately constrained.
- Keep `enforceFSPermissions` enabled when shell commands may modify the workspace.
- Use `step.maxToolCalls` to bound parallel execution, and aggregate limits to bound total work.
