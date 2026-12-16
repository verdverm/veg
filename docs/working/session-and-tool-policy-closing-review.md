# Session and tool policy: closing review

Branch `session-and-tool-limits` at `81ebc0e`, against `main` (`ff251f9`).
Covers the whole branch (`16c8608`..`81ebc0e`) with weight on the close-out commits
`cf33b07`, `92c2174`, `5aa9fa8`, `e2325a1`, `81ebc0e`, and the three review documents
(`session-and-tool-limits-review.md`, the `code-review-1-*` set, `code-review-2-ds4f.md`).

This is a review of the work and of the review documents. Where a bot document and the
code disagree, the code is the record.

---

## 1. What actually shipped

One package, `pkg/agent/policy`, compiling limits, permissions, guidance, and trim from
one `config.Policy` per agent.

- `compile.go` — `Policy{truncator, limits, permissions, guidance, trim}`, immutable after
  `Compile`. No mutex, no counters, no session, no `agent.Context`.
- `limits.go` — `CheckSession`, `CheckModelResponse`, `CheckParallelCalls`, `CheckToolLimits`,
  `CheckToolCall`, `CheckToolResult`; pure functions over a supplied `Usage`.
- `permissions.go` — compiled selector tree, `Authorize`/`Decision`, `BatchPlan` +
  `ApplyBatchPlan` + `MergeFilteredResults` (the check returns a plan, the hook applies it).
- `accounting.go` — `EventDelta` (pure single-event fold), `FoldEvent`/`FoldState`,
  `Account` (Rebuild/Observe/Snapshot/Reset), `InjectedContextKey`.
- `guidance.go` — one `notice()` formatter, `TrimUnits`, `FirstLines`.
- `tokenizer.go` — process-wide tokenizer singleton.

Wiring: `agents/cue.go` `addCallbacks` (five adapters), `agents/outcomes.go` (verdict→surface
translators, trimming), `agents/context.go` `injectProjectContext` through the kept
`CanonicalSession`. Accounting is owned by `localSession.account`, updated in `appendEvent`
after acceptance, rebuilt in `replace`. `sessionView.Usage()` forwards; both handle types
have compile-time `usageReader` assertions.

Deleted: `pkg/agent/tools/limits`, `pkg/agent/tools/permissions`, the `SessionFetcher`, the
history scan, the lock, the invocation registry.

Schema: `schemas/agentic/policy.cue` with four peer groups and the `session → turn → step →
tools` order; `.veg/policy.cue` reshaped accordingly. `event` became `step`.

Test state at HEAD: `go test ./pkg/agent/...` passes except `pkg/agent/runtime`, which has
three red tests (see §5).

---

## 2. Is it right? (read from the code, not the docs)

Correct on inspection:

- `ResponseUsage` sets `Steps = 1` for any non-partial response and takes tokens from
  `UsageMetadata` (candidates + thoughts). No switch on part kinds; text/thinking carry
  tokens through the metadata, which answers the human's "is that an oversight?" — no,
  but the answer only holds because tokens come from the provider, not from parts.
- `CheckModelResponse` counts pending calls via `callCount` and enforces
  `session.maxToolCalls` on them. `CheckToolLimits` uses `u.Turn.Calls+1` for the turn cap
  and `u.Turn.ToolCalls[tool]+1` for the per-tool cap.
- `CheckToolCall` returns `(Verdict, *BatchPlan)`; nothing in the check mutates `args`.
- `CheckToolResult` evaluates the token cap and the line trim independently; the line trim
  wins by construction, not by comparing units against each other.
- `trimToolResult` walks each `results` item's `content`/`output`/`stdout`/`stderr` on its own
  text, then `boundItemAggregate` bounds the item's fields against one shared budget. Copy
  on write; caller map never mutated.
- `markTruncatedAtLine` reads `startLine` through `asInt` (float64 after ADK's JSON
  round-trip), sets `truncatedAtLine`, and appends the resume point to the note.
- `MergeFilteredResults` tolerates `[]any`/`[]map[string]any` and `float64` indices; both the
  allowed-item rewrite and the denied items normalize via `asInt`.
- `decodeAgentics` errors on the retired `limits`/`guidance`/`permissions` kinds and on any
  unknown kind; `preset` and `policy` decode.
- `injectProjectContext` tags both injected events with `policy.InjectedContextKey`;
  `FoldEvent`/`EventDelta` skip tagged events; `IsInjectedContextEvent` accepts bool, string,
  float64, int. `TestUsageRebuiltAfterReloadSkipsInjectedContext` covers the storage round
  trip.
- Denials are one shape: `verdictResult` emits `status: "denied"|"limited"`; `environ`
  defines `StatusDenied`/`StatusLimited`; `exec` (plain and filtered) and `filesys
  list/glob/grep` set `denied`.
