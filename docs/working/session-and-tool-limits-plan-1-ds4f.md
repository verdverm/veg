# Session and tool limits: stateless checks, separate accounting

Status: proposal. Supersedes the framing in `session-history-for-limits-kimi.md`, which analyzed the problem but left the ownership question open. This document defines the target shape of `pkg/agent/tools/limits` and `pkg/agent/tools/permissions` and the path to get there.

---

## 1. Summary

### Problems

1. **Checks are entangled with accounting.** `limits.Policy` holds mutable invocation counters (`invocationID`, `toolCalls`, `toolOutputTokens`) next to its immutable rule set, and therefore owns a `sync.Mutex`. A check that only needs to compare numbers against a limit mutates state and locks to do it.
2. **Checks are entangled with persistence.** `Policy` also carries a `SessionFetcher`, whose whole purpose is to call `session.Service.Get` from inside a callback so the policy can reload the entire conversation history and re-derive usage by scanning every event, on every check.
3. **The policy object is an amalgam.** Resolved configuration, session data access, per-invocation counters, limit enforcement, response shaping, tokenizer invocation, and error formatting all live on one pointer that is passed into tools, callbacks, and context injection.
4. **Failure modes are inconsistent.** Limit violations are sometimes returned as `error`, sometimes as a `map[string]any{"status":"error"}` replacement result, sometimes as a synthetic `LLMResponse`. A failed history lookup is silently converted to "zero usage", so "nothing has happened" and "we could not tell" are indistinguishable.
5. **Permissions carry the same shape of baggage.** `permissions.Policy` is closer to stateless, but its API still returns formulaic `map[string]any` results and mutates `args` in place (`GuardToolCall`), which blurs "check" and "effect".

### Goals

- **Limits and permissions are checks.** They are pure functions of `(resolved rules, current inputs)`. No mutable fields, no mutexes, no database access, no session handle, no history scans.
- **Accounting is a separate, explicit concern** with a single owner, updated once per accepted transition, and supplied to checks as plain values.
- **Limit violations and permission denials are handled like errors and interrupts** — through the existing result/status vocabulary, not through bespoke return shapes invented inside the policy package.
- **Net deletion.** The result should remove significantly more code than it adds. `sessionUsage`, `eventUsage`, the fetcher, the lock, `beginInvocation`, and the `Policy` mutability all disappear.

### Non-goals

- Changing the CUE schemas (`schemas/agentic/agent.cue`) or the configuration surface. The limit families and guidance stay as they are.
- Choosing a new storage format for usage. Accounting state is in-memory bookkeeping over the events already persisted.
- Changing how tokens are counted (local codec vs. HTTP tokenizer). Out of scope, though the split proposed here makes room for revisiting it later.

---

## 2. Background (read this first)

The rest of the document assumes the following, all of which applies to the coding agent under `pkg/agent/`.

### 2.1 The agent loop

`veg` runs a coding agent on top of Google ADK. One user prompt becomes one **invocation**:

1. The runtime (`pkg/agent/runtime`) prepares the session and constructs a fresh agent (`BuildAgentWithSystemPrompt` in `pkg/agent/agents/cue.go`) with callbacks wired in.
2. ADK's `runner.Run` appends the user message to the session and calls the agent.
3. The agent calls the model. The model may request tool calls. ADK runs the tools and feeds the results back to the model, repeating until the model finishes.
4. Every step emits **events** into the session. A session is the whole conversation across many invocations; an invocation is one turn.

### 2.2 Callbacks and tools

veg hooks into the loop at fixed points, each implemented as a function in `addCallbacks` (`pkg/agent/agents/cue.go:335`):

| Hook | When | What veg does there today |
| --- | --- | --- |
| `BeforeAgent` | once, before the agent starts | `limitPolicy.CheckSession` — admission check on turns/tokens |
| `BeforeModel` | before each model call | `injectProjectContext` — injects file contents as synthetic tool events |
| `AfterModel` | when a complete model response arrives | `limitPolicy.GuardModelResponse` — drops excess tool calls, truncates parts |
| `BeforeTool` | before a tool runs | `permissions.GuardToolCall`, `limits.GuardToolCall`, `limits.GuardBatchArgs` |
| `AfterTool` | after a tool returns | `permissions.MergeFilteredResults`, `limits.GuardToolResult` |

