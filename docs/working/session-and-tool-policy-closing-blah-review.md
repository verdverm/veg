# Session and tool policies: closing review

Branch `session-and-tool-limits`, tip `81ebc0e`. This reviews the close-out commits
(`cf33b07` → `81ebc0e`) and the state of the code at HEAD. It does not re-litigate
earlier review rounds; when something is already done it is not mentioned unless the
commit message promised it and the code does not do it.

## 1. Where the code stands

`pkg/agent/policy` holds the compiled, immutable rule set and the pure checks
(`CheckSession`, `CheckModelResponse`, `CheckParallelCalls`, `CheckToolLimits`,
`CheckToolCall`, `CheckToolResult`). Accounting (`Account`) lives in the session service:
`localSession.appendEvent` observes after the commit, `replace` rebuilds, `Usage()` reads a
snapshot; `sessionView` forwards `Usage()`. Callbacks in `agents/cue.go` are five adapters;
`agents/outcomes.go` turns verdicts into result maps / model responses and does the
result trimming; `agents/context.go` injects project context through the kept
`CanonicalSession` and tags those events so they do not count as usage.

`go test ./pkg/agent/...` — every package passes except `pkg/agent/runtime`, which fails on
three tests (see §2.1). `gofmt -l pkg/agent` is clean.

## 2. Open problems at HEAD

### 2.1 Three failing tests in `pkg/agent/runtime`

Committed in `81ebc0e` as recorded holes; the code is unfixed.

- `TestDecodeAgenticsEmbedRejectsNonStruct` — `decodeAgentics`'s `embed` case switches on
  `a.Value.IncompleteKind()` and only handles `cue.StructKind`. A string, list, or number
  embed node is silently ignored: the templates vanish, no error.
- `TestDecodeAgenticsRejectsDuplicatePolicy` — two `@agentic(policy)` nodes decode with the
  last one replacing `cfg.Policy` silently. Same class of failure as the retired
  `limits`/`guidance`/`permissions` kinds the same function now errors on.
- `TestMergePartialEventFunctionCallWithoutID` — `mergePartialEvent`
  (`pkg/agent/runtime/prompt_execution.go:188`) only matches an incoming `FunctionCall` to an
  existing part by `ID`; a call with an empty ID is appended again on each streaming delta.
  The model then sees two calls and one response. Pre-existing in the runtime, not introduced
  by the policy work, but the test records it.

### 2.2 Trim is wired only for tool results

`TrimSpec(scope)` resolves an inherited `{unit, first}` for `session`/`turn`/`step`/`tools`,
but the only production caller is `CheckToolResult`, and only for scope `tools`
(`pkg/agent/policy/limits.go:287`).

- `LimitText` (model response parts, `step.maxOutputTokens`) always trims by tokens; an
  inherited `unit: "lines"` is ignored there.
- The turn and session scopes never trim anything. Their caps are checked in
  `CheckModelResponse`/`CheckSession`, and when they trip the response stops or is refused;
  there is no aggregate trim step as the plan described.
- `Session/Limits` for step/session hydration: the schema accepts a trim at every scope; a
  `turn` or `step` trim spec is stored and read by nobody.

### 2.3 Sub-agents and agent-tools read zero usage

`buildAgentWithPrompt` calls `BuildAgent` for sub-agents (`cue.go`, the `agt.SubAgents`
loop) and for `@agent` tools (`buildTools`), and `BuildAgent` passes `sess == nil` to
`buildAgentWithPrompt`. Every callback they register calls `sessionUsage(sess)` →
`emptyUsage()`, so `CheckSession`, `CheckModelResponse`, and the tool-call checks all see
zeros and never fire. Their events still land in the same session account, so the parent's
accounting is also incomplete for anything they do. Not a regression; still absent.

### 2.4 `defaultGuidanceFor` covers only two of the budget stops

