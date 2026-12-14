# Review 2: session and tool limits

Branch: `session-and-tool-limits` at `ba00708`, compared with `origin/main`.
Prior review: `docs/working/session-and-tool-limits-review.md`; corrections reviewed in `ba00708`.

## Verification

- Reviewed the complete branch diff and the prior review's human feedback.
- Reviewed correction commit `ba00708` against each original finding.
- `go test ./pkg/agent/tools/limits ./pkg/agent/config ./pkg/agent/tools/exec ./pkg/agent/agents` — all pass.
- Inspected the local ADK callback implementation to verify runtime stopping behavior.

## Findings

| # | Severity | Location | Issue |
| --- | --- | --- | --- |
| 1 | High | `pkg/agent/tools/limits/limits.go:265-270` | Turn output budgets are no longer enforced. `GuardToolResult` is a no-op, so configured `session.turn.maxOutputTokens` bounds model output only and never bounds tool output. |
| 2 | High | `limits.go:349-367`; `.extern/adk/agent/callback_context_wrapper.go:77-80` | `ctx.EndInvocation()` is a no-op in ADK after-model callbacks. Session/turn step and token limits therefore return a replacement notice but do not actually stop the invocation as claimed. |
| 3 | Medium | `pkg/agent/models/tokenizer.go:56-65`, `limits.go:207-210` | Configured `maxOutputTokens: 0` disables truncation even though only `-1` is documented as unlimited. `LocalTokenizer.Truncate` has the same special case. |
| 4 | Medium | `pkg/agent/tools/AGENTS.md:72-75` | Documentation is stale: policies are captured by agents/tools rather than stored in an invocation registry, and `GuardToolResult` no longer guards results. |
| 5 | Low | `limits.go:222-230` | `Policy.counters` retains one entry per invocation for the policy's lifetime, with no cleanup. This is smaller than the removed global-registry problem but remains unbounded per-agent state. |

## Detailed findings

### 1. Turn output limits no longer include tool output (High)

The prior implementation charged serialized tool results against the turn output budget. The correction replaced that method with:

```go
func (p *Policy) GuardToolResult(ctx agent.Context, tool string, result map[string]any) map[string]any {
	if p == nil || result == nil {
		return nil
	}
	return nil
}
```

Using `UsageMetadata` is correct for model-generated tokens, but tool results do not have provider output usage metadata. With the current code, `session.turn.maxOutputTokens` is checked only in `GuardModelResponse` against model response metadata. Arbitrarily large tool results pass through the after-tool callback unchanged whenever per-item limits are unset or disabled.

This also leaves `session.event.maxOutputTokens` without tool-result/event coverage and makes the callback name/documentation misleading. The design needs an explicit accounting rule for tool-result tokens; removing full-history tokenization did not require removing aggregate enforcement entirely. Add a callback-level regression test with multiple individually small results that exceed the aggregate turn budget.

### 2. `EndInvocation` does not stop execution from after-model callbacks (High)

The original review explicitly requested verification of ADK stopping semantics. The new tests use a mock whose `EndInvocation` sets `ended = true`, but production ADK wraps after-model callbacks in `callbackContextWrapper`, whose implementation only logs:

```go
func (c *callbackContextWrapper) EndInvocation() {
	log.Print("EndInvocation() is not supported for callback context")
}
```

Consequently, the new calls in `GuardModelResponse` do not set the real invocation's end flag. Returning a text-only replacement may often end the current LLM flow because it looks final, but that is different from the claimed session/invocation termination mechanism and is not guaranteed across the surrounding runner/agent flow. The correction has not resolved the original semantic concern.

Use a supported stopping boundary or ADK mechanism, and add an integration/callback test using the real ADK invocation context rather than only a mock boolean.

### 3. Zero silently disables output truncation (Medium)

Both the schema and configuration comments state that `-1` disables a limit. Other checks use `allowed`, where zero means no quantity is allowed. Output truncation instead bypasses whenever `*max <= 0`, and `LocalTokenizer.Truncate` likewise returns the original text for `max <= 0`.

Thus `maxOutputTokens: 0` behaves like `-1` only for output fields, producing inconsistent semantics within the same `#UnitLimits` type. Either reject zero consistently or make zero retain zero tokens plus a notice; do not silently disable enforcement.

### 4. Stale limits documentation (Medium)

`pkg/agent/tools/AGENTS.md` still says immutable policies are stored per invocation and that `GuardToolResult` guards external results. Both statements contradict the corrected implementation. This can mislead future changes back toward the rejected registry design or hide finding 1.

### 5. Counter lifecycle remains unbounded (Low)

The global registry was correctly removed, but every `Policy` still owns `counters map[string]*invocationState`. `GuardToolCall` creates entries keyed by invocation ID and nothing removes them. Agents rebuilt per prompt limit the practical lifetime, but stable/reused agents will accumulate entries indefinitely. Prefer call-site-local turn accounting or lifecycle cleanup rather than introducing another growing registry.

## Prior-review correction check

| Prior finding | Status |
| --- | --- |
| Session checks gated on token configuration | Corrected; `sessionUsage` is no longer gated and a regression test exists. |
| Incorrect truncation notice numbers | Corrected; notices now report kept/original tokens. |
| Oversized function calls executed with mangled args | Corrected; oversized calls are dropped. |
| Global registry/pruning and policy fallback | Corrected architecturally; policies are passed directly to tools. Residual per-policy counter growth is finding 5. |
| Full-history tokenization / HTTP calls | Corrected for processed events; model usage now uses `UsageMetadata`. Aggregate tool-output enforcement was removed rather than replaced (finding 1). |
| Dead configuration fields | Mostly corrected: batch hierarchy and turn/tool call fields are consumed. Event output coverage remains incomplete (finding 1). |
| Subagent policy divergence | No longer relevant per human direction; explicit policy injection removes the underlying mismatch. |
| Step counting | Improved: user parts are ignored and call/response pairs are collapsed. |
| Metadata consistency | Corrected: filesystem and exec results use truncation notes/metadata rather than successful `Error` notices. |
| Context injection loses truncated result | Corrected: bounded results are injected. |
| CUE validation / unknown selectors | Corrected with canonical schemas and Go selector validation. |
| Per-tool/per-limit guidance | Corrected with parallel nested guidance configuration. |
| Regression tests | Added for most original defects, but production stopping semantics and aggregate output enforcement remain untested. |

## Priority

1. Restore explicit aggregate tool-output enforcement semantics (#1).
2. Replace the unsupported `EndInvocation` calls and test against real ADK behavior (#2).
3. Make zero semantics consistent and update stale documentation (#3, #4).
4. Bound invocation-counter lifetime (#5).
