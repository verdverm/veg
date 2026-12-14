# Review 2: session and tool limits after `ba00708`

Commits reviewed: `ba00708` (`Implemented the review changes`) against `67e6097`/`980a2e0` (the human review of `fbe51cb`). Branch: `session-and-tool-limits`.

## Verification performed

- `go build ./pkg/agent/...` — clean.
- `go vet` on limits, config, agents — clean. `gofmt -l pkg/agent/` — clean.
- `go test ./pkg/agent/tools/limits ./pkg/agent/config ./pkg/agent/tools/exec ./pkg/agent/agents` — all pass, including the new regression tests.
- Probe test: real ADK `agent.NewCallbackContextWithArtifactTracking(&agent.ContextMock{}, nil)` → `cb.Session()` returns **nil** (prints `Session() is not supported for callback context`). Public API, no internal-package access needed — this belongs in the test suite.
- `.extern/adk` source trace: `agent/agent.go:294` (before/after-agent callbacks), `internal/llminternal/base_flow.go:1321` (after-model callbacks), and `agent.NewToolContext` (tool executions) all hand callbacks `callbackContextWrapper`/`toolContextWrapper`, whose `Session()` returns nil (`agent/callback_context_wrapper.go:125`, `agent/tool_context_wrapper.go:123`). Both wrappers' `EndInvocation()` and `Ended()` are also no-ops that only log.
- `grep CountTokens pkg/agent --include=*.go` — no runtime call sites remain; only truncation uses the tokenizer.

## Corrections from the first review and human feedback — status

| # | Original finding / directive | Status |
| --- | --- | --- |
| 1 | Session enforcement gated on `maxOutputTokens` | Code-level fix (usage per-quantity, no gate) — but see **F1: the whole session/turn path is inert at runtime** |
| 2 | "truncated from N to N of M" notice | **Fixed.** "kept %d of %d tokens" + `Kept`/`Original` fields, `TestOutputPrefixAndMetadata` pins it |
| 3 | Truncated call args executed with mangled map | **Fixed.** Over-limit calls are dropped and replaced with a notice part; `TestOversizedFunctionCallIsDropped` — but see **F4** for the consequence of dropping at after-model |
| 4 | Registry pruning / `defaultPolicy` fallback | **Fixed.** Registry deleted entirely; `limits.Policy` compiled per agent and injected into tool constructors and callbacks, mirroring `permissions.Policy` |
| 5 | O(history²) tokenization, HTTP calls per callback | **Tokenization fixed.** Session/turn token usage now comes exclusively from `event.UsageMetadata` (`CandidatesTokenCount + ThoughtsTokenCount`); the openai adapter maps provider usage incl. reasoning tokens. Moot until F1 is fixed |
| 6 | Dead config fields | **Fixed in code.** `maxBatchSize` wired at all four scopes via `BatchSize` hierarchy; turn/session `maxToolCalls` in `GuardToolCall` + `GuardModelResponse`; session/turn `maxSteps` wired. Session-scope reads are inert per F1; turn-call guard works only via event arithmetic |
| 7 | Subagent closure vs registry divergence | **Fixed.** No registry; each agent's tools close over its own policy |
| 8 | Step counting counted user parts, pairs as two | **Fixed in code.** User-content events excluded from steps; call/response pair = 1 (`TestStepCountsIgnoreUserPartsAndPairToolEvents`). Inert at runtime per F1 |
| 10 | Dead `// limits.Configure` comment | **Removed** |
| 11 | `Error`-vs-`Note` metadata drift | **Mostly fixed.** Truncation now lands in `Note` + `Truncated bool` consistently (filesys + exec). Permission-filter notes still ride in `Error` with `status: "ok"` — pre-existing convention, out of scope |
| 12 | Truncated context injection discarded | **Fixed.** `ChargeResult` gone; injection proceeds with per-item bounded reads |
| 13 | No CUE validation, typo selectors inert | **Fixed.** `.veg/limits.cue` imports `agentic.#Limits`/`#Guidance`/`#Tokenizer`; `ValidateLimits` rejects selectors outside `ValidToolSelector`; `TestLimitsRejectUnknownSelector` covers it |
| H | Registry is over-engineering; local to call sites | Done — see #4 |
| H | Never tokenize processed events; use model payload usage | Done — see #5 |
| H | `-1` = unlimited, bypass like permissions | Done — `allowed(n, max)` treats nil and `<0` as unlimited; validation rejects `< -1` |
| H | Follow permissions patterns/flow | Done — inject-into-tool-constructors, `Compile`/`Resolve*`, `OrderedToolSelectors` shared with the same precedence shape |
| H | Subagents are a distraction | Treated as such; no registry, each agent simply compiles its own policy |
| H | Batch hierarchy of defaults | Done — but semantics are min-of-defined, see **F5** |
| H | Guidance per tool / per limit, nested and parallel to limits | Done — `config/guidance.go`, `#Guidance` schema, `unitGuidance` per-limit, most-specific selector wins, `TestPerToolGuidance` |
| H | Tests for the defects | Added — but all session-path tests use a fake context that *does* expose a session, which is exactly what masks **F1** |

