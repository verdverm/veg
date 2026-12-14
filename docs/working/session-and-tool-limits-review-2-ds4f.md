# Review 2 (ds4f): session and tool limits — rewritten with evidence

Branch `session-and-tool-limits`: reviewed at `da1752d` (review commit), code at `144b724`. Compared against `origin/main` and against `session-and-tool-limits-review.md` (review 1 + human feedback), `session-and-tool-limits-review-2-kimi.md`, and `session-and-tool-limits-review-2-q38f.md`.

This document replaces the earlier `-ds4f` pass. The earlier pass listed short table rows (`E1`–`E5`, `M1`–`M3`) with one-line explanations. Each finding here has its own section: the code, the ADK behaviour it depends on, a reproduction, the effect on a user session, and a fix direction.

## Changelog

- `da1752d` snapshot: original findings 1–11, as written above.
- `72a2d67` status: **5** fixed (`GuardToolResult` returns early when `p.tokens == nil`; `TestNilTokenizerBypassesOutputLimits` now calls it), **7** fixed (turn budget charges `limited.Kept`; `TestTruncatedResultChargesKeptTokens`), **8** fixed (new `Policy.countTokens` calls `CountTokens` first and falls back to the local codec; `TestHTTPTokenizerCountsToolResults`), **10** fixed (`sessionUsage` runs before the mutex is taken; `TestGuardToolResultScansSessionOutsidePolicyLock`), **11** fixed (`byteTokenizer` fallback, `models.DefaultTokenizer()`, `newLocalTokenizer` seam; `TestTokenizerDegradesWhenCodecFailsToLoad`).
- `cb5c90b` status: **3** fixed (`CheckSession` tests `u.turns`; `TestCheckSessionCountsCurrentUserEventOnce`). This was the second round's first item; 5, its partner, had already landed in `72a2d67`.
- Next commit status: **1** fixed (`limits.SessionFetcher` / `limits.SessionServiceFetcher` passed to `limits.Compile`, wired in `agents.compileLimits`; `sessionUsage` reads the fetched event list) and **2** fixed (wrapped-context helpers `wrappedCallbackContext` / `wrappedToolContext` in `limits_test.go`, used by the new session tests; `TestCompileLimitsProvidesSessionFetcher` covers the production wiring).
- **Still open: 4, 6, 9.** Finding 9 is deliberately skipped — MCP and other external toolsets are not in use yet.

## How the findings were verified

All probes were run inside the repo on this branch. They were temporary test files and were removed before this document was written; the setup and output are recorded in each section so they can be recreated.

- `go build ./pkg/agent/...`, `go vet ./pkg/agent/tools/limits ./pkg/agent/config ./pkg/agent/agents ./pkg/agent/models`, `gofmt -l pkg/agent`: clean.
- `go test ./pkg/agent/tools/limits ./pkg/agent/config ./pkg/agent/tools/exec ./pkg/agent/tools/filesys ./pkg/agent/agents ./pkg/agent/models`: pass.
- Read the full current `pkg/agent/tools/limits/limits.go`, `limits_test.go`, `tokenizer.go`, `pkg/agent/models/tokenizer.go`, `pkg/agent/config/limits.go`, `limits_json.go`, `guidance.go`, `pkg/agent/agents/cue.go`, `context.go`, `.veg/limits.cue`, `schemas/agentic/agent.cue`, `schemas/agentic/tokenizer.cue`, and the `211f6e5` / `e2aa705` / `67e6097` diffs.
- Read the ADK sources under `.extern/adk/`: `agent/agent.go`, `agent/common_context.go`, `agent/callback_context_wrapper.go`, `agent/tool_context_wrapper.go`, `runner/runner.go`, `internal/llminternal/base_flow.go`, `agent/llmagent/llmagent.go`, and the session service interfaces.
- Probes were written as a temporary `pkg/agent/tools/limits/zz_probe_review_test.go`, run with `go test ./pkg/agent/tools/limits -run TestProbe -v`, then deleted. `git status` was clean afterwards except for the pre-existing `.veg/models.cue` edit.

## Summary

