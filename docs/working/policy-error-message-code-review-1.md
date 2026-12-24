# Policy error messages — code review 1

Review of `docs/working/policy-error-message-report.md` and the branch commits on
`policy-err-msgs`, against merge-base `d85cde4` (HEAD `6008ef4`). All paths are
relative to the repository root. Line numbers refer to committed HEAD `6008ef4`
unless a file's working-tree state is explicitly noted.

Branch commits reviewed (oldest first):

| Commit | Subject |
| --- | --- |
| `4abd227` | docs: add agent policy error message report |
| `ea46aa2` | (human): commit clanker edits as diff for reconciliation |
| `7f73ad3` | docs: reconcile policy error message report edits |
| `c3d7fa6` | policy: consolidate outcome types onto Verdict and rework tests |
| `003878f` | filesys: switch grep filtering to Verdict kinds |
| `0ec48f9` | policy: consolidate checks onto Verdict |
| `6008ef4` | (human): wonder if the clanker actually finished the work this time... |

---

## 1. Verification summary

Commands run against the working tree:

- `go test -count=1 ./pkg/agent/policy/ ./pkg/agent/agents/ ./pkg/agent/tools/...`
  — all pass.
- `go test ./pkg/agent/policy/ -run TestCuetrixMatrix -v` — 59 subtests run, all pass.
- `go vet ./pkg/agent/policy/... ./pkg/agent/agents/...` — clean.
- `gofmt -l pkg/agent/policy/ pkg/agent/agents/` — reports two unformatted files:
  `pkg/agent/policy/limits.go` and `pkg/agent/policy/verdict.go` (misaligned
  struct field comments and a double blank line in `limits.go`, alignment in
  `verdict.go`).
- `go test ./pkg/agent/...` — fails outside the reviewed policy changes in two
  places (verified pre-existing on `d85cde4`):
  - `pkg/agent/config` `TestResolvePolicyMergesDefaultsAndReplacesProject`
    (`policy_test.go:88`): `project turn limit leaked into agent policy`.
  - `go vet` failure in `pkg/agent/runtime` (`runtime.go:278`, `:282`):
    `fmt.Errorf format %q has arg m of wrong type config.Model`. Those lines are
    unchanged from `d85cde4`; `c3d7fa6` only added an unrelated comment at
    `runtime.go:172` inside `fetchModelInfos`.

Live policy denials encountered while running review commands also exercised the
new permission formatting end-to-end; §3.2 documents a formatting defect observed
in that output.

---

## 2. What the branch changed

The commits address the report's first HTML-comment concern ("two words and sets
for the same concept ... needs to be consolidated"):

- `Decision` is removed; `Authorize`, `FilterPaths`, `AuthorizeExecPaths`,
  `DeniedRequest`, `BatchPlan.Strict` now use `policy.Verdict` (`Kind` of
  `Allow`, `Filter`, `Deny`, `Trim`, `Stop`, `pkg/agent/policy/verdict.go:11-24`).
- `OutputResult` becomes a type alias `type OutputResult = Verdict`
  (`pkg/agent/policy/limits.go:70`) with no remaining references in the codebase.
- `LimitItemOutput` and `LimitText` are deleted; `OutputTokens(ctx, scope, tool,
  text)` (`pkg/agent/policy/limits.go:77`) and `CheckToolResult`
  (`limits.go:323`) replace them. `CheckParallelCalls` is unexported as
  `checkParallelCalls` (`limits.go:255`) and folded into `CheckModelResponse`
  (`limits.go:247`).
- Permission denials now put diagnostics in `Verdict.Detail`: shell feature/parse
  errors (`permissions.go:197`), malformed path errors (`:226`), consulted
  patterns for `<unmatched>` (`denyDefault`, `:101`), selector/pattern on rule
  match (`apply`, `:85-97`), the offending sub-command for multi-command scripts
  (`:210`), and the refusing filesystem tool for post-exec denials
  (`AuthorizeExecPaths`, `:373`). `DenialMessage` (`permissions.go:323-331`)
  appends both `v.Detail` and the caller's `detail`.
- Limit detail strings in `CheckSession`, `CheckModelResponse`, and
  `CheckToolLimits` now state observed values and, for `maxSteps` and
  session/turn output, distinguish admission vs response admission.