`defaultGuidanceFor(scope, limit)` drops the file-paging suffix for `maxTurns`, `maxSteps`,
and `tools.maxToolCalls`. `session.maxOutputTokens`, `turn.maxOutputTokens`, and
`session.maxToolCalls` are also `Stop` verdicts on a budget the model cannot make cheaper by
paging, and they still carry "narrow glob/grep patterns … read line ranges". Inconsistent
with the intent recorded on the function.

### 2.5 Batch-size limit has two presentations

`CheckToolLimits` runs in `BeforeTool` and returns `verdictResult` (`status: "limited"`) when
`maxBatchSize` is exceeded. The tool handlers also call `pol.CheckBatch` themselves
(`filesys` in every tool, `exec`), which returns a Go `error` from the handler — ADK turns
that into an error response, a different shape for the same limit. Reachable when the
handler is invoked outside the callback path; on the normal path the hook fires first.

### 2.6 `StatusLimited` is declared and unused

`pkg/agent/services/environ/dagger_exec.go:24` defines `StatusLimited = "limited"`, and the
commit message says denials are one shape through `StatusDenied`/`StatusLimited`. Nothing
uses `StatusLimited`; `verdictResult` (`agents/outcomes.go:36`) emits the literal
`"limited"`, and `filesys` sets its item statuses to the literal `"denied"`.
`StatusDenied` is used by `exec` and `execFiltered`.

### 2.7 `Verdict.Remaining` / `.Offset` are still unread by production code

`CheckToolResult` and `CheckParallelCalls` set them; the notices that report "N lines
remaining" and "kept X of Y, N dropped" compute those numbers inline with local variables.
No consumer reads `Remaining` or `Offset`. `e2325a1`'s commit message says they are consumed;
what it changed is the notice text, not the fields. Same for `KeepUnit: "calls"` — no
`TrimUnits` branch handles `"calls"`; the caller reads `Keep` directly.

### 2.8 `LimitItemOutput` has no caller yet

It is exported and tested; tools return original content and the AfterTool hook trims. This
is unfinished intended work (the per-item bound inside tool handlers), not dead API.

### 2.9 Context injection silently drops files past `maxBatchSize`

`injectProjectContext` clips `paths` to `pol.BatchSize("fs_read", len(paths))` and returns
nothing about the ones left out — the model is never told there were more matching files.
Comment says so; behaviour is a quiet loss of context.

### 2.10 Account folds the unprocessed event

`localSession.appendEvent` updates state from `processedEvent` (`trimTempDeltaState`) and
appends/observes the original `event`. Consistent today because the delta trimming only
removes temp state; it is a pre-existing oddity the accounting work inherited.

### 2.11 Minor leftovers

- `Verdict.String()` and `Verdict.Allowed()` have no production callers.
- `CheckToolResult` line counting on an empty string yields 1 line.
- `renderInstructions`/`PrepareDataWithNameAndState` etc. untouched by the branch.

## 3. Claimed in the close-out commit messages, verified against the code