| # | Severity | Status | One-line description |
| --- | --- | --- | --- |
| 1 | High | fixed | Session, turn and step limits are inert in production: ADK callback and tool contexts return a nil session |
| 2 | High | fixed | Every test of session usage uses a fake context that exposes the session, so finding 1 is invisible to the suite |
| 3 | Medium | fixed `cb5c90b` | `CheckSession` counts the current user event twice (`u.turns+1`) |
| 4 | Medium | open | Tool guidance leaks into turn, event and model-output notices |
| 5 | Medium | fixed `72a2d67` | `GuardToolResult` panics on a nil tokenizer; the `e2aa705` fix guarded only one of the two calls |
| 6 | Medium | open | Truncated tool results replace the tool's declared response shape |
| 7 | Low | fixed `72a2d67` | After one truncated result, every later tool result in the same turn is emptied |
| 8 | Low | fixed `72a2d67` | The HTTP tokenizer provider has no effect on any limit decision |
| 9 | Low | open (skipped) | Per-tool rules cannot name MCP or other external tools |
| 10 | Low | fixed `72a2d67` | `sessionUsage` runs the full event scan while holding the policy mutex |
| 11 | Low | fixed `72a2d67` | Ignored tokenizer construction errors can leave a nil codec behind |


## 1. Session and turn limits are inert in production (High)

**Status: fixed.** `limits.SessionFetcher` (built by `limits.SessionServiceFetcher(svc)`) is passed to `limits.Compile` and called from `Policy.sessionEvents`, so `sessionUsage` reads the fetched event list instead of `ctx.Session()`. `agents.compileLimits` wires the service from `*Session.Service`. A nil fetcher falls back to the context's own `Session()` (test setups); a failing lookup degrades to no history so a limit check never fails a tool call. Tests: `TestCheckSessionSeesHistoryThroughCallbackWrapper`, `TestGuardModelResponseSeesHistoryThroughToolWrapper`, `TestSessionFetcherFailureDegrades`, `TestSessionServiceFetcherUsesServiceAndDegradesOnError`, and the production-wiring test `TestCompileLimitsProvidesSessionFetcher`.

**Consequences the fix makes live** (not fully addressed yet):

- The O(history) scan now really runs on every tool result (`GuardToolResult` → `sessionUsage`). Finding 10 removed the mutex cost but not the scan cost.
- The turn output budget now subtracts provider `UsageMetadata` (model tokens) while tool results are charged via `CountTokens` over the JSON-encoded result — two bases in one subtraction. Under `provider: "http"` that is also one `/tokenize` POST per tool result.
- The effective turn budget for tool output shrinks in production, since `turnUsed` is no longer always zero.

**Location:** `pkg/agent/tools/limits/limits.go:303-318` (`sessionUsage`), called from `CheckSession` (`limits.go:447`), `GuardModelResponse` (`limits.go:370`), and `GuardToolResult` (`limits.go:271`).

`sessionUsage` starts with:

```go
func (p *Policy) sessionUsage(ctx agent.Context) usage {
	var out usage
	if ctx.Session() == nil {
		return out
	}
```

`ctx` in every call site is an ADK `agent.Context` delivered to a callback or a tool. ADK constructs those contexts as wrappers that deliberately hide the session:

- Before/after agent and model callbacks get a `*callbackContextWrapper` (`agent/agent.go:294`, `:377`). Its `Session()` logs `"Session() is not supported for callback context"` and returns nil (`.extern/adk/agent/callback_context_wrapper.go:125-128`).
- Tool callbacks and tool handlers get a `*toolContextWrapper` (`internal/llminternal/base_flow.go:1570` via `agent.NewToolContext`). Its `Session()` logs `"Session() is not supported for tool context"` and returns nil (`.extern/adk/agent/tool_context_wrapper.go:123-126`).

The underlying `*commonContext`, which both wrappers embed, does return the session (`common_context.go:474-476`). The wrappers are the only thing standing between the policy and the session. Veg has no code path that unwraps them; `agents/context.go:103` works around the same restriction for project context injection by calling `sess.Service.Get`, but the limits package has no session service and no `*Session` argument.

**Consequences by call site:**