Each hook receives an `agent.Context` (a wrapper over the invocation context). The wrapper deliberately returns `nil` from `ctx.Session()` (`adk/agent/callback_context_wrapper.go:125`), so callbacks cannot reach the session object directly. This single fact is what produced most of the mess described below.

### 2.3 Tools

Tools are real Go functions with a typed input and output (e.g. `FilesysRead`, `Exec` in `pkg/agent/tools/filesys` and `pkg/agent/tools/exec`). A tool call is where side effects happen: reading files, running scripts, writing files.

### 2.4 What limits are

Limits are configured in CUE (`schemas/agentic/agent.cue`) and resolved by `config.ResolveLimits` / `config.ResolveGuidance` (`pkg/agent/config/limits.go:110`, `:113`). They come in four families:

| Family | What it bounds | Where it is enforced |
| --- | --- | --- |
| `session.limits` | total turns, steps, output tokens, tool call pairs over the whole session | admission, model response |
| `session.turn` | the same, but for one invocation | admission, model response, tool result |
| `session.event` | a single event: max tool calls in one response, max size of one part | model response, tool result |
| `tools` (+ selector rules) | per-tool batch size, per-tool call count, per-tool output size | tool call, tool result |

A `-1` limit means unlimited; `nil` inherits a default. Guidance is a free-text suffix appended to the notice when a limit is hit.

### 2.5 What permissions are

Permissions are a pattern-based policy over tool resources (file paths for `fs_*`, shell commands/features for `exec`). `pkg/agent/tools/permissions` compiles them into per-selector rules with regexes or globs, and answers questions like "may this tool touch this path" and "filter denied entries out of this result".

### 2.6 What "accounting" means here

To enforce a cumulative limit (e.g. `turn.maxOutputTokens: 62500`), something must know how many tokens have been used so far. That "something" is accounting. It is inherently stateful: usage accumulates as the session progresses. The question this document answers is **where that state lives and who updates it** — and the answer is explicitly *not* the policy object.

---

## 3. What exists today

### 3.1 The `limits.Policy` object

`pkg/agent/tools/limits/limits.go:50`:

```go
type Policy struct {
	config    config.Limits        // resolved, immutable
	guidance  config.Guidance      // resolved, immutable
	tokens    Truncator            // tokenizer, immutable after Compile
	sessions  SessionFetcher       // data access injected into a check
	selectors map[string]*selector // resolved, immutable

	mu               sync.Mutex   // guards the fields below
	invocationID     string        // mutable
	toolCalls        int           // mutable
	toolOutputTokens int           // mutable
}
```

Five immutable fields (the actual rules), one data-access closure, and three mutable counters plus a mutex to protect them. Every method on `*Policy` can touch any of these.

### 3.2 The `SessionFetcher`

`pkg/agent/tools/limits/limits.go:67-86`:

```go
type SessionFetcher func(ctx agent.Context) session.Session

func SessionServiceFetcher(svc session.Service) SessionFetcher { ... svc.Get(...) ... }
```

Wired in `agents.compileLimits` (`pkg/agent/agents/cue.go:229`): every policy created for an agent gets a fetcher over `sess.Service`. The fetcher exists only because `ctx.Session()` is `nil` in callbacks. Its `Get` call re-reads the session row, all event rows, app state, and user state from the database, decodes every event, and replaces the in-memory canonical session — then returns it so the policy can clone the event slice and walk all of it. A lookup failure is folded into `nil`, which the policy treats as "empty history".

### 3.3 `sessionUsage` — recomputing everything from history

`pkg/agent/tools/limits/limits.go:346-378`. Every call to `CheckSession`, `GuardModelResponse`, or `GuardToolResult` runs this scan:

```text
for each non-partial event in the entire session:
  - if event is from the current invocation and not the user message -> accumulate turn usage
  - if event is a user text event -> count a session turn (dedup by invocation ID)
  - if event is not a user event -> accumulate session usage
  - per part: function call -> pending request; function response -> one completed pair; else -> one step
  - if UsageMetadata present -> add candidates + thoughts tokens
```

It produces `turns`, and for both session and turn: `steps`, `calls`, `requests`, `outputTokens`. That is: every limit decision re-derives the full history of the session from scratch. The result of the scan is then combined with a `current` delta computed from the payload at hand.

### 3.4 Tool counters — a second, parallel accounting

