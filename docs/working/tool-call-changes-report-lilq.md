# Tool Call Permission System — Changes Report

Investigation for adding a basic permission system to veg's agents (OpenCode-style), covering:

1. `allow` / `deny` per tool (`ask` deferred)
2. `fs_*` rules matched with doublestar glob, `exec` rules with Go regexp
3. `exec` additionally checked against edit paths after the command runs (Dagger-based verification)
4. Project-default config for all agents with per-agent override (no `$HOME`/repo merge work in this pass)

Status: investigation only — nothing implemented yet.

---

## 1. Current state

### Tool execution path

All built-in tools are created in `pkg/agent/agents/cue.go` (`buildTools`) from `agt.Tools`, registered by name (`fs_read`, `fs_list`, `fs_glob`, `fs_grep`, `fs_edit`, `fs_write`, `fs_del`, `exec`). There is **no permission check anywhere** today — every allowed tool runs against whatever environ (`currEnv`) the session holds.

Existing guardrails are output-only (`pkg/agent/tools/limits`):

- ADK callbacks wired in `addCallbacks` (`pkg/agent/agents/cue.go`):
  - `BeforeToolCallback` → `limits.GuardBatchArgs(t.Name(), args)` — bounds the `requests` array.
  - `AfterToolCallback` → `limits.GuardToolResult(ctx.InvocationID(), result)` — per-turn output budget.
  - `AfterModelCallback` → `limits.LimitToolCalls(res)` — drops excess tool calls from one model message.
- The denials surface as ordinary tool results (`{"status":"error","error":...}` or Go errors from handlers), which is exactly how a deny should surface too.

Key structural facts:

- Args reaching `BeforeToolCallback` are already decoded to `map[string]any`; batch tools carry `args["requests"]` as `[]any`. Per-item fields (`path`, `glob`, `regexp`, `script`) are reachable there without touching each handler.
- The limit-exceeded `notice()` pattern (guidance text + withheld content) is a good template for deny messages returned to the model.
- `tool.Toolset` exists but `buildTools` ignores `agt.Toolsets`; toolsets (`fs_query`, `fs_mutate`) are declared in `.veg/tools.cue` only.

### Config plumbing

- Config type: `pkg/agent/config/types.go`. `Config` has top-level `Limits ToolLimits` merged with per-agent `Agent.Limits` via `config.MergeToolLimits` and pushed through `limits.Configure(...)` at agent build time. `Agent` currently carries no permission fields.
- Loading: `@agentic` tagged values in `.veg/*.cue` decode into `Config` (`BackfillAgentic` in `pkg/agent/runtime/runtime.go` handles `kind: "agent" | "tool" | "limits" | ...`; `OldAgenticCUE` is the older whole-package decode used by `ReadEnvConfig`).
- Project scope today: exactly one root — `$REPO/.veg` (git root discovery in `ReadEnvConfig`). There is no user-level (`$HOME/.veg`) load path yet; the request explicitly defers that merge, so "project default" just means: a config layer applied to every agent unless the agent overrides it.

### Environ service (matters for #3)

`pkg/agent/services/environ` implements the client over Dagger:

- Every mutating op returns a **new versioned URI** (`oci://...:N`); `currEnv` in agent state is bumped after `EditFiles`/`WriteFiles`/`ExecBatch`.
- Mutators exist per file op: `dagger_fs_mutate.go` (`EditFile`, `WriteFile`, `Delete`, `Copy`, `Move`), `dagger_exec.go` (`ExecBatch`), queries in `dagger_fs_query.go` (`Stat`, `ReadDirectory`, `GlobDirectory`).
- Because envs are content-versioned, "did the exec change files the fs rules protect?" is answerable by diffing two directory URIs rather than parsing shell output. See §3.

### doublestar availability

`github.com/bmatcuk/doublestar/v4 v4.10.0` is already a direct dependency and used in `pkg/yagu/glob.go` (`doublestar.PathMatch`). No new dep for rule matching. Go stdlib `regexp` covers exec rules. `regexp2` is present but indirect only.

---

