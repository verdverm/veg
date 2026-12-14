# Review 2 (q38f): session and tool limits — updated through `e2aa705`

Commits reviewed: `ba00708` (first correction) → `3b38284` (parallel kimi `-review-2`) → `211f6e5`/`e2aa705` (second correction). Branch tip at time of writing includes all of them. Cross-checked against `session-and-tool-limits-review.md` (review 1 + human feedback) and `session-and-tool-limits-review-2-kimi.md`.

Changelog for this document:

- `ba00708` snapshot: original F1–F9 (session path inert via nil `Session()`, test fakes masking it, `GuardToolResult` no-op still wired, drop-at-after-model semantics, batch min-vs-override, `0`-means-unlimited, guidance scope leak, `turns+1` off-by-one, closed selector list).
- `211f6e5`/`e2aa705` status: F3 (aggregate guard) fixed — kimi #1's fix (with new N1 caveats); kimi #2 fixed (`EndInvocation` calls removed, `TurnComplete: true` on limit responses); kimi #3/F6 fixed — `0` now retains zero tokens + notice in `truncate` and `LocalTokenizer.Truncate` (N2: the fix's counting fallthrough in `GuardToolResult` skips the nil-tokenizer guard); kimi #4/F5 fixed (`AGENTS.md` updated); kimi #5 fixed (counters map → single per-policy state, reset on invocation-ID change). **F1/F2 (nil session) still not fixed.** New findings N1–N5 below.
- Second pass correction: verified in `base_flow.go` that after-tool callback results flow into the `FunctionResponse` verbatim (no typed re-decode) — N1 downgraded from data-destroying High to shape-contract Medium and re-pointed at the real consumers (`context.go`, TUI).

## Verification performed

- `go build ./pkg/agent/...` — clean. `go vet` limits/config/agents — clean. `gofmt -l pkg/agent` — clean.
- `go test ./pkg/agent/tools/limits ./pkg/agent/config ./pkg/agent/tools/exec ./pkg/agent/agents` — all pass, including `TestAggregateTurnOutputLimit`.
- Probe (`ba00708`, unchanged since): public `agent.NewCallbackContextWithArtifactTracking(&agent.ContextMock{}, nil)` → `Session()` returns **nil**. ADK sources: `callbackContextWrapper.Session/EndInvocation/Ended` are nil/no-op/log (`agent/callback_context_wrapper.go:125/78/83`); tool contexts identical (`tool_context_wrapper.go:123`). `commonContext.Session()` — the underlying impl — *does* return the invocation's session; only the callback/tool wrappers hide it.
- Runner appends the user event (`Author: "user"`, role user) before agent start (`runner.go` `appendMessageToSession`); tool-response events carry `Author = agent name`, role user (`functions.go`, `base_flow.go` finalize).
- `inheritModelFields` (`base_flow.go:1239`) carries Partial/TurnComplete/UsageMetadata from the original onto after-model replacements when the replacement leaves them unset — so `TurnComplete: true` on limit replacements is deliberate, not inherited by accident.
- Checked both truncation call sites and both AfterTool return-value consumers (`agents/cue.go`, `agents/context.go`).

## Status: review 1 + human feedback (unchanged assessment)

All 13 original findings and the human directives remain correctly addressed at the code level: registry removed (policy injected per-agent like `permissions.Policy`), `-1`/nil bypass, `UsageMetadata` instead of tokenizing processed events (tokenizer kept, truncation-only), "kept %d of %d" notices, oversized calls dropped not rewritten, batch hierarchy + turn/session fields wired, per-tool/per-limit nested guidance, CUE `#Limits`/`#Guidance`/`#Tokenizer` validation + selector rejection, regression tests throughout.

## Status: my q38f first pass

| ID | Issue | Status after `211f6e5`/`e2aa705` |
| --- | --- | --- |
| F1 | `sessionUsage` returns zero on every callback/tool context (`Session()` → nil); all session/turn-scoped checks inert | **Open.** `if ctx.Session() == nil { return out }` unchanged; no session fetcher injected. `e2aa705` *deepens* the dependency: `GuardToolResult` now calls `p.sessionUsage(ctx)` for the turn budget, which can only ever return zero — see N3 |
| F2 | Test fakes expose a session; production never does | **Open.** Same fakes; no real-ADK-context test added. `TestAggregateTurnOutputLimit` exercises a production path (`GuardToolResult` needs only invocation ID + local tokens) and passes with zero session reads — it doesn't prove F1 fixed or broken |
| F3 | Aggregate `GuardToolResult` removed but still wired | **Fixed.** Restored with per-invocation `toolOutputTokens` accumulation, turn-remaining + event-min bounding, truncated shape `{content, truncated: true, note}`; `TestAggregateTurnOutputLimit` covers the multi-small-results-over-turn case kimi asked for |
| F4 | Dropped calls at after-model become the user-facing final answer | **Open (confirmed design gap).** Worse: `limitResponse` now sets `TurnComplete: true`, making final-answer termination explicit while the notice text still reads like retryable guidance ("narrow your patterns…"). Also see N1 |
| F5 | Batch min-of-defined vs selector override-wins | **Fixed** — `tools/AGENTS.md` now documents the resolution order |
| F6 | `0` vs `-1` for output fields | **Fixed, but see N2** — `truncate`/`LocalTokenizer.Truncate` now bypass only on `< 0`; `0` retains zero tokens + notice, consistent with `allowed` |
| F7 | Tool guidance leaking into session/turn/event notices | **Open** — unchanged |
| F8 | `turns+1` double-counts the just-appended user event | **Open** — unchanged (latent until F1) |
| F9 | Closed hardcoded selector set in 3 places | **Open** — unchanged |

