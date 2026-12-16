# Code review: session and tool policies

Branch `session-and-tool-limits`, code at `81ebc0e`. Reviewed: `pkg/agent/policy`, the
policy wiring in `pkg/agent/agents`, the accounting hook in `pkg/agent/services/session`,
the CUE schema in `schemas/agentic/policy.cue` and `.veg/policy.cue`, and the tests.

## 1. Background (read this first)

The coding agent under `pkg/agent/` runs on Google ADK. One user prompt is an
**invocation** (a turn); a turn is made of **steps**, one model round trip each; a model
response may request several **tool calls** in parallel; one tool call may carry a
**batch** of requests (several paths for `fs_read`, several scripts for `exec`).

Limits are configured in CUE and have four scopes, biggest to smallest:

| Scope | Bounds |
| --- | --- |
| `session` | the whole conversation: turns, steps, output tokens, tool-call pairs |
| `turn` | one prompt: steps, output tokens, tool-call pairs |
| `step` | one model round trip: tokens per response part, parallel calls per response |
| `tools` | one tool call and each batch element: batch size, output tokens, call count |

Three ideas carry the design:

- **Compiled rules.** `policy.Compile(config.Policy, truncator)` produces an immutable
  `policy.Policy` (limits, permissions, guidance, trim). Nothing on it changes at runtime.
- **Pure checks.** `CheckSession`, `CheckModelResponse`, `CheckParallelCalls`,
  `CheckToolLimits`, `CheckToolCall`, `CheckToolResult` read a supplied `policy.Usage`
  snapshot and return a `policy.Verdict` (`Allow`, `Deny`, `Trim`, `Stop`) with a notice
  string. They do not mutate anything and own no state.
- **One owner of accounting.** `policy.Account` lives on the session handle
  (`pkg/agent/services/session/session.go`), is folded once per accepted event in
  `appendEvent`, rebuilt in `replace`, and read through `Usage()`.

The five ADK hook functions are wired in `addCallbacks` (`pkg/agent/agents/cue.go:314`):

| Hook | Callback does |
| --- | --- |
| `BeforeAgent` | `CheckSession`; a non-Allow verdict becomes a stop message |
| `BeforeModel` | `injectProjectContext` (adds matching project files as synthetic tool results) |
| `BeforeTool` | `CheckToolCall`; a refusal becomes `verdictResult`; a filtered batch is applied |
| `AfterTool` | `MergeFilteredResults`, then `trimToolResult` bounds the result |
| `AfterModel` | `CheckModelResponse` (Stop → terminal response), `LimitText` per part, `CheckParallelCalls` (drop excess calls) |

## 2. Where the code lives

| File | Contents |
| --- | --- |
| `pkg/agent/policy/compile.go` | `Policy{truncator, limits, permissions, guidance, trim}`, `Compile`, `TrimSpec` |
| `pkg/agent/policy/limits.go` | the limit checks, `LimitText`, `LimitItemOutput`, `CheckBatch`, `BatchSize`, `ResponseUsage` |
| `pkg/agent/policy/permissions.go` | selector compile, `Authorize`, `FilterPaths`, `BatchPlan`, `ApplyBatchPlan`, `MergeFilteredResults` |
| `pkg/agent/policy/accounting.go` | `EventDelta`, `FoldEvent`, `Account`, `InjectedContextKey` |
| `pkg/agent/policy/guidance.go` | `notice`, `TrimUnits`, `FirstLines` |
| `pkg/agent/policy/verdict.go` | `Kind`, `Verdict`, `Usage`, `ScopeUsage` |
| `pkg/agent/agents/cue.go` | `addCallbacks` and the five adapters |
| `pkg/agent/agents/outcomes.go` | verdict → result map / model response; `trimToolResult`, `boundItemAggregate`, `markTruncatedAtLine` |
| `pkg/agent/agents/context.go` | `injectProjectContext` |
| `pkg/agent/services/session/session.go` | `appendEvent` observes the account, `replace` rebuilds, `Usage()` reads a snapshot |
| `schemas/agentic/policy.cue` | `#Policy` = `limits`, `permissions`, `guidance`, `trim` |