## New findings

| # | Severity | Location | Issue |
| --- | --- | --- | --- |
| F1 | **High** | `limits.go` `sessionUsage` / `CheckSession` / `GuardModelResponse` | Every session- and turn-scoped check is inert at runtime: callback contexts return nil from `Session()`, so `sessionUsage` always returns zero. |
| F2 | High | `limits_test.go` test fakes | `testAgentContext.Session()` returns the fixture — the entire suite passes while production cannot exercise a single session/turn limit. Needs a real-ADK-context regression test. |
| F3 | Medium | `limits.go` `GuardToolResult` | Now a no-op, yet still wired in `AfterTool` callbacks and `context.go` injection; aggregate result bounding is gone and MCP / agent-as-tool output is bounded by nothing. |
| F4 | Medium | `GuardModelResponse` dropped calls | Dropping FunctionCalls at after-model turns the notice text into the invocation's *final answer* (a response without calls ends the flow loop); the model never sees a tool error and cannot retry smaller. |
| F5 | Low | `BatchSize` vs `toolLimits` | Two different composition semantics: scopes combine as min-of-defined, tool selectors as override-wins. Confirm this is the intended "hierarchy of defaults". |
| F6 | Low | `truncate`, `#UnitLimits` | `maxOutputTokens: 0` behaves as unlimited (`*max <= 0` bypass), same as `-1`. Schema allows both; document or normalize. |
| F7 | Low | `customGuidance` | When a session/turn/event-scope guidance is unset, the per-tool `maxOutputTokens` guidance leaks into the session-scoped notice. |
| F8 | Low | `CheckSession` | `u.turns+1` double-counts: the runner already appended the current invocation's user event before `BeforeAgent`, so `maxTurns: N` trips at N−1 completed turns. |
| F9 | Low | `ValidToolSelector` | Closed hardcoded set; new tools (browser, search, veg/flow — all planned per `buildTools` comments) need manual edits to limits *and* guidance validation. |

## Detailed findings

### F1. Session and turn enforcement cannot fire in production (High)

`sessionUsage` starts with:

```go
if ctx.Session() == nil {
    return out
}
```

Every consumer passes an ADK callback or tool context, and **both context wrappers hard-return nil for `Session()`** — by design, with a log line (`Session() is not supported for callback context`). Verified against `.extern/adk` (`callback_context_wrapper.go:125`, `tool_context_wrapper.go:123`) and with a runtime probe using the public `agent.NewCallbackContextWithArtifactTracking` constructor.

Consequences — all silently dead in the built binary:

- `CheckSession`: `maxTurns` and session `maxOutputTokens` never trip → the `BeforeAgent` block never engages (the block *mechanism* — returning content — works fine; it's the counting that's dead).
- `GuardModelResponse`: session/turn `maxSteps`, turn `maxOutputTokens` (`UsageMetadata` budget), session `maxToolCalls` — compared against zero, never fire.
- `callWithinTurn(u.turn.calls+seen)` reduces to the event-only count; `TestTurnToolCallsIncludeCurrentEvent` passes only because its fake exposes the session.
- Side effect: the "not supported" log line prints once per model response.

What still works at runtime (no session needed): event-scope `maxToolCalls` per response, event/args/output token truncation, per-invocation call budget via `p.counters` (`GuardToolCall`), batch checks, per-item tool output limits. That's most of the user-facing truncation story — the *session/turn budget* story is the part that's dead.

The fix pattern already exists one file over: `agents/context.go` notes "A callback context carries no session, so fetch a fresh one" and calls `sess.Service.Get(ctx, ...)`. Give the `Policy` the same escape hatch — a session-fetcher closure (service + app/user/session IDs) supplied at `Compile` from the runtime `Session`, or a `SetSessionFunc` — instead of relying on `ctx.Session()`. One service `Get` per callback is acceptable; the old O(n) tokenization worry that motivated avoiding this is gone now that usage comes from metadata. Cache by event count if the DB read shows up in profiles.

Related: `ctx.EndInvocation()` inside `GuardModelResponse` is also a wrapper no-op. It happens to not matter — a replacement response without FunctionCalls ends the flow loop naturally — but the call gives a false impression of control. Either drop it or leave a comment pointing at the real termination mechanism.