kimi review 2 status: #1 aggregate output → fixed; #2 `EndInvocation` no-op → fixed (removed; termination now rides on a text-only `TurnComplete` response); #3 zero semantics → fixed (with N2 caveat); #4 stale docs → fixed; #5 unbounded counters → fixed (single reset-on-invocation state).

## New findings on `e2aa705`

| # | Severity | Location | Issue |
| --- | --- | --- | --- |
| N1 | **Medium** | `GuardToolResult` + `cue.go` AfterTool | Aggregate truncation replaces the response with a flat `{content, truncated, note}` map — a shape that no longer matches any tool's declared response schema, cuts JSON mid-structure, and breaks veg's own typed-decode consumers (`context.go` path extraction, TUI tool rendering). Model-visible, not model-destroyed. |
| N2 | Low (latent) | `GuardToolResult` count path | `truncate` keeps its `p.tokens == nil` bypass, but the no-truncation count `p.tokens.Truncate(ctx, encoded, -1)` is a direct call with no nil check — a nil-tokenizer policy passes `truncate` unharmed and panics one line later. Unreachable via `Compile`, but the permissions idiom of a zero-value policy in tests lands exactly there. |
| N3 | Medium | `GuardToolResult` turn-budget line | `p.sessionUsage(ctx).turn.outputTokens` is dead *and* misleading under F1: with a turn budget set and the nil-session path taken, the turn's model output is counted as 0 and the entire budget is handed to tool results. Deliberately counting only tool output would be fine; reading a function that structurally cannot return anything is not. |
| N4 | Low | `truncate` call sites (per-item vs aggregate) | Per-item truncation passes literal scope `"tool"` (`LimitItemOutput`) or `"event"` (model response parts), so guidance lookup and the notice's scope label for per-item output misreport — `tools.exec.guidance.maxOutputTokens` never applies to `LimitItemOutput` notices, and aggregate notices say "turn" even when the event ceiling caused them. |
| N5 | Low | `GuardToolResult` counting | Each tool result is encoded and counted twice per call (once via `truncate` when bounded, once via `Truncate(-1)` when not). Fine for local codecs (CPU only), but under the `http` tokenizer selection this doubles per-tool-call work against a 30s-timeout provider endpoint for no counting benefit — `CountTokens`/encode-length is the cheaper exact path. |

## Detailed new findings

### N1. Truncation replacement response breaks shape contracts (Medium)

`GuardToolResult`'s truncated return is:

```go
return map[string]any{"content": limited.Content, "truncated": true, "note": limited.Notice}
```

Verified in the flow (`base_flow.go` `invokeAfterToolCallbacks` → `FunctionResponse{Response: result}`): a non-nil after-tool return becomes the response map **as-is** — the flow never re-decodes it through the tool's type, so the model receives this map verbatim as the function response JSON. The truncated prefix and notice survive. What breaks is everything that expects the tool's *declared* response shape:

- The response no longer matches the tool's declared response schema (`{results: [...]}` → `{content: string}`); strict providers or schema-validating clients can reject it.
- The prefix is of the **serialized whole-results JSON** — a 10-item batch truncated at the aggregate ceiling ends mid-JSON, delivering a dangling `"results":[{...` fragment as an opaque string.
- veg's own consumers decode responses by type: `context.go` `decodeToolResponse` on a replaced `fs_read` response yields zero-valued `ReadResults` → touched-path extraction silently sees nothing; the TUI's `tool_component.go` decodes the same way and renders an empty tool result for a call that actually ran and returned data.
- Same shape story for the `{"status": "error", ...}` returns from `GuardToolCall`/`GuardBatchArgs` (before-tool short-circuit → response verbatim): as *responses* they're fine for the model (permissions' `Denial` uses the identical convention), but they hit the same veg-decoder blind spot.

Fix direction: truncate **per-item within the typed map** (walk `results[i]` content/output/stdout fields — the per-item `Note`/`Truncated` convention already exists) so the replacement keeps the declared shape; reserve the flat form for external/MCP tools whose responses have no schema. Add a callback-level test asserting a truncated response still decodes into `ReadResults`/`ExecResults` with non-empty items.