| Call site | Guarded by | What `u` contains in production |
| --- | --- | --- |
| `CheckSession` (`BeforeAgent`, `cue.go:331`) | `session.limits.maxTurns`, `session.limits.maxOutputTokens` | `turns = 0`, `session.outputTokens = 0` → both limits always pass |
| `GuardModelResponse` (`AfterModel`, `cue.go:401`) | `session.limits.maxSteps`, `session.turn.maxSteps`, `session.limits.maxOutputTokens`, `session.turn.maxOutputTokens`, `session.limits.maxToolCalls` | all zeros; only `current` (the single response's own parts) participates → the session and turn totals never accumulate |
| `GuardToolResult` (`AfterTool`, `cue.go:390`) | turn output budget floor | `sessionUsage().turn.outputTokens = 0` → the turn budget is entirely given to tool output |

So with defaults, the only limits that actually enforce in a real session are per-event ones: `session.event.maxToolCalls` (drops excess function calls in one model response), `session.event.maxOutputTokens` (per-part truncation), the per-tool `tools.*` limits in handlers, and `session.turn.maxToolCalls` through `GuardToolCall`'s own counter (which does not touch the session). Everything described in the schema as session-wide — `maxTurns`, `session.maxSteps`, `session.maxOutputTokens`, `turn.maxSteps`, `turn.maxOutputTokens` — is decorative.

**Reproduction** (temporary test, `go test -run TestProbeF1CallbackHidesSession -v`):

```go
max := 1
p := testPolicy(t, config.Limits{Session: config.SessionLimitConfig{Limits: config.SessionLimits{MaxTurns: &max}}})
var events testEvents
for i := 0; i < 10; i++ {
    events = append(events, &session.Event{InvocationID: "old", Author: "user",
        LLMResponse: model.LLMResponse{Content: genai.NewContentFromText("hello", genai.RoleUser)}})
}
inv := &testAgentContext{id: "inv-1", session: &testSession{events: events}}
cc := agent.NewCallbackContextWithArtifactTracking(inv, nil)
t.Logf("wrapped Session() nil: %v", cc.Session() == nil)
t.Logf("CheckSession with maxTurns=1 over 10 prior turns: %v", p.CheckSession(cc))
```

Output:

```text
Session() is not supported for callback context
    zz_probe_review_test.go:29: wrapped Session() nil: true
Session() is not supported for callback context
    zz_probe_review_test.go:30: CheckSession with maxTurns=1 over 10 prior turns: <nil>
```

The invocation context behind the wrapper has all the events and the session; the policy still sees none of them because it asks the wrapper.

**Fix direction:** the session has to be fetched the same way `agents/context.go` already fetches it for project-context injection: `sess.Service.Get(ctx, &session.GetRequest{AppName: ctx.AppName(), UserID: ctx.UserID(), SessionID: ctx.SessionID()})`. `addCallbacks` already receives `*Session` (with `Service`), so it can pass a session fetcher to `limits` at `Compile` time or as an explicit argument. Callback contexts expose `AppName`, `UserID`, `SessionID` (the wrappers forward those; `callback_context_wrapper.go:198, 253, 238`). Once that is done, `sessionUsage` should take the fetched event list instead of `ctx.Session()`. Add a test that uses `agent.NewCallbackContextWithArtifactTracking` over a fake invocation context, not `testAgentContext` directly.

## 2. The test fakes hide finding 1 (High)

**Status: fixed.** `wrappedCallbackContext` and `wrappedToolContext` in `limits_test.go` build the contexts ADK actually hands to callbacks and tools (`agent.NewCallbackContextWithArtifactTracking`, `agent.NewToolContext`), and each new session test asserts the wrapper's `Session()` is nil before exercising the policy. `testAgentContext` remains for identity fields and for the tests that exercise the `ctx.Session()` fallback. The fake-context tests listed below still pass, but the new wrapper tests are what would fail if the fetcher were dropped.

**Location:** `pkg/agent/tools/limits/limits_test.go:42-56`, and the four tests that rely on it.

```go
type testAgentContext struct {
    agent.ContextMock
    id      string
    session *testSession
}
func (c *testAgentContext) Session() session.Session {
    if c.session == nil { return nil }
    return c.session
}
```

`testAgentContext` is a bare `agent.ContextMock` with `Session()` overridden to return the fake session. Production code never hands `limits` an unwrapped context: every callback and tool context is one of ADK's two wrappers. Tests that depend on the override:

- `TestSessionLimitsWithoutOutputTokenLimit` (`:183`) — sets `ctx.session`
- `TestSessionUsageUsesModelTokenMetadata` (`:196`) — sets `ctx.session`
- `TestTurnToolCallsIncludeCurrentEvent` (`:213`) — sets `ctx.session`
- `TestStepCountsIgnoreUserPartsAndPairToolEvents` (`:286`) — sets `ctx.session`

Each of these passes while the production behavior is that `sessionUsage` returns all zeros. That is why the two rounds of reviews, and the regression tests added in `211f6e5`, did not notice finding 1: the only thing that would have caught it is constructing the context the way ADK does.

**Fix direction:** one helper in `limits_test.go` that wraps a `testAgentContext` in `agent.NewCallbackContextWithArtifactTracking` (for callback paths) and `agent.NewToolContext` (for tool paths), used by the four session tests. Keep `testAgentContext` for `InvocationID` and `AppName`; the wrapper is what changes.

## 3. `turns+1` counts the current user event twice (Medium)

**Status: fixed in `cb5c90b`.** `CheckSession` now tests `u.turns` directly, since the current turn's user event is already in the session. `TestCheckSessionCountsCurrentUserEventOnce` pins both directions: the first prompt of a fresh session with `maxTurns: 1` passes, the second prompt is rejected. `TestSessionLimitsWithoutOutputTokenLimit` was extended to carry two prior turns so it still asserts enforcement.

**Location:** `pkg/agent/tools/limits/limits.go:453`.

```go
if !allowed(u.turns+1, p.config.Session.Limits.MaxTurns) {
```

`CheckSession` runs in `BeforeAgent` (`pkg/agent/agents/cue.go:331`). The runner appends the user message to the session **before** running the agent: `runner.go:870` calls `appendMessageToSession` (event `Author: "user"`, `Content.Role: user`), then `runner.go:888` `agentToRun.Run(ctx)`, and `agent.go:194` invokes `runBeforeAgentCallbacks` inside that. So by the time `CheckSession` reads the session, the current invocation's user event is already in it, and `sessionUsage` counts it as one turn. Adding 1 again double-counts.

**Reproduction** (`TestProbeF8TurnsPlusOne`): a session containing just the current invocation's user event, with `maxTurns: 1`:

```text
CheckSession on the first prompt with maxTurns=1: limit exceeded (maxTurns): session already has 1 user/assistant turns, max is 1. Reply with a more targeted request...
```

The first prompt of a brand-new session is rejected as soon as the finding 1 fix makes `CheckSession` see the session. Before that fix it is latent.

**Fix direction:** check `u.turns` (with the current event already counted), or exclude the current event's user part in `sessionUsage` and keep `+1`. Pick one and assert it with a wrapped-context test.

## 4. Tool guidance leaks into turn and event notices (Medium)

**Location:** `pkg/agent/tools/limits/limits.go:83-112` (`customGuidance`), callers at `:135`, `:251`, `:370-430`.

`customGuidance(scope, limit, tool)` starts by seeding `out` from the tool guidance whenever `tool != ""`:

```go
var out string
if tool != "" {
    out = unitGuidance(p.guidance.Tools.Guidance, limit)
    for _, name := range config.OrderedToolSelectors(tool, p.selectors) {
        if custom := unitGuidance(p.selectors[name].guidance, limit); custom != "" {
            out = custom
        }
    }
}
switch scope {
case "turn":
    if limit == "maxSteps" { return p.guidance.Session.Turn.MaxSteps }
    if custom := unitGuidance(p.guidance.Session.Turn.UnitGuidance, limit); custom != "" { out = custom }
case "event":
    if custom := unitGuidance(p.guidance.Session.Event, limit); custom != "" { out = custom }
...
```

The scope-specific string only overrides `out` when it is non-empty. If a user configures `tools.guidance` (the default tool-level strings) and does not configure `session.turn`/`session.event` guidance, the tool string is what appears in turn- and event-scope notices. Callers that pass a tool name with a non-tool scope:

- `GuardToolCall` → `notice("turn", "maxToolCalls", tool, ...)` (`limits.go:251`)
- `GuardModelResponse` → `truncate(ctx, "event", part.FunctionCall.Name, ...)` (`limits.go:406`) and `truncate(ctx, "event", "model", ...)` (`limits.go:412`)
- `GuardToolResult` → `truncate(ctx, scope, tool, ...)` where `scope` is `"turn"` or `"event"` (`limits.go:279-284`)

The `"tool"` scope from `LimitItemOutput` (`limits.go:202`) is not a case in the switch, so it always ends up with tool guidance. But the aggregate tool-result notice deliberately reports `"turn"` or `"event"` (`scope := "turn"` … `scope = "event"`), and since `tool` is still non-empty there, tool guidance still leaks into it.

**Reproduction** (`TestProbeF7ToolGuidanceLeak`): a policy with only `tools.guidance.maxOutputTokens: "tools-default"` and an event-scope output limit; then an event-scope model text truncation:

```text
event-scope notice (only tools guidance set): "limit exceeded (maxOutputTokens): exec tool result output kept 1 of 8 tokens. ... tools-default"
event-scope model text notice: "one\nlimit exceeded (maxOutputTokens): model event output kept 1 of 5 tokens. ... tools-default"
GuardToolCall turn notice: "limit exceeded (maxToolCalls): exec call/response pair 1 exceeds the 0 per-turn limit. ... exec-string"
```

The model text comes from the model, not from `exec`, yet it carries `tools-default` guidance. `TestEventToolResultGuidance` (`limits_test.go:255-269`) passes only because it sets both an event string and a tool string, and the event string overwrites `out`; it does not cover the case where event guidance is unset.

**Fix direction:** only consult tool guidance when `scope == "tool"` (or when the notice is produced by a per-tool handler). Turn, session and event notices should consult their own bucket and fall back to the default guidance string, not to `tools.guidance`. Extend `TestEventToolResultGuidance` with an unset-event case that asserts the tool string is absent.

## 5. `GuardToolResult` panics on a nil tokenizer (Medium)

**Status: fixed in `72a2d67`.** `GuardToolResult` returns nil early when `p.tokens == nil`, and the no-truncation count goes through `Policy.countTokens`. `TestNilTokenizerBypassesOutputLimits` now calls `GuardToolResult`; it panicked with a nil dereference before the change.

**Location:** `pkg/agent/tools/limits/limits.go:256-260` and `:284-294`.

`e2aa705` added a bypass to `truncate`:

```go
func (p *Policy) truncate(...) OutputResult {
    if p == nil || p.tokens == nil || max == nil || *max < 0 {
        return OutputResult{Content: output}
    }
```

but `GuardToolResult` then calls the tokenizer directly:

```go
limited := p.truncate(ctx, scope, tool, string(encoded), max, "tool result")
if limited.Notice == "" {
    _, counted, _, err := p.tokens.Truncate(ctx, string(encoded), -1)   // p.tokens may be nil
```

With a nil tokenizer, `truncate` returns the input unchanged (no notice), so control always reaches the direct call and nil-dereferences. The new test `TestNilTokenizerBypassesOutputLimits` (`limits_test.go:243-253`) only exercises `LimitItemOutput`, which goes through `truncate` and returns safely.

**Reproduction** (`TestProbeN2NilTokenizerPanic`):

```go
p, _ := Compile(config.Limits{}, config.Guidance{}, nil)
p.GuardToolResult(testContext("nil"), "exec", map[string]any{"content": "hello"})
```

Output:

```text
recovered panic: runtime error: invalid memory address or nil pointer dereference
```

`Compile` accepts the nil tokenizer without error, so a caller constructing a policy without the tokenizer gets a panic on the first tool result. Today `agents/cue.go` passes `limits.Tokenizer()`, which `init()` populates, so production does not hit it — but the permissions idiom of a zero-value policy in tests (`&permissions.Policy{}`) makes a nil-tokenizer `limits.Policy` likely, and `Compile` explicitly permits it.

**Fix direction:** early-return nil when `p.tokens == nil` at the top of `GuardToolResult` (same guard as `GuardToolCall`/`p == nil`), or route the count through a `p.tokens == nil`-aware helper. Extend `TestNilTokenizerBypassesOutputLimits` to call `GuardToolResult`.

## 6. Truncated tool results break the declared response shape (Medium)

**Location:** `pkg/agent/tools/limits/limits.go:298`; `pkg/agent/agents/context.go:159-214` (`latestToolPaths`, `decodeToolResponse`).

When the aggregate guard truncates, it returns:

```go
return map[string]any{"content": limited.Content, "truncated": true, "note": limited.Notice}
```

ADK's after-tool path assigns this return value to the `FunctionResponse.Response` map verbatim (`base_flow.go:1942-1956`, `:1879-1891`). Every built-in tool declares a `{results: [...]}` shape (`ReadResults`, `ListResults`, `ExecResults`, …). The replacement has no `results` array; it has `content`. Veg's own consumers decode by type:

- `agents/context.go` `latestToolPaths` decodes `response.Response` into `filesys.ReadResults` etc. for `fs_read`, `fs_list`, `fs_grep`, `fs_write`, `fs_edit`, `fs_del`, `fs_glob` (`context.go:163-214`).
- The TUI tool component decodes the same way (per q38f N1).

**Reproduction** (`TestProbeN1Shape`): unmarshalling the replacement map into a `{results: []}` struct gives `decoded results from truncated map: 0` — no error, zero items. The response is still JSON and the model sees the prefix and the note, but any consumer of the tool's response type sees an empty result.

The prefix is also computed over the serialized map (`json.Marshal(result)`), so the content string is a cut-off JSON document (`{"results":[{"path":"...","content":"...`), not a value in the schema.

**Fix direction:** truncate per item inside the typed shape. Tools already carry per-item `Truncated`/`Note` fields (`exec.ExecResult`, `filesys.ReadResult`, `filesys.EditResult`), and `execResultsFromResponse` / `boundedOutput` already populate them. The aggregate guard should only shorten the string fields of existing items (and keep enough structure that the map still decodes), reserving the flat `{content}` shape for external/MCP tools whose responses have no declared type. Add a test that a truncated `fs_read` response still decodes into `filesys.ReadResults` with the same number of items.

## 7. One truncated result empties all later results in the turn (Low)

**Status: fixed in `72a2d67`.** The turn budget now charges `limited.Kept` — the tokens actually sent to the model — instead of `limited.Original`, and the rule is written down in `pkg/agent/tools/AGENTS.md`. `TestTruncatedResultChargesKeptTokens` asserts the second, small result still goes through; it failed before the change.

**Location:** `pkg/agent/tools/limits/limits.go:295-297`.

```go
p.mu.Lock()
p.toolOutputTokens += limited.Original
p.mu.Unlock()
```

`limited.Original` is the token count of the **whole** oversized result before truncation, not what was kept (`limited.Kept` is the kept count). After one truncated result, `toolOutputTokens` exceeds the turn budget, so the next call computes `budget = max - 0 - toolOutputTokens <= 0` and `truncate` returns `Content: ""` for any result.

**Reproduction** (`TestProbeE4ChargesOriginal`): turn `maxOutputTokens: 12`, first result oversized, second result is `"a short result"`:

```text
first (truncated): true
second result: map[string]interface {}{"content":"", "note":"limit exceeded (maxOutputTokens): exec tool result output kept 0 of 7 tokens. ...", "truncated":true}
```

The second result's text is replaced by an empty content plus a notice. That is the intended `0` semantics (retain nothing) but the budget should probably charge what was kept, or the policy should document that one oversized result consumes the whole turn. Either way the choice is not written down anywhere.

**Fix direction:** decide whether the turn budget charges `Kept` (tokens actually sent) or `Original` (tokens produced). If `Kept`, change the line and add a test asserting the next result still has content. If `Original`, document it in `UnitLimits` and add the test so the behavior is intentional.

## 8. The HTTP tokenizer provider has no effect (Low)

**Status: fixed in `72a2d67`.** The count-only path goes through the new `Policy.countTokens`, which calls `CountTokens` first and falls back to the local codec when the provider call errors. Under `provider: "http"` the charge for a tool result is the provider's count; the mixed-basis comparison with `UsageMetadata` is documented in `AGENTS.md`. `TestHTTPTokenizerCountsToolResults` serves `/tokenize` and asserts the charge equals the provider count rather than the local codec's.

**Location:** `pkg/agent/tools/limits/tokenizer.go:30-57` (`ConfigureTokenizer`), `pkg/agent/models/tokenizer.go:69-95` (`HTTPTokenizer`), `pkg/agent/tools/limits/limits.go:209,286`.

Three facts together:

1. `HTTPTokenizer.Truncate` delegates to the local codec: `return t.local.Truncate(ctx, text, max)` (`models/tokenizer.go:93-94`). The comment above it says so: "Prefix truncation uses a local codec so tool output handling does not require repeated network round trips."
2. `limits` never calls `CountTokens`; it calls only `Truncate` (`limits.go:209`, `:286`). `rg CountTokens` finds only `models/tokenizer_test.go:34` as a caller.
3. `ConfigureTokenizer` with `provider: "http"` builds an `HTTPTokenizer` and stores it. The only behavioural difference is that it first requires `resolved[cfg.HTTP.Model]` to exist and can fail `BackfillAgentic` with `http tokenizer model %q not found` (`tokenizer.go:44-52`, `runtime.go:477`).

So selecting `provider: "http"` in `.veg/limits.cue` changes no truncation result or count anywhere. The schema (`schemas/agentic/tokenizer.cue`) advertises `http.model`/`http.endpoint` and the doc says "HTTP may be selected with tokenizer.http.model naming a configured model whose endpoint/auth is used" — the endpoint/auth are never used by a limit path. This also means q38f's N5 ("doubles per-tool-call work against a 30s-timeout provider endpoint") is wrong: under `http` today the double encode is local code and makes no network call. The earlier review reasoned from the type name rather than the code; corrected here.

**Fix direction:** either wire `CountTokens` into the count-only path (for the no-truncation branch in `GuardToolResult`) so `http` means something, or drop the `http` option from `#Tokenizer` and `ConfigureTokenizer` until it is used. If wiring it, note that `GuardToolResult` counts on every tool result; the endpoint must be treated as optional (fall back to local if it errors) and the mixed-basis comparison with `UsageMetadata` should be stated.

## 9. Per-tool rules cannot name MCP or other external tools (Low)

**Location:** `pkg/agent/config/limits_json.go:156-164` (`ValidToolSelector`), `pkg/agent/tools/AGENTS.md:75`.

`ValidToolSelector` is a closed list:

```go
case "*", "fs_*", "fs_ro", "fs_rw", "exec",
    "fs_read", "fs_list", "fs_glob", "fs_grep", "fs_write", "fs_edit", "fs_del":
```

`ValidateLimits` and `ValidateGuidance` reject any other selector (`ValidateLimits(rule "github_search")` → `invalid tool limit selector "github_search"`).

This is deliberate (`F9` in q38f: "Closed hardcoded selector set in 3 places → Open") and the schema mirrors it in `schemas/agentic/agent.cue`. But `GuardBatchArgs` and `GuardToolResult` are wired in the generic `BeforeTool`/`AfterTool` callbacks (`cue.go:374,390`) and `tools/AGENTS.md:75` says they "cover built-in and external tools". The MCP toolsets (`github`, `tavily`, `quickbooks` in `agents/cue.go` `buildMcp`) produce tool names that cannot be targeted by `tools.<name>` rules or guidance; only `*`, `fs_*`, `fs_ro`, `fs_rw` apply to them. A user cannot give an MCP tool a different output limit or guidance, and the error message (`invalid tool limit selector`) does not explain that the set is fixed.

**Fix direction:** accept exact names not in the known set (they can never match a built-in by accident, and `OrderedToolSelectors` already only returns keys present in the rules map), and keep the pattern names (`*`, `fs_*`, `fs_ro`, `fs_rw`) validated. Update the CUE schema's open properties (`[string]?: #ToolLimitRule` or a comment). If the closed set is intended, say so in `AGENTS.md` and in the error text.

## 10. `sessionUsage` runs under the policy mutex (Low)

**Status: fixed in `72a2d67`.** The scan runs before `p.mu.Lock()`; the lock now only covers reading and updating `toolOutputTokens`. `TestGuardToolResultScansSessionOutsidePolicyLock` uses `TryLock` from inside the event scan to detect the lock scope, and failed before the change.

**Location:** `pkg/agent/tools/limits/limits.go:268-277`.

```go
p.mu.Lock()
remaining := p.config.Session.Turn.MaxOutputTokens
if remaining != nil && *remaining >= 0 {
    budget := *remaining - p.sessionUsage(ctx).turn.outputTokens - p.toolOutputTokens
    ...
}
p.mu.Unlock()
```

`sessionUsage` iterates every non-partial event in the session and groups parts (`limits.go:303-318`). While that runs, `p.mu` is held, so `GuardToolCall`, `GuardToolResult`, `beginInvocation`, and other `GuardToolResult` calls on the same policy wait on the scan. Today finding 1 makes `sessionUsage` return immediately (nil session), so this is latent; once finding 1 is fixed the lock covers an O(session history) loop on every tool result.

**Fix direction:** compute the usage before taking the lock, or hold the lock only around reading and updating `toolOutputTokens` (see N3 in q38f: this also avoids reading `sessionUsage` at all if it stays zero).

## 11. Ignored tokenizer construction errors (Low)

**Status: fixed in `72a2d67`.** `init()` uses the new `models.DefaultTokenizer()`, which degrades to a `byteTokenizer` (counts bytes, truncates on a rune boundary) when no codec loads; `NewHTTPTokenizer` does the same through a `newLocalTokenizer` test seam. `TestTokenizerDegradesWhenCodecFailsToLoad` forces a codec load failure and asserts counting, truncation, and the HTTP tokenizer's local fallback all still work.

**Location:** `pkg/agent/tools/limits/tokenizer.go:15-18`, `pkg/agent/models/tokenizer.go:78-87`.

```go
func init() {
    local, _ := models.NewLocalTokenizer("", "o200k_base")
    tokenizerState.tokens = local
}
```

```go
local, err := NewLocalTokenizer(modelName, "o200k_base")
if err != nil {
    local, _ = NewLocalTokenizer("", "o200k_base")
}
```

Both discard the error. `NewLocalTokenizer` returns `(*LocalTokenizer, error)`; on error it returns nil. A nil `*LocalTokenizer` stored in the interface is non-nil as an interface value, so `p.tokens == nil` bypasses do not catch it and `Truncate`/`CountTokens` dereference `t.Codec` (or `t.local`) and panic. Today `o200k_base` is always embedded, so it does not fire, but the `HTTPTokenizer` fallback is the exact case that should degrade gracefully.

**Fix direction:** keep the error and either return it from `ConfigureTokenizer`/fail fast at startup, or store a small no-op tokenizer that returns the input and counts by bytes so nil-checks elsewhere stay meaningful.

## Corrections to earlier reviews

- **q38f N5 rationale was wrong.** The "HTTP tokenizer → 30s-timeout provider endpoint per function response" cost does not exist: `HTTPTokenizer.Truncate` is local (`models/tokenizer.go:93-94`) and `CountTokens` has no production caller. The double encode is CPU-only. The actual issue is finding 8: the HTTP provider is dead.
- **q38f N4 is partly fixed.** `e2aa705` gave the aggregate `GuardToolResult` call a `scope` of `turn` or `event` (`limits.go:279-284`). `LimitItemOutput` still passes the literal `"tool"` (`limits.go:202`), which is not one of the `customGuidance` switch cases (finding 4).
- **q38f F6 was only partly fixed.** `e2aa705` added `p.tokens == nil` to `truncate` but not to the direct call in `GuardToolResult`; `N2` is reproducible as finding 5.
- **F1/F2 were still open** in q38f's table and remain open; finding 1/2 add the reproduction and the exact ADK wrapper lines.

## What was verified correct

- Step pairing: a `FunctionCall` part in one event and its `FunctionResponse` part in a later event collapse to one step because `eventUsage` carries `requests` across events and subtracts responses; unpaired calls count after `+= requests` (`limits.go:322-349`). `TestStepCountsIgnoreUserPartsAndPairToolEvents` covers the pair case.
- `eventUsage` adds `CandidatesTokenCount + ThoughtsTokenCount` (`limits.go:345-367`); `TestSessionUsageUsesModelTokenMetadata` asserts 8 + 3 = 11. (It uses the fake context, so it does not test the session path; the arithmetic is right.)
- `beginInvocation` resets `toolCalls`/`toolOutputTokens` on invocation-ID change; `GuardToolCall`, `GuardToolResult`, `CheckSession` all call it (or reset inline), so counters are per invocation.
- `allowed(n, max)` treats nil and negative as unlimited and zero as "no quantity allowed"; `truncate`/`LocalTokenizer.Truncate` bypass only on `< 0`, matching `TestZeroOutputTokensRetainsNothing`.
- `limitResponse` sets `TurnComplete: true`; ADK's `inheritModelFields` (`llmagent.go:453`) does not unset it. That is the intended replacement for the removed `EndInvocation` calls.
- `LocalTokenizer.Truncate` returns `(text, original, original, nil)` when no truncation, and `(prefix, max, original, nil)` when truncated, so `original > count` is the right notice condition.

## Test gaps (each with the finding it pins)

| Gap | Finding | Status |
| --- | --- | --- |
| No test constructs an ADK callback/tool context; all session tests use `testAgentContext` | 1, 2 | closed — `wrappedCallbackContext` / `wrappedToolContext` used by `TestCheckSessionSeesHistoryThroughCallbackWrapper`, `TestGuardModelResponseSeesHistoryThroughToolWrapper` |
| No test for `CheckSession` on a session that already contains the current user event | 3 | closed `cb5c90b` — `TestCheckSessionCountsCurrentUserEventOnce` |
| No test for tool guidance absent from a turn/event notice when no scope guidance is set | 4 | open |
| `TestNilTokenizerBypassesOutputLimits` does not call `GuardToolResult` | 5 | closed `72a2d67` — the test now calls it |
| No test that a truncated built-in response still decodes into its declared results type | 6 | open |
| No test asserting the second tool result after a truncated one | 7 | closed `72a2d67` — `TestTruncatedResultChargesKeptTokens` |
| No test that `provider: "http"` changes any limit decision | 8 | closed `72a2d67` — `TestHTTPTokenizerCountsToolResults` |
| No test naming an MCP tool in a selector | 9 | open (skipped — no MCP yet) |
| No test that the usage scan stays outside the policy mutex | 10 | closed `72a2d67` — `TestGuardToolResultScansSessionOutsidePolicyLock` |
| No test for tokenizer construction when codec loading fails | 11 | closed `72a2d67` — `TestTokenizerDegradesWhenCodecFailsToLoad` |

## Priority

1. **Findings 1 and 2** — done: `limits.SessionFetcher` + `agents.compileLimits` + wrapped-context tests.
2. **Finding 3** — done in `cb5c90b`.
3. **Finding 4** — scope the guidance lookup; extend `TestEventToolResultGuidance`. **Open.**
4. **Finding 5** — done in `72a2d67`.
5. **Finding 6** — truncate per item inside the declared shape; add a decode test. **Open.**
6. **Findings 7 and 8** — done in `72a2d67` (charge `Kept`; wire `CountTokens` with a local fallback).
7. **Findings 10 and 11** — done in `72a2d67`. **Finding 9** skipped: MCP and other external toolsets are not in use yet.
