# Tool Call Permissions — Investigation Report

## Goal

Add a basic permission system for agent tool calls, OpenCode style:

1. `fs_*` and `exec` tools can be allowed, denied, or set to ask.
2. `fs_*` rules match with doublestar globs (go.mod already has `github.com/bmatcuk/doublestar/v4 v4.10.0`); `exec` rules match with Go regexp against the script.
3. `exec` also honors the edit permission after execution, by checking whether the Dagger environ changed (fs mutation via shell still requires edit).
4. Config: project-level defaults for all agents, with per-agent overrides. Only `REPO/.veg/...` is considered; `$HOME/.veg/...` merging is explicitly out of scope.

## Current State (first-party code only)

### Where tool calls flow

- Tools are created in `pkg/agent/agents/cue.go` (`buildTools`) from `agt.Tools` names, e.g. `fs_read` -> `filesys.FilesysRead`, `exec` -> `exec.Exec`.
- ADK invokes tools through `BeforeToolCallbacks` in `addCallbacks` (`pkg/agent/agents/cue.go:354`), which today only runs `limits.GuardBatchArgs(t.Name(), args)`.
- `limits.GuardBatchArgs` shows the deny pattern already in use: returning a non-nil `map[string]any` from `BeforeToolCallback` short-circuits the tool. Current shape is `{"status": "error", "error": "..."}`. A permission denial reuses this exact mechanism with a distinct status so the model can retry differently.
- All fs tools and `exec` are batched: args carry a `requests` array (`ReadArgs`, `WriteArgs`, `EditArgs`, `DeleteArgs`, `ExecArgs`, ...). Permission checks must look inside `args["requests"]`, not top-level args. Single-item tools (`fs_mkdir`, `fs_rename`, `fs_copy`) carry their fields at the top level.

### Activity/event surfacing (for the ask flow)

- `pkg/agent/agents/session.go` — `Session.Emit(Activity{Stage, Message, CallID, Index, Status})` over `ActivityChan`/`OnActivity`; TUI routes `StageExec` for tool progress and other stages as a status line (`pkg/agent/cmd/tui/chat.go`, `activityMsg` case).
- Dialog infrastructure exists and is generic: `pkg/agent/cmd/tui/dialog_registry.go` (`dialogSpec`, `DialogContext`, `dialogManager` in `dialog.go`). A permission prompt is a new dialog spec, opened on an incoming activity rather than a keybinding.

### Exec -> fs change detection (already exists)

- `pkg/agent/services/environ/dagger_exec.go`: `ExecBatch` runs scripts, then calls `hasFilesystemChanges(ctx, base, working)` (line 118/155) which diffs the working container against the base via `Changes().AddedPaths/ModifiedPaths/RemovedPaths`. This is the same signal needed to enforce "exec counts as an edit" — if the exec batch changed the fs and edit is not permitted for the matched paths, the change is already published as a new environ version, so enforcement here is detect-after-the-fact (report + optionally rollback or deny next time), not prevent.

## Design

### Config schema (CUE)

In `schemas/agentic/agent.cue` (agent) and the project-level `.veg/agents.cue` / a new `permissions` section:

```cue
permissions: {
  fs_read:  {allow: [...string], deny: [...string], ask: [...string]}
  fs_write: {allow: [...string], deny: [...string], ask: [...string]}
  fs_edit:  {...}
  fs_del:   {...}
  exec:     {allow: [...string], deny: [...string], ask: [...string]} // regexps
}
```