- `CheckBatch` returns `Verdict` (`limits.go:48-50`), delegating to
  `CheckToolLimits(tool, n, Usage{})`; handlers wrap `v.Notice` with `fmt.Errorf`.
- Tests: `details_test.go` (4 tests) and CUE-driven `cuetrix_test.go` +
  `testdata/first.cue` (59 cases from 13 concatenated groups).

Overall: the consolidation direction is sound and most of the report's §7 message
complaints are directly addressed in intent, but several changes introduce new
bugs or incomplete cleanups, and the message-text report itself is now stale in
several sections.

---

## 3. Findings in committed code (ordered by severity)

### 3.1 Permission `Detail` is overwritten with the formatted message, breaking its reason-only contract (Medium — latent)

In `BatchPlan.verdict` (`pkg/agent/policy/permissions.go:413-431`) both the
malformed branch and the strict-denial branch assign:

```go
v.Detail = DenialMessage(v, "malformed batch arguments") // or (v, b.Detail)
v.Notice = v.Detail
```

This conflates `Detail` (the reason clause) with `Notice` (the finished string),
breaking `DenialMessage`'s contract of appending `v.Detail`. On today's live
model path this defect is **latent**, not an active double-wrapping bug:
`BeforeTool` renders refusals through `verdictResult` (`outcomes.go:33-48`), which
places `v.Notice` (a single `DenialMessage`) into `"error"` alongside `tool` and
`resource` and never calls `DenialMessage` a second time. The concrete defects
now and under reuse are:

- Any caller (present or future) that calls `DenialMessage(v, ...)` on a verdict
  returned by `BatchPlan.verdict` produces nested text such as
  `permission denied: ...; permission denied: ...; choose an allowed resource ...;
  <detail>; choose an allowed resource ...`, repeating the matched-rule header
  and the fixed advice sentence. Re-wrapping already occurs inside
  `BatchPlan.verdict` itself (`v.Detail = DenialMessage(v, ...)` reads `v.Detail`
  in the malformed branch only before assignment, so its own assignment is a
  single wrap; the hazard is downstream callers and readers of `v.Detail`).
- Callers reading `v.Detail` as the short human-readable reason (the field's
  documented role in `verdict.go:56`, and the convention `DenialMessage` and
  `apply` rely on) instead get a full preformatted `permission denied:` message.
  `details_test.go:65-70` (`TestBatchDenialDetails`) checks `v.Detail` for
  `"requests"`, which passes with the full formatted string and so misses this.

Recommended fix: keep `v.Detail` as the short reason (e.g. `b.Detail` or
`malformed batch arguments`) and put `DenialMessage(v, b.Detail)` only in
`v.Notice`. Add a test asserting `strings.Count(msg, "permission denied:") == 1`
and `strings.Count(msg, "choose an allowed resource") == 1`.

### 3.2 Empty `Detail` on `authorizeExec` regex denials produces a double colon in multi-command messages (Medium)

In `authorizeExec` (`pkg/agent/policy/permissions.go:287-291`), a `DenyStrict`
regex match returns early after setting `v.Kind = Deny` and `v.Rule`, **without**
setting `v.Detail`. `apply` is never called on that path.

For a single command the model gets:
`permission denied: exec resource "..." matched deny-strict rule "..."; the entire batch was rejected before execution; ...`
(no `matched selector ...` reason, acceptable on its own).

For a multi-command script, `Authorize` (`permissions.go:210`) prepends
`fmt.Sprintf("command %q in script: %s", command, v.Detail)` to that empty string,
producing `command "cat x" in script: ` with a trailing colon and blank reason.
This was observed directly during this review: a script containing `sed` and `awk`
was denied with:

```text
permission denied: exec resource "..." matched deny rule "^sed "; command "..." in script: ; the entire batch was rejected before execution; choose an allowed resource or ask the user to change the policy
```

Note also that `DenialMessage` still uses `v.Rule.Effect`, and `authorizeExec`
assigns `v.Rule = rule.PermissionRule` (raw configured effect `deny`) rather than
the normalized `rule.effect` used by `apply` (`permissions.go:95`), so exec
strict-deny regex rules print `deny` while filesystem rules normalized through
`apply` print `deny-strict` (see §4.2). Set `v.Detail` (and `v.Rule.Effect =
rule.effect` if consistency is wanted) in the early-return branch of
`authorizeExec`.