`GuardToolCall` (`limits.go:258`) increments `Policy.toolCalls` and enforces `turn.maxToolCalls` / per-tool call limits. `GuardToolResult` (`limits.go:282`) tokenizes the result, checks it against `event.maxOutputTokens` and a "remaining turn budget" computed as `turn.maxOutputTokens - sessionUsage().turn.outputTokens - Policy.toolOutputTokens`, truncates if needed, and adds the charged amount to `Policy.toolOutputTokens`. `beginInvocation` (`limits.go:524`) resets the counters when `ctx.InvocationID()` changes — called from both `CheckSession` and `GuardToolResult`, with `GuardToolCall` doing its own copy of the same reset logic under the lock.

So usage is tracked **twice**: once by rescanning history (for model output), once by mutable counters on the policy (for tool output), and the two are subtracted from each other in the budget formula even though they are measured by different authorities (provider usage metadata vs. a tokenizer over JSON-encoded results).

### 3.5 Result shapes invented inside the package

- `CheckSession` returns `error`; the `BeforeAgent` callback turns it into a model text message.
- `GuardModelResponse` returns a replacement `*model.LLMResponse`, either a `limitResponse("...")` whose `Content` is the notice text and which stops the turn, or a mutated copy of the response with parts dropped/truncated.
- `GuardToolCall` / `GuardBatchArgs` / `GuardToolResult` return `map[string]any` blobs like `{"status":"error","error":"..."}` or `{"content":...,"truncated":true,"note":...}` that the caller passes straight back to ADK as the tool result.

Meanwhile, tools already have a typed result vocabulary: `ExecResult.Status` includes `ok`, `error`, `not_run`, `running`, `interrupted`, and tool handlers return `(Result, error)`. Limit violations do not use any of it consistently.

### 3.6 Permissions

`pkg/agent/tools/permissions/permissions.go`: `Compile` builds `selectors` (patterns + compiled regexes), `features`, `enforceFS`. It has **no mutable state and no lock** — it is already the shape limits should have. Its remaining rough edges:

- `GuardToolCall(toolName, args)` both checks and mutates `args` in place (filters the `requests` array).
- Its violation return type is `map[string]any` with a `Denial(...)` helper.
- `MergeFilteredResults(toolName, args, result)` mutates `result` in place and is called from the `AfterTool` callback even when no filtering is configured.

### 3.7 What this costs, concretely

One invocation with an admission check, two model responses and one tool result performs four full session reloads from the database, four full event scans, and a handful of counter mutations under a lock, just to compare a few integers against a few others. The code paths, and the tests that pin them (`limits_test.go` has tests for fetcher degradation, wrapped callback contexts, and lock scoping), exist to support that structure, not to support limit enforcement itself.

---

## 4. The core problem in one sentence

**A check was given an object that owns state and a data source, so it started using both — when a check is a function of (rules, inputs) and nothing else.**

Three distinct concerns were collapsed into `limits.Policy`:

1. **Rules** — resolved configuration, selectors, guidance, tokenizer. Genuinely belongs to a compiled limits object. Immutable.
2. **Accounting** — how much has been used in this session / this invocation; how many tool calls, how many tokens. Stateful, mutable, has a lifecycle. Does **not** belong to a check.
3. **Data access** — loading the session to get events. Belongs to session persistence. A check should never trigger a database read.

The `SessionFetcher` is the symptom of #3; `Policy.mu` and the counters are the symptom of #2; the fact that `Policy` is a pointer passed into tools and callbacks and context injection is the symptom of the amalgamation.

---

## 5. The proposed design

### 5.1 `limits` becomes an immutable rule set

Replace `Policy` with a value that holds only what `Compile` produces:

```go
// in pkg/agent/tools/limits

// Compiled is a validated, immutable limit rule set. Every check is a pure
// function of this value and the inputs passed to it.
type Compiled struct {
	config    config.Limits
	guidance  config.Guidance
	tokens    Truncator
	selectors map[string]*selector
}

func Compile(l config.Limits, guidance config.Guidance, tokens Truncator) (*Compiled, error)
```

No `SessionFetcher`, no counters, no mutex, no `beginInvocation`, no `sessionUsage`, no `eventUsage`, no `agent.Context` parameter anywhere in the package. Methods that currently take `ctx agent.Context` take `context.Context` only where a tokenizer call needs it.

What stays on `*Compiled` (all pure):