## 3. Verification at HEAD

Run from the repo root:

| Command | Result |
| --- | --- |
| `gofmt -l pkg/agent` | no output |
| `go test ./pkg/agent/...` | every package passes except `pkg/agent/runtime` (three failing tests, §4.1) |
| `go test -race ./pkg/agent/...` | same three failures, no races |

## 4. Findings

### 4.1 Three failing tests in `pkg/agent/runtime`

All three assert behaviour the code does not yet have. Failures reproduced at HEAD:

1. `TestDecodeAgenticsEmbedRejectsNonStruct` (`runtime/backfill_holes_test.go:14`).
   In `decodeAgentics` (`runtime/backfill.go:97`), the `embed` case switches on
   `a.Value.IncompleteKind()` and only handles `cue.StructKind`. A string, list, or number
   embed node is ignored with no error, so `cfg.Templates` stays empty and the templates
   disappear silently.
2. `TestDecodeAgenticsRejectsDuplicatePolicy` (`runtime/backfill_holes_test.go:28`).
   Two `@agentic(policy)` nodes both decode; `cfg.Policy = p` in the `policy` case
   (`runtime/backfill.go:85`) lets the last one win silently. The neighbouring retired
   kinds (`limits`, `guidance`, `permissions`) do return an error.
3. `TestMergePartialEventFunctionCallWithoutID` (`runtime/partials_test.go:89`).
   `mergePartialEvent` (`runtime/prompt_execution.go:188`) matches an incoming
   `FunctionCall` to an existing part by `ID` only (`:217`). A call whose `ID` is empty
   skips the match loop and is appended on every streaming delta, so the merged event
   holds the same call (same pointer) twice.

### 4.2 Trim still has a unit selector; tokens was the decision

`trim` was decided as token-only. The code still carries a two-unit design:

- schema: `#TrimSpec{ unit: "tokens" | "lines", first: int & >0 }`
  (`schemas/agentic/policy.cue:114`) and `config.TrimSpec{Unit, First}`
  (`pkg/agent/config/policy.go:237`), validated in `ValidateTrim` (`:480`);
- `.veg/policy.cue:29` configures `trim: session: { unit: "lines", first: 200 }`;
- `CheckToolResult` (`policy/limits.go:276`) evaluates a line trim when the inherited
  spec has `unit == "lines"` (`:287`), and the line verdict wins when both the token cap
  and the line trim trip (`:291`);
- `TrimUnits` (`policy/guidance.go:127`) dispatches on `"lines"` vs `"tokens"`, and
  `FirstLines` (`:146`) is the line applier;
- `Verdict.KeepUnit` (`policy/verdict.go:45`) carries `"tokens"` or `"lines"` (and
  `"calls"`, §4.6) from check to caller.

All of this goes if trim is token-only: the selector, the line path, and `FirstLines`.

### 4.3 Trim runs in one place only

`TrimSpec(scope)` resolves an inherited spec for `session`, `turn`, `step`, `tools`
(`policy/compile.go:86`). The only production caller is `CheckToolResult`, for scope
`tools` (`policy/limits.go:287`).

- `LimitText` (`policy/limits.go:108`), the `step.maxOutputTokens` check on model response
  parts, trims by tokens through the truncator and ignores any inherited `lines` spec.
  Its only caller is `trimResponseParts` (`agents/outcomes.go:87`).
- `turn` and `session` never trim anything: their token/step/turn caps are checked in
  `CheckModelResponse` / `CheckSession` and produce `Stop`, not `Trim`. No aggregate trim
  step exists at those scopes.
- The `turn` and `step` trim entries in `resolveTrim` are therefore stored and read by
  nothing.

### 4.4 Guidance strings are hardcoded in Go, and the CUE guidance blocks are empty