### 3.3 `CheckBatch` passes stubbed `Usage{}` into `CheckToolLimits`, and handlers return lossy errors (Medium)

`CheckBatch(tool, n)` delegates to `CheckToolLimits(tool, n, Usage{})`
(`pkg/agent/policy/limits.go:48-50`). Consolidating onto `CheckToolLimits` is
intended — one check covering `maxBatchSize`, per-tool `maxToolCalls`, and
`turn.maxToolCalls` — but `CheckBatch` supplies an empty `Usage{}` instead of
real usage from its caller:

- `u.Turn.ToolCalls[tool]+1` (= 1 with empty `Usage{}`) against
  `limits.MaxToolCalls` — so `tools.maxToolCalls: 0` (valid under
  `schemas/agentic/policy.cue`, `int & >=-1`) makes `CheckBatch` deny a
  1-item batch with the detail `<tool> call 1 exceeds the 0 per-tool limit
  (0 completed in this turn)`.
- `u.Turn.Calls+1` (= 1) is checked against `turn.maxToolCalls` —
  `turn.maxToolCalls: 0` likewise falsely denies, and for any cap above 0
  the check passes regardless of how many calls already ran in the turn.

Policy should evaluate the `Usage` its caller passes rather than fabricating
it internally; sourcing `Usage` belongs to the caller in each context.
This cannot be left to ADK's `BeforeTool` hook alone, because tool handlers
also run outside ADK (or directly via `tool.Run`), where no callback fires.

Separately, the eight batch handlers
(`pkg/agent/tools/filesys/filesys.go:263,276,326,374,428,460,560`,
`pkg/agent/tools/exec/exec.go:106`) reduce a non-`Allow` `Verdict` to
`fmt.Errorf("%s", v.Notice)`, discarding `Kind`, `Limit`, `Scope`, `Detail`,
and the other verdict fields and producing a bare error string.

Recommended fix: pass real `Usage` explicitly into `CheckBatch` and
`CheckToolLimits` (never stubbing `Usage{}` inside policy), and change the
batch handlers to return the full `Verdict` instead of an `error` so no
limit or permission information is lost.

### 3.4 `OutputTokens` trims against the configured token count, not the actual prefix kept (Medium)

In `OutputTokens` (`pkg/agent/policy/limits.go:77-126`):

1. It truncates twice for the cap path: once to measure (`:90`), then again at
   the end (`:123`) with `keptTokens` (`count`, the number of tokens kept in the
   first pass). Tokenizer truncation is not guaranteed to be idempotent when
   passed a *count* rather than the original string; passing `count` tokens'
   worth of limit to `Truncate` can trim further if tokenization of the prefix
   differs, or if the `trim.first` branch chose a different `keptTokens`.
2. If the second `Truncate` errors (`:123`), `v.Text` is left as `""` while
   `v.Kind == Trim`, `Keep > 0`, and `Notice` claims `kept N tokens`. The caller
   `trimResponseParts` (`pkg/agent/agents/outcomes.go:94`) uses `limited.Text`
   directly, which would silently replace the model's text part with an empty
   string. `trimToolResult` (`outcomes.go:181`) avoids `v.Text` by calling
   `pol.TrimTokens(ctx, text, verdict.Keep)` — which itself swallows errors and
   returns the *untrimmed* text on error (`pkg/agent/policy/guidance.go:126-133`),
   another path where a `Trim` verdict can leave content unchanged while setting
   `truncated: true` and a "kept N tokens" note.
3. `p.deny("tools", "maxOutputTokens", tool, "")` is called at `:116` only to
   mutate `Kind` to `Trim` afterwards; a `trim`-specific constructor or direct
   `Verdict` literal avoids constructing a notice twice and discarding the first.

### 3.5 `AfterModel` calls `CheckModelResponse` twice and rebuilds trim notices instead of using `verdict.Notice` (Low–Medium)

`pkg/agent/agents/cue.go:406-419`:

- Calls `pol.CheckModelResponse(res, sessionUsage(sess))` once for `Stop`, then
  trims text parts, then calls `CheckModelResponse` a second time to look for
  `Trim`. Between the two calls only `trimResponseParts` changed `res` (and
  `ResponseUsage` derives tokens from `UsageMetadata`, which `trimResponseParts`
  does not alter), so a single call before `trimResponseParts` could capture both
  `Stop` and `Trim` verdicts (step `maxToolCalls` is checked last in
  `CheckModelResponse`, after all `Stop` conditions — folding parallel-call
  `Trim` into `CheckModelResponse` means a `Trim` cannot coexist with a `Stop`,
  which is fine, but running the check twice is redundant work).
- `trimResponseCalls` (`outcomes.go:126-130`) still ignores `verdict.Detail` and
  `verdict.Notice` and rebuilds `kept %d of %d tool calls, %d dropped` via
  `pol.Notice(...)`, preserving the discarded-policy-notice issue from report
  §3.3/§7. Since `checkParallelCalls` now computes `v.Remaining` and
  `v.Offset`, `trimResponseCalls` could take the verdict and use `verdict.Notice`
  (or `verdict.Detail` with `pol.Notice`).
- `trimResponseParts` (`outcomes.go:88`) passes `""` for the tool argument to
  `pol.OutputTokens(ctx, "step", "", part.Text)`; `OutputTokens` overwrites it
  with `"model"` (`limits.go:83`). Passing `""` in the caller is fine but
  misleading; the `scope == "step"` branch silently discards the caller's `tool`
  argument.

### 3.6 Dead code, stale comments, and formatting (Low)

- `OutputResult` alias (`pkg/agent/policy/limits.go:68-70`): comment says "kept
  only for any straggler references", but `rg` finds zero uses anywhere in the
  repo. It should be deleted.
- `parallelCallCount` (`pkg/agent/agents/outcomes.go:60-71`) is no longer used by
  production code (only by `outcomes_test.go` and `trim_limits_test.go`); its
  duplicate logic in `policy.callCount` and `checkParallelCallsFor`
  (`cuetrix_test.go:212-221`) means three near-identical call-count helpers exist.
- `CheckModelResponse` doc comment (`limits.go:218-224`) says "The AfterModel
  hook applies that instead of running the model's response forward" — but the
  hook trims the calls and continues running them; it does not stop the
  response. Likewise `OutputTokens` doc (`limits.go:72-75`) says `"tools"
  resolves the tool's selector, "step" is the model response part cap` but any
  scope other than `"step"` (including a typo like `"steps"`) silently falls into
  the tools branch.
- `BatchSize` comment (`limits.go:53-56`) mentions "Kept on the verdict's Keep
  for any caller that wants it from the check itself" — `BatchSize` returns an
  `int`, not a verdict, and does not call `CheckBatch`. Also `BatchSize`
  (`limits.go:57-63`) still uses `max < 0 || n < max`, returning `max` when
  `n == max` (harmless because it returns the same `n == max` value, so this is
  equivalent to `allowed`, just written differently).
- `gofmt` failures in `limits.go` and `verdict.go` as noted in §1.

---

## 4. Assessment of permission and limit message improvements

### 4.1 Improvements that are real and verified

- Shell disabled-feature and parse-error details now survive into `DenialMessage`
  via `v.Detail = err.Error()` (`permissions.go:197`, tested by
  `details_test.go:43-50` and `first.cue:536-546`). This resolves one of the
  report's sharpest criticisms.
- `<unmatched>` now names the consulted patterns (`denyDefault`,
  `permissions.go:101-110`, formatted as `selector:pattern` by
  `selectorPatterns`, `:307-315`), verified by `details_test.go:27-30`.
  Caveat: `selectorPatterns` can produce a long string for large rule sets, and
  it lists patterns in selector order (`*`, `fs_*`, ..., exact tool) rather than
  the order they would be prioritized, which may mislead a model about which one
  "wins". It is still far better than naming none.
- Multi-command denials name the offending command when there is more than one
  (`permissions.go:210`, `details_test.go:52-55`). Subject to the empty-Detail
  bug in §3.2.
- Malformed filesystem resources keep `empty or malformed path`
  (`permissions.go:228`, `details_test.go:32-35`).
- `AuthorizeExecPaths` now records the refusing filesystem tool in `Detail`
  (`permissions.go:375`), verified by `details_test.go:58-71`.
- Session/turn step and output-token limit details now include observed counts
  and distinguish invocation admission from model-response admission
  (`limits.go:180`, `:231`, `:237`, `:240`).

