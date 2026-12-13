# Tool permissions

Veg's agent tool permissions combine resource matching with shell feature checks. A tool call must pass both layers before execution. Configuration lives under an agent's `permissions` field in CUE.

```cue
agents: coding: {
	permissions: {
		fs_read: {
			patterns: [
				{pattern: "docs/**", effect: "allow"},
				{pattern: "**", effect: "deny"},
			]
		}
		exec: {
			features: {
				allowDefault: false
				allowPipelines: true
			}
			patterns: [
				{pattern: "^git status$", effect: "allow"},
				{pattern: "^head$", effect: "allow"},
			]
		}
	}
}
```

An agent's `permissions` map replaces the project defaults. An empty map disables configured restrictions rather than inheriting them.

Each selector is independent. A tool is restricted only by selectors that have patterns for it. Configuring `exec` never restricts the filesystem tools, and a selector with no `patterns` never arms a pattern policy — `features` alone is a feature setting, not a restriction.

## Configuration scope and merging

Permissions are grouped by tool selector. Supported selectors are `*`, `fs_*`, `exec`, and the individual filesystem tool names. Each selector owns an ordered `patterns` list; `exec` additionally owns shell `features`.

Project and agent policies do **not** merge pattern lists or feature fields. The entire agent `permissions` map replaces the project map when present:

```cue
permissions: {
	fs_read: {patterns: [{pattern: "docs/**", effect: "allow"}]}
	exec: {patterns: [{pattern: "^git status$", effect: "allow"}]}
}
agents: coding: {
	permissions: {
		fs_read: {patterns: [{pattern: "src/**", effect: "allow"}]}
	}
}
```

For `coding`, only `src/**` reads are configured. The project `docs/**` and `exec` rules are not inherited. Omitting `permissions` uses the project policy. Explicitly setting `permissions: {}` creates an unconfigured policy for that agent, allowing supported tools without pattern restrictions; it does not mean "deny everything."

This replacement model is intentional: inheritance by appending rules makes it difficult to remove a broad project allow or reason about the effective policy. Replacement makes each agent's configuration self-contained. CUE references remain available when reuse is desired:

```cue
let common = {
	fs_read: {patterns: [{pattern: "docs/**", effect: "allow"}]}
}
agents: coding: permissions: common
```

## Design model

The policy has two independent checks:

1. **Syntax and feature authorization** determines which shell constructs may appear.
2. **Resource authorization** determines whether the resulting filesystem path or executable command is permitted.

Both must pass. A matching allow pattern never enables a disabled shell feature, and enabling a feature never bypasses command matching. Parsing before matching avoids fragile attempts to recognize pipes, substitutions, and heredocs with regular expressions alone. The AST also distinguishes pipes from redirections, quoted operators from real operators, and command boundaries from their arguments.

Feature defaults are resolved in CUE rather than with tri-state Go fields. Every feature decodes to a concrete boolean, while `allowDefault` keeps configurations concise and explicit overrides possible.

## Pattern effects and selectors

Each entry has a `pattern` and an `effect`:

- `allow`: permit the resource.
- `deny` or `deny-strict`: reject the request or batch.
- `deny-filter`: omit the matching request from a batch when filtering is supported.

Filesystem patterns use `doublestar` glob syntax. `*` matches within one path component; `**` crosses component boundaries. Paths are cleaned before matching, including `.` and `..` resolution.

Filesystem precedence is evaluated in this order:

1. Ignore selectors that do not apply to the requested tool.
2. Match the normalized path against applicable globs.
3. Select the deepest matching specificity tier, counting components other than `**`.
4. Within that tier, any strict deny wins.
5. Otherwise the last matching allow or `deny-filter` rule wins.
6. No match means strict denial, but only for tools that have at least one applicable pattern. A tool no selector covers is unrestricted.

The exact-tool, `fs_*`, and `*` selectors participate in the same specificity calculation. Selector specificity alone does not override a deeper path rule.

```cue
patterns: [
	{pattern: "docs/**", effect: "allow"},
	{pattern: "docs/private/**", effect: "deny"},
	{pattern: "**", effect: "deny"},
]
```