`policy/limits.go:17` defines:

```go
const defaultGuidance = "Reply with a more targeted request: narrow glob/grep patterns, name specific paths, batch at most maxBatchSize items, and read line ranges (startLine/endLine) instead of whole files."
```

`defaultGuidanceFor(scope, limit)` (`limits.go:19`) returns it for every scope/limit except
`maxTurns`, `maxSteps`, and `tools.maxToolCalls`. `notice()` appends it to every other
notice (`policy/guidance.go:89`), so `session.maxOutputTokens`,
`turn.maxOutputTokens`, and `session.maxToolCalls` notices carry the file-paging text
although those stops cannot be answered by paging.

Meanwhile the configured guidance is empty: `.veg/policy.cue:34` gives
`guidance: { session: {}, turn: {}, step: {}, tools: {} }`, and the schema has string
fields for each limit (`schemas/agentic/policy.cue:69-110`). The only notice text the code
can currently emit beyond its fixed detail sentence is the Go constant.

Target: the strings live in CUE, which supplies them for every scope and limit before
this code runs. `defaultGuidance` and `defaultGuidanceFor` are removed.

### 4.5 `LimitItemOutput` has no production caller

`Policy.LimitItemOutput` (`policy/limits.go:88`) bounds one tool output to the tool-scope
`maxOutputTokens` and returns `OutputResult{Content, Notice, Original, Kept}`. It is
tested (`limits_test.go:78,96,400,413,427`) and called from nowhere else. Tool handlers
return untrimmed output; the `AfterTool` hook trims (`agents/outcomes.go:161`). The
per-item handler-side bound is the missing piece.

### 4.6 `Remaining`/`Offset` are set but unread; `KeepUnit: "calls"` is unhandled

- `Verdict.Remaining` and `Verdict.Offset` (`policy/verdict.go:46-47`) are set in
  `CheckParallelCalls` (`limits.go:220-221`) and both branches of `CheckToolResult`
  (`:297-298`, `:305-306`). No production code reads either field. The notices that
  say "N lines/tokens remaining" and "kept X of Y, N dropped" build those numbers from
  local variables (`limits.go:293`, `:302`; `agents/outcomes.go:128-129`).
- `CheckParallelCalls` sets `KeepUnit = "calls"` (`limits.go:219`). `TrimUnits`
  (`guidance.go:128`) handles only `"lines"` and `"tokens"` and returns the input
  unchanged for anything else; callers apply a call trim by reading `Keep` directly
  (`trimResponseCalls`, `agents/outcomes.go:110`).

### 4.7 `StatusLimited` is declared and unused; status strings are literals elsewhere

`pkg/agent/services/environ/dagger_exec.go:24` defines `StatusLimited = "limited"`
(next to `StatusDenied = "denied"`, `:23`). Callers:

- `verdictResult` (`agents/outcomes.go:35`) writes the literals `"limited"` and
  `"denied"` into the status field.
- `filesys` writes the literal `"denied"` into item status (`tools/filesys/filesys.go:296`,
  `:350`, `:397`) and tests against the literal at `:409`.
- `exec` uses `environ.StatusDenied` (`tools/exec/exec.go:147,149`;
  `tools/exec/filtered.go:69,72,74`).
- `policy.ApplyBatchPlan` writes `"denied"` into filtered request maps
  (`policy/permissions.go:465`).

`StatusLimited` therefore has no user, and the same two status values are spelled in
four places.

### 4.8 The batch-size limit has two presentations

`CheckBatch(tool, n)` (`policy/limits.go:70`) returns a Go `error` built from the limit
notice. It is called inside every tool handler: `fs_*` at `filesys.go:262,275,325,373,427,459,559`
and `exec` at `exec.go:105`. The same limit is also enforced by `CheckToolLimits`
(`limits.go:252`), reached from `CheckToolCall` in `BeforeTool` (`agents/cue.go:362`),
which returns a `verdictResult` map with `status: "limited"`. On the normal callback path
the hook refuses first; a handler reached directly returns the error shape instead, and
ADK turns that into an error response. One limit, two result shapes.