### 4.2 Issues from report §7 that remain unresolved

- **Effect string inconsistency (`deny` vs `deny-strict`) still present.**
  `apply` now sets `v.Rule.Effect = rule.effect` (`permissions.go:96`), which
  normalizes filesystem `deny` to `deny-strict`. However `authorizeExec`
  (`permissions.go:288`) assigns `rule.PermissionRule` directly, so exec regex
  denials still print `matched deny rule`. Pseudo-rules (`<unmatched>`,
  `<invalid shell script>`, etc.) print `deny-strict`. Mixed spellings persist.
- **Fixed trailing advice** `choose an allowed resource or ask the user to
  change the policy` is still unconditional in `DenialMessage`
  (`permissions.go:347`), including for `<invalid shell script>`,
  `<malformed arguments>`, and post-exec refusals where changes already ran.
  The branch added reason text *before* the advice, which makes the advice
  slightly more jarring next to `"heredocs are not allowed"` or
  `"requests: expected a batch request object..."`.
- **Still called `matched ... rule "<unmatched>"`**: even with `patterns
  considered: ...` appended in `Detail`, the sentence `matched deny-strict rule
  "<unmatched>"` remains contradictory for pseudo-rules.
- **Guidance scope leak** (`customGuidance`, `guidance.go:14-23`): untouched by
  this branch; `LimitText` replacement `OutputTokens(ctx, "step", ...)` still
  forces tool `"model"`, so step notices still inherit tool guidance when step
  guidance is unset. `first.cue:286-296` asserts `limit exceeded (maxOutputTokens)`
  but does not test guidance bleed for `model`.
- **`CheckToolResult` trim cause** (`limits.go:100-117`): the branch now appends
  `(maxOutputTokens=N)` or `(trim.first=N)` (or omits one when the other is more
  aggressive). When both caps trim equally (`count == keptTokens`), `trimApplied`
  is appended in the `else` branch (`:108`) alongside `capApplied`, yielding
  `(maxOutputTokens=N, trim.first=N)` — verified by reading lines 102-110.
- **Handler batch return type**: handlers should return the full `Verdict`
  rather than converting `v.Notice` into a `fmt.Errorf` string, which drops
  `Kind`, `Limit`, `Scope`, `Detail`, and other fields (§3.3).

---

## 5. Review of the new tests (`cuetrix_test.go`, `testdata/first.cue`, `details_test.go`)

The CUE loader approach (`load.Instances` + `ctx.BuildInstance` + `Decode`,
`cuetrix_test.go:88-117`) works and keeps test authoring in CUE without the veg
runtime, matching the request recorded in `TASKS.md`. Concerns:

1. **Ops that bypass the verdict assertions and misrepresent removed APIs**
   (`cuetrix_test.go:149-182`):
   - `"limitItemOutput"` calls `p.CheckToolResult` (not the deleted
     `LimitItemOutput` — different behavior: it now consults `trim` and emits
     `"tool result kept ... tokens remaining"` rather than `"tool output kept ..."`),
     then calls `checkStrings(t, exp, v.Notice, v.Notice)` — passing `v.Notice`
     as the **detail** argument, and returning early so `Kind`, `Keep`, `Scope`,
     `Limit`, `Resource`, and `Rule` are never checked.
   - `"limitText"` calls `p.OutputTokens(ctx, "step", "", call.Text)` and
     likewise passes `v.Notice` as both detail and notice and skips all verdict
     field assertions.
   - `"checkBatch"` checks `bv.Allowed() == exp.Err` (inverted logic is correct
     for pass/fail: `Allowed()==false` when `Err==true`), then calls
     `checkStrings(t, exp, bv.Notice, bv.Notice)` — passing `Notice` as both
     detail and notice — and returns early, leaving `Scope`, `Limit`, and
     `Detail` unchecked. It also only covers zero-usage cases matching the
     current `Usage{}` stub; once `Usage` is passed explicitly, add non-zero
     `Usage` and `maxToolCalls: 0` cases.
   - `"batchSize"` returns early without checking `Kind` etc. (fine, since it
     returns an `int`, but `expect` fields set on a batchSize case would be
     silently ignored).