## 2. OpenCode reference model

From `.extern/opencode/packages/core/src/permission.ts` (+ `permission/policy.ts`, `shell/permissions.ts`):

- Rules are `{ action, resource, effect }` with effect `allow | deny | ask`, stored as a **ruleset**; evaluation is first-match over ordered rulesets, later narrow denies can re-deny a blanket allow.
- Agent-owned ruleset (`agent.permissions`) plus session-level ruleset layered on top; a missing agent ruleset denies everything.
- `Permission.Service` exposes `assert` / `allows` / `reply` / `ask`; `ask` parks a deferred until a human replies (this is the piece deferred here).
- Saved "allow always" entries are persisted per project (`PermissionSaved`) — not needed for this pass.
- Shell commands are parsed by `ShellParse.scan` into subcommand resources, then matched against rules; unparseable commands with any configured shell deny fail closed (`UnverifiableError`). This is the closest analogue of requirement #3's spirit.

Takeaways to copy (conceptually, in Go):

- ordered rule lists, deny-wins semantics, agent rules overriding project rules wholesale
- deny results delivered to the model as tool-level failures with a reason string, never as panics
- fail-closed posture when a rule *cannot* be evaluated (relevant for exec: an unverifiable script must not silently pass)

What to drop for now: interactive ask/reply plumbing, session rulesets, saved-always persistence, URL/site logic, plugin hooks.

---

## 3. Proposed design

### 3.1 Config shape

New CUE schema, parallel to `limits.cue` — `.veg/permissions.cue` (whole-package) plus `@agentic(permissions)` so `BackfillAgentic` picks it up like `limits` does:

```cue
package config

// rules are evaluated in order; first match wins; deny beats allow on tie?
permissions: {
    @agentic(permissions)

    // applies to every agent unless the agent sets its own list
    agents: {
        // per-tool defaults when the agent has no matching rule
        default?: "allow"

        fs: [...rule]
        exec: {...}
    }
}

rule: {
    // doublestar glob against the tool's resource (see 3.2)
    match: string
    // allow | deny ("ask" reserved, treated as deny for now)
    effect: "allow" | "deny"
}
```

Go side, mirroring `ToolLimits`:

```go
// pkg/agent/config/types.go
type PermissionRule struct {
    Match  string `json:"match"`  // doublestar glob for fs_*, go regexp for exec
    Effect string `json:"effect"` // "allow" | "deny" | "ask"
}

type PermissionConfig struct {
    // rules per tool-group; agent list replaces, never merges
    Fs   []PermissionRule `json:"fs"`
    Exec []ExecRule        `json:"exec"`
    // paths guarded indirectly by exec (edit-guard, §3.3)
    GuardEditPaths []string `json:"guardEditPaths"`
}

type Agent struct {
    ...
    Limits ToolLimits       `json:"limits"`
    Permissions PermissionConfig `json:"permissions,omitempty"` // nil = inherit project default
}
```

Merge semantics: same convention as `MergeToolLimits` — `len(rules) == 0` means unset and inherits the project default; a non-empty agent list **replaces** the project list entirely (OpenCode does per-agent replacement, and merging ordered rule lists is ambiguous about precedence). `Config.Permissions` holds the project default.

Because `limits.Configure` is global-mutable today (package-level vars guarded by a mutex, called per agent build), permissions should follow the same interim pattern but note the caveat in §6: multiple agents sharing a process get last-Configure-wins. Better: move resolution into `buildAgentWithPrompt` where `cfg` and `agt` are both in hand and pass the resolved policy into the callback closure explicitly.

### 3.2 Matching

**fs tools.** Resource = the `path` argument of each item. Rule patterns are doublestar globs, e.g. `docs/**`, `*.env`, `**/secrets/*`. Match helper:

```go
func matchRule(rules []PermissionRule, resource string) (string /*effect*/, bool) {
    for _, r := range rules {
        if ok, err := doublestar.PathMatch(r.Match, resource); err == nil && ok {
            return r.Effect, true
        }
    }
    return "", false // no rule matched → policy default (allow)
}
```

