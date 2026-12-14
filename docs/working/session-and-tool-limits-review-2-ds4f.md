# Review 2 (ds4f): session and tool limits — through `144b724`

Branch `session-and-tool-limits` at `144b724`. Compared against `origin/main`, `session-and-tool-limits-review.md` (review 1 + human feedback), `session-and-tool-limits-review-2-kimi.md`, and `session-and-tool-limits-review-2-q38f.md`.

Scope: verify the follow-up fixes in `211f6e5`/`e2aa705` and the q38f status claims against the code and ADK sources, not just the diffs.

## Verification

- `go build ./pkg/agent/...`, `go vet` on limits/config/agents/models, `gofmt -l pkg/agent`: clean.
- `go test ./pkg/agent/tools/limits ./pkg/agent/config ./pkg/agent/tools/exec ./pkg/agent/tools/filesys ./pkg/agent/agents ./pkg/agent/models`: pass.
- Probe 1: `agent.NewCallbackContextWithArtifactTracking(&agent.ContextMock{}, nil).Session()` → nil, logging `Session() is not supported for callback context`. Confirmed against `.extern/adk/agent/callback_context_wrapper.go:125` and `tool_context_wrapper.go:123`; the unwrapped `commonContext.Session()` (`common_context.go:474`) does delegate to the invocation context.
- Probe 2: `Compile(config.Limits{}, config.Guidance{}, nil).GuardToolResult(...)` → **nil pointer dereference at `limits.go:286`** (`p.tokens.Truncate(ctx, string(encoded), -1)`).
- Read the full current `limits.go`, `limits_test.go`, `config/limits.go`, `config/limits_json.go`, `config/guidance.go`, `models/tokenizer.go`, `agents/cue.go`, `agents/context.go`, `.veg/limits.cue`, `schemas/agentic/agent.cue`, `schemas/agentic/tokenizer.cue`, and the `211f6e5`/`e2aa705` diffs.
- Read ADK callback/runner sources: `runBeforeAgentCallbacks` (`agent.go:287-340`), `runBeforeAgent` + `Run` ordering (`agent.go:187-230`), `appendMessageToSession` (`runner.go:1336`) before `agentToRun.Run` (`runner.go:888`), `inheritModelFields` (`llmagent.go:453`), and `TurnComplete` consumers.

## Status of prior findings

| ID | Source | Status now |
| --- | --- | --- |
| F1 session usage nil on every callback/tool context | q38f | **Still open.** `limits.go:305` unchanged. Every session/turn-scope check (`CheckSession`, `GuardModelResponse` checks, `GuardToolResult` turn budget) reads zero in production. No session fetcher injected. |
| F2 test fakes mask nil session | q38f | **Still open.** No real-ADK-context test. `TestSessionLimitsWithoutOutputTokenLimit`, `TestSessionUsageUsesModelTokenMetadata`, `TestTurnToolCallsIncludeCurrentEvent`, `TestStepCountsIgnoreUserPartsAndPairToolEvents` all use `testAgentContext.Session()` returning a `*testSession` production never provides. |
| F3 aggregate `GuardToolResult` removed but wired | q38f | **Fixed** — restored with per-invocation `toolOutputTokens`, turn-remaining min event ceiling, `TestAggregateTurnOutputLimit`. New caveats N1/N3/E5 below. |
| F4 dropped calls become the final answer | q38f | **Open, now explicit.** `limitResponse` sets `TurnComplete: true`; confirmation in `inheritModelFields` means the flag survives. |
| F5 stale `AGENTS.md` | q38f | Fixed (`tools/AGENTS.md:72`). |
| F6 `0` vs `-1` | q38f | **Fixed, but incomplete** — see E1 below: the nil-tokenizer guard added in `truncate` is bypassed by the direct call in `GuardToolResult`. |
| F7 tool guidance leaks into scope notices | q38f | **Still open.** `customGuidance` seeds `out` from tool guidance whenever `tool != ""` and only overrides it if a scope-specific string is configured. `GuardToolCall` passes the tool name on a `turn` notice; `GuardModelResponse` passes `"model"` and function-call names on `event` notices. See E2. |
| F8 `turns+1` double-counts a just-appended user event | q38f | **Still open** (latent). `CheckSession` runs in `BeforeAgent` after `appendMessageToSession` (`runner.go:870` before `888`); `sessionUsage` counts the current user event as a turn. |
| F9 closed selector list | q38f | Open, now consistent between CUE and Go — but it excludes MCP tools; see M3. |
| N1 truncated response breaks declared response shape | q38f | **Open.** `GuardToolResult` still returns `{content, truncated, note}` for every tool. |
| N2 nil-tokenizer bypass in `GuardToolResult` | q38f | **Open and reproducible** (Probe 2). `e2aa705` guarded `truncate`, not the direct count call. `TestNilTokenizerBypassesOutputLimits` covers only `LimitItemOutput`. |
| N3 `sessionUsage` inside `GuardToolResult` is dead under F1 | q38f | **Open.** Line 271 still calls it under `p.mu`. |
| N4 scope strings misreport per-item guidance/notice scope | q38f | **Partly fixed.** `e2aa705` gives the aggregate call `turn`/`event`; `LimitItemOutput` still hardcodes `"tool"` (`limits.go:202`). |
| N5 double encode/count per tool result | q38f | **Open, but the prior rationale was wrong** — see C1. |
| Review 2 kimi #1–#5 | kimi | Fixed as previously assessed. Residuals live in E1/E2/E3/E4. |