2. **`Rule` assertion is all-or-nothing** (`cuetrix_test.go:233-236`):
   `if v.Rule.Pattern != exp.Rule` fails whenever a caller sets `expect.kind`
   without `expect.rule` on a permission case where a rule matched, and its
   comment says `rule: ""` means "no configured rule should be matched". This
   forces every permission expectation to pin `rule`, which is why limit cases
   and permission cases cannot share a generic expectation struct cleanly.
   A `*string` for `Rule` (nil = unchecked) would be cleaner and match the
   pointer convention already used for `Keep`/`Remaining`/`BatchSize`.
3. **`testScopeUsage` omits `ToolCalls`** (`cuetrix_test.go:44-53`), and
   `usage()` always initializes `ToolCalls` to an empty map. As a result the CUE
   matrix **cannot express per-tool call counts** — it cannot test
   `CheckToolLimits` per-tool `maxToolCalls` over a threshold, only
   `CheckBatch` with zero usage. `CheckToolCall` (limits + `planBatch`
   interaction) and `CheckToolLimits` have no `op` in `runCase` at all: the 13
   CUE groups never exercise `CheckToolCall`, `planBatch` (strict batch
   rejection, partial filter, all-filter, malformed `requests[i]`),
   `FilterPaths`, or `AuthorizeExecPaths`.
4. **`TestCuetrixMatrix` duplicate-name tracking is ineffective**
   (`cuetrix_test.go:124-132`): `seen[tc.Name]` is checked and set *inside*
   `t.Run` closures over loop variable `tc` (Go 1.22+ per-iteration `tc` makes
   this safe, and `t.Run` runs synchronously unless `t.Parallel` is called — so
   it does currently detect duplicates, as written, but doing the check in the
   outer loop before `t.Run` is clearer and standard).
5. **`compileCase` merges defaults via `config.ResolvePolicy(config.Policy{}, &c)`**
   (`cuetrix_test.go:119`): good parity with production defaults, but it means
   cases never test `Compile` on a bare policy without default merging, and any
   field `ResolvePolicy` drops or rewrites is masked. (Given the pre-existing
   failure of `TestResolvePolicyMergesDefaultsAndReplacesProject` in
   `pkg/agent/config` on `d85cde4`, `ResolvePolicy` is not a neutral step.)
6. **`first.cue` sweeps are narrow.** `batchTests` sweeps 2 caps × 3 sizes = 6
   cases; most other groups are hand-written 1–3 case lists plus a 4×3 selector
   sweep. The `TASKS.md` goal of "every combination of tools and policies" and
   "when two would apply, which gets triggered" is largely unmet:
   - `checkParallelCalls` is invoked through `CheckModelResponse` with
     `Usage{}` (`checkParallelCallsFor`), so interaction between session/turn
     limits and parallel-call trim is never tested (e.g., session step limit +
     parallel calls over cap -> `Stop` wins; session `maxToolCalls` + step
     `maxToolCalls` both exceeded -> `Stop` wins because session check runs
     first in `CheckModelResponse`).
   - `CheckToolLimits` precedence (batch size vs per-tool calls vs turn calls)
     is untested in CUE.
7. `details_test.go` has no tests for `BatchPlan.verdict`'s formatted output,
   `authorizeExec`'s early-return `Detail` (hence §3.1 and §3.2 went unnoticed),
   or `OutputTokens` `Text` content (only notice substrings).

---

## 6. Accuracy of `docs/working/policy-error-message-report.md`

`7f73ad3` reconciled the report against pre-refactor code, and the user
added documentation links and `<!-- ... -->` review comments (no body updates).
Relative to HEAD `6008ef4`, large parts of the report now describe removed
types, functions, and message text:

- §1 (table and prose): `Decision` no longer exists; `Authorize` returns
  `Verdict`. `DenialMessage` signature is now `(v Verdict, detail string)` and
  appends `v.Detail` as well as `detail`.
- §2.1: limit detail texts changed; `.veg/policy.cue` example notices in the
  report omit the newly added `(...)` cause suffix on trim notices (which is
  in `limits.go:117`).
- §2.2: says `<unmatched>` names no configured pattern and multi-command
  denials do not name the offending command — both were improved on this branch
  (`permissions.go:105-113`, `:220`). The claim that `Decision.apply` copies the
  raw configured `Effect` is no longer true for `apply` (`v.Rule.Effect =
  rule.effect`), though still true for `authorizeExec`'s early return. Line
  references (`:297-303`, `:91-94`, etc.) are stale.
