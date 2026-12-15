# Session and tool limits: stateless checks, centralized outcomes

This document proposes how the agent's limit and permission policies should be structured. It argues that limits and permissions are the same kind of thing — small, pure, idempotent validation checks — and that none of the consequences of a check (accounting, truncation, dropping work, denying or interrupting a call, persistence) belong at the point where the check runs. Those effects belong in one component higher up. The document covers the current state, the problems, the target design, and a migration path; it is written to be readable without prior knowledge of the codebase.

Document structure:

- **1. Summary** — the problems, the goals, and the non-goals in one place.
- **2. Background** — the agent loop, callbacks, tools, limits, permissions, and accounting, introduced from scratch.
- **3. What exists today** — the `limits.Policy` object, the `SessionFetcher`, the history scan, the parallel tool counters, the mixed result shapes, and permissions.
- **4. The core problems** — checks entangled with state and with history; checks doing effects; inconsistent handling of error/interrupt/limit/permission outcomes.
- **5. The proposed design** — pure checks scoped to their own level; one higher-level component that decides accounting, resolution, and persistence; immutable compiled rules; `Policy` removed; permissions unified with limits.
- **6. Deletions vs. additions** — what goes away and what replaces it, with an expected net reduction.
- **7. Migration order** — six independently testable steps.
- **8. Behavioral invariants** — the semantics that must survive the rewrite.
- **9. Open questions** — the decisions still to make.

---

## 1. Summary

### Problems

1. **Checks are entangled with accounting.** `limits.Policy` holds mutable invocation counters (`invocationID`, `toolCalls`, `toolOutputTokens`) next to its immutable rule set, and therefore owns a `sync.Mutex`. A check that only needs to compare numbers against a limit mutates state and locks to do it.
2. **Checks are entangled with persistence.** `Policy` also carries a `SessionFetcher`, whose whole purpose is to call `session.Service.Get` from inside a callback so the policy can reload the entire conversation history and re-derive usage by scanning every event, on every check.
3. **Checks perform effects.** Limit and permission checks return replacement payloads, mutate argument maps, mutate result maps, and stop model responses all from inside the check function. The check and its consequence are the same code.
4. **Outcomes are handled inconsistently.** A limit hit or a permission denial can surface as an `error`, a `map[string]any{"status":"error"}`, a replacement `LLMResponse` with notice text, or a truncated result with a `note` — different from how the same runtime handles ordinary tool errors and interruptions, which already have a status vocabulary. A failed history lookup is silently converted to "zero usage".
5. **The policy object is an amalgam.** Resolved configuration, session data access, per-invocation counters, limit enforcement, response shaping, tokenizer invocation, and error formatting all live on one pointer that is passed into tools, callbacks, and context injection.
6. **Higher-level limits are checked in lower-level places.** A tool result callback reconstructs the whole session's usage to check a turn-level token budget; a model response check re-verifies tool call budgets that per-tool checks already cover. Each level re-checks what other levels own instead of assuming they do their job.

### Goals

- **Limits and permissions are checks.** Pure, idempotent, isolated functions of `(resolved rules, current inputs)`. No mutable fields, no mutexes, no database access, no session handle, no history scans, no effects. Closer to input validation than to enforcement.
- **Each level checks only its own scope.** A tool call check verifies tool/event-level limits and stops there. Session and turn checks assume individual calls and results handled themselves. No check re-derives another level's facts.
- **Outcomes are handled in one place.** Error, interrupt, limit, and permission are the same category of "this operation was refused or cut short". They are produced by the lower level as a decision, and their consequences are applied by one higher-level component that also owns accounting, resolution, and persistence — the session service's `AppendEvent` boundary or its equivalent.
- **Accounting is a separate concern** with a single owner, updated once per accepted transition, supplied to checks as plain values.
- **Net deletion.** The result should remove significantly more code than it adds. `sessionUsage`, `eventUsage`, the fetcher, the lock, `beginInvocation`, the `Policy` mutability, and the wrapper of effects around checks all disappear.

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

Tools are real Go functions with a typed input and output (e.g. `FilesysRead`, `Exec` in `pkg/agent/tools/filesys` and `pkg/agent/tools/exec`). A tool call is where side effects happen: reading files, running scripts, writing files. Tools already model outcomes with a status vocabulary: `ExecResult.Status` includes `ok`, `error`, `not_run`, `running`, `interrupted`, and handlers return `(Result, error)`.

<!-- I would like to add vocab for limits and permissions too -->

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

