# Review: session and tool limits

Commit reviewed: `bbc4a20` (`feat(agent): add session and token limits`).
Reference: `docs/working/session-and-tool-limits-research-fusion.md` (snapshot `9432db4`).

## Human Feedback

- The registry is unacceptable, pure over engineering. It broke from the permission patterns and how this information is obtained and used. All necessary information should be local to the call sites, no need for this.
- We should never tokenize fully processed events or output, that information is already being provided by the LLM model response payloads. Exact data without calculation. We primarily use the limits for truncation, I suspect most of this is on the payload, and the tokenizer may have been a distraction, but I want to keep the tokenizer implementation as is.
- We need to change unlimited to -1 - if no limits are set, do not enforce anything, bypass like permissions do
- Double check that this work does not break from patterns in permissions, I expect similar flow and often neighboring code
- We are not using any subagents yet, that is a distraction and should be ignored as such
- for 6. dead config fields - batches should work by a hierarchy of defaults; the others should be used as I intended
- guidance is supposed to be per tool / limit
- perhaps we make it a similarly nested config/types/data, but separate / parallel to limits
- Add tests for defects so they do not come back later


## Verification performed

- `go build ./pkg/agent/...` — clean.
- `go vet` on limits, config, models, filesys, exec, agents — clean.
- `gofmt -l pkg/agent/` — clean.
- `go test ./pkg/agent/tools/limits ./pkg/agent/config ./pkg/agent/tools/exec ./pkg/agent/agents` — all pass.
- Ad-hoc CUE decode probe (`Value.Decode` of a nested limits value into `config.Limits`) — `Tools.Rules` does populate through the custom `UnmarshalJSON`; the `json:"-"` field is not a CUE-decode hazard.

## What this commit does

Replaces the flat `config.ToolLimits` byte-based system with nested `config.Limits` (session/turn/event scopes plus per-tool rules), a compiled immutable per-agent `limits.Policy` stored per ADK invocation (fixing the `Configure` global-clobber problem the research flagged), token-based truncation via a veg-global tokenizer (local `tiktoken-go/tokenizer` default, HTTP selectable), token-bounded output prefixes with truncation metadata instead of withholding whole results, removal of `MaxReadsPerTurn`/`NoteFullRead`, per-invocation per-tool call budgets enforced before side effects, and `BeforeAgent`-anchored session turn/call checks derived from durable events.

This aligns with the majority of the research doc's refinement list: zero-means-unlimited with pointer presence semantics, guidance appended rather than replacing generated detail, prefix output instead of withholding, selectors compiled once, tokenizer global to veg, `maxReadsPerTurn` dropped.

## Findings

