# Code review: session and tool limits consolidation (commit 78f6b5c)

Review of `78f6b5ce0202` ("agent: consolidate limits, permissions, guidance, trim into pkg/agent/policy") against the plan in `docs/working/session-and-tool-limits-plan-1-ds4f.md`.

Scope reviewed: `pkg/agent/policy` (all files), `pkg/agent/config/policy.go`, `pkg/agent/agents/{cue,outcomes,session,context}.go`, `pkg/agent/services/session/{session,service}.go`, `pkg/agent/tools/{filesys,exec}`, `schemas/agentic/policy.cue`, the new test files, and the wiring in `pkg/agent/runtime`.

Validation run for this review: `go build ./pkg/agent/...`, `go test` on `policy`, `config`, `agents`, `services/session` (all green), `cue eval .veg/policy.cue` (evaluates cleanly against the schema), and a manual trace of the callback/accounting paths.

## 1. Verdict

The consolidation achieved what the plan promised. The things the plan told us to look for are all true on disk:

- `pkg/agent/policy` has no `session.Service` reference and no `agent.Context` in its exported API; the only `sync` uses are the tokenizer singleton (`tokenizer.go`) and `Account` (`accounting.go`), both owners of their state, not checks.
- The stateful `limits.Policy` (mutex, counters, `SessionFetcher`, `sessionUsage` history scan) is gone; 2,071 deletions against 3,315 insertions, but the additions are mostly new tests (~1,500 lines of test code) — the production delta is roughly neutral, not the "significant net deletion" the plan projected. That is acceptable: the deletions removed a *broken* structure and the additions include the accounting layer that did not exist before.
- Checks are pure and idempotent: `CheckSession(Usage)`, `CheckModelResponse(resp, Usage)`, `CheckToolLimits(tool, n, Usage)` take supplied numbers and return `Verdict`. The `limits_test.go` suite now constructs rules, supplies numbers, and asserts verdicts — exactly the tell-tale sign §6 asked for.
- The one-owner rule for accounting is honored: `localSession.appendEvent` observes the event only after it is accepted, `replace` (Create/Get/Clone/Splice) rebuilds, and nothing else mutates the account.
- The CUE-first order was followed, and the schema (`schemas/agentic/policy.cue`) matches the Go types field-for-field, including the `event`→`step` rename and the flat tool selector maps with the custom JSON codec.

The design itself is sound and the implementation is faithful. The findings below are real but none of them are architectural; they are enforcement gaps, one dead code path, and a few semantics that differ from what the names suggest.

## 2. Findings

### 2.1 Parallel calls from one response evade per-tool `maxToolCalls` (major)

`CheckToolLimits` (`pkg/agent/policy/limits.go:231`) enforces the per-tool call cap with:

```go
if !allowed(u.Turn.ToolCalls[tool]+1, limits.MaxToolCalls) {
```

`u.Turn.ToolCalls[tool]` is only incremented by `EventDelta` when the tool's **function response** arrives (`accounting.go:44`). So when a model response requests N parallel calls of the same tool, every `BeforeTool` in that batch sees the same snapshot — the counter has not moved yet — and all N are admitted. The cap only bites on the *next* round trip, one response late, and a single oversized parallel batch is never refused at all (it can only be cut off by `step.maxToolCalls`, a different limit).

This is the same "each level assumes the others did their job" hole the plan closed for budgets; the parallel-call case reopened it for per-tool call counts. Fix options: count pending requests at `BeforeTool` time (the hook applies `BatchPlan` already, so a pending-per-tool counter keyed by invocation would fit), or have `CheckParallelCalls`/`CheckModelResponse` reject per-tool parallel counts against the tool selector.

### 2.2 All-filtered deny-filter batches lose the denial entirely (major)

`ApplyBatchPlan` (`pkg/agent/policy/permissions.go:471`) is called from `BeforeTool` with `result == nil` (`agents/cue.go:424`). When every element of a batch is denied by `deny-filter` rules (`planBatch` returns `Kept: []`, `Denied: [...]`), the branch:

```go
if len(kept) == 0 {
    if result != nil { ... }
    delete(args, "requests")
    return
}
```

builds `deniedMaps` and then discards them, and deletes `args["requests"]`. The tool then runs with zero requests and returns an empty result. In `AfterTool`, `MergeFilteredResults` bails out because `args["requests"]` no longer parses — so the model gets `{"results":[]}` with no trace of *why*. The partial-filter case (kept > 0) works because the denial maps are stashed on the first kept request and merged back after the run.

Fix: when `kept == 0`, return a refusal result from `BeforeTool` directly (a `Verdict`-shaped denial covering the whole batch) instead of letting an empty call run.

### 2.3 `sessionView` does not satisfy `UsageReader` (medium, latent)