Note: `doublestar.PathMatch` is single-pattern matching only; prefix semantics come from writing `dir/**`. Normalize args the same way for both the allow-check and the glob-syntax rules: strip `./`, reject absolute escapes at policy level if desired (session uris are repo-scoped anyway, so lower risk).

Per-tool group mapping:

| tool | action | resource |
| --- | --- | --- |
| fs_read / fs_list / fs_glob / fs_grep | read-ish | request.Path (for glob: the `glob` pattern itself) |
| fs_write / fs_edit / fs_del | mutate | request.Path |
| exec | exec | `request.Script` (regexp) |

Rules could key off tool name groups (`"fs_read:deny"`) or stay path-only. Path-only matches OpenCode (`action` is the tool, `resource` is the path); recommend keeping both dimensions: `action: "fs_write"` + `match: "docs/**"` lets a project deny deletes everywhere while allowing writes in scratch dirs. Minimal viable: split `Permissions.Fs` into optional per-action sub-lists, with a flat list applying to all fs tools.

**exec.** Resource = the script string, matched with Go `regexp` (`regexp.MustCompile` at config-decode time; invalid regex is a config error, fail fast). Semantics: `^(\s*)(rm -rf|sudo|curl .*\| sh)\b` style anchors. Recommendation: match the whole script with `FindString`-style search (not full-anchor `MatchString`) since scripts are multiline blobs; document that `^`/`$` apply per line with the `(?m)` flag users can include themselves.

### 3.3 Where the check goes

Two options:

**(a) New ADK BeforeTool callback in `addCallbacks`** (recommended): symmetric with `limits.GuardBatchArgs`, no changes to handlers.

```go
c.BeforeToolCallbacks = append(c.BeforeToolCallbacks,
    llmagent.BeforeToolCallback(func(ctx agent.Context, t tool.Tool, args map[string]any) (map[string]any, error) {
        if resp := permissions.GuardToolCall(t.Name(), args, agt.Permissions, cfg.Permissions); resp != nil {
            return resp, nil // {"status":"error","error":"permission denied: ..."} shaped like limits.withheld
        }
        return nil, nil
    }),
)
```

The callback walks `args["requests"]` items, extracts `path`/`glob`/`script` per tool name, evaluates, and denies per-item. Limitation vs per-handler checks: batched calls need the item loop in the guard (same as `GuardBatchArgs` already does), and denial granularity becomes "whole batch or per-item error entry" — per-item error entries fit the existing `{status,error}` result shapes fine.

**(b) Inside each handler** next to `limits.CheckBatch`. More precise (handlers know arg types natively), but 8 call sites and drift-prone.

Recommend (a); (b) later if exec needs richer argv analysis.

Return shape: reuse the `limits.withheld(errText)` pattern so the TUI/status code (`toolResultMarker`) already renders it as a red cross, and the model gets actionable text.

### 3.4 exec honors edit rules — post-hoc Dagger check

The stated intent: exec must not become a bypass of fs write/edit/delete restrictions, checked *after* the run with Dagger. Design:

1. Config lists guarded paths (either explicit `guardEditPaths`, or derived automatically: any `deny` rule under the fs mutate actions is its guarded set — cleaner, zero extra config).
2. `exec` handler snapshots the relevant subtrees before `ExecBatch` (cheap: record directory listing hashes / use existing `getDagDir` on `currUri`).
3. After `ExecBatch` returns and `currEnv` is bumped to `resp.NextUri`, diff old vs new for guarded paths:
   - If Dagger gains `Directory.Diff` usage elsewhere it can be reused; otherwise compare `ReadDirectory` recursive listings + file contents for small trees, or hash subtrees via `Directory.Serialized`/export. Pragmatic v1: compare recursive listings and mtimes-hashes only for guarded prefixes.
4. On violation, do **not** roll back (the env version already advanced and rollback semantics are out of scope); instead:
   - mark the offending exec result(s) `status: "error"` with an explicit message: "exec modified guarded path(s) X — treat as denied",
   - optionally restore the guarded paths in a follow-up mutation (write old contents back via `environ.Client().WriteFiles/EditFiles`) so the session stays consistent. Restore is cheap with versioned envs and recommended.