| # | Severity | Location | Issue |
| --- | --- | --- | --- |
| 1 | High | `limits.go` `sessionUsage` | Session-scope enforcement silently inert when `session.limits.maxOutputTokens` is unset. |
| 2 | High | `limits.go` `truncate` | Notice numbers are wrong: "truncated from N to N of M" (confirmed live in this session's own tool output). |
| 3 | High | `limits.go` `limitEventOutput`/`limitJSON` | Truncated function-call args are replaced with a `{content: <truncated JSON string>}` map and the call still executes. |
| 4 | Medium | `limits.go` registry | Pruning can drop an active invocation mid-run; fallback is `defaultPolicy` with a nil tokenizer, so limits silently stop enforcing. |
| 5 | Medium | `limits.go` `sessionUsage` | Session `maxSteps`/`maxTurns`/token checks tokenize and iterate the entire event history on every model response and every tool result; with the HTTP tokenizer this is a network call per function response. |
| 6 | Medium | `config/limits.go` | `session.event.maxBatchSize`, `session.turn.{maxBatchSize,maxToolCalls}`, and `session.limits.maxBatchSize` are accepted by validation and merge but never read by any enforcement path. |
| 7 | Medium | `cue.go` vs tools | Subagent callback limits and tool-handler limits can diverge (closure policy vs registry policy). |
| 8 | Low | `limits.go` `sessionUsage` | Step counting is every content part of every event, including user prompt parts — deviates from the "message part, thinking part, or call/response pair" definition and penalizes multi-part user prompts. |
| 9 | Low | `go.mod` | Resolved post-review: `go mod tidy` promoted `github.com/tiktoken-go/tokenizer` to the direct require block (also promoted `openai-go/v3`). |
| 10 | Low | `runtime.go:463` | Dead commented `// limits.Configure(cfg.Limits)` left behind. |
| 11 | Low | filesys vs exec | Truncation metadata conventions drift: filesys puts the notice in `Error`, exec uses `Note` + `Truncated`. |
| 12 | Low | `context.go` | Truncated context injection is dropped entirely (`ChargeResult` false) — tokens charged, nothing injected, notice lost. |
| 13 | Low | `.veg/limits.cue` | No CUE-level `#Limits` validation (no schema import in that file); typo'd keys decode silently as tool-selector rules via `UnmarshalJSON`. |

## Detailed findings

### 1. Session limits gated on a token limit being configured (High)

`sessionUsage` returns all zeros unless `p.config.Session.Limits.MaxOutputTokens != nil && *v > 0`:

```go
func (p *Policy) sessionUsage(ctx agent.Context) usage {
	var out usage
	if p.config.Session.Limits.MaxOutputTokens != nil && *p.config.Session.Limits.MaxOutputTokens > 0 {
		...
	}
	return out
}
```

`CheckSession` (maxTurns, session maxToolCalls) and the session `maxSteps` check in `GuardModelResponse` both consume `sessionUsage`. `config.DefaultLimits()` sets no session-scope limit, so a user who configures only `session.limits.maxTurns: 50` (a completely reasonable configuration — the whole point of session turn limits) gets **no enforcement at all**. The usage computation must be gated per-quantity (or not gated), not on whether the token budget happens to be set.

### 2. Wrong numbers in truncation notices (High)

`truncate` builds:

```go
p.notice("maxOutputTokens", fmt.Sprintf("%s %s output was truncated from %d to %d of %d tokens", scope, kind, count, *max, original))
```

`Truncate` returns `(text, count, original)` where `count == *max` whenever truncation happened, so the message renders as "truncated from 5000 to 5000 of 8086 tokens" — the "from" should be `original`. This exact malformed text appeared in this session's own tool output while reviewing, so it is user-visible in practice. Order should be `(original, *max, original)` or the phrasing should be "kept %d of %d tokens".

### 3. Truncated tool calls still execute with mangled args (High)

`limitEventOutput` replaces `part.FunctionCall.Args` with `limitJSON`'s result:

```go
map[string]any{"content": limited.Content, "truncated": true, ...}
```

This is a stringly-typed replacement for a structured args object. The truncated call is **not dropped** — it proceeds to `BeforeTool` and executes with an args map that no longer matches the tool's schema. For `fs_read`/`exec` this mostly fails with a decode error, but it is semantically wrong: the correct behavior per the research doc is to drop the over-limit call and append a notice (as `GuardModelResponse` already does for `maxToolCalls`), or to reject before execution. Truncating a tool's *input* is a different operation from truncating tool *output*, and this path effectively corrupts input.

Related: `GuardToolResult` returns `"content": <truncated JSON prefix as string>` — the model receives raw truncated JSON inside a JSON field. Workable, but a decoded/partial map or an explicit `partialContent` convention would be cleaner and is worth a follow-up decision.

### 4. Registry pruning can disable enforcement mid-invocation (Medium)

`stateFor` prunes the oldest half at 128 tracked invocations, keyed by `lastAt`. There is still no end-of-invocation deletion, and `policyFor` falls back to `defaultPolicy` (compiled with a nil tokenizer) when a state is missing:

- If a live invocation's state is pruned (possible under concurrency with subagents/MCP traffic creating interleaved invocation IDs), subsequent `CheckBatch`/`LimitItemOutput` calls inside tool handlers resolve `defaultPolicy` — **no truncation, defaults for everything** — for the remainder of the run.
- The LRU key is `lastAt`, updated on every touch, so the active invocation is normally the most recent and is safe; the hazard is the recreate-with-`defaultPolicy` path when the entry is evicted anyway (e.g., >64 concurrent invocations updated out of order).

Cheap fix: never fall back to `defaultPolicy` for enforcement — either keep a `sync.Map` of invocationID→policy with unbounded-but-bounded-counter growth, or return an error/refuse when state is missing rather than silently switching to unenforced defaults.

### 5. O(history) work per callback, with network calls under HTTP tokenizer (Medium)

`sessionUsage` iterates all non-partial session events and `CountTokens` every `FunctionResponse.Response` — and it is called:

- in `GuardModelResponse` (every complete model response),
- in `GuardToolResult` (every tool result),
- in `CheckSession` (every agent start).

With the local tokenizer this is CPU-only but O(history²) over a session. With `provider: "http"` it is a 30-second-timeout HTTP POST **per function response in history, per tool result** — a long session would add seconds-to-minutes of latency per step and hammer the provider. The gate from finding 1 currently masks this for default configs, but fixing finding 1 exposes it. Needs incremental per-invocation accounting plus a persisted/derived session counter, or at minimum caching keyed by event count.

Also note `GuardModelResponse` holds `s.mu` across `sessionUsage`, serializing all callbacks of the invocation behind history tokenization.

### 6. Dead configuration fields (Medium)

`ValidateLimits` and `MergeLimits` accept and propagate limits that no code reads:

- `session.event.maxBatchSize` (batch is enforced via `Tools` scopes only),
- `session.turn.maxBatchSize`, `session.turn.maxToolCalls` (only `MaxOutputTokens` and `MaxSteps` are read at turn scope),
- `session.limits.maxBatchSize`.

Either wire them (turn-scope call budget arguably belongs on the invocation-wide `GuardToolCall` counter, not per tool) or reject them in `ValidateLimits` so users don't believe they configured something. Same for the schema: `#TurnLimits & #UnitLimits` advertises fields the engine ignores.

### 7. Subagent policy inconsistency (Medium)

Callbacks capture their agent's `limitPolicy` closure, but built-in tool handlers call package-level `limits.CheckBatch`/`LimitItemOutput`, which resolve `policyFor(ctx)` — the first policy registered for the invocation ID (the root agent's, via `BeginInvocation` in root `BeforeAgent`). A subagent whose limits differ from the root gets its own policy in its model/tool callbacks but the root's policy in handler self-checks. Concretely: `GuardBatchArgs` (closure) and `CheckBatch` inside the handler (registry) can enforce different batch limits for the same call. The per-invocation policy registry should be keyed/written so the currently-executing agent's policy wins (e.g., `BeginInvocation` on subagent start storing an agent-scoped override, or handlers taking the policy explicitly).