Permissions are a pattern-based policy over tool resources (file paths for `fs_*`, shell commands/features for `exec`). `pkg/agent/tools/permissions` compiles them into per-selector rules with regexes or globs, and answers questions like "may this tool touch this path" and "filter denied entries out of this result". They are a policy of exactly the same kind as limits: a configured rule set plus a question about a specific input.

### 2.6 What accounting means here

To enforce a cumulative limit (e.g. `turn.maxOutputTokens: 62500`), something must know how many tokens have been used so far. That "something" is accounting. It is inherently stateful: usage accumulates as the session progresses. The question this document answers is **where that state lives and who updates it** — and the answer is explicitly *not* the policy object.

---

## 3. What exists today

### 3.1 The `limits.Policy` object

`pkg/agent/tools/limits/limits.go:50`:

```go
type Policy struct {
	config    config.Limits         // resolved, immutable
	guidance  config.Guidance       // resolved, immutable
	tokens    Truncator             // tokenizer, immutable after Compile
	sessions  SessionFetcher        // data access injected into a check
	selectors map[string]*selector  // resolved, immutable

	mu               sync.Mutex    // guards the fields below
	invocationID     string         // mutable
	toolCalls        int            // mutable
	toolOutputTokens int            // mutable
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

Meanwhile, tools already have a typed result vocabulary (`ok`, `error`, `not_run`, `interrupted`), and the runtime already distinguishes completed, failed, and interrupted work. Limit violations do not use any of it consistently.

### 3.6 Permissions

`pkg/agent/tools/permissions/permissions.go`: `Compile` builds `selectors` (patterns + compiled regexes), `features`, `enforceFS`. It has **no mutable state and no lock** — it is already the shape limits should have. Its remaining rough edges show the same entanglement:

- `GuardToolCall(toolName, args)` both checks and mutates `args` in place (filters the `requests` array).
- Its violation return type is `map[string]any` with a `Denial(...)` helper.
- `MergeFilteredResults(toolName, args, result)` mutates `result` in place and is called from the `AfterTool` callback even when no filtering is configured.

### 3.7 What this costs, concretely

One invocation with an admission check, two model responses and one tool result performs four full session reloads from the database, four full event scans, and a handful of counter mutations under a lock, just to compare a few integers against a few others. The code paths, and the tests that pin them (`limits_test.go` has tests for fetcher degradation, wrapped callback contexts, and lock scoping), exist to support that structure, not to support limit enforcement itself.

---

## 4. The core problems

### 4.1 A check was given state and a data source

Three distinct concerns were collapsed into `limits.Policy`:

1. **Rules** — resolved configuration, selectors, guidance, tokenizer. Genuinely belongs to a compiled limits object. Immutable.
2. **Accounting** — how much has been used in this session / this invocation; how many tool calls, how many tokens. Stateful, mutable, has a lifecycle. Does **not** belong to a check.
3. **Data access** — loading the session to get events. Belongs to session persistence. A check should never trigger a database read.

The `SessionFetcher` is the symptom of #3; `Policy.mu` and the counters are the symptom of #2; the fact that `Policy` is a pointer passed into tools and callbacks and context injection is the symptom of the amalgamation.

### 4.2 A check was given effects

A pure check would answer one question and return a verdict. Today the guard functions also *do things*: they replace the model response, drop function calls, truncate output, prepend notices, rewrite argument maps, merge filtered results, and bump counters. Because the check performs its own consequence:

- The consequence is implemented per-check, in a different shape each time.
- The check cannot be idempotent — running it twice changes the outcome.
- The consequence runs wherever the check runs, so accounting, persistence, and history access leak into it.
- Error, interruption, limit, and permission are four unrelated code paths and four unrelated result formats, though operationally they are one thing: *this operation was refused or cut short, and here is why*.

### 4.3 Checks re-check other levels

Because there is no ownership boundary per level, each check reaches across levels: `GuardToolResult` loads session history to compute a turn budget; `GuardModelResponse` re-checks session/turn/tool-call budgets using the full scan; `GuardToolCall` counts calls across the invocation in a policy-held counter. Nothing can assume that the layer below or above already did its job, so every layer does everything.

### 4.4 The shape we want

**Checks are validation. Outcomes have one owner.** A check is a small function: rules + this input → verdict. Nothing is mutated, nothing is fetched, nothing is persisted, nothing is shaped. The verdict — error, interrupt, limit, permission denial — travels up to a single component that owns what happens next: accounting, resolution, effect, and persistence.

---

## 5. The proposed design

<!-- (human)

Can we work in permissions, so it's all one thing, or would that be re-tangling things that do actually work a bit differently and should remain separate?

I'm not against changing the shape of the config/cue, it is still very early for both policy types.
Treating and handling them together would also generally reduce cognitive load on humans and bots.

Regardless the decision, we should make it clear before implementation.
 -->

### 5.1 `limits` becomes an immutable rule set

Replace `Policy` with a value that holds only what `Compile` produces:

```go
// in pkg/agent/tools/limits