`docs/readme.md` is allowed by `docs/**`. `docs/private/key` is denied by the deeper `docs/private/**` rule. `src/main.go` matches only the fallback deny.

## Shell execution

Exec patterns are regular expressions. Scripts are parsed with `mvdan.cc/sh/v3/syntax`; malformed scripts are denied. Pipelines and AND/OR lists are decomposed, and every subcommand must match an allow rule.

`features` apply on their own, with or without patterns. Setting a feature to `false` rejects the construct even when no patterns exist, because feature checks run before any pattern matching.

`exec.enforceFSPermissions` controls whether changes made by `exec` are also checked against `fs_write`, `fs_edit`, and `fs_del` permissions. It defaults to `true`; set it to `false` to skip these post-exec filesystem checks.

```cue
exec: {
	features: {
		allowDefault: false
		allowPipelines: true
		allowAndOr: true
	}
	patterns: [
		{pattern: "^git status$", effect: "allow"},
		{pattern: "^head$", effect: "allow"},
		{pattern: "^echo ", effect: "allow"},
	]
}
```

This permits `git status | head && echo done`. It does not permit output redirection, heredocs, command substitution, or other disabled features.

## Feature defaults and overrides

`allowDefault` supplies the value of every omitted feature flag. It defaults to `true`. Set it to `false` for a deny-by-default policy, then explicitly enable desired features. Note that this changes only which shell constructs may appear; it does not arm pattern restrictions:

```cue
features: {
	allowDefault: false
	allowEvaluation: false
	allowCommandSubstitution: false
	allowProcessSubstitution: false
}
```

CUE resolves these defaults before decoding the policy into Go; individual feature fields remain booleans.

### Feature reference

| Field | Controls |
| --- | --- |
| `allowHeredocs` | `<<` and `<<-` inline documents |
| `allowCommandSubstitution` | `$(...)` and backtick substitution |
| `allowProcessSubstitution` | `<(...)` and `>(...)` |
| `allowSubshells` | Parenthesized subshells and brace groups |
| `allowControlFlow` | `if`, `for`, `while`, and `case` |
| `allowFunctions` | Shell function declarations |
| `allowBackground` | Commands ending in `&` |
| `allowPipelines` | `|` and `|&` pipelines |
| `allowAndOr` | `&&` and `||` lists |
| `allowSequences` | Multiple commands separated by semicolons or newlines |
| `allowArithmetic` | `$((...))` arithmetic expansion |
| `allowRedirections` | Convenience enable for input and output redirection |
| `allowInputRedirects` | `<` and `<>` independently |
| `allowOutputRedirects` | `>`, `>>`, and related output redirects independently |
| `allowExpansions` | `$VAR` and `${...}` parameter expansion |
| `allowEvaluation` | `eval`, `exec`, `source`, and `.` |

### Pipelines versus output redirection

These operations are independent. A pipeline requires `allowPipelines`; writing a file requires `allowOutputRedirects` or the broader `allowRedirections`.

```cue
features: {
	allowDefault: false
	allowPipelines: true
}
```

This allows `cmd | head`, provided both command patterns allow their subcommands. It denies `cmd > file`.

```cue
features: {
	allowDefault: false
	allowOutputRedirects: true
}
```

This allows `cmd > file` when the full command matches an allow pattern, but denies pipelines and input redirects. Regexes for redirects must match the complete printed command; use `(?s)` for multiline commands or heredocs.

Exec patterns use Go regular expressions rather than globs. They have no path-depth specificity: a matching strict deny wins; otherwise the last matching allow or filter rule wins; no match denies. Anchor patterns with `^` and `$` where exact commands are intended, and use `(?s)` when `.` must match newlines.

## Batch behavior

Strict denial rejects the entire batch before execution. Filter denial removes only matching requests, records their errors, and merges those errors back with results from allowed requests. If every request is filtered, no tool execution occurs.

Filesystem changes made through `exec` are checked after execution against write, edit, and delete permissions. Offending changes are not published to the next environment state.

## Security guidance

Prefer `allowDefault: false` with narrowly scoped patterns. Command patterns alone do not make dynamic shell evaluation safe: command substitution, functions, variable expansion, and `eval` can obscure executed commands. Enable those only when their behavior is understood and separately constrained.