- `defaultGuidanceFor` drops the file-paging suffix for `maxTurns`/`maxSteps` and
  `tools.maxToolCalls`.
- Dead API actually gone now: `Denial`, `CheckAuthorization`, `TestDenial` are not in the
  tree (the `41c41cb` message claimed this before it was true; `e2325a1` made it true).

---

## 3. Human review points (`code-review-1-human.md`), point by point

1. **`context.go` rename.** `context.go` now reads `injectProjectContext(ctx, pol, agt, sess, req)`
   with named locals (`touched`, `globMatches`, `selected`, `paths`, `callEvent`,
   `responseEvent`). Done.
2. **`cue.go` — good design.** Unchanged assessment; `addCallbacks` is five short adapters.
3. **`ResponseUsage` switch.** Removed. Step set unconditionally; tokens from `UsageMetadata`.
   Text/thinking are included because the provider reports them.
4. **`permissions.go` — plan, run, reassemble.** Held: `BatchPlan` is returned, `ApplyBatchPlan`
   in `BeforeTool`, `MergeFilteredResults` in `AfterTool`.
5. **`exec.go` — keep all the information, trim higher up.** `execResultsFromResponse`
   reports status/exit/stdout/stderr and never trims. `interruptedResults` reports
   `interrupted` with the cause. The denial path sets per-item and aggregate `denied`.
6. **`filesys.go` — return original content + paging info.** `readResultFromRange` keeps the
   full `content`, sets `TruncatedAtLine = EndLine` when the environ range was cut, and
   `ReadResult` carries `Content`, `StartLine`, `EndLine`, `Truncated`, `TruncatedAtLine`.
   The hook computes the resume line again after its own trim (`markTruncatedAtLine`).

All six are addressed. `LimitItemOutput` is exported and tested and has no production caller
yet — that is deliberate, not dead code. It is the per-item tool-side bound the human asked
for; calling it from the tool handlers is unfinished follow-up work. It stays.

---

## 4. Where the bot review documents got it wrong

- **`code-review-2-ds4f.md` §1.D** claims `Denial`/`CheckAuthorization`/`TestDenial` are still
  present. They are not at HEAD (`e2325a1` removed them; `git diff 41c41cb HEAD --
  pkg/agent/policy/permissions.go` shows the deletion). The review was written against
  `41c41cb`, whose message already claimed the removal — the claim was false then, true now.
- **`code-review-2-ds4f.md` §2.2** says `defaultGuidance` is still global. It is not;
  `defaultGuidanceFor(scope, limit)` exists.
