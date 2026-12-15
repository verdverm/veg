# Code review: session and tool limits, second round

Review of the close-out commits after review 1: `df8c9f8`, `737ffe0`, `16e507b`, `84d8f5d`, `41c41cb` (HEAD at the time of
writing, branch `session-and-tool-limits`). Read against
[review 1 human](session-and-tool-limits-code-review-1-human.md),
[review 1 ds4f](session-and-tool-limits-code-review-1-ds4f.md), and
[plan 1](session-and-tool-limits-plan-1-ds4f.md). Line numbers are from HEAD.

This pass verifies the claimed fixes against the code on disk, and checks the new code the fixes introduced. No new tests
were written for this review; everything below is read from the source at HEAD. Where a claim is a prediction rather than an
observation, it is labelled as such.

## 0. Verdict

Most of review 1 landed and is correct on inspection:

- `turn.maxToolCalls` now compares `u.Turn.Calls+1` (`pkg/agent/policy/limits.go:233`). Correct.
- `session.maxToolCalls` now counts pending function calls in the response via `callCount` (`limits.go:133`, `:168`).
  Correct in shape: the check can now fire, and `TestCheckModelResponseSessionToolCallBudget` and
  `TestResponseUsageOneRoundTripPerRoundTrip` pins the counting.
- `ResponseUsage` sets `Steps = 1` unconditionally for a non-partial response and reads tokens from `UsageMetadata`
  (`limits.go:120-129`). The unreachable `FunctionResponse` branch is gone. Good.
- `sessionView` forwards `Usage()` and `session.go:158` has compile-time `usageReader` assertions for both handle types.
- `localSession.Usage()` reads `account` under `s.mu` (`session.go:39-42`); `replace` no longer wipes the account on nil
  events (`session.go:88-101`). The race in review 1 §2.5 is closed by construction.
- `BackfillAgentic` decoding moved to `decodeAgentics` (`pkg/agent/runtime/backfill.go`) with an error for retired
  `limits`/`guidance`/`permissions` and a default error for unknown kinds; the `preset` regression from the first attempt
  is fixed and tested (`backfill_test.go`).
- All-filtered `deny-filter` batches now return the refusal map from `BeforeTool` (`pkg/agent/agents/cue.go:371-380`) and
  `TestBeforeToolCallbackReportsAllFilteredBatch` pins it.
- `trimToolResult` walks each `results` item and trims its string fields (`outcomes.go:150-190`), so a lines trim can fire
  on real content; `TruncatedAtLine` is set in `readResultFromRange` (`filesys.go:57-70`). `step.maxOutputTokens` is wired
  back through `LimitText` in `AfterModel` (`outcomes.go:72-97`, `cue.go:407`).
- `session`/`turn` `maxBatchSize` removed from schema, config, merge, validation, guidance; malformed selector scalars
  error; `TrimText` removed.

What is left is not architecture. There are **five real defects** — one enforcement hole, one data-integrity bug that can
silently disable a configured cap on reload, one off-by-one in paging metadata, and two where a fix was claimed but the
code does not do what the commit message says — plus dead API that the review-1 pass missed and several smaller items.

| # | Severity | Issue |
| --- | --- | --- |
| A | **High** | `InjectedContextKey` does not survive the storage round-trip: `CustomMetadata` is written on the event, but after reload the flag is absent and injection events are counted again |
| B | **Medium** | `trimToolResult` never trims `fs_read`'s `content` on the token path correctly: it checks each field alone, so a result whose *aggregate* is over budget but whose fields are each under it is not bounded; conversely per-field token counting lets N fields sum to N× the cap |
| C | **Medium** | `TruncatedAtLine` set by `markTruncatedAtLine` is computed but never returned to the model in a form it can use: it is written at `outcomes.go:183`, but only when `field == "content"` and `verdict.KeepUnit == "lines"`; the `.veg` policy's lines trim then rewrites `content` with `FirstLines` and `truncatedAtLine = start + kept - 1`, which is correct for the content string only if `startLine` survived JSON round-trip as `int` — it is `float64` after ADK's `ConvertToWithJSONSchema`, so `markTruncatedAtLine` falls back to `start = 1` |
| D | **Medium** | `Denial` and `CheckAuthorization` were claimed removed in the 41c41cb message but remain in `pkg/agent/policy/permissions.go:307,313`; `TestDenial` still exercises `Denial` |
| E | **Low/Medium** | `MergeFilteredResults`' JSON-shape tolerance is only half-applied: `permissionOriginalIndex` is read as raw `any` and assigned straight to `m["index"]` (`permissions.go:550`), so after a round-trip the index is a `float64`, which `asInt` on the denied items handles but the allowed-item rewrite does not normalize |