```go
func (c *Compiled) BatchSize(tool string, n int) int
func (c *Compiled) CheckBatch(tool string, n int) error
func (c *Compiled) LimitItemOutput(ctx context.Context, tool, output string) OutputResult
```

These are tool-local: they depend only on the rules and the single call/result at hand. They are used from tools (`filesys`, `exec`) and context injection exactly as they are today, with the same call sites.

Note: `nil`-tolerant receivers can go too. `Compile` always returns a usable value; callers that pass `nil` today (`injectProjectContext(ctx, nil, ...)` in tests) get a zero-value/no-limits `Compiled` or a small guard, and the tests simplify accordingly.

### 5.2 Usage is a plain value, computed by its owner, passed to checks

The cumulative facts a check compares against are a small struct:

```go
// in pkg/agent/tools/limits

// Usage is a snapshot of accumulated activity, supplied by whoever owns
// accounting. Checks read it; they never produce or mutate it.
type Usage struct {
	Turns        int
	Steps        int
	Calls        int
	OutputTokens int
}
```

The check functions become pure comparisons:

```go
func (c *Compiled) CheckAdmission(sample Sample, session, turn Usage) error
func (c *Compiled) CheckModelResponse(sample Sample, session, turn Usage, resp *model.LLMResponse) *model.LLMResponse
func (c *Compiled) CheckToolResult(sample Sample, turn Usage, tool, result ...) OutputResult
```

(Exact signatures are an implementation detail; the invariant is: rules + supplied usage + payload in, decision out. No session, no events, no context-derived session lookup.)

Where the usage numbers come from is now an explicit, separately owned concern — see 5.3.

### 5.3 Accounting gets one owner and one update point

Usage must be maintained by whoever sees every accepted transition. Two candidate owners, both legitimate:

**Option A — the session service.** The app owns `AppendEvent` (`pkg/agent/services/session/service.go:712`). Every persisted event passes through it: normal runner events, injected project context, interruption finalization, state deltas. The service already maintains the canonical in-memory session (`localSession`), already commits or rejects each event atomically, and already knows the event exactly. It can keep a `Usage` per session (and per invocation via `InvocationID`) and update it once, inside `appendEvent`, only after the commit succeeds.

**Option B — the runtime.** `executeAgent` (`pkg/agent/runtime/prompt_execution.go:131`) observes every non-partial event after the runner persists it. A small tracker there can fold each event into `Usage`. The catch is that direct writes (`injectProjectContext` appends two events itself; `finalizeInterruptedPartials` and `finalizeInterruptedCalls` append in `executePrompt`) also have to feed the tracker — solvable by routing all appends through a helper, but it means touching every write site.

Option A is the smaller change and has the stronger invariant: an event counts toward usage **if and only if** it was committed to the session. It also automatically covers injection and interruption paths without special cases. The recommendation is **Option A**, with the usage struct living in `pkg/agent/services/session` (or a tiny sibling package) and being read via a session-level accessor.

Details to pin down regardless of owner (they are behavioral contracts, not implementation choices):

- A new session starts at zero usage.
- `AppendEvent` success means the event is counted exactly once; failure means it is not counted.
- Turn membership is by `InvocationID`; a turn counter resets when a new invocation begins.
- The user's text event increments `Turns` (deduped per invocation) but not steps/output.
- A function call increments `Calls` only when its response arrives (the pair counts as one step, one call), preserving today's pairing semantics from `eventUsage`.
- Partial events are not counted until finalized into a non-partial event.
- A model response's output tokens come from `UsageMetadata` (candidates + thoughts) — already on the event.

Then the enforcement points become:

- **Admission (`BeforeAgent` / `CheckSession`):** read committed usage from the session (no `Get`, no scan, no fetch); compare `Turns`, `OutputTokens`. The handle is available because `PreparePrompt` already loaded the canonical session.
- **Model response (`AfterModel`):** read committed session and turn usage plus the supplied `Usage`; add the delta derived from the response (`resp.UsageMetadata`, its parts via the same one function that `AppendEvent` uses); decide. The result then lands in the session and increments usage in the same way any other response does — counted once, on commit, not here.
- **Tool result (`AfterTool`):** shape the result locally against `event.maxOutputTokens` and a remaining turn budget passed in as a number. No history access. Charging tool-output tokens to the turn budget is the accounting owner's job, not the check's.

### 5.4 `Policy` goes away

