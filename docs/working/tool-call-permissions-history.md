# Tool-call permissions: branch history

## Scope

- Branch: `tool-call-permissions` at `1e97ab4`.
- Base: `main` at `510dff6`.
- Commits: 21.
- Branch diff before this documentation pass: 28 files, 3,290 insertions, 232 deletions. Documentation accounts for a substantial portion of the additions.
- Related branch: `tool-call-permissions-veg` at `a8ca717`; it contains an earlier permission-gating fix, but not the final scoped-policy, pair-pattern, or human configuration corrections.

## Timeline

| Commit | Type | Change |
| --- | --- | --- |
| `9eb02a2` | Investigation | Added the first tool-permission investigation report. |
| `b3c3936` | Investigation | Added a system-change report examining callbacks, configuration, environment state, and exec enforcement. |
| `2a91db1` | Investigation | Added another implementation analysis; the retained reports are named by model suffix. |
| `6eeb025` | Design | Synthesized the investigations into one detailed design with ordered rules, strict/filter effects, preflight filtering, and post-exec publication checks. |
| `928fa60` | Design | Refined per-item filtering, discovered-path filtering, and exec checkpoint semantics. |
| `771290b` | Implementation | Introduced the permission configuration model, compiled ordered rules, filesystem/regexp matching, callbacks, changed-path reporting, and post-exec authorization. |
| `f8461ba` | Refactor | Grouped patterns by tool selector instead of representing every rule as an independent flat entry. |
| `bd9517e` | Implementation | Added shell parsing and split pipelines and AND/OR lists into individually authorized commands. |
| `0d5f105` | Fix | Changed filesystem rule resolution to prefer deeper matching path patterns over broad rules. |
| `373993e` | Implementation | Added independently configurable shell features, including redirections, expansions, substitutions, control flow, and evaluation. |
| `7d7505c` | Refactor | Renamed exec feature fields to the `allow...` configuration vocabulary. |
| `442afd0` | Refactor | Moved permission definitions into the canonical agent schema and aligned configuration decoding with it. |
| `fd1b0c5` | Cleanup | Removed the superseded `schemas/agentic/agentic.cue` file and old definition. |
| `aabf493` | Cleanup | Simplified CUE definitions and removed redundant schema structure. |
| `b548f81` | Cleanup | Standardized permission naming. |
| `9166368` | Fix | Made selectors independent: configuring one tool no longer imposed unmatched denial on unrelated tools; features alone did not arm pattern matching. |
| `e20a83b` | Fix | Combined scoped selectors with features-only exec configuration and added `exec.enforceFSPermissions`, defaulting to `true`. |
| `53ab1fa` | Fix | Changed CUE patterns from map/object forms to ordered `[pattern, effect]` pairs and added JSON decoding tests. |
| `9cfe394` | Cleanup | Removed unintended generated/git metadata from the change set. |
| `1e97ab4` | Cleanup | Restored actual project settings and retained explanatory notes around tool limits. |

## Design evolution

### 1. Investigation

The initial reports established the relevant existing boundaries:

- `pkg/agent/agents/cue.go` constructs built-in tools and owns ADK callbacks.
- `BeforeToolCallbacks` can short-circuit execution with a structured result.
- All governed filesystem and exec requests are batched under `requests`.
- `pkg/agent/services/environ/dagger_exec.go` already compared containers with Dagger change sets.
- `currEnv` is the session's publication boundary; an after-tool callback would run too late to prevent publication.

Early ideas that did not survive unchanged:

| Early proposal | Final direction |
| --- | --- |
| `allow`, `deny`, and interactive `ask` | `allow`, `deny-strict`/`deny`, and `deny-filter`; `ask` deferred. |
| Package-global active policy | Compiled per-agent policy captured by callbacks and tools. |
| Boolean "filesystem changed" check | Complete added, modified, and removed path metadata. |
| Warning or rollback after exec | Withhold the candidate environment from session state before updating `currEnv`. |
| All-or-nothing batches only | Strict batch rejection or per-item filtering, according to the matched rule. |

### 2. Fused design

`tool-call-changes-report-fusion.md` provided the implementation plan:

- Project defaults plus agent rules.
- Ordered decisions and unmatched denial for governed resources.
- Filesystem doublestar globs and exec Go regular expressions.
- Strict preflight denial before any item executes.
- Per-item filtering with original-index restoration.
- Discovered-path filtering for list, glob, and grep.
- Changed-path checks immediately before session publication.
- Per-item execution for filtered exec so later scripts never build on denied state.
- No user-level configuration, approval persistence, or interactive approval UI.

The implementation retained these major boundaries but changed the configuration and precedence model.

### 3. Ordered rules to grouped selectors

The initial implementation used flat `{tool, pattern, effect}` rules. The branch later moved to:

```cue
permissions: {
    fs_read: {
        patterns: [
            ["docs/**", "allow"],
            ["docs/private/**", "deny"],
        ]
    }
    exec: {
        features: allowDefault: false
        patterns: [["^git status$", "allow"]]
    }
}
```

Consequences:

- A selector owns its patterns and exec settings.
- Supported selectors are `*`, `fs_*`, `exec`, and individual supported filesystem tool names.
- Agent `permissions` replace the complete project map rather than appending to it.
- An explicitly empty agent map removes inherited restrictions.
- A selector without patterns does not govern its tool.