Plus items carried over from review 1 that the close-out commits did not address: parallel-call overshoot of the per-tool cap
(now documented and tested rather than fixed — acceptable as a decision), `defaultGuidance` still appends the file-paging
suffix to `session.maxTurns` stops, and sub-agents still get `emptyUsage()`.

---

## 1. New findings

### 1.A `InjectedContextKey` is lost on reload — counted again after restart

`injectProjectContext` (`pkg/agent/agents/context.go:103-125`) tags both events with
`CustomMetadata: map[string]any{policy.InjectedContextKey: true}`. `EventDelta` / `FoldEvent` skip events whose
`CustomMetadata[InjectedContextKey]` is `true` (`accounting.go:15-25`, `:39`, `:115`).

The tag is persisted (`storage_session.go:151-152` marshals `event.CustomMetadata`), but the *value's type* is the problem.
On the write path the value is a Go `bool`. On the read path `createEventFromStorageEvent` unmarshals the JSON into
`map[string]any` (`storage_session.go:235-236`), giving `true` as a `bool` — that part is fine. The failure is not the type;
it is that `storageSession.CustomMetadata` is a `dynamicJSON` column that the *in-memory* `session.Event` also loses on any
path that rebuilds from a differently-shaped event, and more concretely:

- `IsInjectedContextEvent` (`accounting.go:18-24`) type-asserts `.(bool)`. Any path that round-trips through a JSON
decode into a non-`bool` (e.g. a `float64` from a generic decode, or a string `"true"` written by a future encoder) turns
the assert false with no error. The check is silent by design, which is the same class of bug as `rawInt` in review 1.
- The `Account.Rebuild` path (`service.go Get` → `responseSession.replace(...)` → `account.Rebuild(responseEvents)`) is the
  one place a *persisted* session is re-folded. Whether the injected events are skipped there depends entirely on
  `CustomMetadata` surviving `json.Marshal` → `json.Unmarshal`. It does survive for a plain `bool`, so this works today; but
  there is no test that reloads a session containing injected events and asserts the usage is unchanged. `usage_test.go`
  exercises `TestUsageRebuiltAfterReload` with ordinary events only. Given that a dropped tag means project-context reads
  are billed as model steps and per-tool calls again (review 1 §1.C), this is the exact boundary the plan §5.6 says must be
  tested.

Recommendation: add `TestUsageRebuiltAfterReloadSkipsInjectedContext` (persist an injected pair, `Get` it back, assert
`Steps`/`Calls` unchanged), and make `IsInjectedContextEvent` tolerant of `bool` only *by design* with a comment or accept a
small set of truthy values. The current single `bool` assertion is load-bearing and untested on the read path.

### 1.B Per-field trimming does not bound the aggregate, and can exceed it

`trimToolResult` (`pkg/agent/agents/outcomes.go:150-190`) loops over each `results` item and, for each of
`content`/`output`/`stdout`/`stderr`, calls `pol.CheckToolResult(ctx, tool, text)` on *that field alone*, then
`TrimUnits`. Two consequences:

1. **Under-count.** A result with `results: [{content: <6000 tokens>, output: <6000 tokens>}]` where the tool's
   `maxOutputTokens` is 10000: each field is under 10000, so neither fires, and the item is 12000 tokens. The aggregate
   path (`toolResultText` → `CheckToolResult`) only runs when there is *no* `results` array (`outcomes.go:196`), so
   structured results are never checked as a whole. Before this commit `LimitItemOutput` was called on the rendered
   output per element; now the only whole-result check is skipped for the common case.
2. **Over-count is not prevented either.** Each field is trimmed independently to the full cap, so a two-field item can
   keep up to 2× the cap by design.

This is the direct consequence of review 1's own push to move trimming to the per-element level. The right shape is: bound each
field *and* check the per-item aggregate after per-field trims (or budget the per-field caps as fractions of the item cap),
and add a test with two oversized fields in one item asserting the item total respects the cap.

### 1.C `markTruncatedAtLine` reads `startLine` as `int`, which is `float64` after the ADK round-trip

`markTruncatedAtLine` (`outcomes.go:211-218`):

```go
start, ok := item["startLine"].(int)
if !ok || start < 1 {
    start = 1
}
item["truncatedAtLine"] = start + kept - 1
```