- §3.3: `CheckParallelCalls` no longer exists as an exported method; it is
  `checkParallelCalls` called inside `CheckModelResponse`.
- §3.4: `CheckBatch` returns `Verdict`, not `error`; handlers wrap `v.Notice`
  in `fmt.Errorf`. Also `CheckBatch` now delegates to `CheckToolLimits`.
- §3.7: `LimitItemOutput` and `LimitText` no longer exist. Their replacement
  `OutputTokens(..., "step", ...)` uses detail text `model step output kept K of N
  tokens, max is M, D discarded` (`limits.go:144`), not `model step output kept K
  of N tokens`.
- §4.4: `AfterModel` checks `verdict.Kind == policy.Stop` (line 407) and calls
  `CheckModelResponse` a second time for `Trim` (line 416), not
  `CheckParallelCalls`. `trimResponseParts` checks `limited.Kind != policy.Trim`
  rather than `limited.Notice == ""` — a behavioral improvement: a policy
  detail could never leave `Notice` empty (`notice` always adds `limit exceeded
  (...)`), so the old check was safe, but `Kind` is cleaner.
- §7 "Observed values are inconsistently included" and "Which check fired is not
  always distinguishable": both are substantially fixed in `CheckSession` and
  `CheckModelResponse` (though `turn maxSteps` at `limits.go:234` still says
  `invocation reached N steps, max is M` without naming the turn/invocation scope
  explicitly, and turn output tokens now say `turn output would reach...`,
  which does name turn).
- §7 "Disabled shell features ... are erased", "`<unmatched>` ... names no
  configured pattern", "Denial tool identity is lost on post-exec checks":
  addressed in code (with the caveats in §3.2 and §4.2 above).
- §8 test line numbers and `LimitItemOutput`/`LimitText` references are stale.

The HTML comments embedded in the report also raise a design
question worth flagging for the next pass: the comment in §2.2 says denials
lack "which rule was broken" — the report body and code actually print the
matched pattern (`rule %q`), and `apply` now adds `matched selector %q rule %q`.
What is still missing is not the rule string but *why* (for pseudo-rules) and
*actionable scope-specific remediation* instead of the universal `choose an
allowed resource` suffix. The §2 HTML comment also notes tool schema violations
need user-configurable feedback content — tool schema validation happens in ADK
before `BeforeToolCallbacks` policy checks see args (and malformed batch args
that do reach `planBatch` produce `<malformed arguments>` with no guidance
field support, since guidance only covers limit names via `guidanceForLimit` /
`ruleGuidance`, `guidance.go:59-78`).

---

## 7. Suggested priority order

1. Fix `BatchPlan.verdict` so `v.Detail` stays a plain reason and only
   `v.Notice` holds `DenialMessage` (§3.1).
2. Populate `v.Detail` (and consistent `Rule.Effect`) on `authorizeExec`
   early-return strict denials to eliminate `"in script: ;"` (§3.2, §4.2).
3. Pass real `Usage` explicitly into `CheckBatch` / `CheckToolLimits` instead of
   stubbing `Usage{}`, and change the batch handlers to return the full
   `Verdict` instead of `fmt.Errorf(v.Notice)` (§3.3).
4. Clean up `OutputTokens` to keep the `kept` string returned by its first
   `Truncate` pass (no second truncation, never an empty `Text` on `Trim`),
   delete the `OutputResult` alias, remove or test-use `parallelCallCount`, and
   run `gofmt` on `limits.go` and `verdict.go` (§3.4, §3.6).
5. Fix `cuetrix_test.go` ops so `limitItemOutput`/`limitText`/`checkBatch` assert
   on a single `Verdict` without substituting `Notice` for `Detail`, make `Rule`
   a `*string` (or optional-only check), add `ToolCalls` to `testScopeUsage`, and
   add ops for `CheckToolLimits` and `CheckToolCall` covering overlap/precedence
   combinations (§5).
6. Update `policy-error-message-report.md` (or supersede it with a post-refactor
   report) so it no longer documents `Decision`, `LimitText`, and pre-change
   strings as current code (§6).
