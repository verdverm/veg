# Code review: session and tool policies (`78f6b5c`), third pass

Review of `78f6b5c` ("agent: consolidate limits, permissions, guidance, trim into pkg/agent/policy") against
[session-and-tool-limits-plan-1-ds4f.md](session-and-tool-limits-plan-1-ds4f.md), read alongside the two earlier reviews
([glmf](session-and-tool-limits-code-review-1-glmf.md), [qfsh](session-and-tool-limits-code-review-1-qfsh.md)).

This pass re-read the code with the prior findings in hand and ran targeted probes. It does not repeat their analysis; it
records what was confirmed, what was confirmed **differently**, and what only showed up when the checks were exercised with
values the existing tests never construct. Line numbers are from the working tree at `e797fe4` (code unchanged since `78f6b5c`).

## 0. Verdict

The architectural claims hold. The package is the shape the plan described: pure `Check*` methods over supplied `Usage`,
one `Verdict` vocabulary, `Account` owned at the session boundary, no `session.Service`, no `agent.Context`, no history scan.
The prior reviews' core findings are all real on disk and I reproduced them.

What this pass adds is four **enforcement** bugs that the two earlier reviews missed, two of which make a configured limit a
no-op while its curated test suite stays green:

| # | Severity | Issue |
| --- | --- | --- |
| A | **High** | `session.maxToolCalls` is never enforced: the only reader is gated on a `ResponseUsage` field a model response cannot produce |
| B | **High** | `turn.maxToolCalls` is checked against the **per-tool** counter, so a turn with many tools can exceed it freely |
| C | **High** | Project-context injection is counted as model activity: it consumes step budget and per-tool `maxToolCalls` quota (a configured `fs_read.maxToolCalls: 1` makes the model's first real read fail) |
| D | **High** | `BackfillAgentic`'s kind switch has no `default`, so retired `limits`/`guidance`/`permissions` nodes — and any typo'd kind — are silently dropped |

Plus the confirmation that three knobs are dead (`session`/`turn` `maxBatchSize`, `step.maxOutputTokens`, `trim: lines`), and the
prior items on `sessionView.Usage()`, all-filtered `deny-filter` batches, and decode-error swallowing.

Validation run for this review: `go build ./pkg/agent/...`, `go test ./pkg/agent/policy ./pkg/agent/config
./pkg/agent/agents ./pkg/agent/services/session` (all green), `go test -race ./pkg/agent/services/session`, `go vet` on the
four packages (clean), `staticcheck ./pkg/agent/policy` (one harmless S1021 in the moved `shell.go`), plus throwaway probe
tests described below (removed; not committed).

---

## 1. New findings

### 1.A `session.maxToolCalls` cannot fire (dead limit)

`CheckModelResponse` (`pkg/agent/policy/limits.go:150`) is the only place `l.Session.MaxToolCalls` is read:

```go
if delta.Calls > 0 && !allowed(u.Session.Calls+delta.Calls, l.Session.MaxToolCalls) { ... }
```

`delta` is `ResponseUsage(resp)` (`limits.go:120`), and `delta.Calls` is incremented only on a part with
`FunctionResponse != nil`. A model response carries `FunctionCall` parts, never `FunctionResponse` — `ResponseUsage` also
treats a `FunctionCall` part as `Steps = 1` and leaves `Calls` at 0. So on every real response `delta.Calls == 0`, the guard
short-circuits, and the session call-pair budget is never checked. `CheckSession` does not read `Session.Calls` either
(`limits.go:103`), and `CheckToolLimits` reads only `Turn.ToolCalls[tool]` and `Turn.MaxToolCalls`.

Probe result (session `MaxToolCalls: 1`, `u.Session.Calls: 100`, a response with two `FunctionCall` parts):

```text
delta={Turns:0 Steps:1 Calls:0 ...}
verdict={Kind:allow ...}
```

The plan's §5.5 table assigns `session.*` call pairs to the model-response check, so the *placement* is right; the
*measurement* is wrong. `ResponseUsage` deliberately mirrors `EventDelta` (calls counted on response arrival), which makes
it the wrong function to answer "how many calls is this response requesting". The check needs the request count for the
effect on the next step, or the owner needs to enforce the cap when the response event is accounted. Either way
`delta.Calls > 0` has to go.

No test covers this: `limits_test.go` has no `Session.MaxToolCalls` case at all.

### 1.B `turn.maxToolCalls` reads the per-tool counter, not the turn's

`CheckToolLimits` (`limits.go:215`):

```go
if !allowed(u.Turn.ToolCalls[tool]+1, limits.MaxToolCalls) { ... }      // per-tool scope, correct
if !allowed(u.Turn.ToolCalls[tool]+1, p.limits.limits.Turn.MaxToolCalls) { ... } // turn scope, wrong quantity
```

`u.Turn.ToolCalls[tool]` is one tool's count. The turn's total is `u.Turn.Calls`, which `ScopeUsage` already carries and
which `FoldEvent` maintains. With `turn.maxToolCalls: 2`, a turn that has completed two calls of *different* tools
(`Calls: 2`, `ToolCalls: {fs_list: 1, exec: 1}`) admits a third call to `fs_read`:

Probe result:

```text
turn aggregate 2 = 2; third call verdict = {Kind:allow ...}
```

`TestCheckToolCallCountsPairsBeforeRunning` (`limits_test.go:167`) configures `Turn.MaxToolCalls: 1` and supplies
`ToolCalls: {"exec": 1}` for an `exec` call — per-tool and per-turn coincide, which is why it passes. One test with two
tools is enough to catch it. Fix is one expression: `u.Turn.Calls+1`.

### 1.C Context injection is billed as model activity and consumes per-tool call quota

`injectProjectContext` (`pkg/agent/agents/context.go:60-120`) appends two events through `sess.Service.AppendEvent` on the kept
handle: a `FunctionCall` event (`Author: ctx.AgentName()`) and a `FunctionResponse` event (`Author: "user"`, `RoleUser`).
Accounting folds them like any other event:

- the call event is non-user content → `Steps += 1` on session and turn;
- the response event carries a `FunctionResponse` → `Calls += 1` and `ToolCalls["fs_read"] += 1`;
- neither carries `UsageMetadata` → `OutputTokens += 0`, even though real file content is now in the transcript the model reads.

Probe result (one injected pair, folded):

```text
session={Turns:0 Steps:1 Calls:1 OutputTokens:0 ToolCalls:map[fs_read:1]}  turn={...same...}
```

Consequences that bite in practice:

- `tools.fs_read.maxToolCalls: 1` (a plausible "read at most one file" rule) is burned by the injection itself; the model's
  first genuine `fs_read` is refused (`CheckToolLimits` sees `ToolCalls["fs_read"] == 1`). Probe confirmed:
  `fs_read call 2 exceeds the 1 per-tool limit`.
- Every injected interaction costs a step against `turn.maxSteps` / `session.maxSteps`, so a file-heavy context can push a
  turn to `Stop` without the model having called anything.
- Injected content is invisible to `session.maxOutputTokens` / `turn.maxOutputTokens`, so the aggregate budgets that exist
  to bound "mass going back into a model request" undercount exactly the mass the agent adds on its own.

This is the plan's §5.6 contract working as written ("normal runner events, injected project context, and interruption
finalization — no special cases in checks") meeting a counting rule (`EventDelta`/`ResponseUsage`) that was designed for
model output alone. The mismatch is the assumption, not the fold: an injected context read is not a model step and not a
model tool call, and it must not consume the model's quotas. Options: keep injection out of `Steps`/`ToolCalls`/`Calls`
(tag the event, e.g. via `Author` or a `CustomMetadata` key the fold recognizes), or charge it against output tokens with a
local tokenizer count instead of zero and exempt it from call/step caps. Whichever is chosen needs a boundary test in
`usage_test.go` and a callback-level test that a configured `tools.fs_read.maxToolCalls` still leaves the model its first call
after an injection.

### 1.D Retired config nodes are dropped by a switch with no default

`Runtime.BackfillAgentic` (`pkg/agent/runtime/runtime.go:348-457`) switches on `a.Veg.Agentic.Kind` with cases for `agent`,
`provider`, `model`, `tool`, `environ`, `defaults`, `policy`, `tokenizer`, `embed` — and **no `default`**. There is no error
path for an unhandled kind, so:

- a project still holding `.veg/limits.cue`, `.veg/guidance.cue`, or `.veg/permissions.cue` (all three were separate nodes
  before this commit) loads successfully with those values ignored;
- for `permissions` that means `cfg.Policy.Permissions` is empty → `compilePermissions` builds zero selectors → `Authorize`
  returns `Allowed: true` for everything → **an existing deny-list becomes allow-all, silently**;
- a typo'd kind (`@agentic(polcy)`) is dropped with no diagnostic anywhere.

This is the same finding qfsh raised (§1.3), with the added point that there is nothing to "fail loudly" *from* — the switch
swallows every unknown kind, not just the retired ones. Fix: a `default:` returning an error that names the retired kinds
and points at `.veg/policy.cue`, and that rejects any other unknown kind. Given that `BackfillAgentic` is the single door
through which all agentic config arrives, a hard error there is the cheapest safety in the whole subsystem.

Related, same function: `case "policy": cfg.Policy = p` replaces; there is no `MergePolicy`. Two policy nodes (a
project `.veg/policy.cue` plus an `@agentic(policy)` one) resolve last-one-wins, silently, and the losing side may be the
permissions. Before the consolidation `limits` and `guidance` merged per node (`MergeLimits` / `MergeGuidance` in the old
`BackfillAgentic`), so contributors stacked; now only the last policy node survives.

And one step further out: `ResolvePolicy(project, agent)` (`pkg/agent/config/policy.go:180`) replaces the whole project
policy when an agent has one, so an agent that overrides only `limits` drops the project's `permissions`. The plan records
that as a decision (§9), but the code does not comment it at the field or the resolver, and the effect (a read-only agent
definition that also widens filesystem access) is a security-relevant surprise for whoever writes the first agent policy.
At minimum the doc comment on `Agent.Policy` should say "replaces project policy entirely, including permissions"; the nicer
behaviour is per-group fallback when the agent group is empty.

---

## 2. Confirmed from the prior reviews (independently reproduced)

### 2.1 `sessionView` has no `Usage()` — `agents.Session.Usage()` degrades to zero

`pkg/agent/services/session/session.go:98-123`: `sessionView` forwards `ID`, `AppName`, `UserID`, `State`, `LastUpdateTime`,
`Events` — not `Usage`. `databaseService.Get` returns a `sessionView` whenever `req.After` or `req.NumRecentEvents` is set
(`service.go:301`), and `agents.Session.Usage()` (`pkg/agent/agents/session.go:52`) does a runtime type assertion that then
fails and returns zero `Usage`. Plan §10.3 claims `sessionView` inherits via `core`; it does not.

Not firing today only because `PreparePrompt` (`pkg/agent/runtime/handlers/common/chat.go:64`) calls `Get` unfiltered. Every
limit in the system is silently disabled the moment someone windows that call. Fix: one forwarding method and a compile-time
assertion (`var _ UsageReader = (*sessionView)(nil)`). Agreeing with qfsh that the assertion should live beside the type,
not in a test.

### 2.2 Whole-batch `deny-filter` loses the denial

`ApplyBatchPlan` (`permissions.go:468`, the `len(kept) == 0` branch at `:495`) is called from `BeforeTool` with
`result == nil`. The block that writes `results`/`status: "filtered"`/`deniedCount` is guarded by `if result != nil`, so it
never runs; `deniedMaps` is built and dropped; `delete(args, "requests")` runs; the tool executes on zero requests.
`MergeFilteredResults` (`permissions.go:526`) then bails out because `args["requests"]` no longer parses.

Historical note: the pre-commit `GuardToolCall` (`git show 78f6b5c^:pkg/agent/tools/permissions/permissions.go:350`) returned
`map[string]any{"results": denied, "status": "filtered", ...}` from `BeforeTool` for exactly this case. The refactor lost
the behaviour while porting: the status map was moved into `ApplyBatchPlan`'s `result != nil` branch, which the one caller
can never enter. That is a regression, not a design gap, and it is a good argument for putting the `len(Kept) == 0` case
back at the call site where the information still exists (return a refusal result from `BeforeTool` rather than letting an
empty call run).

### 2.3 `trim: lines` cannot fire where it is wired

`.veg/policy.cue` sets `trim: session: {unit: "lines", first: 200}`; `resolveTrim` (`compile.go:86`) does propagate it to
`tools`, and `CheckToolResult` (`limits.go:237`) does evaluate it. But `out` at both call sites (`agents/cue.go:388`,
`agents/context.go:78`) is `toolResultText(result)` = `json.Marshal(map)`, which is one line by construction (newlines
inside strings are escaped), so `lines == 1` and `lineOver` is false. The unit test `TestCheckToolResultLineTrim` passes a raw
multi-line string, which is not what the callback can ever supply. Additionally, the per-element path that actually bounds
output (`LimitItemOutput` → `truncate`) never consults the trim spec.

So the one genuinely new capability in the commit does not affect any output path, and the config the repo ships with
advertises it. Decide: wire line trimming at the per-element level inside the tools (where line-oriented output lives) or
drop `trim` from the schema until it is wired. Leaving the block is the "limit intent misread" failure §1 of the plan was
written against.

### 2.4 `step.maxOutputTokens` is dead; `session`/`turn` `maxBatchSize` are dead

`LimitText` (`limits.go:94`) is the only reader of `Step.MaxOutputTokens` and has no non-test caller; `AfterModel`
(`agents/cue.go:396`) checks steps, tokens, and session calls but never a part size — and the old `GuardModelResponse`
(`78f6b5c^:pkg/agent/tools/limits/limits.go:465-475`) did truncate oversized response parts. So the commit removed a
truncation capability and left the knob. Likewise `SessionLimits.MaxBatchSize` and `TurnLimits.MaxBatchSize`
(`config/policy.go:30,38`) are validated, merged, decoded, guided — and read by no check (batch size exists only at the
tool scope, which is the plan's own argument for why it should not exist higher up). Three configured no-ops.

### 2.5 `localSession.Usage()` races the `account` field

`Usage()` (`session.go:35`) reads `s.account` with no lock while `replace`/`rebuildAccountLocked` (`:78-95`) and the lazy
init in `appendEvent` (`:125-140`) assign it under `s.mu`. `Account` guards its own state, so this is a pointer-field race
with a narrow window (first assignment vs. first read), not an accounting race. `go test -race` on the package is green
today because no test interleaves a callback read with the first append. Allocate the account in `canonical()` / on
construction so the field is never reassigned; then the `nil` checks in `Usage()` and `appendEvent` (including the
`Rebuild(s.events[:len-1])` bootstrap, which is otherwise unreachable dead code) can go away and the race is gone by
construction.

Second, related: `List` and `ListSessionSummaries` call `sess.replace(..., sess.EventsSnapshot(), ...)` (`service.go:369,443`)
for handles whose events were never loaded, so `rebuildAccountLocked` folds `nil` and reports **zero usage for a session
with history**. `PreparePrompt` uses `Get`, so this is latent, but any handle produced by `List` now carries a confidence
-inspiring wrong number.

### 2.6 Decode errors swallowed; `Remaining`/`Offset` semantics; unit-mixed trim arbitration

- `rawInt`/`rawString` (`config/policy.go:344-360`) return `nil`/`""` on any unmarshal error, so `maxOutputTokens: "5000"`
  silently becomes *unset* (inherit default) rather than a validation error. Selector-level errors already propagate in the
  same function; these should too.
- `CheckToolResult` sets `Remaining` to "budget left under the cap" in the token branch (`limitValue(max)-keptTokens`) and
  to "amount discarded" in the line branch (`lines-lineSpec.First`) — two quantities under one field name whose doc says
  the former. `CheckParallelCalls`' Allow branch returns `Remaining: limitValue(max)-n`, which is `-1-n` (negative) when
  unlimited, while `allowVerdict()` uses `-1` as the sentinel; its Allow branch also returns `Keep: n` where a plain allow
  elsewhere returns `-1`. Nothing reads any of these today.
- The line/token arbitration `lineOver && (!tokenOver || lineSpec.First < keptTokens)` compares lines to tokens. It happens
  to pick the more aggressive trim and no test pins the two-limits-armed case. Also the verdict is constructed as a token
  trim with a `0 of 0` detail before the line branch overwrites it.

### 2.7 Dead API, half-adopted status vocabulary, doc drift

- No non-test callers: `Denial` (`permissions.go:307`), `CheckAuthorization` (`:313`), `TrimText` (`guidance.go:128`), `LimitText`
  (`limits.go:94`). `Denial` is a leftover returning `map[string]any{"status":"error"}` — the anti-shape §4.2 targeted —
  kept for a caller that no longer exists (`ApplyBatchPlan` is the only other place that still writes a literal `status:
  "error"`, on the denied request maps it stashes for merging).
- `verdictResult` emits `limited`/`denied` as the plan specified, but tool-internal denials (`filesys` list/glob/grep via
  `DenialMessage`, `exec`'s `AuthorizeExecPaths`) still set `Status: "error"` with a denial string. §5.4's claim that the
  model sees refusals "in the same shape" as other outcomes holds only for the hook-caught ones.
- Plan §6's tell-tale sign ("no `sync` import") is false (`accounting.go`, `tokenizer.go`); §10.3's `sessionView` claim is
  false (§2.1); §5.5/§7.7's trim claims are only half-wired (§2.3); §10.2 lists `CheckAuthorization` in the API table.
  Commit size is `+3315 / -2071` = net **+1244**, so "net deletion" should be restated as "the broken structure was
  deleted and the accounting layer that did not exist was added".
- `defaultGuidance` is a single global suffix, so a `session.maxTurns` stop tells the model to "read line ranges
  (startLine/endLine) instead of whole files" — visible in the probe output above. Per-scope defaults (a stop-level
  "wrap up and summarize") is a three-line change.
- `execResultsFromResponse` joins `Stdout+Stderr` with no separator and, on truncation, puts the prefix in `Stdout` and
  clears `Stderr`.
- `compilePermissions` reports `"permission rule %d: invalid tool selector %q"` using the sorted-name index `i`, which is
  a rule number for a name error.
- Nits: `CheckBatch` wraps a string with `fmt.Errorf("%s", ...)`; `cloneScope` names a local `copy`; `TestStepGuidance` has a
  dead `_ = got`; `TestHTTPTokenizerDrivesCountingThroughPolicy` builds a local tokenizer and assigns `p.truncator`
  directly, asserting nothing about the HTTP path its name promises; `ApplyBatchPlan`'s filtered state travels inside the
  request maps and `MergeFilteredResults` type-asserts `[]map[string]any`, which only survives because ADK hands the same
  maps back.

### 2.8 Parallel calls and the per-tool cap

Agreeing with glmf §2.1 and qfsh §2.6: `ToolCalls[tool]` only moves when the function *response* is appended, so N parallel
calls of one tool in a single response all see the same snapshot and all pass `maxToolCalls`. §1.B makes `turn.maxToolCalls`
worse in the same direction: it is not just late, it is counting the wrong thing. Fixing §1.B is one line; the parallel
hole needs either a pending-count at `BeforeTool` or a rejection at `CheckModelResponse`; if it stays, it needs a comment
and a test asserting the overshoot as a decision.

Sub-agents (`agents/cue.go:203,252` call `BuildAgent(...)`, which passes `sess == nil`) get `emptyUsage()` from every
callback, so their `CheckSession` / `CheckModelResponse` always read zero and their `injectProjectContext` returns
immediately. Their events still land in the session the parent holds, so the parent's account sees them a step late. Either
thread the canonical handle through or state that sub-agents are exempt.

---

## 3. What held up under probing

- Pure checks, one verdict vocabulary, no `session.Service`/`agent.Context` in the policy API. `TestChecksArePureAndIdempotent`
  really does pin it; supplying numbers produces verdicts, no state moves.
- `Account` lifecycle: count on accepted append, rebuild on `replace`, snapshot copy isolation, turn reset by
  `InvocationID` with the `turnCounted` dedup. `usage_test.go` expresses §5.6 directly and passes, including the race build.
- `ResponseUsage` and `EventDelta` sharing one counting rule is the right structural choice — the flaw in §1.A is that the
  rule answers "what did this record contribute" and was reused for "what is this response about to request".
- `planBatch` returning a plan and `BeforeTool` applying it is the right separation; §2.2 is a porting slip in the
  all-denied corner, not a flaw in the shape.
- `resolveTrim` inheritance is six lines and matches the tree spec; the problem is only that its leaf consumer receives a
  one-line JSON blob (§2.3).
- The ported test suites are genuinely better than what they replaced: boundary contracts are asserted directly rather
  than inferred from scans, and the permission precedence/scope/shell suites survived the move intact.

---

## 4. What the tests do not cover (each maps to a finding)

1. `session.maxToolCalls` at all (§1.A) — no test constructs it.
2. `turn.maxToolCalls` across two different tools (§1.B).
3. Context injection's effect on usage, and a configured per-tool call cap after an injection (§1.C).
4. An unknown or retired `@agentic(...)` kind through `BackfillAgentic` (§1.D).
5. `sessionView.Usage()` / the `UsageReader` assertion (§2.1).
6. `BeforeTool` with every batch element `deny-filter`ed (§2.2).
7. Line trim through the real `AfterTool` input — `json.Marshal` of a result map (§2.3).
8. A response carrying both a token and a line limit armed (§2.6).
9. Malformed scalar decode in a flat selector map (§2.6).
10. A handle from `List` reporting usage (§2.5), and an interleaved first-append/first-read under `-race`.
11. Args round-tripped through JSON between `BeforeTool` and `AfterTool`.

---

## 5. Suggested order of work

Fix the silent-failure items first; they are all small.

1. `BackfillAgentic` default case: error on retired/unknown kinds, and reject or merge duplicate `policy` nodes (§1.D). This
   is the only item here that can widen permissions on upgrade.
2. `turn.maxToolCalls` → `u.Turn.Calls+1`, with a two-tool test (§1.B).
3. Rewire the `session.maxToolCalls` check so it can actually fire; add a test that constructs a response with parallel
   calls against the session cap (§1.A).
4. Decide the accounting treatment of injected context — exempt from step/call quotas, or billed some defensible way — and
   add the boundary test (§1.C). Until then, breadcrumbs in the code: a comment at `injectProjectContext` saying the
   injection consumes the model's per-tool and step quota.
5. `sessionView.Usage()` + compile-time assertion; allocate `account` at construction and drop the `nil` paths (§2.1, §2.5).
6. Restore the all-denied `deny-filter` result from `BeforeTool`; add the test (§2.2).
7. One decision for the three dead knobs: wire `trim: lines` at the per-element level (where line structure exists) or cut
   `trim` from the schema; restore part truncation in `AfterModel` or drop `step.maxOutputTokens`; delete
   `session`/`turn.maxBatchSize` from schema and config (§2.3, §2.4).
8. Strict flat-map decoding; `UsageReader` for sub-agents or an explicit exemption; `Remaining`/`Offset` either documented
   as write-only or given one meaning; delete `Denial`, `CheckAuthorization`, `TrimText`, `LimitText` or mark them test-only
   (§2.6–§2.8).
9. Doc pass: correct §6/§10.2/§10.3/§5.4/§5.5/§7.7 and the net-deletion expectation; add the missing plan-level statement
   that an agent policy replaces the project policy's permissions (§1.D, §2.7).

Nothing in this list touches the architecture. The design in the plan survived the refactor and survives this review: what
is left is that four limits do not enforce, one test suite pins per-tool behaviour where it means per-turn, and the config
surface accepts three knobs and a node family that do nothing.