### F2. Test suite cannot catch F1 (High)

`testAgentContext` implements `Session()` to return the fixture, so all session-limit tests run against a context shape production never provides. Add a regression test built from the *real* wrapper — `agent.NewCallbackContextWithArtifactTracking(&agent.ContextMock{}, nil)` — asserting either (a) current graceful no-op behavior, or after the F1 fix, (b) enforcement through the injected session fetcher. This is the "tests for defects" directive applied to the fix itself.

### F3. Aggregate result bounding removed, wiring left behind (Medium)

`GuardToolResult` is now `return nil`, but it's still the return value of the `AfterTool` callback and still called in `injectProjectContext`. The stated model is "tools report their own items" — true for filesys/exec, false for MCP toolsets and `@agent` tools, whose results now enter history with zero bounds. Either restore an aggregate guard (marshal + `LimitItemOutput` on the whole response) or delete the dead wiring and note the gap.

### F4. Dropped tool calls end the turn as a user-facing message (Medium)

A replacement model response with text-only parts is, to the flow, a final answer. So one oversized `fs_write` args blob terminates the invocation and the `"...did not run"` notice is delivered to the *user* as the assistant message — the model never receives it as a function response and cannot retry with a smaller payload. The `GuardToolCall` path handles this better: returning an error result from `BeforeTool` produces a proper FunctionResponse the model sees. Consider the same shape for event-limit drops (keep the calls, synthesize error responses via the before-tool path keyed by args size) — or accept turn-termination deliberately and say so in the guidance text ("end of run, resend narrower").

### F5–F9. Minor

- **F5**: `BatchSize` takes min across `session.limits`/`turn`/`event`/`tools` while `toolLimits` is override-wins across selectors. So `tools.fs_read.maxBatchSize: 20` can never raise a session-level `3`. Plausible reading of "hierarchy of defaults", but it's two semantics in one function — worth a comment in `#Limits` docs.
- **F6**: validation admits `0`; `truncate` bypasses on `*max <= 0`. A user writing `maxOutputTokens: 0` intending "block everything" gets "unlimited".
- **F7**: `customGuidance` seeds `out` from the tool rule before the scope switch, so e.g. `tools.exec.guidance.maxOutputTokens` also appears on session-scope output notices when `session.limits.maxOutputTokens` guidance is unset. "Each field customizes only its own notice" is otherwise correctly implemented.
- **F8**: runner appends the user event (`Author: "user"`, role user — confirmed `runner.go` `appendMessageToSession`) before `BeforeAgent` runs, so `u.turns` already includes the current turn; the `+1` in `allowed(u.turns+1, ...)` off-by-ones it. Only observable at the exact boundary, and only after F1 is fixed.
- **F9**: `ValidToolSelector`'s closed list is the right call for typo-catching (it fixes #13), but it is a third hardcoded tool list (with `selector.matches` and the CUE `#Limits` key set). One shared list would keep them from drifting.

## Semantic notes (verified correct)

- **Selector precedence** — `OrderedToolSelectors` (`*` → `fs_*` → `fs_ro`/`fs_rw` → exact) applied in `toolLimits` matches permissions ordering; `TestToolSelectorPrecedence` covers exact-beats-group.
- **Pair counting** — call event: `requests++`; response event: `steps++`; final `steps += requests` yields 1 per pair regardless of event split. Matches the schema comment.
- **`resolve` semantics** — agent `limits`/`guidance` presence replaces project wholesale (`ResolveLimits`/`ResolveGuidance`), same as permissions; defaults always merge underneath. Consistent with the schema docs.
- **`counters` lifetime** — the per-invocation map lives on a `Policy` built fresh per `executeAgent`, so it dies with the run; no leak without the old registry's pruning.
- **`inheritModelFields`** (base_flow) — the after-model replacement loses nothing: Partial/TurnComplete/UsageMetadata are inherited by the flow when the replacement leaves them unset.
- **Exec truncation** — applies to the `stdout+stderr` concatenation; on truncation the prefix goes to `Stdout` and `Stderr` is cleared. Boundary-blurring but deliberate and consistent between `exec.go` and `filtered.go`.

## Suggested priority

1. **F1** — inject a session fetcher into `Policy` (the `context.go` pattern); until then no session/turn limit is real.
2. **F2** — real-callback-context regression test alongside the fix.
3. **F4** — decide drop-vs-synthesize for oversized calls; it changes agent behavior on the most common limit trip.
4. **F3** — restore or remove the aggregate guard.
5. F5–F9 at leisure.