// Compiled is a validated, immutable limit rule set. Every check is a pure
// function of this value and the inputs passed to it.
type Compiled struct {
	config    config.Limits     // (human): should this field be 'limit'?
	guidance  config.Guidance
	tokens    Truncator         // (human): should this field be 'truncator'?
	selectors map[string]*selector
}

func Compile(l config.Limits, guidance config.Guidance, tokens Truncator) (*Compiled, error)
```

No `SessionFetcher`, no counters, no mutex, no `beginInvocation`, no `sessionUsage`, no `eventUsage`, and no `agent.Context` parameter anywhere in the package. Methods that need a context for a tokenizer call take `context.Context` only.

What stays on `*Compiled` (all pure):

```go
func (c *Compiled) BatchSize(tool string, n int) int
func (c *Compiled) CheckBatch(tool string, n int) error
func (c *Compiled) LimitItemOutput(ctx context.Context, tool, output string) OutputResult
```

These are tool-local: they depend only on the rules and the single call/result at hand. They are used from tools (`filesys`, `exec`) and context injection exactly as they are today, with the same call sites. `nil`-tolerant receivers can go too; `Compile` always returns a usable value.

### 5.2 Checks are pure, idempotent, input validation

The cumulative checks become plain comparisons over supplied numbers. Usage is a small value that the caller already has:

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

The checks become pure functions: rules + supplied usage + this payload → verdict. No session, no events, no context-derived session lookup. Running the same check twice with the same inputs gives the same answer and changes nothing.

### 5.3 Each check covers only its own level

Only part of a policy needs to be checked at a time. Each check is scoped to the level it runs at and assumes the other levels handle themselves:

| Level | Check | Limits in scope | Assumes |
| --- | --- | --- | --- |
| invocation admission | `CheckSession` | `session.limits`, `session.turn` | nothing has run yet in this invocation |
| model response | `CheckModelResponse` | `session.*`, `turn.*`, `event.maxToolCalls`, event output size | each tool call and tool result has already been checked when it ran |
| tool call | `CheckToolCall` | `tools.*` (selector limits), `event.maxBatchSize` | the model response that requested it was already checked |
| tool result | `CheckToolResult` | `event.maxOutputTokens`, the tool's own output size | the call was already authorized; higher-level token budgets are handled where usage is applied |

A tool call check does not inspect session or turn limits. A session/turn check does not re-verify individual tool calls. A tool result check does not rebuild a session-wide budget to decide how big this one result may be — the remaining budget arrives as a number, or the decision is made at the level that owns usage.

### 5.4 One higher-level component owns outcomes, accounting, resolution, and persistence

Error, interrupt, limit, and permission are the same category of event: a request from the lower level to refuse, stop, or trim an operation. Today they are four paths with four shapes. The target is one path:

- **Lower levels return the verdict, not the result.** A check returns an error, or a typed decision (permit / deny / trim-to-N / stop), and applies nothing. Tool calls return a limit or permission refusal the same way a tool returns an error or an interrupted batch: as an outcome, not as a pre-shaped payload.
- **One component applies outcomes.** A single owner higher up decides what a refusal means and performs the effect: record it in accounting, resolve/deny/trim, produce the final result or terminal event, and persist it. The natural boundary is the session service's `AppendEvent` (`pkg/agent/services/session/service.go:712`) or a thin outcome handler beside it: every event already passes through it, it already commits or rejects atomically, it already maintains the canonical in-memory session, and it already holds the event exactly.
- **Accounting lives with that owner.** Usage is initialized at session create/load, updated once per accepted event (only after the commit succeeds), and read back as `Usage`. This automatically covers normal runner events, injected project context, and interruption finalization — no special cases in the checks.
- **Resolution and persistence are decided there too.** Whether a truncated result replaces the original, whether excess calls are dropped before execution, whether a denial becomes a tool error in the transcript, and when the turn stops are decisions of the outcome owner, not of the validator.

This gives one consistent lifecycle for everything that is not a normal success: the operation produced an outcome; the owner resolves it, accounts for it, and persists it. As a result:

- Checks can be written and tested as table-driven validation: rules + input → verdict.
- Accounting has one update point and can be reasoned about (exactly-once, committed-or-not).
- There is no "failed history load == zero usage" case, because checks no longer load history at all.

Behavioral contracts the owner must satisfy:

- A new session starts at zero usage.
- `AppendEvent` success means the event is counted exactly once; failure means it is not counted.
- Turn membership is by `InvocationID`; a turn counter resets when a new invocation begins.
- The user's text event increments `Turns` (deduped per invocation) but not steps/output.
- A function call increments `Calls` only when its response arrives (the pair counts as one step, one call).
- Partial events are not counted until finalized into a non-partial event.
- Model output tokens come from `UsageMetadata` (candidates + thoughts) on the event.

### 5.5 Limits and permissions are the same kind of policy

Permissions (`pkg/agent/tools/permissions`) are already stateless after `Compile`. Align them with limits so "policy" means one thing throughout:

1. **Pure checks, no mutation.** Split `GuardToolCall` into a pure query ("what is the decision for this request?") and an explicit filtering step applied by the outcome owner. No in-place mutation of `args`.
2. **Return typed decisions.** `Decision` already exists; callers turn a denial into the same outcome vocabulary limits use. Drop `map[string]any` returns and the `Denial` helper that formats them.
3. **No unconditional effects.** `MergeFilteredResults` is a no-op unless the tool's policy has filter rules; the caller checks `HasFilterRules()` first. It mutates `result` in place today; return filtered data instead.

After this, `permissions` and `limits` expose the same shape: `Compile(config) (*Rules, error)` and pure `Check*(input) Verdict` functions, with all consequences applied by the shared outcome owner.

### 5.6 `Policy` goes away

After 5.1–5.5 there is nothing left to keep in a `Policy`:

- configuration → `Compiled` (immutable, created once per agent)
- mutable counters → accounting (owned by the outcome owner)
- session access → gone (no fetcher, no `ctx.Session()` use)
- `guard*` methods → pure checks taking `Usage`

`compileLimits` in `pkg/agent/agents/cue.go` reduces to `limits.Compile(resolvedLimits, resolvedGuidance, limits.Tokenizer())` — no `sess` parameter, no fetcher. `buildTools`, `addCallbacks`, and `injectProjectContext` keep receiving the `*limits.Compiled` where they need rules, but nothing in it changes at runtime.

`injectProjectContext`'s own `sess.Service.Get` (`pkg/agent/agents/context.go:103`) is a separate issue: it exists because the callback lacks the canonical session handle. Retaining the canonical handle on `agents.Session` (which `PreparePrompt` already has at `pkg/agent/runtime/handlers/common/chat.go:64`) removes that `Get` too, but it is not required to delete the limits fetcher.

### 5.7 What the callbacks look like afterwards

`addCallbacks` keeps the same five hooks, but each becomes a short adapter: check, then hand the verdict to the outcome owner.

```text
BeforeAgent:  usage := owner.SessionUsage(handle); admission check -> verdict
BeforeModel:  injectProjectContext(...)                       (unchanged; keeps its own Get for appends)
AfterModel:   check response against supplied usage -> verdict + trim/drop plan
BeforeTool:   permissions + call-count check -> verdict
AfterTool:    tool-result size check -> verdict
```

Every hook has the same structure: build the input, call the pure check, hand the verdict (and the payload the owner needs) to the component that resolves, accounts, and persists. No hook mutates state, fetches history, or formats a result.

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
| guard-returns-map plumbing and in-check shaping in callbacks | `cue.go:380-417` |
| fetcher/lock/wrapper tests | `limits_test.go` (the fetcher suites, `TestGuardToolResultScansSessionOutsidePolicyLock`, `TestCheckSessionSeesHistoryThroughCallbackWrapper`, etc.) and `permissions_test.go:59` |
| `permissions` in-place mutation of `args`/`result` | `permissions.go:305, 359` |

Expected additions:

- An outcome/accounting component at the session boundary: usage struct, one fold function (event → usage delta), and the resolution of outcomes (deny, trim, drop, stop) — a few hundred lines with tests, replacing the fetcher, scan, lock, and per-check shaping.
- Pure check functions on `*limits.Compiled` and `permissions` taking supplied values and returning verdicts.
- A `Usage` accessor on the session.

Tell-tale sign the change succeeded: `pkg/agent/tools/limits` ends up with no `sync` import, no `session.Service` reference, no `agent.Context` in its exported API, and a test file that only constructs rules, supplies numbers, and asserts verdicts.

---

## 7. Migration order

Each step is independently testable and reduces code before the next.

1. **Extract accounting from history scanning.** Add the per-event fold function and its `Usage` struct, with table-driven tests matching today's `eventUsage` semantics (turn dedup, call/response pairing, partial skipping, metadata tokens). No behavior change yet.
2. **Move accounting and outcome handling to the session boundary.** Initialize usage on session create/load; fold on successful `AppendEvent`; apply outcome effects (deny, trim, drop, stop) there; expose a snapshot. Verify via tests that replay the same events as today's scan.
3. **Convert limit and permission checks to pure functions.** Replace `Policy` methods with `*Compiled` / `*Rules` functions taking `Usage` and inputs; return verdicts. Delete the fetcher, the scan, the lock, and the in-check shaping. Rewrite `limits_test.go` around supplied usage.
4. **Rewire callbacks and tools.** Callbacks read usage from the session handle, call pure checks, and hand verdicts to the outcome owner; `Compiled` replaces `Policy` in `buildTools`, `addCallbacks`, `injectProjectContext`, `filesys`, `exec`. Delete `compileLimits`'s `sess` parameter. Fix `injectProjectContext` to use the retained handle (optional but natural here).
5. **Normalize result shapes.** Move limit and permission refusal onto the same error/interrupt vocabulary the tools and runtime already use; drop `map[string]any` guard returns and ad-hoc notices carrying result payloads.
6. **Clean up permissions.** No in-place mutation of `args`; conditional `MergeFilteredResults` returning data; typed decisions out.

After step 4 the `SessionFetcher` concept and the `Policy` object are gone. Steps 5–6 are cleanup that removes the remaining slop.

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

1. **Where exactly the outcome owner lives.** Recommended: at the session service boundary (`AppendEvent` plus a small outcome resolution step), since every event passes through it and it already owns canonical memory and atomic commit. The runtime event stream is the alternative, but it misses direct writes unless every append site is routed through a helper.

<!-- (human)
AppendEvent seems the natural point, it's where we make decisions about what to keep and discard, where we persist and decide what the client will eventually see as truth (after optimistic updates are settled)
-->

2. **Where the per-invocation (turn) counter reset lives.** It becomes an accounting concern keyed by `InvocationID`; the natural place is the same owner, reset on first event of a new invocation.

<!-- (human)
It seems like the intent of the limits may be unclear.
- Each is a per-* not accumulative
- The scope determines an amount of agglomeration
- but we don't want to limit numbers of reads or exec output across calls, only per
- we limit the individual tools as a whole through turn / message level scopes
 -->

3. **Per-turn tool-output budget semantics.** Today the remaining turn budget subtracts locally tokenized tool output from provider-reported model output. Should those share one budget, or should tool-result sizing be bounded only by `event.maxOutputTokens` with its own turn-scoped counter? The new separation makes either easy; pick one and document it.

<!-- (human)
- we really shouldn't need subtract anything from anything, this sounds like backwards handling
- I think this gets back to the point that you are inferring limit intent to be things I do not intend
- event may be a bad choice of word for scoping, what I really mean is that there are requests to the llm between tool calls, thinking, responding - where ADK can call multiple tools from a response (and veg van batch inside them for sequential) 
- each tool call has limits (and other policies) on output and batch size
- each batch element has to be checked for permissions, it's output should be bounded by the same limit, and after each has run, the tool call can check at the end how we want to trim them up for return to get the partial limit under the turn max (or maybe we cut each one off significantly? something I think should be configurable, sort of like guidance, peer spec nested as the same tree) - for now, let's take the first N tokens or N lines as available configuration options
-->


4. **ADK patch.** Forwarding `ctx.Session()` through the callback/tool wrapper (`adk/agent/callback_context_wrapper.go:125`, `tool_context_wrapper.go:123`) removes the need to retain handles manually. Useful, optional, and independent of the accounting ownership decision.

<!-- (human)
I would prefer not to patch. I assume this also means less code change?
-->


5. **Canonical session handle on `agents.Session`.** Needed to remove the `Get` in `injectProjectContext` and to let callbacks reach the accounting snapshot. Low-risk addition; decide whether to do it in this pass or separately.

<!-- (human)
Is this about not throwing away one of the session handles, so we don't need to Get the generic version to get to the real version?
-->