`agents.Session.Usage()` (`agents/session.go:47`) type-asserts `CanonicalSession.(UsageReader)`. That works for `*localSession` (which implements `Usage()`), but `databaseService.Get` returns a `*sessionView` wrapper whenever `req.After` or `NumRecentEvents` is set (`service.go:301`), and `sessionView` delegates only ID/AppName/UserID/State/LastUpdateTime/Events. Today `PreparePrompt` uses an unfiltered `Get`, so the handle is always a `*localSession` — but the first caller that passes a windowed `Get` gets **silently zero usage**, and every admission check becomes a no-op for that session. Either give `sessionView` a `Usage()` that forwards to `core`, or make `Usage()`'s fallback loud (return a flag / log) rather than a quiet zero.

Related, same shape: sub-agents are built via `BuildAgent` with `sess == nil` (`agents/cue.go` subagent loop), so all of a sub-agent's callbacks read zero usage and its turn/session limits never fire even though its events land in the same session. If sub-agents are meant to be governed, they need the canonical handle threaded through too; if not, the fallback should be documented.

### 2.4 Dead and unused config fields (medium)

- `SessionLimits.MaxBatchSize`, `TurnLimits.MaxBatchSize` (`config/policy.go:28,37`) are validated, merged, and never checked by any code path. No check inspects `Session.MaxBatchSize` or `Turn.MaxBatchSize`; batch size only exists at the tool scope. Either wire them or drop them from the schema — a user setting `turn.maxBatchSize` gets no enforcement and no error.
- `CheckAuthorization` (`permissions.go:313`) and `Denial` (`permissions.go:307`) have no non-test callers; the batch path goes through `planBatch`/`FilterPaths`. `Denial` is explicitly kept "for callers that still hand a payload straight back to ADK" — no such caller remains; consider deleting both or marking them test-only.
- `Verdict.Remaining` and `Verdict.Offset` (the paging triple) are computed by `CheckToolResult` and `CheckParallelCalls` but consumed by **no caller** — `applyResultTrim` uses only `Keep`/`KeepUnit`, and `trimResponseCalls` uses only `Keep`. The fields are the plan's forward-looking paging contract, so keeping them is defensible, but today they are write-only. Worth a comment saying so, and `CheckParallelCalls`' Allow path can produce a nonsense negative (`Remaining: limitValue(max) - n` when `max < 0` yields `-1 - n`, not `-1`).
- `KeepUnit: "calls"` (`limits.go:172`) is a third unit value that `TrimUnits` does not implement and the `TrimSpec` schema does not allow. It happens to be unused (the caller reads `Keep` directly), but it is a latent contract violation if anyone ever routes that verdict through `TrimUnits`.

### 2.5 Trim verdict construction is convoluted and fragile (medium)

`CheckToolResult` (`limits.go:233-267`) computes the token trim, then conditionally overrides with the line trim, choosing the branch by `lineOver && (!tokenOver || lineSpec.First < keptTokens)`. Two problems:

1. Comparing `lineSpec.First` (lines) against `keptTokens` (tokens) is comparing different units. The intent is presumably "prefer whichever trim is more aggressive," but there is no unit-safe basis for the comparison — a 200-line cap vs. a 5000-token cap can pick either depending on content length.
2. When only `lineOver` fires, the verdict's `Limit` stays `"maxOutputTokens"` and the initial `p.deny(...)` detail string interpolates `keptTokens`/`original` as `0/0` before being overwritten. It works, but the intermediate state is wrong-by-construction and the fix for the earlier `trim_test.go` bug lives entirely in this conditional. Cleaner: resolve the applicable trim first (tokens vs. lines, by unit-safe rule), then build one verdict.

### 2.6 Double tokenization on every oversized result (minor, performance)

The per-element `LimitItemOutput` tokenizes each element (`exec.go:88`, `filesys/output.go:10`), then the `AfterTool` hook re-tokenizes the whole result JSON (`toolResultText` + `CheckToolResult`) even when the tool just proved everything is under the cap. With the default 10,500-token cap this is two full tokenizations per element plus one per call. `CheckToolResult` could accept a precomputed count or the tools could signal "already bounded" to skip the re-check; not urgent, but it is O(n) tokenizations for O(n) elements on the common path.

### 2.7 `rawInt`/`rawString` swallow decode errors (minor)

`ToolLimitConfig.UnmarshalJSON` (`config/policy.go:264`) uses `rawInt`, which returns `nil` on any unmarshal failure. A config that says `maxOutputTokens: "many"` silently becomes *unset* (→ inherits the default), rather than failing validation. Given the plan's "no silent degradation" stance, the flat-map decoder should return the error and let `ValidatePolicy`/`Compile` report it.

### 2.8 Small correctness notes (minor)