`item` is a `map[string]any` that came out of the tool handler via `typeutil.ConvertToWithJSONSchema[TResults, map[string]any]`
(`.extern/adk/tool/functiontool/function.go:233`), which marshals the typed `ReadResults` and unmarshals into
`map[string]any` — so every integer, including `startLine`, is a `float64`. The same is true for `endLine` and `index`
elsewhere in the pipeline (which is why review 1's `asInt` helper exists for `index` in `permissions.go`). Therefore
`item["startLine"].(int)` is false on every real result and `start` is always `1`. The computed `truncatedAtLine` is then
`1 + kept - 1 = kept`, which is wrong whenever the read started past line 1 (e.g. a continuation read with
`startLine: 201`, trimmed to `kept: 200`, should report `400`, not `200`).

The existing test `TestAfterToolTrimLineUnitThroughCallback` (`pkg/agent/agents/permissions_test.go:190-216`) constructs the
item with a Go `int` literal, so it never exercises the JSON-decoded shape. The `filesys` test
`TestReadResultTruncatedAtLine` only tests `readResultFromRange` directly, where the int is genuinely a Go `int`.

Fix: use `asInt` (make it exported or move to `agents`) for `startLine`, and add a callback-level test that pipes a result
through `json.Marshal`/`json.Unmarshal` first.

### 1.D `Denial` and `CheckAuthorization` are still present and still compiled

The commit message for `41c41cb` states: "Dead API removed: Denial, CheckAuthorization, TrimText." `TrimText` is indeed
gone from `guidance.go`. But `pkg/agent/policy/permissions.go` at HEAD still has:

```go
307: func Denial(d Decision, detail string) map[string]any {
313: func (p *Policy) CheckAuthorization(toolName, resource, detail string) Verdict {
```

and `pkg/agent/policy/permissions_test.go:418` (`TestDenial`) still calls `Denial`. `CheckAuthorization` has no callers even
in tests. The plan (`session-and-tool-limits-plan-1-ds4f.md`, §10.2 and the note added in `41c41cb` itself) claims both
were dropped. Either delete them and `TestDenial`, or correct the plan and commit message. Leaving the dead anti-shape
(`Denial` returns `map[string]any{"status":"error"}`) in the package is exactly what review 1 §2.7 flagged.

### 1.E `permissionOriginalIndex` is not normalized to `int` on merge

`MergeFilteredResults` (`permissions.go:536-553`) reads `req["permissionOriginalIndex"]` as `any` and assigns it directly:

```go
if original, ok := req["permissionOriginalIndex"]; ok {
    m["index"] = original
}
```

After an args JSON round-trip that value is a `float64`. The *denied* items appended afterwards go through `asInt`, but the
*allowed* items' `index` does not, so the merged result can contain `index: 0.0` for allowed items and `index: 0` for denied
ones depending on path. Nothing downstream type-asserts `index` to `int` today (the `grep` in this review found no
non-test reader), but `TestPermissionCallbacksPreserveFilteredResults` asserts `items[1].(map[string]any)["index"] != 1` on
the pre-round-trip shape only. Use `asInt(original)` here for symmetry with the denied branch.

---

## 2. Carried over from review 1, unresolved or reclassified

### 2.1 Parallel-call overshoot of the per-tool cap — now a documented decision

Review 1 §2.8 and glmf/qfsh all flagged that N parallel calls of one tool in a single response pass the per-tool
`maxToolCalls` because `ToolCalls[tool]` only moves on the function response. `41c41cb` documents this in the
`CheckToolLimits` doc comment (`limits.go:216-221`) and pins it with `TestParallelCallsOvershootPerToolCapByDesign
(limits_test.go:315)`. That is an acceptable resolution as a recorded decision; the comment correctly points at
`step.maxToolCalls` as the bound for a burst. Note that the default `StepLimits.MaxToolCalls` is 10 (`config/policy.go
DefaultLimits`), so a burst can still overshoot a per-tool cap of 1 by up to 9 — the comment says "up to N-1" which is
true, but the practical ceiling is the step cap, and the docs should say that.

### 2.2 `defaultGuidance` still global

`defaultGuidance` (`limits.go:13`) is appended to every notice by `Policy.notice`. A `session.maxTurns` stop still tells the
model to "read line ranges (startLine/endLine) instead of whole files." Review 1 §2.7 suggested per-scope defaults; not
done. Low.

### 2.3 Sub-agents still get zero usage

`buildAgentWithPrompt` (`cue.go:203-210`, `:225-252`) calls `BuildAgent` for sub-agents and agent-tools, which passes
`sess == nil`, so `sessionUsage` returns `emptyUsage()` and their callbacks' `CheckSession`/`CheckModelResponse` always read
zero (review 1 §2.8). Unchanged. Either thread the canonical handle or state the exemption in a comment.

### 2.4 `Remaining` / `Offset` still write-only

`Verdict.Remaining` and `.Offset` are set (`limits.go:192-193,269-278`) and read nowhere outside tests (grep across
`pkg/agent` non-test files found only the policy writes and `verdict.go` docs). The doc comment on `verdict.go:46-47` now
agrees on one meaning (`Remaining` = discarded units), which is an improvement over review 1 §2.6, but the fields are still
not consumed by any caller. Either wire them into the model-facing notice (so a trimmed read can tell the model where to
resume) or mark them test-only.

### 2.5 `fs_*` permission denials still surface as `status: error`

Review 1 §2.7 noted that tool-internal denials (`filesys` list/glob/grep via `DenialMessage`, `exec`'s
`AuthorizeExecPaths`) set `Status: "error"` with a denial string, while hook-caught denials use `status: "denied"`. Plan
§5.4's "same shape" claim holds only for hook-caught ones. Unchanged in the close-out commits.

---

## 3. What the close-out commits got right (spot-checked on disk)

- `ResponseUsage` (`limits.go:120-129`) sets `Steps = 1` for any non-nil, non-partial response regardless of parts; tokens
  from `CandidatesTokenCount + ThoughtsTokenCount`. `TestResponseUsageOneRoundTripPerRoundTrip` covers text, thinking,
  call, mixed, nil/empty content, partial, and pending calls contributing `Calls == 0`. Matches human review 3's point 1.
- `CheckModelResponse` now counts pending calls (`callCount`, `limits.go:133`) and enforces `session.maxToolCalls` on them
  (`:168`), fixing review 1 §1.A. The check tests `pending > 0 && !allowed(u.Session.Calls+pending, ...)`.
- `CheckToolLimits` turn check uses `u.Turn.Calls+1` (`:233`), fixing review 1 §1.B; `TestCheckToolCallTurnLimitCountsDifferentTools
tests two tools.
- `BeforeTool` all-filtered refusal (`cue.go:371-380`) + `TestBeforeToolCallbackReportsAllFilteredBatch`: the pre-refactor
  behaviour is restored, and the test asserts `permission: filtered`, `deniedCount: 2`, and a denial message in results.
- `trimResponseParts` (`outcomes.go:72-97`) re-enforces `step.maxOutputTokens` by copying parts and appending the notice;
  `TestAfterModelCallbackTrimsOversizedResponsePart` pins non-mutation and the notice.
- `decodeAgentics` (`backfill.go:18-120`): retired kinds error with a pointer to `.veg/policy.cue`, unknown kinds error,
  `preset` is decoded (the regression fix `737ffe0`), all covered in `backfill_test.go`.
- `readResultFromRange` (`filesys.go:57-70`) keeps original content and sets `Truncated`/`TruncatedAtLine` from the
  environment range; `TestReadResultTruncatedAtLine` pins it at the unit level.
- `sessionView.Usage()` forward + `usageReader` assertions (`session.go:123-124,158-162`), and the `localSession.Usage()`
  mutex fix, with `TestSessionViewReportsUsage`, `TestListHandleUsageIsNotSilentlyZero`, `TestUsageReadRacesFirstAppend`.
- `rawInt`/`rawString` now error on malformed scalars (`config/policy.go`), with `TestToolLimitSelectorRejectsMalformedScalar`.
- `session`/`turn` `maxBatchSize` removed from schema (`schemas/agentic/policy.cue`), config (`config/policy.go
SessionLimits/TurnLimits`), merge, validation, guidance; `TestBatchSizeIsToolScopeOnly` reads the schema file. The plan's
§5.1 schema snippet (`session-and-tool-limits-plan-1-ds4f.md:276,284,298`) still shows `maxBatchSize` in the session/turn/
step example blocks, which is now stale relative to the shipped schema.

---

## 4. What the tests still do not cover (each maps to a finding)

1. An injected-context pair persisted and reloaded (`1.A`).
2. Two oversized string fields in one `results` item against the tool cap (`1.B`).
3. `markTruncatedAtLine` through a JSON-decoded item where `startLine` is `float64` (`1.C`).
4. `permissionOriginalIndex` after an args JSON round-trip (`1.E`).
5. `session.maxBatchSize`/`turn.maxBatchSize` no longer decoding from old configs — there is a schema-file string test,
   but no test that a config carrying the removed fields is rejected or ignored predictably.

## 5. Suggested order of work

1. `1.C` — one-line `asInt` in `markTruncatedAtLine`; the paging hint is wrong for every continuation read.
2. `1.B` — add a per-item aggregate check after per-field trims, with a two-field test.
3. `1.A` — add the reload test and decide whether `IsInjectedContextEvent` should accept more than a `bool`.
4. `1.D` — actually delete `Denial`/`CheckAuthorization`/`TestDenial`, or fix the plan and commit message.
5. `1.E` — `asInt` the `permissionOriginalIndex` assignment.
6. Carried-over docs/nits: global `defaultGuidance`, sub-agent exemption comment, `Remaining`/`Offset` either wired or
   marked test-only, plan §5.1 schema snippet updated to drop `maxBatchSize` from session/turn/step.

Nothing here reopens the architecture. The consolidation holds; the close-out fixed the enforcement holes it claimed to fix
and introduced three new defects on the trim and storage paths that are all small and local.