After 5.1–5.3 there is nothing left to keep in a `Policy`:

- configuration → `Compiled` (immutable, module-scoped, created once per agent)
- mutable counters → accounting (owned by the session service)
- session access → gone (no fetcher, no `ctx.Session()` use)
- `guard*` methods → pure functions taking `Usage`

`compileLimits` in `pkg/agent/agents/cue.go` reduces to `limits.Compile(resolvedLimits, resolvedGuidance, limits.Tokenizer())` — no `sess` parameter, no fetcher. `buildTools`, `addCallbacks`, and `injectProjectContext` keep receiving the `*limits.Compiled` where they need rules, but nothing in it changes at runtime.

### 5.5 Permissions get the same treatment

`permissions.Policy` is already the right shape (immutable after `Compile`, no lock, no state). Changes to align it:

1. **Rename/retire the "guard" terminology** — see 5.6.
2. **Separate checking from mutating `args`.** `GuardToolCall` currently filters the `requests` array in place. Split into a pure query ("what is the decision for this request?") and an explicit filtering step the callback applies to `args`, or return filtered args rather than mutate.
3. **`MergeFilteredResults`** should not be called unconditionally; it is a no-op unless the tool's policy has filter rules. Have the callback check `HasFilterRules()` first and only then apply.
4. **Return typed decisions, not maps.** `Decision` already exists; callers (the callbacks, `exec`) turn a denial into whatever the tool result vocabulary wants.

### 5.6 Limit violations and permission denials behave like errors and interrupts

This is the second big simplification. Today a limit hit can be: an `error` (batch check), a `map[string]any{"status":"error"}` (tool call), a replacement `LLMResponse` with notice text (model response), or a truncated result with a `note` (tool result). A permission denial is another map shape with `"permission":"denied"`. Meanwhile the tools already have a status vocabulary (`ExecResult.Status`, `ExecResults.Status`) and the runtime already distinguishes completed, failed, and interrupted.

The target:

- **A check returns a decision/error, not a result payload.** `limits/Compiled` and `permissions` return `error` (or a typed `Decision`). The callback or tool decides how to surface it, in the same way it surfaces any other failure or interruption.
- **In the tool layer**, a denied/over-limit call produces a normal tool error/result with the existing status fields (`status: "error"` or `"denied"` as appropriate), identical in shape to a runtime failure or an interrupted batch. The model sees the same kind of message it sees when a tool fails for any other reason; the `notice()` string (with guidance) is just the error message.
- **In the model-response layer**, a limit that should stop the turn returns the existing terminal response shape (`TurnComplete: true` with the notice as text) — a normal way the loop already stops.
- **No silent degradation.** Because checks no longer load history, the "failed lookup == empty history" bug vanishes. Accounting is in memory; if it is missing, that is a programming/state error visible at the accounting boundary, not a silent zero.
- **One place formats notices.** `notice()` and `customGuidance()` stay in the limits package, pure, but are used to produce error text, not embedded inside three different return shapes.

### 5.7 What the callbacks look like afterwards

`addCallbacks` keeps the same five hooks, but each becomes a short adapter:

```text
BeforeAgent:  usage := accounting.SessionUsage(handle); checkAdmission(usage) -> notice or nil
BeforeModel:  injectProjectContext(...)                               (unchanged; keeps its own Get for appends)
AfterModel:   usage := accounting.Snapshot(handle); pure check + shape
BeforeTool:   decision := permissions.Authorize(...) / pure call-count check -> error or nil
AfterTool:    shape result locally; no accounting mutation here
```

`injectProjectContext`'s own `sess.Service.Get` (`pkg/agent/agents/context.go:103`) is a separate issue: it exists because the callback lacks the canonical session handle. Retaining the canonical handle on `agents.Session` (which `PreparePrompt` already has at `pkg/agent/runtime/handlers/common/chat.go:64`) removes that `Get` too, but it is not required to delete the limits fetcher.

---

## 6. Deletions vs. additions

Expected removals:

| Deletion | Location |
| --- | --- |
| `type Policy` with its mutable fields | `pkg/agent/tools/limits/limits.go:50-61` |
| `SessionFetcher`, `SessionServiceFetcher` | `limits.go:67-86` |
| `sessionEvents` | `limits.go:382` |
| `sessionUsage`, `eventUsage` scan | `limits.go:346-425` (moves to accounting as a single-event fold) |
| `beginInvocation`, `callWithinTurn`, `Policy.mu`, `toolCalls`, `toolOutputTokens` gating | `limits.go:57-60, 264, 286, 302, 319-331, 488, 524` |
| fetcher wiring in `compileLimits` | `pkg/agent/agents/cue.go:229-235` |
| guard-returns-map plumbing in callbacks | `cue.go:380-417` |
| fetcher/lock/wrapper tests | `limits_test.go` (the fetcher suites, `TestGuardToolResultScansSessionOutsidePolicyLock`, `TestCheckSessionSeesHistoryThroughCallbackWrapper`, etc.) and `permissions_test.go:59` |
| `permissions` in-place mutation of `args`/`result` | `permissions.go:305, 359` |

Expected additions:

- An accounting struct + one fold function (event → usage delta), owned by the session service (or runtime), ~100-150 lines with tests.
- Pure check functions on `*limits.Compiled` taking `Usage`.
- A `Usage` accessor on the session.

Tell-tale sign the change succeeded: `pkg/agent/tools/limits` ends up with no `sync` import, no `session.Service` reference, no `agent.Context` in its exported API, and a test file that only constructs rules and asserts decisions.

---

## 7. Migration order

Each step is independently testable and reduces code before the next.

1. **Extract accounting from history scanning.** Add the per-event fold function and its usage struct, with table-driven tests matching today's `eventUsage` semantics (turn dedup, call/response pairing, partial skipping, metadata tokens). No behavior change yet.
2. **Move accounting to the session service.** Initialize usage on session create/load; fold on successful `AppendEvent`; expose a snapshot. Verify via tests that replay the same events as today's scan.
3. **Convert limit checks to pure functions.** Replace `Policy` methods with `*Compiled` functions taking `Usage`. Delete the fetcher and the scan. Rewrite `limits_test.go` around supplied usage.
4. **Rewire callbacks and tools.** Callbacks read usage from the session handle and pass it in; `Compiled` replaces `Policy` in `buildTools`, `addCallbacks`, `injectProjectContext`, `filesys`, `exec`. Delete `compileLimits`'s `sess` parameter. Fix `injectProjectContext` to use the retained handle (optional but natural here).
5. **Normalize result shapes.** Move limit/permission failures onto the tool/error/interrupt vocabulary; drop `map[string]any` guard returns.
6. **Clean up permissions.** No in-place mutation of `args`; conditional `MergeFilteredResults`; typed decisions out.

After step 4 the `SessionFetcher` concept is gone. Steps 5–6 are cleanup that removes the remaining clanker slop.

---

## 8. Behavioral invariants to keep

These are currently encoded in the scan/guard logic and its tests; the new design must preserve them (and can test them more directly):

- First prompt under `maxTurns: 1` is admitted; the second is rejected (the user event is appended before `BeforeAgent` on the ordinary runner path).
- A function call and its response count as one step and one completed call.
- A non-partial model response contributes its provider metadata (candidates + thoughts) before it is committed; after commit it is in committed usage and must not be counted again.
- A truncated tool result charges the retained token count, not the original.
- User-role events (state deltas, user text) do not count as steps; only user text events start turns.
- Partials are excluded until finalized.
- Injection and interruption finalization follow the same accounting definition as normal events.

---

## 9. Open questions

1. **Accounting owner: session service vs. runtime.** Recommended: session service (Option A). The runtime option costs less in package coupling but requires touching every direct-append site.
2. **Where does the per-invocation (turn) counter reset live?** It becomes an accounting concern keyed by `InvocationID`; the natural place is the same owner, reset on first event of a new invocation.
3. **Per-turn tool-output budget semantics.** Today the remaining turn budget subtracts locally tokenized tool output from provider-reported model output. Should those share one budget, or should tool-result shaping be bounded only by `event.maxOutputTokens` with its own turn-scoped counter? The new separation makes either easy; pick one and document it.
4. **ADK patch.** Forwarding `ctx.Session()` through the callback/tool wrapper (`adk/agent/callback_context_wrapper.go:125`, `tool_context_wrapper.go:123`) removes the need to retain handles manually. Useful, optional, and independent of the accounting ownership decision.
5. **Canonical session handle on `agents.Session`.** Needed to remove the `Get` in `injectProjectContext` and to let callbacks reach the accounting snapshot. Low-risk addition; decide whether to do it in this pass or separately.