5. Fail-closed: scripts we cannot analyze don't matter here since the check is outcome-based, not parse-based — a nice property of the Dagger-diff approach vs OpenCode's scanner.

Cost note: the diff runs inside the container engine after every exec batch when any guarded path exists; keep it scoped to guarded prefixes only.

Alternative rejected: pre-exec static scan (OpenCode-style parser). Requirement says "checking with dagger after", and outcome-based checking catches every channel (heredocs, curl-pipe, indirect writes), at the price of letting the write happen once and reverting it.

### 3.5 Project default + per-agent override

- Project default lives at `Config.Permissions`, loaded like `limits` (`@agentic(permissions)` tag → `BackfillAgentic` case "permissions" → `agentconfig.MergePermissionConfig(cfg.Permissions, l)` field-by-field).
- Per-agent override: `agents.<name>.permissions` replaces the default (or sets it when the project has none). Resolution happens in `buildAgentWithPrompt` before wiring callbacks; store the resolved `PermissionConfig` in the closure (not a package global, unlike `limits.Configure` — avoid the shared-state footgun while it's still greenfield).
- Deferred by request: `$HOME/.veg/...` merge with `$REPO/.veg/...`; today's loader already resolves only the repo root (`ReadEnvConfig`), so this drops straight in when multi-tier loading lands (the TODO already sits in `ReadEnvConfig`).
- Also wire `defaults.permissions` if `SessionDefaults` should carry it — optional, skip unless asked.

### 3.6 Files touched (est.)

| File | Change |
| --- | --- |
| `pkg/agent/config/types.go` | `PermissionConfig`, `PermissionRule`, `Agent.Permissions`, `Config.Permissions`, merge helper |
| `.veg/permissions.cue` (new) | project default rules, `@agentic(permissions)` |
| `.veg/agents.cue` | (optional) sample per-agent override |
| `pkg/agent/runtime/runtime.go` | `case "permissions"` in `BackfillAgentic` |
| `pkg/agent/agents/cue.go` | resolve policy in `buildAgentWithPrompt`, new `BeforeToolCallback` |
| `pkg/agent/tools/permissions/` (new pkg) | rule matching (doublestar, regexp), `GuardToolCall` |
| `pkg/agent/tools/exec/exec.go` | pre/post Dagger diff for guarded paths, restore step |
| `pkg/agent/tools/AGENTS.md` | document the subsystem |
| `docs/working` report | update with decisions made during implementation |

---

## 4. Rollout order

1. Types + CUE + loader (pure plumbing, testable by decode).
2. Pure matcher package + unit tests (glob semantics, regexp validation, replace-vs-merge resolution).
3. `BeforeToolCallback` wiring with deny → withheld-shaped result; manual test via TUI on `coding` agent.
4. exec guard: derive guarded paths from deny rules, pre-snapshot, post-diff, error-mark; add restore-mutation.
5. Docs + `veg env sync veg-cli-local` validation pass.

## 5. Open questions

- Deny message wording: plain "permission denied: <rule>" vs limits-style guidance prose. Guidance style keeps the model unstuck; recommend guidance style.
- Should unmatched fs access default `allow` (OpenCode-ish with per-agent default ruleset) or `deny` (safer)? Recommend `allow` for parity with current behavior; configs opt into restrictions.
- `fs_glob`/`fs_grep`: match against the pattern argument or the search root path? Both? (Both is cheapest and least surprising.)
- Toolset references (`agt.Toolsets` unused today): permissions keyed by tool name will simply apply once toolsets expand — no extra work, but worth noting.
- Does "edit" in requirement 3 mean only `fs_edit`, or all mutate actions (`fs_write`, `fs_del`)? Treating all three as guarded mutations is near-zero extra work; confirm.
- Ask flow: future work will need a session-level approval channel (`Session.Emit` Activity already streams events to TUI/webview clients — an approval request would ride the same bus).