- **`code-review-2-ds4f.md` §1.B** (per-field trim can't bound an item) was fixed by
  `boundItemAggregate`, with `TestBoundItemAggregateCapsEveryField` and
  `TestTrimToolResultBoundsItemAggregate`.
- **`code-review-2-ds4f.md` §1.C** (float64 `startLine`) was fixed by `asInt` in
  `markTruncatedAtLine`, with `TestMarkTruncatedAtLineWithFloatStartLine`.
- **`code-review-2-ds4f.md` §1.A** (injected tag on reload) — the code was already correct for
  plain bools; the doc's own text admits the tag survives. `e2325a1` broadened the predicate
  and added the reload test. The finding was overstated as "High".
- **`code-review-2-ds4f.md` §1.E** (`permissionOriginalIndex` float64) was fixed: the
  allowed-item rewrite now goes through `asInt`.
- **`code-review-2-ds4f.md` §2.5** says `fs_*` denials surface as `status: error`. Fixed in
  `e2325a1` (`filesys` sets `denied`).
- **`session-and-tool-limits-test-race-coverage.md`** is written against `2791327`; its
  coverage numbers for `agents`, `config`, and `runtime` are superseded by `81ebc0e`
  (74.7%, 87.9%, 38.9%). Its claim that the review-2 defects "live at the integration seams"
  is right, but it lists the `float64` `startLine` gap as open when `trim_limits_test.go`
  now covers it.
- **`code-review-1-ds4f.md` §1.C** (injected context billed) is fixed by the tag +
  `InjectedContextEvent`. §1.A/§1.B (`session.maxToolCalls`, turn cap) are fixed. §1.D (no
  `default` in `decodeAgentics`) is fixed.
- **`code-review-1-glmf.md` §2.1** (parallel calls overshoot per-tool cap) is now an explicit
  decision: documented on `CheckToolLimits`, pinned by a test. Not a defect; the doc's
  proposed fix (pending counter) was not taken and does not need to be.
- **§2.3 of glmf/qfsh** (`sessionView` has no `Usage`) is fixed, with assertions in
  `session.go`.
- **qfsh §1.3 / ds4f §1.D** (retired config nodes fail open) is fixed by the error cases.
- What the bots got right and stays open: `Remaining`/`Offset` are the paging triple's remaining
  two fields and are not consumed yet. `KeepUnit: "calls"` has no `TrimUnits` branch.
  Sub-agents still get `emptyUsage()` (documented as a decision, not a bug). These are
  unfinished wiring, not dead code — the bot reviews that proposed deleting them are wrong.

---

## 5. Open items at HEAD

1. **Three red tests in `pkg/agent/runtime`** (`81ebc0e` deliberately committed them as
   recorded holes):
   - `TestDecodeAgenticsEmbedRejectsNonStruct`: `decodeAgentics`'s `embed` case only handles
     `cue.StructKind` and silently ignores anything else — templates lost with no error.
   - `TestDecodeAgenticsRejectsDuplicatePolicy`: two `@agentic(policy)` nodes are accepted,
     last-one-wins. Same class as the retired-kind silent drop the branch just fixed.
   - `TestMergePartialEventFunctionCallWithoutID`: a streamed FunctionCall without an ID is
     appended twice. Pre-existing in `prompt_execution.go`, not introduced here, but the
     test records it.
   These are the next three fixes. Leaving them red blocks `go test ./pkg/agent/...`.
2. **`LimitItemOutput` is not yet called from the tool handlers — unfinished intended work.**
   Tools return originals and the AfterTool hook trims; wiring the per-item bound into the
   handlers is the remaining piece. The function and its tests stay.
3. **`Remaining`/`Offset` are not yet consumed — unfinished intended work.** They are the rest
   of the paging triple (`Keep` is read). Wire them into the notices/consumers; do not delete.
4. **`CheckBatch` errors** (tool-internal batch guard) still surface as a Go error from the
   tool handler, which ADK maps to an error response — a different shape from the
   `status: "limited"` refusal in `BeforeTool`. It is the same check, so the two paths
   disagree on presentation. Minor.
5. **`TrimText` reference in plan §10.2 / §11** — the function is gone; `TrimUnits` is the
   applier. Stale prose in `plan-1-ds4f.md`.
6. **`plan-1-ds4f.md` §5.1 schema snippet** still shows `maxBatchSize` in the guidance `tools`
   block as the only leftover, and the doc's §10.2 file map is accurate. The `e2325a1`
   commit claims it updated §5.1; the session/turn/step blocks are clean, the guidance block
   is not a defect (maxBatchSize is a real tools guidance field).
7. **`exec` and `filesys` mutation results**: a strict-permission refusal after a batch runs
   marks every item `denied` in `exec`, but `filesys` filters paths per item before the
   call. Consistent enough.

---

## 6. Test quality

`81ebc0e` added 1,566 lines of tests, most of them adversarial:

- `agents/cue_test.go` (374 lines): `BuildAgent*`, prompt rendering, callback wiring.
- `agents/trim_limits_test.go` (153): `markTruncatedAtLine` with a float `startLine`,
  `boundItemAggregate`, non-mutation of the caller map, flat-result path, `asInt` shapes,
  `trimResponseCalls` counts and non-mutation.
- `config/policy_roundtrip_test.go` (154): flat selector JSON round-trips, precedence,
  limit boundaries, resolve/merge aliasing.
- `policy/accounting_invariants_test.go` (180): turn counting, injected tag, call/response
  steps, rebuild == observe.
- `runtime/backfill_test.go`, `partials_test.go`, `prompt_test.go`: decode kinds, prompt queue
  and subscription lifecycles, partial merging, interrupted partials.

The three red tests are the point of the commit and are honest: they assert the behaviour
that *should* hold and fail today.

Gaps that remain (from the coverage doc, rechecked): `runtime/backfill.go` other eight kinds;
`agents/cue.go` instruction rendering beyond the new tests; `policy/verdict.go` `String()` /
`Allowed()` (dead); `CountTokens` only reached with a configured tokenizer;
`config/policy.go` `MarshalJSON` now covered by the round-trip test; `tools/filesys` still
~1.7% overall (only `readResultFromRange` tested).

---

## 7. Verdict

The architecture the plan asked for is in place and the close-out commits fixed every
enforcement hole the three review rounds found, including the ones the earlier commit
messages prematurely claimed fixed. The human review's six points are all addressed.

The review documents are the weak part: they were written at different commits, several
describe state that a later commit already fixed, and two assert defects that do not exist
at HEAD (`Denial`/`CheckAuthorization` remain; `defaultGuidance` still global). Read them as
a timeline, not as a description of HEAD.

Close-out needs: the three `pkg/agent/runtime` holes fixed (or the tests moved to a
`t.Skip` with a tracking note — but they are cheap fixes), and the unfinished wiring
finished: `LimitItemOutput` called from the tool handlers, `Remaining`/`Offset` consumed by
a caller, `KeepUnit="calls"` given a `TrimUnits` branch, plus the stale plan prose
(`TrimText`, the guidance `maxBatchSize` note) corrected. None of the unfinished pieces is
a defect to delete.