| Claim | Verdict |
| --- | --- |
| `turn.maxToolCalls` compares the turn aggregate (`cf33b07`) | True — `u.Turn.Calls+1`. |
| `session.maxToolCalls` counts pending calls (`cf33b07`) | True — `callCount(resp)` in `CheckModelResponse`. `CheckSession` does not check it (admission reads turns/steps/output only). |
| `sessionView` forwards `Usage()` + assertion (`cf33b07`) | True — `session.go:123`, assertions on both types. |
| `decodeAgentics` errors on retired/unknown kinds (`cf33b07`) | True — but `embed` non-struct and duplicate `policy` are still silent (§2.1). |
| All-filtered batch returns refusal from `BeforeTool` (`cf33b07`) | True — `cue.go` returns the `ApplyBatchPlan` result when `len(Plan.Kept)==0`. |
| `preset` nodes decode again (`0c449fa`) | True. |
| `ResponseUsage` sets `Steps = 1` unconditionally (`6eb36c3`) | True. |
| Tools return original output, hook trims (`92c2174`) | True; `LimitItemOutput` is not called from handlers (§2.8). |
| `step.maxOutputTokens` enforced via `LimitText` in `AfterModel` (`5aa9fa8`) | True — token trim only, ignores a configured `lines` spec (§2.2). |
| Trim selection precedence: lines win (`5aa9fa8`) | True — `lineOver` short-circuits to the line verdict. |
| `Remaining` = units dropped beyond the kept prefix (`5aa9fa8`) | True internally; still no reader (§2.7). |
| `session`/`turn` `maxBatchSize` removed from schema/config/merge/validation/guidance (`5aa9fa8`) | True — schema, Go types, merge, validation, guidance; `TestBatchSizeIsToolScopeOnly` pins the schema. |
| Malformed selector scalars error (`5aa9fa8`) | True — `rawInt`/`rawString` return errors. |
| `MergeFilteredResults` tolerates `[]any`/`float64` (`5aa9fa8`) | True — both `deniedRequests` and `asInt` on both branches. |
| Injected project context tagged and excluded (`5aa9fa8`) | True — `InjectedContextKey` on both events, fold skips; tolerant predicate since `e2325a1`; reload test present. |
| `localSession.Usage()` reads `account` under `s.mu`; `replace` keeps account on nil events (`5aa9fa8`) | True. |
| Parallel-call overshoot documented + tested (`5aa9fa8`) | True — `CheckToolLimits` doc comment and a test. |
| Dead API removed: `Denial`, `CheckAuthorization`, `TrimText` (`5aa9fa8`) | True at HEAD; `e2325a1` finished it (`5aa9fa8` still had `Denial`/`CheckAuthorization` — the removal is in `git diff 41c41cb HEAD -- pkg/agent/policy/permissions.go`). |
| `boundItemAggregate` bounds all fields of an item against one cap (`e2325a1`) | True. |
| `startLine` read through `asInt`; note carries resume line (`e2325a1`) | True. |
| `permissionOriginalIndex` normalized via `asInt` (`e2325a1`) | True. |
| `Trim` verdict `Remaining`/`Offset` consumed (`e2325a1`) | False as stated — notice text changed, fields unread (§2.7). |
| Denials one shape via `StatusDenied`/`StatusLimited` (`e2325a1`) | Partly — `StatusLimited` unused, literals elsewhere (§2.6). |
| `defaultGuidanceFor` scope-aware (`e2325a1`) | Partly — misses three budget stops (§2.4). |
| plan §5.1 snippet drops removed `maxBatchSize` (`e2325a1`) | True for the limits block; the guidance snapshot may still show it because `maxBatchSize` is a valid tools guidance field there. |
| `81ebc0e` adversarial tests | True — 1,566 lines; three deliberately red (§2.1). |

## 4. Tests

Coverage at HEAD (from `81ebc0e`): `pkg/agent/policy` 89.2%, `config` 87.9%, `agents`
74.7%, `runtime` 38.9%, `services/session` 63.1%, `tools/exec` 76.4%, `tools/filesys` 1.7%.
`go test -race` over `pkg/agent/...` is clean apart from the three runtime failures.

What is still thinly covered:

- `pkg/agent/runtime/backfill.go` decode for the other eight kinds (`agent`, `provider`,
  `model`, `tool`, `environ`, `defaults`, `tokenizer`, `embed`); only the guard paths and
  `preset`/`policy` are exercised.
- `pkg/agent/agents/cue.go` callback bodies are covered only through helpers; no test runs a
  real ADK invocation through `addCallbacks` (the sub-agent zero-usage path in §2.3 has no
  test at all).
- `pkg/agent/tools/filesys` — only `readResultFromRange` is tested.
- `pkg/agent/policy` — the `lines` trim path is tested with a raw multi-line string; no test
  pins `LimitText` under a `lines` trim (§2.2).
- No test for `CheckBatch`'s error path versus the hook's `verdictResult` (§2.5).