### 8. Step/turn counting semantics (Low)

`sessionUsage.steps` counts **every part of every event** — user text parts, model text, thoughts, function calls, function responses. Consequences:

- A user who sends several prompts (parts) burns the session step budget without any model activity.
- The research definition — "message part, thinking part, or tool call/response pair (count as one)" — is not implemented; pairs count as two (call part + response part).
- Queued prompts coalesce into one invocation, so `maxTurns` counts distinct invocation IDs with user events, not user/assistant pairs; N rapid prompts = 1 turn. This is a documented ambiguity in the research doc, but the implementation silently picked the coarsest reading.

### 9–13. Minor

- **go.mod**: resolved post-review — `go mod tidy` moved `tiktoken-go/tokenizer` into the direct require block (and promoted `openai-go/v3`). No action needed.
- **runtime.go**: `// limits.Configure(cfg.Limits)` comment is now misleading — the replacement mechanism is per-agent `ResolveLimits` + registry. Delete it.
- **filesys vs exec**: `boundedOutput` results land in `ReadResult.Error`/`ListResult.Error`/etc. (with `status` still `"ok"`) while `ExecResult`/`EditResult` use `Note` + `Truncated`. Pick one convention; `Error` on a successful item is easy for consumers to misread as failure.
- **context injection**: `ChargeResult(...) == false` (result was truncated) discards the injection entirely — including the truncation notice that would have told the model why. Injecting the truncated `responseMap` (the replacement `GuardToolResult` already built) would preserve signal.
- **`.veg/limits.cue`**: the file has no `import "github.com/verdverm/veg/schemas/agentic"`, so `#Limits`/`#Tokenizer` never validate the project values; only Go-side decode+`ValidateLimits` applies. Also `UnmarshalJSON` on `ToolLimitConfig` treats every non-`limits` key as a selector rule with no name validation — `fs-read: limits: ...` (typo) silently becomes an inert rule. Validating selectors against the known set (`*`, `fs_*`, `fs_ro`, `fs_rw`, exact built-in names) at `Compile` would catch this.