### 4.9 Context injection drops files past the batch cap without saying so

`injectProjectContext` (`agents/context.go:60-63`) computes
`maxBatch := pol.BatchSize("fs_read", len(paths))` and truncates `paths` to it. The
comment at `:57` states the consequence: excess files are not injected and the model is
never told they matched. No notice or count of the dropped paths is produced.

### 4.10 Factual notes

- `Kind.String()` (`policy/verdict.go:19`) and `Verdict.Allowed()` (`:51`) have no
  production callers. There is no `Verdict.String()`.
- `CheckToolResult` counts lines as
  `len(strings.Split(strings.TrimSuffix(out, "\n"), "\n"))` (`limits.go:286`); on the
  empty string that is 1, not 0.
- `appendEvent` (`services/session/session.go:147`) names two variables for one event:
  `processedEvent := trimTempDeltaState(event)` is passed to `updateSessionState`, and the
  original `event` is appended and observed. `trimTempDeltaState` (`:237`) filters
  `event.Actions.StateDelta` in place and returns the same pointer, so the two variables
  are the same object; the names suggest otherwise. `service.go:738` also calls
  `trimTempDeltaState` before the event reaches `appendEvent`.

## 5. Test coverage

`go test ./pkg/agent/... -cover` at HEAD:

| Package | Coverage |
| --- | --- |
| `pkg/agent/policy` | 89.2% |
| `pkg/agent/config` | 87.9% |
| `pkg/agent/agents` | 74.7% |
| `pkg/agent/runtime` | 38.9% |
| `pkg/agent/services/session` | 63.1% |
| `pkg/agent/tools/exec` | 76.4% |
| `pkg/agent/tools/filesys` | 1.7% |

Test files added in `81ebc0e` (1,432 lines; the commit's total of 1,566 includes 134 lines of a
coverage doc):

| File | Lines | Covers |
| --- | --- | --- |
| `agents/cue_test.go` | 374 | `BuildAgent*`, prompt rendering, `buildTools` errors, callback wiring |
| `agents/trim_limits_test.go` | 153 | `markTruncatedAtLine`, `boundItemAggregate`, caller-map non-mutation, flat result, `asInt`, `trimResponseCalls` |
| `config/policy_roundtrip_test.go` | 154 | flat selector JSON round-trip, precedence, limit boundaries, resolve/merge aliasing |
| `policy/accounting_invariants_test.go` | 180 | turn counting, injected tag, call/response steps, rebuild == observe |
| `runtime/backfill_test.go` | 102 | decode of `agent`, `provider`, `model`, `tool`, `environ`, `defaults`, `tokenizer`, `embed`, name fallback |
| `runtime/backfill_holes_test.go` | 37 | the two failing decode tests (§4.1) |
| `runtime/partials_test.go` | 144 | partial merging, interrupted partials, the failing no-ID call test (§4.1) |
| `runtime/prompt_test.go` | 288 | prompt queue and subscription lifecycles |

Not covered:

| Area | Untested |
| --- | --- |
| `pkg/agent/runtime` | `client.go`, `run.go`, `runtime.go`, `executePrompt`, `executeAgent` at 0%; `decodeAgentics` at 83.8% |
| `pkg/agent/agents/cue.go` | `addCallbacks` exercised through individual callbacks only (90%); no test drives a full ADK invocation |
| `pkg/agent/agents/context.go` | `grepOutputPaths` at 0%, `latestToolPaths` at 28.6% |
| `pkg/agent/policy` | `LimitText` under a `lines` trim spec; a `calls` `KeepUnit` through `TrimUnits`; `CheckBatch`'s error path exercised only directly, never compared with the hook's `verdictResult` |
| `pkg/agent/tools/filesys` | only `TestReadResultTruncatedAtLine` exists |