- `appendEvent` (`services/session/session.go:142`) appends the original `event` but persists state from `processedEvent`; the account observes the same pointer so this is consistent today, but `s.events` holding the un-trimmed event while state was updated from the trimmed one is a pre-existing oddity the accounting work inherited rather than fixed.
- The lazy bootstrap in `appendEvent` (`account == nil → NewAccount + Rebuild(events[:len-1])`) is correct but only reachable if `Create`/`Get` never ran `replace` first; every current construction path does, so the branch is untested dead-ish code. Fine to keep, worth a test if kept.
- `EventDelta` sets `modelRoundTrip` for a `FunctionCall` part via a duplicated branch (`accounting.go:47-52`): both the `FunctionCall` case and `default` compute the same `!isUserTurn`. Intentional (calls and text both mark a step) but the switch reads like a copy-paste; one `modelRoundTrip = !isUserTurn` outside the response case would say it once.
- `verdictResult` emits `limit`/`tool`/`resource` keys even when the values are empty strings. Harmless noise in the model-facing payload; consider omitempty discipline on the map.
- The `name == "*"` regex/glob interplay in `compilePermissions` (`permissions.go:139-158`) took three reads to follow and is the least clear code in the package. A comment on what a `*`-selector pattern is allowed to be (regex for exec, glob for fs) would prevent regressions.
- The zero-value `policy.Usage{Session: ScopeUsage{ToolCalls: map[string]int{}}, Turn: ...}` literal appears in four places (`services/session/session.go:35-40`, `agents/session.go:48,54`, `outcomes.go:20`). One exported `policy.ZeroUsage()` removes the drift risk: add a field to `ScopeUsage` and one forgotten literal compiles fine while silently reporting zero.

### 2.9 Doc/code drift (minor)

- Plan §5.4 and the commit message say the tool status vocabulary gains `denied`/`limited` "alongside ok/error/not_run/interrupted." In code, `denied`/`limited` exist only in the ad-hoc refusal map from `verdictResult` (`outcomes.go:31`); the typed results (`ExecResult.Status`, file result `Status`) still use `error` for denials (`exec.go:142`, `filesys.go:294`). §10.5 records the deviation, but the plan's §5.4 and the commit message overstate what shipped.
- Plan §10.2 lists `CheckAuthorization` as a check in the API table; it is unused (see 2.4).
- The schema still accepts `maxBatchSize` at session/turn scope where enforcement does not exist (2.4). Schema and enforcement are out of sync there.

## 3. What is good

- **The fold rules are the single source of truth.** `ResponseUsage` is the same counting logic as `EventDelta` applied to an unpersisted response (`limits.go:126`), so the pre-commit check and the post-commit accounting cannot drift — this was the plan's sharpest invariant and it is enforced structurally, not by comment.
- **`Account` lifecycle matches the contracts in §5.6 exactly.** Count-on-successful-append, rebuild on wholesale replace, snapshot isolation, turn reset by `InvocationID` with the `turnCounted` dedup — all implemented and all covered by `usage_test.go`, including "failed append not counted" and "rebuild after Splice."
- **`BatchPlan` is the right answer to the one hard case.** The check returns `Kept`/`Denied`/`Strict`/`Malformed` by original index and never touches `args`; the hook applies it; `MergeFilteredResults` restores indices afterward. The separation is clean even though (2.2) the all-filtered corner leaks.
- **`resolveTrim` inheritance is six lines and matches the tree-walk spec** — session → turn → step → tools, each scope falling back to the last set spec above it (`compile.go:93`). The simplicity here is what the whole plan was pushing toward.
- **Test port quality is high.** The permission suites were converted to the new API rather than deleted, and the new coverage (purity/idempotence, accounting unit + boundary, trim inheritance, BatchPlan, verdict paging) targets exactly the invariants the old tests pinned accidentally.

## 4. Recommended follow-ups, in order

1. Fix 2.2 (all-filtered batches) — it silently discards denial information the model needs.
2. Fix or consciously accept 2.1 (parallel calls vs. per-tool `maxToolCalls`); if accepted, document that the per-tool cap is advisory for parallel batches and `step.maxToolCalls` is the real bound.
3. Give `sessionView` a `Usage()` (2.3) and thread the canonical handle to sub-agents or document the exemption.
4. Decide on the dead `maxBatchSize` fields at session/turn scope (2.4) — schema/enforcement mismatch is the worst kind of config surface.
5. Make the flat-map JSON decoding strict (2.7).
6. Cleanups: unit-safe trim selection in `CheckToolResult` (2.5), `policy.ZeroUsage()` (2.8), delete or annotate `CheckAuthorization`/`Denial` and the unused `Remaining`/`Offset` writers, and reconcile plan §5.4/commit message with what actually shipped (2.9).

No blockers for the commit itself; 1 and 2 are the ones I would not let sit through another release.