- `fs_*` values are doublestar glob patterns matched against the path argument(s) of each request item.
- `exec` values are Go regexp patterns matched against each script string.
- Precedence per pattern list: `deny` > `ask` > `allow`; unmatched -> default (allow for read-like tools, ask for `fs_write`/`fs_edit`/`fs_del`/`exec`, following OpenCode's conservative defaults).
- Project defaults live once in the project config (`agents.cue`-level `permissions`), and each agent may override: `agents: coding: {permissions: {...}}`.

### Go config

In `pkg/agent/config/types.go`, alongside `ToolLimits` (the model to follow — it already has project defaults + per-agent override via `MergeToolLimits`):

```go
type ToolPermissions struct {
  Allow []string `json:"allow"`
  Deny  []string `json:"deny"`
  Ask   []string `json:"ask"`
}
type Config struct { ... Permissions map[string]ToolPermissions } // key: tool name
// Agent gets: Permissions map[string]ToolPermissions `json:"permissions"`
```

Merge helper `MergeToolPermissions(base, override map[string]ToolPermissions)` — per tool, per list: override replaces when set, otherwise base wins (same zero-means-unset convention as `MergeToolLimits`).

### Runtime check

New package `pkg/agent/tools/permissions` (sibling of `limits`), configured in `buildAgentWithPrompt` next to `limits.Configure`:

- `Configure(cfg)` compiles regexps once at agent build; glob compilation via `doublestar.Compile` at build time too, so per-call cost is just matching.
- `Check(toolName string, args map[string]any) Decision` called from the existing `BeforeToolCallbacks` entry in `addCallbacks`, before `limits.GuardBatchArgs`.
- Path extraction: for batched tools, iterate `args["requests"]` and read the `path`/`src`/`dst` fields; for `exec`, read `requests[i].script`. Non-conforming shapes fall through to deny (safe default).
- Decision outcomes:
  - `allow` -> return `nil` from the callback, tool runs normally.
  - `deny` -> return `{"status": "error", "error": "permission denied for <tool> matching <pattern>", "permission": "denied"}` (same short-circuit shape as `limits.withheld`).
  - `ask` -> the callback emits an Activity/`Ask` event on the session and blocks pending a decision. Implementation options:
    a. Simplest first cut: treat `ask` as interactive-only — if no interactive channel is attached (headless/server), fall back to deny. The TUI dialog is opened via the existing `dialogSpec` mechanism when the ask event arrives; the decision is injected back via session state (`ctx.State().Set("permission:<callID>", "allow"/"deny")`) or by resuming the blocked callback on a channel held by the Session.
    b. The channel-resume variant keeps the ADK callback synchronous: `permission.Await(callID)` parks on a channel that the TUI/answer path signals. Needs a timeout (default deny) to avoid a stuck session.
- Per-request granularity: a batched call can mix allowed/denied paths. First cut: all-or-nothing per tool call (any denied item denies the whole call, with the offending items named in the error). Item-level filtering is a follow-up.

### Exec honors edit

- After `ExecBatch` succeeds in the exec tool handler, if `resp.NextUri != currUri` (i.e. the environ version advanced = fs changed), check the exec tool's permission config: if the matched rule was only `allow` (script-level) but the tool-level `edit` permission for the affected paths is not granted, treat as a violation: report via Activity with the changed paths (available from the diff in `hasFilesystemChanges`) and optionally roll the environ back to `currUri` (the version chain already supports this — environ URIs are tagged versions).
- Minimal viable version: exec keeps its own allow/deny/ask on script patterns; when a script mutates the fs and the agent lacks `fs_edit` permission (any path), the exec result is annotated with a permission warning. Full rollback is a follow-up.

## Files to touch

| File | Change |
| --- | --- |
| `schemas/agentic/agent.cue` | add `permissions` field to Agent |
| `.veg/agents.cue` (project config) | project-level default permissions |
| `pkg/agent/config/types.go` | `ToolPermissions`, merge helper, `Agent.Permissions` |
| `pkg/agent/tools/permissions/` (new) | compile patterns, `Check`, ask/deny/allow resolution |
| `pkg/agent/agents/cue.go` | wire `Configure` next to `limits.Configure`; call `Check` in `BeforeToolCallbacks` |
| `pkg/agent/agents/session.go` | Activity/ask plumbing (new Stage + Status constants as needed) |
| `pkg/agent/cmd/tui/` | permission prompt dialog (new `dialogSpec`) + answer path |
| `pkg/agent/tools/exec/exec.go` | post-exec fs-change check against edit permission |
| `pkg/agent/services/environ/dagger_exec.go` | (read-only use) reuse `hasFilesystemChanges` diff output for reporting |

## Open questions

1. Default posture when nothing is configured: allow-all (today's behavior) or deny-by-default? Suggest allow-all when no `permissions` key exists at all, so existing projects keep working.
2. Does `ask` need to work in the server/websocket runtime (`pkg/agent/runtime/`), or TUI-only for now?
3. Should `exec` fs-change enforcement roll back the environ or just warn?
4. Pattern matching against absolute or repo-relative paths? Environ paths are container-relative; rules will most naturally be written repo-relative, so the check should normalize against the environ workdir before matching.