The retained fusion report describes the earlier flat-list and append behavior; `docs/agent/tool_permissions.md` describes current behavior.

### 4. Shell feature controls

Exec authorization split into two checks:

1. Parse the script with `mvdan.cc/sh/v3/syntax` and enforce feature flags.
2. Print and match decomposed commands with configured regular expressions.

Feature flags cover:

- Heredocs; command and process substitution.
- Subshells/groups and control flow.
- Functions and background jobs.
- Pipelines, AND/OR lists, and sequences.
- Arithmetic and parameter expansion.
- Input, output, and convenience redirection controls.
- `eval`, `exec`, `source`, and `.`.

CUE resolves omitted flags from `allowDefault`, which defaults to `true`. Go therefore receives concrete booleans rather than tri-state fields.

### 5. Filesystem precedence

Filesystem decisions evolved from simple ordered matching to path-specific precedence:

1. Collect applicable matching globs across exact, `fs_*`, and `*` selectors.
2. Count components other than `**` as specificity.
3. Use only the deepest matching tier.
4. Let a strict deny win within that tier.
5. Otherwise let the last matching allow or filter decision win.
6. Strictly deny unmatched paths only when an applicable selector governs the tool.

This permits a deep public allow inside a broader private deny without making selector type itself the precedence rule.

### 6. Scoped and combined policies

Two late fixes addressed interactions between independent settings:

- `9166368` stopped an `exec` policy or one filesystem selector from implicitly denying every other tool.
- `e20a83b` restored the ability to combine those scoped policies with features-only exec configuration and optional post-exec filesystem enforcement.

The intended model is now:

- Shell features constrain exec whether or not patterns exist.
- Patterns constrain only tools covered by a selector with patterns.
- Post-exec filesystem authorization checks the union of `fs_write`, `fs_edit`, and `fs_del` decisions.
- `enforceFSPermissions: false` disables only the post-exec filesystem check, not preflight exec feature or pattern checks.

## Branch artifacts

### Runtime implementation

| File | Responsibility |
| --- | --- |
| `pkg/agent/config/types.go` | Permission maps, pattern pairs, effects, exec features, and JSON decoding. |
| `schemas/agentic/agent.cue` | Agent permission schema, exec extension, and shell feature defaults. |
| `pkg/agent/runtime/runtime.go` | Decode project-level `@agentic(permissions)` values. |
| `pkg/agent/tools/permissions/permissions.go` | Compilation, authorization, batch filtering, result merging, and changed-path checks. |
| `pkg/agent/tools/permissions/shell.go` | Shell parsing, feature enforcement, and command decomposition. |
| `pkg/agent/agents/cue.go` | Per-agent compilation and ADK callback/tool wiring. |
| `pkg/agent/tools/filesys/filesys.go` | List/glob/grep discovered-path filtering. |
| `pkg/agent/tools/exec/exec.go` | Strict post-exec authorization before `currEnv` publication. |
| `pkg/agent/tools/exec/filtered.go` | Single-item filtered execution and checkpoint publication. |
| `pkg/agent/services/environ/dagger_exec.go` | Per-item candidate URIs and changed-path enumeration. |

### Tests

- `pkg/agent/tools/permissions/permissions_test.go`: compilation, resources, malformed arguments, filtering, changed paths, and policy isolation.
- `pkg/agent/tools/permissions/precedence_test.go`: path specificity, selector precedence, normalization, and strict batch behavior.
- `pkg/agent/tools/permissions/scope_test.go`: selector independence and features-only policies.
- `pkg/agent/tools/permissions/shell_test.go`: shell constructs, decomposition, features-only authorization, and filesystem-enforcement toggle.
- `pkg/agent/tools/exec/exec_test.go`: strict non-publication, allowed publication, and filtered checkpoint progression using a fake runner.
- `pkg/agent/agents/permissions_test.go`: before/after callback filtering and original-index restoration.
- `pkg/agent/config/permissions_test.go`: ordered pair decoding and rejection of obsolete object patterns.

### Documentation

- `docs/working/tool-call-changes-report-{glmf,kimi,lilq}.md`: independent investigations and implementation proposals.
- `docs/working/tool-call-changes-report-fusion.md`: synthesized pre-implementation design; useful for rationale, not current configuration syntax.
- `docs/agent/tool_permissions.md`: current user-facing semantics and examples.
- `pkg/agent/tools/AGENTS.md`: subsystem summary; its opening permission sentence still refers to the earlier flat representation.
- `tool-call-permissions-{history,report,review}.md`: branch history, current-state report, and final code review.

## Prior review material

No completed permission-specific code review existed in the current worktree before this pass.

Reviewed historical material:

- The four design/investigation reports above, especially their security limitations and test plans.
- `a8ca717:docs/tmp/tool-limit-review.md`: a tool-limits review carried on the related branch, not a review of this permission implementation. Its conclusions do not validate permission behavior.
- `470fca5:docs/temp/three-way-human-review.md`: an unrelated chat-TUI review template.
- Final human cleanup commits, which corrected project settings and removed incidental review artifacts.

The fused design's test plan remains useful for identifying missing integration coverage, but its append-based override model and flat rule syntax are superseded.