## New findings

| # | Severity | Location | Issue |
| --- | --- | --- | --- |
| E1 | Medium | `limits.go:286` | `GuardToolResult`'s no-truncation count calls `p.tokens.Truncate(..., -1)` directly, so a nil-tokenizer policy panics after `truncate` silently no-ops. Verified by probe. |
| E2 | Medium | `limits.go:84-106` | `customGuidance` lets tool-level guidance leak into turn/session/event notices whenever no scope-specific guidance is configured. `TestEventToolResultGuidance` passes only because the event guidance it sets overwrites the tool string; it doesn't test the unset case. |
| E3 | Medium | `tokenizer.go` (`limits` + `models`) | `provider: "http"` has no runtime effect: every limit path calls `Truncate`, and `HTTPTokenizer.Truncate` delegates to the local codec. `CountTokens` (the only remote method) has no production caller — only `tokenizer_test.go`. Selecting `http` merely requires a resolvable model and can fail `BackfillAgentic`. |
| E4 | Low | `limits.go:282-295` | After a truncation, `toolOutputTokens += limited.Original` charges the full oversized result, so the next tool result in the same invocation gets `max = 0` and returns empty content plus a notice. Whether the budget should charge kept or original tokens is not stated; the current behavior makes one large result disable all later tool output in the turn. |
| E5 | Low | `models/tokenizer.go:75-83`, `pkg/agent/tools/limits/tokenizer.go:15-18` | Ignored errors: `init()` does `local, _ := NewLocalTokenizer(...)`; `NewHTTPTokenizer` falls back to `local, _ = NewLocalTokenizer(...)`. A failure leaves a nil `*LocalTokenizer` whose `Truncate`/`CountTokens` panic on `t.Codec`/`t.local`. |
| M1 | Low | `limits.go:269-274` | `sessionUsage` is called while holding `p.mu`, iterating the whole session event history under the lock. With F1 fixed this serializes all callbacks on history traversal. |
| M2 | Low | `config/limits.go:120-122` vs `config/guidance.go:30-36` | `ResolveGuidance` replaces project guidance wholesale when an agent sets any guidance (same rule as limits, and documented on `Agent`), but the `Guidance` doc comment says the policy "supplements the default", and `MergeGuidance` in `runtime.go` only merges multiple project/agentic nodes. The agent-vs-project replacement rule is not stated where a reader of `guidance.go` would look for it. |
| M3 | Low | `config/limits_json.go:156-164` | `ValidToolSelector` accepts only built-in names and `fs_*` groups. MCP toolsets (`github`, `tavily`, `quickbooks`) and any future external tool cannot be named in `tools.*` rules or guidance, while `GuardBatchArgs`/`GuardToolResult` comment that they cover "external tools". Either allow exact unknown names or document the restriction. |

### E1 detail

```go
limited := p.truncate(ctx, scope, tool, string(encoded), max, "tool result")
if limited.Notice == "" {
    _, counted, _, err := p.tokens.Truncate(ctx, string(encoded), -1) // panics when p.tokens == nil
```

`truncate` returns early on `p.tokens == nil` (added in `e2aa705`), so the fallthrough always runs with a nil tokenizer. Confirmed with `Compile(config.Limits{}, config.Guidance{}, nil)` → panic at `limits.go:286`. The test added in `e2aa705` only exercises `LimitItemOutput`. Guard once at the top of `GuardToolResult` (or route the count through `p.truncate` with an unlimited max) and add the `GuardToolResult` case to the nil-tokenizer test.

### E2 detail

`customGuidance(scope, limit, tool)`:

- sets `out` from tool guidance if `tool != ""`;
- then, for `case "turn"` / `case "event"` / `case "session"`, overrides `out` only when a scope string exists.

Callers that pass a tool name with a non-tool scope:

- `GuardToolCall` → `notice("turn", "maxToolCalls", tool, ...)`;
- `GuardModelResponse` → `truncate(ctx, "event", part.FunctionCall.Name, ...)` and `truncate(ctx, "event", "model", ...)`;
- `truncate` → `notice(scope, "maxOutputTokens", tool, ...)` for those event truncations.

So a `tools.guidance.maxOutputTokens` string appears in model-output and turn-level notices. `TestEventToolResultGuidance` sets both an event and a tool string and asserts the event one wins, which passes because of the override, not because tool guidance is excluded.

### E3 detail

`HTTPTokenizer.Truncate` → `t.local.Truncate(ctx, text, max)`. `limits.go` never calls `CountTokens` (only `models/tokenizer_test.go` does). Consequences:

- `provider: "http"` changes no limit behavior; it only makes `ConfigureTokenizer` validate `resolved[cfg.HTTP.Model]` and can fail runtime backfill with `http tokenizer model %q not found`.
- Truncation counts are for the local codec, while `GuardModelResponse` compares them against provider `UsageMetadata`. Mixed bases (acceptable if intended; not documented).

Either wire `CountTokens` into the count path or drop the HTTP provider from the schema/config until it is used.

## Corrections to the prior review (q38f)

- **C1 — N5's cost claim is wrong.** q38f says the double count means "a 30s-timeout HTTP POST per function response" and "the provider endpoint... still one call, currently two per tool result". `HTTPTokenizer.Truncate` is local (`models/tokenizer.go:89-91`), and `CountTokens` is never called by `limits`. The double encode is CPU-only today. The real issue is E3: the HTTP path is dead.
- **C2 — N4 is partly fixed, not open.** `e2aa705` added the `scope := "turn"` / `scope = "event"` selection before the aggregate `truncate`. Only the per-item `"tool"` scope remains.
- **C3 — F6 is not fully fixed.** `e2aa705` added the nil-tokenizer bypass to `truncate` but left the unguarded direct call in `GuardToolResult` (E1).

## Semantic checks (verified correct)

- `turns+1` only double-counts because the runner appends the user event before `BeforeAgent`; once F1 is fixed, count `u.turns` (or check whether the current user event is already in history) rather than adding 1 unconditionally.
- Step pairing: a call part in one event and its response part in a later event collapse to one step because `eventUsage` carries `requests` across events and subtracts responses. Unpaired calls count as a step after `+= requests`. Consistent with the documented definition.
- `GuardToolResult` only accumulates `toolOutputTokens` when the result is not truncated (count path) or when truncated (charges `Original`), so a failed `Truncate` (error) returns the size error map without charging. Acceptable.
- `eventUsage` `outputTokens` adds `CandidatesTokenCount + ThoughtsTokenCount`; `Tests` assert 8 + 3 = 11. Matches q38f.
- `beginInvocation` resets per-ID counters on change; `GuardToolCall`, `GuardToolResult`, `CheckSession` all call it (or reset inline). Consistent.

## Test gaps

- Nil-tokenizer `GuardToolResult` panic (E1) — one-line addition to `TestNilTokenizerBypassesOutputLimits`.
- Tool guidance not present in a `turn`/`event` notice when no scope guidance is set (E2).
- A real ADK callback/tool context (F1/F2): the session must be fetched via `sess.Service.Get` inside `limits`. `context.go:103` already does this for project context injection, and `agents/context.go` has a `*Session` to pass.
- Truncated result charging `Original` vs `Kept` (E4) — assert the turn budget behavior after one oversized result.
- `provider: "http"` runtime behavior (E3) — either assert truncation counts hit the endpoint or remove it.
- `TestEventToolResultGuidance` should also assert absence of tool guidance when event guidance is unset.

## Priority

1. **F1/F2** — inject the session fetcher (mirroring `agents/context.go`'s `sess.Service.Get`), add the real-ADK-context regression test. Everything session/turn is inert until this is done.
2. **E1** — guard the count call; add the `GuardToolResult` nil-tokenizer test.
3. **E2** — scope-guidance lookup should not default to tool guidance for turn/session/event scopes; fix the test that hides it.
4. **N1** — truncate per-item within typed results so decoded shapes survive.
5. **E3/E4/E5** — wire or drop the HTTP tokenizer, state the charge-original rule, handle the ignored `NewLocalTokenizer` errors.
6. F4, F7, F8, F9, M1–M3 as scheduled.