## Semantic notes (correct but worth confirming intent)

- **`BeginInvocation` placement**: only root-agent `BeforeAgent` registers the invocation policy. If ADK ever invokes tools outside a `BeforeAgent`-preceded flow (or a policy is pruned, see #4), handlers fall back to defaults. Test coverage for the fallback path is absent.
- **`EndInvocation` inside `GuardModelResponse`**: `ctx.EndInvocation()` is called from an after-model callback and the method returns a replacement response. ADK's `EndInvocation` semantics are documented for before/after *agent* boundaries (`agent_test.go` `EndsBeforeMainCall`/`EndsAfterMainCall`); whether the flag short-circuits the *flow loop* after after-model replacement is not covered by any test here. If it doesn't, the tool calls following the truncated response may still execute. Add a callback-level test pinning this.
- **`GuardToolCall` counts only surviving calls** (dropped calls never reach `BeforeTool`) — correct interaction with `GuardModelResponse`, and `TestEventToolCalls` covers the response side but not the combined drop-then-count sequence.
- **`HTTPTokenizer.local` error ignored**: `local, _ := NewLocalTokenizer(modelName, "o200k_base")` — if that ever errors, `Truncate` nil-panics. The hardcoded encoding is currently always valid, but the ignored error is fragile.
- **Defaults vs project values**: Go defaults (turn 62,500 tokens / tools 10,500) differ from `.veg` (125,000 / 25,000 / fs_read+exec 5,000). Intentional per the doc, but the `fs_read` 5,000-token item limit is a significant reduction from the previous 20,000-byte `outputLimits.fs_read` for whole-file reads — expect more truncated reads in practice.

## Deviations from the research doc

| Doc expectation | Implementation | Assessment |
| --- | --- | --- |
| `maxToolCalls` counts call/response pairs | Event scope counts FunctionCall parts per response (pairs of one); invocation scope counts per-tool pairs; session scope counts FunctionResponse parts | Mixed; three different pair definitions across scopes |
| `0` means unlimited, omission distinguishable | Pointer semantics, validated non-negative | Matches |
| Agent `limits` replaces project | `ResolveLimits`: agent present → project ignored entirely | Matches |
| Return output prefix + truncation metadata | Implemented for items and aggregates | Matches (but see #2, #3) |
| Drop `maxReadsPerTurn`/`NoteFullRead` | Removed | Matches |
| Tokenizer global to veg, local default, HTTP option | `ConfigureTokenizer` in runtime backfill, `schemas/agentic/tokenizer.cue` | Matches |
| Guidance supplements generated details | `notice()` appends configured guidance to `defaultGuidance` | Matches |
| Session/step limits require run/session stopping | `BeforeAgent` content return + `ctx.EndInvocation` | Partially matches; stopping semantics unverified (#semantic notes) |
| Event partial/streaming handling | `GuardModelResponse` still ignores `Partial` responses | Unchanged gap; streaming partials bypass all event limits |

## Test gaps

- No test that `CheckSession`/session `maxSteps` enforce when only `maxTurns`/`maxSteps` are configured (would have caught #1).
- No test for notice text content after truncation (would have caught #2).
- No test that a truncated function call is dropped rather than executed with mangled args (#3).
- No test for the registry-eviction fallback path (#4).
- No CUE→`config.Limits` decode test in `pkg/agent/config` (permissions has JSON decode tests; limits has none at all — the merge/validate/unmarshal code is only tested indirectly through limits tests).
- No end-to-end `.veg/limits.cue` validation against `#Limits`.
- No test that `sessionView`-filtered sessions (compaction/`NumRecentEvents`) don't skew `sessionUsage` counts.

## Suggested priority

1. Fix #1 (session gating) and #2 (notice numbers) — small, user-visible correctness.
2. Fix #3 (drop over-limit calls instead of rewriting args).
3. Wire or reject the dead fields (#6) and validate selector names at compile (#13).
4. Add the missing tests above, especially callback-level session-limit tests.
5. Then address #5 (session-usage cost) and #7 (subagent policy consistency) before enabling HTTP tokenizers in real sessions.