### N2. `GuardToolResult`'s count path bypasses its own nil guard (Low, latent)

`truncate` keeps its `p.tokens == nil` bypass at the tip — but the counting call in `GuardToolResult` is direct, with no guard of its own:

```go
limited := p.truncate(ctx, scope, tool, string(encoded), max, "tool result")
if limited.Notice == "" {
    _, counted, _, err := p.tokens.Truncate(ctx, string(encoded), -1) // unguarded
```

With a nil-tokenizer policy, `p.truncate` silently no-ops (returns full content, no notice) — and control falls into the direct `p.tokens.Truncate` and nil-panics. The guard in one path, missing in its immediate fallthrough, is the pattern bug. Today unreachable (`Compile` is fed the global which `init()` always populates), but the *permissions* idiom of handing tests a zero-value policy (`&permissions.Policy{}` meaning "enforce nothing") makes a `&limits.Policy{}` likely in any future test. Reuse `p.truncate` for the count, or early-return when `p.tokens == nil` at the top of `GuardToolResult`.

### N3. `sessionUsage` inside `GuardToolResult` — dead input, real consequence

`budget := *remaining - p.sessionUsage(ctx).turn.outputTokens - p.toolOutputTokens`

Under F1 the middle term is always 0, so the "turn output budget" enforces only against accumulated tool output. If F1 is fixed by injecting a session fetcher (review 1's proposed `context.go` pattern — the underlying `commonContext` does expose the session; only the callback/tool wrappers hide it, so an injected `sess.Service.Get` is the only way to get it), be aware this line then *subtracts the same model tokens twice*: `sessionUsage(ctx).turn.outputTokens` is recomputed fresh, while events appended during this invocation may already include model responses counted elsewhere. Decide whether tool-output accounting is a separate sub-budget (current apparent intent, per the reset-on-invocation `toolOutputTokens`) or shares the turn budget with model output, and encode that once.

### N4–N5 (minor)

- **N4**: scope strings are display+guidance keys: `LimitItemOutput` hardcodes scope `"tool"`, which is not one of the `customGuidance` switch cases (`session`/`turn`/`event`) — so per-item notices can only ever pick up tool-rule guidance, never an event-scope override; conversely the aggregate call reports `"turn"`/`"event"` per the min winner, while the per-item reads of the *same* effective event ceiling are labeled `"tool"`. Unify the scope taxonomy (suggest: scope = configured bucket name, `tool` only for `tools.*`).
- **N5**: the unbounded count `_, counted, _, err := p.tokens.Truncate(ctx, encoded, -1)` fully encodes, then discards, what `truncate` may have already encoded. `CountTokens` (local: codec count; http: the provider endpoint — still one call, currently two per tool result). Minor under local, non-trivial under `provider: "http"`.

## Semantic notes on `e2aa705` (verified correct)

- **Single-state counters**: `invocationID`/`toolCalls`/`toolOutputTokens` reset on ID change via `beginInvocation`; the Policy is built fresh per `executeAgent`, so cross-invocation bleed requires two concurrent invocations sharing one agent instance — the runtime serializes prompts per session, and the mutex makes even that a reset race rather than a corruption. Acceptable; a stale-ID write under contention can zero a running invocation's counters, worth a comment if concurrency ever widens.
- **`TurnComplete: true` on `limitResponse`**: makes the text-only replacement an explicit final answer (flow ends the loop on a response without FunctionCalls regardless; the flag additionally tells clients the turn ended). `inheritModelFields` will not unset it. This is the honest replacement for the removed `EndInvocation` — but it confirms F4's user-visible semantics: limit notices arrive as the assistant's final message, not as tool feedback.
- **Reset in `beginInvocation` clears `toolOutputTokens`** on each new invocation — per-turn accounting is per-invocation, matching the tool-call counter's prior semantics.
- **`TestSessionUsageUsesModelTokenMetadata`** now asserts `limited.TurnComplete` instead of the mock's `ended` — the only assertion that maps to production behavior.

## Priority

1. **F1/F2** — unchanged: inject the session fetcher, add the real-ADK-context regression test. Everything session/turn remains decorative without it.
2. **N1** — truncate per-item inside the typed response shape before the aggregate guard sees real traffic; the flat replacement breaks schema contracts and veg's own response decoders. Add a callback-level test pinning the decoded shape (kimi's "callback-level regression test" ask extends to shape, not just triggering).
3. **N2** — early-return (or route through `p.truncate`) when `p.tokens == nil` in `GuardToolResult`; make zero-value `Policy` mean enforce-nothing like permissions.
4. **F4** — reword limit notices as final-answer-appropriate text (or restructure as synthesized function responses so the model can retry) — same decision as kimi #2's residual.
5. N3–N5, F7–F9 at leisure.
