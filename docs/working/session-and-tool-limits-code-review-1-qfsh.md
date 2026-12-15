# Code review: session and tool policies (`78f6b5c`)

Review of the consolidation of `limits`, `permissions`, `guidance`, and `trim` into `pkg/agent/policy`, against the design in
[session-and-tool-limits-plan-1-ds4f.md](session-and-tool-limits-plan-1-ds4f.md). Line references are from the tree at
`78f6b5c` (schema work from `f25c1b7`). Function names are the reliable anchor; line numbers are approximate.

## 0. Verdict

The architecture goal was achieved and the code is better than before in the ways that mattered:

- The `SessionFetcher` and the four-per-invocation full-session reload + full event scan are gone. Checks are pure functions of
  (compiled rules, supplied `Usage`, this payload). `TestChecksArePureAndIdempotent` pins it.
- The mutable `limits.Policy` (mutex + counters + session handle) is gone. Accounting is a single-event fold owned at the
  `AppendEvent` boundary, rebuilt on load/clone/splice, read as a snapshot.
- One verdict vocabulary (`Allow`/`Deny`/`Trim`/`Stop`) replaces four payload shapes. Checks return verdicts; the hooks apply
  effects (`ApplyBatchPlan`, `applyResultTrim`, `trimResponseCalls`, `terminalResponse`).
- `BatchPlan` is the right answer to "a check must describe a filtered batch without mutating it", and the callback-side apply
  keeps the mutation at the hook that owns it.
- Tests are unusually good for a refactor of this size: unit + boundary + callback-adapter layers, purity/idempotence, paging
  fields, trim inheritance.

What needs attention, in priority order:

| # | Severity | Issue |
| --- | --- | --- |
| 1 | **High** | `sessionView` does not forward `Usage()` → usage silently reads zero (plan's own "no silent degradation" goal) |
| 2 | **High** | Whole-batch `deny-filter` case: the reason is deleted with the requests and never merged back |
| 3 | **High** | Removed config keys (`limits`/`guidance`/`permissions`) are silently ignored on upgrade — permissions fail **open** |
| 4 | **High** | Configured `trim` (`unit: lines`) has no effect anywhere in the shipped wiring |
| 5 | Med | Response-part size (`step.maxOutputTokens`) is a dead limit; a truncation capability regressed |
| 6 | Med | Several configured limits are unreachable (`session.maxBatchSize`, `turn.maxBatchSize`) |
| 7 | Med | `Verdict.Remaining` means two different things; line/token arbitration compares different units |
| 8 | Med | `localSession.Usage()` reads the `account` field without `s.mu` (data race on first use) |
| 9 | Med | Filtered-batch state travels through the args map via a private key; silently degrades if ADK re-encodes args |
| 10 | Med | Per-tool/turn call caps count *completed* pairs, so one parallel step can overshoot; not documented |
| 11 | Low | Dead API kept: `Denial`, `CheckAuthorization`, `TrimText`, `LimitText`, `ToolLimitRule`-level guidance paths |
| 12 | Low | `denied`/`limited` status vocabulary is not actually used by the tools' per-item results |
| 13 | Low | Plan §6/§10.2 acceptance claims are now false ("no `sync` import", "`sessionView` inherits via `core`") |
| 14 | Low | Net line count went **up** (+1244), not down; the "net deletion" expectation should be restated |
| 15 | Low | Notice text: one global guidance suffix for every scope; scalar decode errors swallowed |

None of these are architecture problems. They are wiring, coverage, and dead-config problems — i.e. the shape is right and
several edges are not connected.

---

## 1. High severity

### 1.1 `sessionView` has no `Usage()` — usage can silently be zero

`pkg/agent/services/session/session.go` gives `localSession` a `Usage()` method and forwards `ID`, `AppName`, `UserID`,
`State`, `LastUpdateTime`, `Events` on `sessionView` — but **not** `Usage`. Plan §10.3 states the opposite:

> `localSession.Usage()` returns a snapshot; `sessionView` inherits via `core`.

`agents.Session.Usage()` (`pkg/agent/agents/session.go`) does a runtime type assertion:

```go
if reader, ok := s.CanonicalSession.(UsageReader); ok {
    return reader.Usage()
}
return policy.Usage{...zero...}
```

`databaseService.Get` returns `&sessionView{core: responseSession, ...}` whenever `After` or `NumRecentEvents` is set
(`service.go`, end of `Get`). Through that path the assertion fails and **every** check sees zero usage: admission, model
response, per-tool call counts. All limits are silently disabled. `PreparePrompt` currently calls `Get` without those fields,
so it is not firing today — it is a one-line change away from firing, and the failure mode is invisible.

Fix:

```go
func (v *sessionView) Usage() policy.Usage { return v.core.Usage() }

var _ agents.UsageReader = (*sessionView)(nil) // or a local interface assertion
```

Better: make the read non-optional. `agents.Session` could hold a `policy.UsageSource` field set explicitly by
`PreparePrompt` instead of asserting on an ADK interface, so a missing implementation is a compile error rather than zero usage.
The same objection applies to `CanonicalSession == nil` returning zero: a session that was never prepared should not look like
a session with no usage. Prefer an explicit error or at minimum a debug log — "no silent degradation" is §5.4's own rule.

### 1.2 Whole-batch filtered: the denial reason disappears

`policy.ApplyBatchPlan` (`pkg/agent/policy/permissions.go`) is called from `BeforeTool` with `result == nil`:

```go
policy.ApplyBatchPlan(t.Name(), args, nil, plan)
```

When every element is `deny-filter`, the function takes the `len(kept) == 0` branch — the block that writes
`results`/`status: "filtered"`/`deniedCount` into `result` is skipped because `result` is nil — and then
`delete(args, "requests")`. Consequences in sequence:

1. `BeforeTool` returns `nil, nil`, so ADK still runs the tool, now with no `requests`.
2. The tool handler runs with an empty batch and returns an empty result set (`CheckBatch(name, 0)` passes).
3. `AfterTool`'s `MergeFilteredResults` early-returns: `requests` is gone (or empty), so the denied items — the only content
   worth returning — are never merged back.
4. The model sees `{"results": []}` with no explanation, for a call it definitely made.

The plan's intent (§5.6) is that a refusal is *reported*, not that it vanishes. Suggested fix: in `BeforeTool`, after
`CheckToolCall`, handle the empty-keep case explicitly — return a result map (`status: "filtered"`, `denied` entries with their
notices, `allowedCount: 0`) instead of letting the tool run on an empty batch. That is the one place the information still
exists. `agents/permissions_test.go` covers the *partial* filter case ("filtered-batch preservation") and not this one, which
is why it survived; add the `len(Kept) == 0` case.

### 1.3 Removed config keys fail open

`Runtime.BackfillAgentic` (`pkg/agent/runtime/runtime.go`) previously handled `permissions`, `limits`, and `guidance` nodes and
now handles only `policy`. A project that upgrades with an existing `.veg/limits.cue`, `.veg/guidance.cue`, or
`.veg/permissions.cue` gets those nodes ignored, and `cfg.Policy` stays zero — which for permissions means **no selectors, so
everything is allowed** (`compilePermissions` with no selectors → `Authorize` returns `Allowed: true`). A deny-list silently
becomes an allow-all on `git pull`. That is a security-relevant silent failure.

Two fixes, both cheap:

- Fail loudly on the retired node names: `case "limits", "guidance", "permissions": return fmt.Errorf("%s: moved under policy (see .veg/policy.cue)", name)`.
- Same treatment for the pre-`policy` `.veg/limits.cue` shape (`session.limits` / `session.turn` / `session.event`) — note the
  `event`→`step` rename means the *old* block would also fail to decode under the new schema with a confusing error rather than
  a pointer at the rename.

Related, same function: `case "policy": cfg.Policy = p` **replaces** the accumulated value, whereas the old limits path
merged (`cfg.Limits = MergeLimits(cfg.Limits, l)`). Two files contributing a policy node (very plausible with
`@agentic(policy)` plus a `.veg/policy.cue`) means last-one-wins, silently. Either add `MergePolicy` or warn on the second
node.

Also worth stating in the changelog: because `limits`, `guidance`, and `permissions` are now one pointer,
`ResolvePolicy(project, agent)` means an agent that overrides only limits **also drops the project permissions**
(`pkg/agent/config/policy.go`). That is a documented decision (§9) but it is newly *load-bearing*: before, the three pointers
were independently replaceable. Either keep the replace semantics and make it loud in the schema comment, or fall back
per-group when the agent group is empty.

Observation to check (not proof): in the container running this review, an `fs_read` truncation reported the built-in default
(10500) rather than the project value (`tools.fs_read.maxOutputTokens: 10000` in `.veg/policy.cue`), and the notice wording
(`"truncated from %d to %d of %d"`) is not the text in the current tree (`"kept %d of %d tokens"`). That binary predates this
commit, so it does not indict this code — but it does mean the config-resolution path for the new `policy` node has not been
exercised end-to-end. Worth one manual `veg env sync veg-cli-local` + real prompt against `.veg/policy.cue` before trusting
§10.1.

### 1.4 The `trim` peer group is configured, validated, inherited — and unused

`trim` is the only genuinely new capability in this change, and it does not reach any output path:

- `TrimUnits` (`guidance.go`) is called from exactly one place: `agents.applyResultTrim`, driven by a `Trim` verdict from
  `CheckToolResult`.
- `CheckToolResult`'s line branch requires `lineOver`, computed as `strings.Split(strings.TrimSuffix(out, "\n"), "\n")` on
  `out` — and the `out` the shipped call sites pass is `toolResultText(result)` = `json.Marshal(result)`, which is a **single
  line** (newlines inside strings are escaped as `\n`). Line count is therefore 1 and `lineOver` is false. The configured
  `trim: session: {unit: "lines", first: 200}` in `.veg/policy.cue` can never fire on a tool result.
- The per-item path that *does* bound output — `boundedOutput` → `LimitItemOutput` (`filesys`, `exec`) — is token-only and never
  consults the trim spec at all.
- `TrimText` (the scope-aware entry point) has no non-test caller.

So: for the `.veg/policy.cue` default, trimming is dead; only `limits.tools.maxOutputTokens` does work, and it does it in
tokens. This is the single largest gap between the plan (§5.5, §7 step 7, §10.2) and the shipped code, and the tests do not
catch it because they call `CheckToolResult` with multi-line *raw* text (`limits_test.go`
`TestCheckToolResultLineTrim`) rather than what the callback actually passes.

Pick one, deliberately:

1. Wire it: apply the trim spec at the per-element level inside the tools (`FirstLines` for `unit: "lines"` before/instead of
   token truncation), which is where line-oriented output actually lives — and where trimming a line boundary keeps JSON intact.
2. Ship it as unwired: drop `trim` from `schemas/agentic/policy.cue` for now, keep the code, and move §5.5 into a follow-up doc.

What not to do is leave a documented, validated, inherited config block that does nothing — it is exactly the "limit intent
misread" failure §1 was written to prevent.

---

## 2. Medium

### 2.1 `step.maxOutputTokens` is unreachable (regression)

`LimitText` (`limits.go`) is the only reader of `p.limits.limits.Step.MaxOutputTokens`, and its only call site is
`TestStepGuidance`. The old `GuardModelResponse` truncated oversized response parts. `CheckModelResponse` now checks steps,
tokens, and session call pairs, but nothing bounds a single response part, and `AfterModel` has no part-trimming step.
`step.maxOutputTokens` is therefore configured, validated, documented in the schema comment ("max size of one response part"),
and never enforced — with the truncation capability itself gone.

Either restore it in the `AfterModel` adapter (`LimitText` per text part, apply the notice — the machinery is already written)
or remove the field. Same decision as §1.4, smaller version.

### 2.2 Other unreachable limits

| Field | Read anywhere? |
| --- | --- |
| `session.maxBatchSize` | no — validated + guidance only |
| `turn.maxBatchSize` | no — validated + guidance only |
| `step.maxOutputTokens` | only via uncalled `LimitText` (see 2.1) |
| `trim.*` | effectively no (see 1.4) |

Batch size is a tool-scope concept and arguably has no business existing at `session`/`turn` — that is the plan's own per-scope
argument (§2.4). The fix is to delete them from `#Limits` and `SessionLimits`/`TurnLimits` (plus guidance + validation), not to
invent aggregate batch semantics. A schema that advertises no-op knobs is worse than a smaller schema.

For completeness, the ones that do work: `session.{maxTurns,maxSteps,maxOutputTokens,maxToolCalls}`, `turn.{maxSteps,
maxOutputTokens,maxToolCalls}`, `step.maxToolCalls`, `tools.{maxOutputTokens,maxBatchSize,maxToolCalls}` + selectors.

### 2.3 `Verdict.Remaining` is two different quantities

`CheckToolResult` (`limits.go`) sets `Remaining` differently in its two branches:

```go
verdict.Remaining = limitValue(max) - keptTokens   // tokens: budget left under the cap
...
verdict.Remaining = lines - lineSpec.First         // lines: amount discarded
```

§5.4 defines `Remaining` as "how much of the limit is left beyond what was kept". The line branch instead reports discarded
count, so a consumer paging through a result gets a wrong resume signal from one unit and a right one from the other.

Compounding it, the arbitration between the two is a unit error:

```go
if lineOver && (!tokenOver || lineSpec.First < keptTokens) { ... }
```

`lineSpec.First` is lines, `keptTokens` is tokens. The comment says "whichever is exceeded first decides the verdict"; what the
code does is compare a line count to a token count, which is only meaningful because lines are nearly always numerically
smaller than tokens. It happens to pick the more aggressive trim, so behavior is defensible; the reasoning is not, and no test
pins the intent for the two-limits-armed case (`TestCheckToolResultLineTrim` configures a line trim with a token cap that never
fires). Suggested: compare *deficit ratios* or just define precedence explicitly ("line trim wins when both are configured")
and say so in the comment + a test.

### 2.4 Unsynchronized read of `localSession.account`

`account` is written under `s.mu` (`replace` → `rebuildAccountLocked`, and the lazy init in `appendEvent`) but read without it:

```go
func (s *localSession) Usage() policy.Usage {
    if s.account == nil { ... }
    return s.account.Snapshot()   // no s.mu
}
```

`Account` guards its own fields, so this is not a usage-accounting race; it is a race on the pointer field. Callbacks read
`Usage()` from a different goroutine than the runner's appends — the exact interleaving `go test -race` wants to find. In
practice the pointer is allocated once and then reused (`rebuildAccountLocked` only allocates when nil), so the window is the
first append vs. the first read.

Cheapest fix: allocate in `s.canonical(...)` so `account` is never nil and never reassigned, then the unsynchronized read is
benign-by-construction and the `nil` branch in `Usage()`/`appendEvent` (including the `Rebuild(s.events[:len-1])` lazy path) can
go away. Otherwise take `s.mu.RLock()` in `Usage()`.

Related: `replace(mergeStates(...), sess.EventsSnapshot(), ...)` in `List` and `ListSessionSummaries` (pre-existing, from
`75e1ae7`) passes the handle's current in-memory events, since those methods don't load events. For a cache-miss canonical that
means `nil` → `rebuildAccountLocked` produces a **zero** account for a session that has history in the DB. Not reachable as a
`CanonicalSession` today (`PreparePrompt` uses `Get`), but a session handle produced by `List` now carries a usage number that
is quietly wrong. Worth a comment or an explicit `Usage()` guard for handles not hydrated by `Get`.

### 2.5 Filtered-batch state rides in the args map

`ApplyBatchPlan` writes `permissionDeniedRequests` (`[]map[string]any`), `permissionAllowedCount`, `permissionDeniedCount`, and
`permissionOriginalIndex` into the request maps, and `MergeFilteredResults` reads them back in `AfterTool`, asserting
`first["permissionDeniedRequests"].([]map[string]any)`. This depends on ADK handing the *same* map values back to the
`AfterTool` callback. If any layer round-trips the function-call args through JSON on the way in (plausible for
agent-as-tool, MCP, sub-agent branches, or a future ADK change), the slice arrives as `[]any`, the assertion fails, and the
denied items are dropped — the same silent loss as §1.2, with no error.

Also note this path mutates the *nested* request maps, i.e. the maps that came from the model's function call. That is fine as
"the hook owns the effect" per §10.2, but it means the plan is not a pure value any more — after `ApplyBatchPlan` the args own
the plan. Two options: keep it and add a test that round-trips args through `json.Marshal`/`Unmarshal` and asserts denials
survive (it will fail today, which is the point); or move the plan out-of-band, keyed by `ctx.FunctionCallID()`.

### 2.6 Call-count limits are enforced on completed pairs

`CheckToolLimits` reads `u.Turn.ToolCalls[tool]` from the committed account and adds 1 for the call about to run — but
`ToolCalls` only increments when the *function response* is appended (`EventDelta`: "the call is counted when its response
arrives"). A single model response carrying N parallel calls of the same tool therefore passes a `maxToolCalls` cap of 1..N-1
and then completes all N. This is the intended "forgiving of brief overage" posture (§9), but it is undocumented at the site,
and "per-tool max 2 calls, got 10" will read as a bug.

Add a comment at `CheckToolLimits` ("counts completed pairs; one step can overshoot by up to `step.maxToolCalls`-1") and one
test asserting that behavior so it is a decision rather than an accident. If a strict cap is ever wanted, the check needs a
pending-calls count owned by the same boundary — deliberately out of scope here.

---

## 3. Low severity and design conformance

### 3.1 API surface kept that has no callers

Grep across `pkg/`, `cmd/` for non-test callers of the policy package: `Denial`, `CheckAuthorization`, `TrimText`, `LimitText`
have none. `Denial` is the most objectionable — it is the pre-refactor anti-shape, kept behind a comment about "callers that
still hand a payload straight back to ADK", and those callers no longer exist (the equivalent behavior is `verdictResult`).
Deleting it removes the only place in the package that still returns `map[string]any{"status":"error"}`, which is the thing §4.2
was about. Same for `CheckAuthorization` (`Authorize` + `Decision` is what tools actually use).

`FilterPaths` returning `(allowed, denied, *strict)` with a `*Decision` for "abort everything" is a third shape alongside
`Verdict` and `BatchPlan`; it predates this change, but the consolidation was the moment to fold it into `BatchPlan`.

### 3.2 The new status vocabulary is only half-adopted

`verdictResult` (`agents/outcomes.go`) correctly emits `status: "limited"` / `"denied"`. But the tools' own per-item denials —
`fs_list`, `fs_glob`, `fs_grep` (`FilterPaths` / `Authorize` results), `exec`'s `AuthorizeExecPaths` — still set
`Status: "error"` with a denial *string*. §5.4's goal ("the model sees a limit or denial in the same shape as any other
non-success tool outcome") is met only for refusals caught in the hook, not for content-level denials caught inside the tool.
Fine as a scoped decision, but then §5.4 and §10.5 should say so; today they read as if the vocabulary were adopted throughout.
`StatusDenied`/`StatusLimited` constants in `environ` next to `StatusOK`/`StatusInterrupted` would make the vocabulary one list
instead of two conventions.

### 3.3 Doc claims that no longer hold

| Claim | Reality |
| --- | --- |
| §6 tell-tale sign: "`pkg/agent/policy` has no `sync` import" | `accounting.go` and `tokenizer.go` both import `sync`; §11 acknowledges the placement, §6 was not updated |
| §10.3: "`sessionView` inherits via `core`" | not implemented (§1.1) |
| §5.5 / §7.7: trim applied at tool-element, response, turn, session levels | only a token cap at the result boundary, and lines never fire (§1.4) |
| §2.4 / table in §5.5: `session.*`, `turn.*` checked at admission | `CheckSession` checks session scope only; correct behavior, stale table |
| §5.4: `Verdict.Truncate` | field dropped in implementation (fine — it was illustrative; the plan could note it) |

§10/§11 are otherwise accurate and unusually useful — the "things that differed and why" section is the right instinct. These
five lines are the fix.

One more framing point: the commit is `+3315 / -2071` (net **+1244**), against §6's "expected net reduction". The deletions are
real (the two `tools/limits` files at 539 + 577 lines, `tools/permissions` moved, three config files ≈ 363 lines, the fetcher,
the scan, the
lock), and production code is roughly flat, but the honest statement is *complexity moved and was tested*, not *net code
deleted*. Worth correcting so the next reader doesn't hunt for the reduction.

### 3.4 Correctness nits worth taking

- **Scalar decode failures are silently treated as unset.** `rawInt`/`rawString` (`config/policy.go`) return
  `nil`/`""` on a failed `json.Unmarshal`, so `maxOutputTokens: "5000"` or a typo'd key silently *disables* the limit.
  `ToolLimitConfig`/`ToolGuidanceConfig.UnmarshalJSON` already propagate selector-level errors; propagate these too.
- **One global guidance suffix for every scope.** `defaultGuidance` is appended to every notice, so a `session.maxTurns` stop
  tells the model to "read line ranges (startLine/endLine) instead of whole files" — advice with no referent, and it is the text
  `BeforeAgent` hands back as the turn-ending message. Per-scope defaults (stop-level: "wrap up and summarize") would cost
  three lines. Custom guidance is appended to the default and never replaces it, which is per plan — but combined with a wrong
  default the notice becomes noise.
- **`execResultsFromResponse`**: `LimitItemOutput(ctx, name, result.Stdout+result.Stderr)` concatenates the streams with no
  separator, and on truncation assigns the joined prefix to `Stdout` and clears `Stderr`. The model can't tell which stream a
  line came from, and a truncation in the middle of the boundary silently mislabels it. Pre-existing-ish, but this commit touched
  the function; a `\n---stderr---\n` marker or per-stream budget is cheap.
- **Builtin shadowing**: `copy := u` (`cloneScope`, `FilterPaths`), `copy := make(...)` (`applyResultTrim`). Rename
  (`out`/`merged`) — `staticcheck` will eventually complain and it reads as a typo for `copy()`.
- `CheckParallelCalls` Allow branch: `Remaining: limitValue(max) - n` yields `-1 - n` when unlimited — a *negative* remaining
  where `allowVerdict()` uses `-1` as the sentinel. Currently unread; fix before anyone consumes it.
- `TestStepGuidance` has a stray `_ = got` (dead statement). `TestHTTPTokenizerDrivesCountingThroughPolicy` builds a *local*
  tokenizer and mutates `p.truncator` directly — the name promises an HTTP path it doesn't exercise.

### 3.5 Permissions (`permissions.go`, largely moved code)

The compile-time validation is good (unknown selector rejected, regex/glob validated per selector family, `deny` normalized to
`deny-strict`). Three notes on the precedence core, which is dense and only partly pinned:

- `Authorize`'s specificity loop is correct-by-construction but hard to read: the invariant is "highest specificity wins; at
  equal specificity, later selector wins; `deny-strict` beats everything at equal specificity." The third clause is real
  behavior (`if rule.effect == DenyStrict { matchedRule = rule; continue }` + the guard on the other branch) with no test
  naming it. One table test with `fs_*: [["**","allow"]]` + `fs_read: [["**","deny-filter"]]` and a same-specificity
  allow/strict-deny collision would make the invariant load-bearing instead of incidental.
- `compilePermissions` reports the *sorted index* in `"permission rule %d: invalid tool selector %q"` — a rule number for a
  name error. Use the name only.
- `[string]~(tool, _)` as the `#Permissions` key pattern in `schemas/agentic/policy.cue:132` reads like a typo'd disjunction.
  Confirm it does what's intended (`cue eval` of the package passes once `#ShellFeatures` resolves, but the Go validator is the
  thing actually enforcing the selector set — the CUE guard may be decorative).
- `governed()` is O(selectors) per call and `Authorize` is called per batch element and per grep match. Fine at these sizes;
  precompute a per-tool bitmask at `Compile` time if grep over wide trees shows up in profiles.

### 3.6 `Account` placement

§11 records this as a deliberate deviation, and it is defensible — but `pkg/agent/policy` now contains the two stateful things
in the subsystem (`Account` with a mutex, the tokenizer global) alongside the pure checks, which is the separation §4.1 asked
for. `pkg/agent/policy` (pure) + `pkg/agent/policy/usage` (`EventDelta`/`FoldEvent`/`Account`) would restore it at the cost of
one import path, and would make the §6 tell-tale sign true again. Not urgent; do it if the package grows another owner.

---

## 4. Test assessment

Strong where it matters — the boundary contracts (§5.6) are covered directly rather than through the old scan-shaped tests, and
deleting the fetcher/lock/wrapper suites while keeping their *semantics* (turn dedup, call/response pairing, partials skipped,
provider-metadata tokens, snapshot copy isolation) is the right trade.

`services/session/usage_test.go` is the most valuable new file: new session at zero, user text is a turn not a step, model
response = 1 step + metadata tokens, function response = 1 call not a step, partial skipped, turn reset on new invocation,
rebuild after `Get`, failed append not counted, rebuild after `Splice`. That list *is* the contract, expressed as tests instead
of prose.

`policy/limits_test.go` correctly tests the new shape (supplied usage, selector precedence, paging fields, nil-tokenizer
bypass, purity). `agents/outcomes_test.go` earns its keep on the two "never mutate" guarantees (response copy, result-map copy).

Gaps, each mapping to a finding above:

1. **`sessionView.Usage()`** — a compile-time assertion catches it; nothing today does.
2. **BeforeTool with every element `deny-filter`ed** — the empty-`Kept` path (§1.2).
3. **Line trim through the real `AfterTool` input** (`json.Marshal` of a result map) — would fail today and expose §1.4.
4. **Partial event finalized into a non-partial event counts once** — `TestAppendEventAccount` skips partials, but the
   finalize-then-count path (partials merged/finalized in `applyEvent`) is the one where double counting would appear.
5. **Args re-encode between `BeforeTool` and `AfterTool`** — §2.5.
6. **Two limits armed at once** (token cap + line cap) — §2.3.
7. **`config` decode with a malformed scalar** — currently passes silently (§3.4).

## 5. Suggested order

Cheap and load-bearing first, then the honest bookkeeping.

1. `sessionView.Usage()` + assertion (§1.1) — 3 lines.
2. Empty-`Kept` filtered-batch path + test (§1.2).
3. Hard error on retired config nodes (§1.3) — the only item here with a security consequence.
4. Decide on `trim` (§1.4): wire it at the per-element path or cut the block. Same call for `step.maxOutputTokens` (§2.1) and
   `session`/`turn` `maxBatchSize` (§2.2) — three dead knobs, one decision.
5. `Remaining` semantics + precedence comment + test (§2.3); allocate `account` at construction (§2.4).
6. Reuse-safety tests for the args channel (§2.5) and the parallel-call overshoot note (§2.6).
7. Delete the dead API, fix the stale §5.4/§6/§10.2 claims, correct the net-deletion expectation (§3.1–§3.3).

Everything here is additive or reductive at the edges. The design held up under reading: the levels are the ones the plan named,
the checks are pure, the ownership boundary is where it said it would be, and nothing in the new package touches
`session.Service` or `agent.Context` in its exported API. That part is done.
