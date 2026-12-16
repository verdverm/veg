# Agent Policy

Compiled agent rules, pure limit/permission checks, usage accounting, and the runtime-wide tokenizer.

**Sparknotes:** one immutable `Policy` per agent; checks return `Verdict` values; callers apply effects. `Account` is the only mutable usage owner and belongs to the session, not a check. Permissions cover built-in `fs_*` and `exec`; limits cover session, turn, step, and tools.

## Contents

| File | Purpose |
| --- | --- |
| [`compile.go`](compile.go) | `Compile`, immutable `Policy`, selector compilation, trim inheritance. |
| [`verdict.go`](verdict.go) | `Allow`/`Deny`/`Trim`/`Stop`, `Verdict`, `Usage`, `ScopeUsage`. |
| [`limits.go`](limits.go) | Session/response/tool checks, selector-resolved limits, token helpers. |
| [`permissions.go`](permissions.go) | Resource authorization, filesystem precedence, batch plans and merging. |
| [`shell.go`](shell.go) | Shell parsing, feature checks, pipeline/AND-OR decomposition. |
| [`guidance.go`](guidance.go) | Guidance selection, notice formatting, `TrimTokens`. |
| [`accounting.go`](accounting.go) | Pure event fold and mutex-protected `Account`. |
| [`tokenizer.go`](tokenizer.go) | Process-wide local/HTTP tokenizer selection. |

## Key contracts

- `Policy` has no session service, database, `agent.Context`, invocation counters, or policy mutex.
- Checks do not mutate arguments/results or persist events. Callback and tool boundaries apply their verdicts and plans.
- `CheckToolCall` returns `(Verdict, *BatchPlan)`. `ApplyBatchPlan` is called by `BeforeTool`; `MergeFilteredResults` by `AfterTool`.
- Limit scopes are ordered `session`, `turn`, `step`, `tools`. Omitted limits inherit defaults, `-1` means unlimited, and `0` is a zero cap.
- `Account.Observe` runs once per accepted session event; `Rebuild` runs after history replacement. Snapshots deep-copy tool-call maps.
- Injected project context is tagged with `InjectedContextKey` and contributes no usage.
- Token trim specs inherit `session -> turn -> step -> tools`; only the tools spec currently bounds tool results.
- Exec post-checks control environment publication, not rollback or external side effects.

## Main consumers

| Consumer | Integration |
| --- | --- |
| `pkg/agent/agents/cue.go` | Compile once per agent; wire ADK callbacks and tools. |
| `pkg/agent/agents/outcomes.go` | Turn verdicts into tool/model outcomes; apply output/call trims. |
| `pkg/agent/agents/context.go` | Policy-aware context reads and synthetic event injection. |
| `pkg/agent/services/session/session.go` | Own and expose the canonical `Account`. |
| `pkg/agent/tools/filesys` | Batch checks and discovered-path authorization. |
| `pkg/agent/tools/exec` | Shell policy use and changed-path publication checks. |

## Tests

`limits_test.go`, `permissions_test.go`, `precedence_test.go`, `scope_test.go`, and `shell_test.go` cover checks and precedence. `accounting_test.go` plus `accounting_invariants_test.go` pin event folding and rebuild equivalence. `trim_test.go` covers token-prefix application. Callback, exec-publication, and session-boundary tests live in their consuming packages.

## Related

Detailed internals: [`docs/devs/agent/policy.md`](../../../docs/devs/agent/policy.md).

Configuration guide: [`docs/user/agent/policy.md`](../../../docs/user/agent/policy.md).
