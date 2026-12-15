# Session and tool policies: stateless checks, centralized outcomes

This document proposes how the agent's limit and permission policies should be structured. It argues that limits and permissions are the same kind of thing — small, pure, idempotent validation checks — and that none of the consequences of a check (accounting, truncation, dropping work, denying or interrupting a call, persistence) belong at the point where the check runs. Those effects belong in one component higher up. It also proposes consolidating `limits`, `permissions`, `guidance`, and `trim` into a single `pkg/agent/policy` package with one compiled rule set and one vocabulary of verdicts. The document covers the current state, the problems, the target design, and a migration path; it is written to be readable without prior knowledge of the codebase.

Document structure:

- **1. Summary** — the problems, the goals, and the non-goals in one place.
- **2. Background** — the agent loop, callbacks, tools, limits, permissions, and accounting, introduced from scratch.
- **3. What exists today** — the `limits.Policy` object, the `SessionFetcher`, the history scan, the parallel tool counters, the mixed result shapes, and permissions.
- **4. The core problems** — checks entangled with state and with history; checks doing effects; inconsistent handling of error/interrupt/limit/permission outcomes.
- **5. The proposed design** — one consolidated `pkg/agent/policy` package for limits, permissions, guidance, and trim; pure checks scoped to their own level; one higher-level component at `AppendEvent` that decides accounting, resolution, and persistence; immutable compiled rules; `Policy` removed as a stateful object.
- **6. Deletions vs. additions** — what goes away and what replaces it, with an expected net reduction.
- **7. Migration order** — independently testable steps, CUE first.
- **8. Behavioral invariants** — the semantics that must survive the rewrite.
- **9. Resolved decisions** — what the review settled.
- **10. Implementation notes** — the code that actually shipped: file map, verdict vocabulary, accounting semantics, and where the design's delegation of effects landed.
- **11. Actual implementation sequence** — the order the work really happened in, and why it differed from §7.

---

## 1. Summary

### Problems

1. **Checks are entangled with accounting.** `limits.Policy` holds mutable invocation counters (`invocationID`, `toolCalls`, `toolOutputTokens`) next to its immutable rule set, and therefore owns a `sync.Mutex`. A check that only needs to compare numbers against a limit mutates state and locks to do it.
2. **Checks are entangled with persistence.** `Policy` also carries a `SessionFetcher`, whose whole purpose is to call `session.Service.Get` from inside a callback so the policy can reload the entire conversation history and re-derive usage by scanning every event, on every check.
3. **Checks perform effects.** Limit and permission checks return replacement payloads, mutate argument maps, mutate result maps, and stop model responses all from inside the check function. The check and its consequence are the same code.
4. **Outcomes are handled inconsistently.** A limit hit or a permission denial can surface as an `error`, a `map[string]any{"status":"error"}`, a replacement `LLMResponse` with notice text, or a truncated result with a `note` — different from how the same runtime handles ordinary tool errors and interruptions, which already have a status vocabulary. A failed history lookup is silently converted to "zero usage".
5. **The policy objects are an amalgam.** Resolved configuration, session data access, per-invocation counters, limit enforcement, response shaping, tokenizer invocation, and error formatting all live on one pointer that is passed into tools, callbacks, and context injection. A second pointer (`permissions.Policy`) covers the same tools for a different question, with its own result shapes.
6. **Higher-level limits are checked in lower-level places.** A tool result callback reconstructs the whole session's usage to check a turn-level token budget; a model response check re-verifies tool call budgets that per-tool checks already cover. Each level re-checks what other levels own instead of assuming they do their job.
7. **Limit intent is misread.** The current code treats many limits as accumulating budgets to subtract from (a running "remaining turn tokens" figure mixing provider metadata and locally tokenized tool output). The intent is per-scope caps — per call, per batch element, per response, per invocation — combined only where a scope explicitly says so.

### Goals

- **Limits and permissions are checks.** Pure, idempotent, isolated functions of `(resolved rules, current inputs)`. No mutable fields, no mutexes, no database access, no session handle, no history scans, no effects. Closer to input validation than to enforcement.
- **One policy concept.** Limits and permissions are consolidated into one package with one compiled rule set and one vocabulary of verdicts, because they ask the same kind of question (is this input permitted under configured rules?) and differ only in what the rules talk about.
- **Each level checks only its own scope.** A tool call check verifies tool/step-level limits and permissions and stops there. Session and turn checks assume individual calls and results handled themselves. No check re-derives another level's facts.
- **Outcomes are handled in one place.** Error, interrupt, limit, and permission are the same category of "this operation was refused or cut short". They are produced by the lower level as a decision, and their consequences are applied by one higher-level component that also owns accounting, resolution, and persistence — at the session service's `AppendEvent` boundary.
- **Accounting is a separate concern** with a single owner, updated once per accepted transition, supplied to checks as plain values.
- **Per-scope limits mean per-scope checks.** No cross-scope subtraction of one measurement from another; each scope's numbers are its own. Aggregate turn/session caps are enforced by the owner at accept time, forgiving brief overage rather than pushing remaining-budget math into lower checks.
- **Code moved and was tested, not net deleted.** `sessionUsage`, `eventUsage`, the fetcher, the lock, `beginInvocation`, the `Policy` mutability, the second policy package, and the wrapper of effects around checks all disappear, but the accounting layer that did not exist before was added in their place: the branch came in at net +1244 lines. The broken structure was deleted; the honest claim is that complexity moved and is now covered by boundary tests.

### Non-goals

- Preserving the current separation of `limits` and `permissions` as distinct packages. The configuration surface may change; both are early enough that reshaping their CUE schemas is cheap (see §5.1).
- Patching ADK. The implementation should avoid modifying `.extern/adk`; handle retention on the veg side (see §5.8).
- Choosing a new storage format for usage. Accounting state is in-memory bookkeeping over the events already persisted.
- Changing how tokens are counted (local codec vs. HTTP tokenizer). Out of scope, though the split proposed here makes room for revisiting it later.

---

## 2. Background (read this first)

The rest of the document assumes the following, all of which applies to the coding agent under `pkg/agent/`.

### 2.1 The agent loop

`veg` runs a coding agent on top of Google ADK. One user prompt becomes one **invocation**:

1. The runtime (`pkg/agent/runtime`) prepares the session and constructs a fresh agent (`BuildAgentWithSystemPrompt` in `pkg/agent/agents/cue.go`) with callbacks wired in.
2. ADK's `runner.Run` appends the user message to the session and calls the agent.
3. The agent calls the model. The model may respond with text, thinking, and one or more tool calls. ADK runs the tool calls and feeds the results back to the model, repeating until the model finishes.
4. Each step emits **events** into the session. A session is the whole conversation across many invocations; an invocation (a turn) is one prompt's worth of work; a step is one model round trip inside a turn.

A single tool call can itself be a **batch**: e.g. `fs_read` takes a `requests` array and reads several paths in one call; `exec` runs several scripts sequentially in one call. Each element of a batch is a separate resource access and a separate piece of output, all inside one tool call.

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

That vocabulary has no terms for limits or permissions yet. A limit hit or denial currently masquerades as a generic error string or a special map shape. One goal is to extend the status vocabulary so limits and permissions are first-class outcomes, sibling to `error` and `interrupted` (see §5.4).

### 2.4 What limits are

Limits are configured in CUE (`schemas/agentic/agent.cue`) and resolved by `config.ResolveLimits` / `config.ResolveGuidance` (`pkg/agent/config/limits.go:110`, `:113`). Their intent is **per-scope caps**, not cross-scope budgets:

- A limit never says "how much is left"; it says "this many at most, at this scope".
- The scope names what is counted together. The scopes nest, from the whole conversation down to a single resource access:

```text
session            — the whole conversation
  turn             — one prompt: one ADK invocation / one runner.Run / one InvocationID
    step           — one model round trip inside a turn (ADK's Flow.runOneStep);
                     the response may carry thinking, reply text, and N parallel tool calls
      tool call    — one tool call from that response (one of the N)
        element    — one entry in the tool call's batch (one path, one script, …)
```

The limit scopes map onto these levels directly: `tools.*` bounds one tool call and each of its batch elements, `step` bounds one model round trip, `turn` bounds one invocation's aggregate, and `session` bounds the conversation's aggregate. `maxSteps` counts model round trips — one per `step` — and lives on the `turn` and `session` scopes where an aggregate of them makes sense; it is not a field of the `step` scope itself (bounding a step per step is not meaningful).
- We do not cap total reads or total exec output across separate calls; each call is bounded on its own, and the turn/message scopes bound the aggregate *mass* that goes back into a model request.

What is configured today (`config.Limits`):

| Family | What it bounds | Where it applies |
| --- | --- | --- |
| `session.limits` | total turns, steps (model round trips), output tokens, tool call pairs over the whole session | admission, model response |
| `session.turn` | the same, but for one invocation | admission, model response |
| `session.step` (today `session.event`) | one model round trip: max tool calls the response may request; max size of a response part | model response |
| `tools` (+ selector rules) | one tool call and each of its batch elements: batch size, output size, call count | tool call, tool result |

A `-1` limit means unlimited; `nil` inherits a default. Guidance is a free-text suffix appended to the notice when a limit is hit; trimming behavior should become similarly configurable per scope (see §5.5).

`event` is the wrong word for this scope: in ADK (and this document), an *event* is a single persisted record — a user message, a model response, a tool result. The scope means one model round trip, which ADK calls a **step** (`Flow.runOneStep`). It is renamed `step` when the schema is reshaped for the consolidation in §5.1. The word "step" is reserved for this meaning throughout: the old `maxSteps` that counted message parts and call/response pairs goes away, and `maxSteps` on `turn`/`session` counts model round trips instead — no overloaded terms.

Each scope is a closed `#definition` with the fields that make sense for it. Shared field groups cannot be factored into a smaller `#definition` and embedded: in CUE a definition is a closed struct, so anything embedding one becomes closed to concrete values. The scope's fields are therefore written out directly; plain (non-`#`) structs would stay open but would leak regular fields into the package.

### 2.5 What permissions are

Permissions are a pattern-based policy over tool resources (file paths for `fs_*`, shell commands/features for `exec`). `pkg/agent/tools/permissions` compiles them into per-selector rules with regexes or globs, and answers questions like "may this tool touch this path" and "filter denied entries out of this result". They are a policy of exactly the same kind as limits: a configured rule set plus a question about a specific input.

### 2.6 What accounting means here

To enforce a `session` or `turn` cap (e.g. `turn.maxOutputTokens`), something must know how much has been used so far in that scope. That "something" is accounting. It is inherently stateful: usage accumulates as the session progresses. The question this document answers is **where that state lives and who updates it** — and the answer is explicitly *not* the policy object.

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

So usage is tracked **twice**: once by rescanning history (for model output), once by mutable counters on the policy (for tool output), and the two are subtracted from each other in the budget formula even though they are measured by different authorities (provider usage metadata vs. a tokenizer over JSON-encoded results). The subtraction itself is suspect: it treats unrelated measurements as one running budget, which is not what the limits are meant to express.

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

1. **Rules** — resolved configuration, selectors, guidance, tokenizer. Genuinely belongs to a compiled rules object. Immutable.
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

**Checks are validation. Outcomes have one owner.** A check is a small function: rules + this input → verdict. Nothing is mutated, nothing is fetched, nothing is persisted, nothing is shaped. The verdict — error, interrupt, limit, permission denial — travels up to a single component that owns what happens next: accounting, resolution, effect, and persistence. Limits and permissions are two rule families in the same check system, not two systems.

---

## 5. The proposed design

This section starts with the shape of the consolidation, then the pieces: compiled rules, pure checks, per-level scope, the outcome owner, trimming, and what the callbacks and wiring look like afterwards.

### 5.1 One policy package for limits and permissions

Limits and permissions are consolidated into one package, **`pkg/agent/policy`** — not under `tools`, because the policy is not just about tools. It governs session, turn, and step limits as well as per-tool rules and permissions, so it lives with the agent rather than inside the tool directory. One rule set, compiled once per agent, with checks that ask either family's kind of question. Justification for the consolidation: both are static configured rules over agent activity (tool input and output for permissions and tool limits, response/step/turn/session aggregates for the cumulative limits); both are checked at the same points in the loop; both produce the same class of verdict and need the same higher-level handling. Keeping them apart duplicates the compile/select/notice/verdict scaffolding and forces every call site to thread two pointers that behave identically.

The configuration shape is decided: **Shape A**, one `policy` config block with peer groups for `limits`, `permissions`, `guidance`, and `trim`. Users will want much more variability in permissions — different projects, different directories, different agents, different access — while limits are not tied to a specific project or agent. Keeping the groups separately authored reflects that difference, while still compiling and checking them together as one policy. Guidance is a peer because it already is one today (`config.Config.Guidance` and the per-agent `guidance?` sit beside `limits` and `permissions` with the same project-default / agent-replace shape). Trim is a peer because it says *how* to cut when a limit is hit, not *how much* is allowed. The tokenizer is **not** in `policy`: it is runtime-wide (top-level `tokenizer` block, one per runtime), not per agent, and is passed into `Compile`.

**Shape A — one policy config, four peer groups.** Two blocks follow: the schema definitions in `schemas/agentic/policy.cue`, and what a user writes in `.veg/policy.cue`. Field order is `session`, `turn`, `step`, `tools` everywhere (biggest scope to smallest). Each scope spells out the fields that make sense for it; there are no shared `#definition` mixins, because CUE definitions are closed structs and anything embedding one becomes closed to concrete values.

**1) Schema definitions — `schemas/agentic/policy.cue`**

```cue
package agentic

// Policy definitions. The `policy?` fields on the root config and on Agent
// live in agent.cue and reference #Policy from this file. The runtime-wide
// `tokenizer` block stays top-level in its own schema (tokenizer.cue), not
// under policy (not per agent).

#Policy: {
    limits:      #Limits
    permissions: #Permissions
    guidance:    #Guidance
    trim:        #Trim
}

// --- limits: per-scope caps; -1 = unlimited, omitted = default ------------

#Limits: {
    // session, turn, step, tools - biggest scope to smallest

    session: {
        maxOutputTokens?: int & >=-1
        maxBatchSize?:    int & >=-1
        maxToolCalls?:    int & >=-1 // call/response pairs, counted as one
        maxSteps?:        int & >=-1 // model round trips in the whole session
        maxTurns?:        int & >=-1 // user/assistant pairs
    }

    turn: {
        maxOutputTokens?: int & >=-1
        maxBatchSize?:    int & >=-1
        maxToolCalls?:    int & >=-1
        maxSteps?:        int & >=-1 // model round trips in one invocation
    }

    step: {
        // one model round trip (replaces the old `event` scope)
        maxOutputTokens?: int & >=-1 // max size of one response part
        maxToolCalls?:    int & >=-1 // tool calls one response may request (parallel calls)
    }

    tools: {
        // per tool call / batch element
        maxOutputTokens?: int & >=-1
        maxBatchSize?:    int & >=-1
        maxToolCalls?:    int & >=-1

        "*"?:      #ToolLimitRule
        "fs_*"?:   #ToolLimitRule
        fs_ro?:    #ToolLimitRule
        fs_rw?:    #ToolLimitRule
        fs_read?:  #ToolLimitRule
        fs_list?:  #ToolLimitRule
        fs_glob?:  #ToolLimitRule
        fs_grep?:  #ToolLimitRule
        fs_write?: #ToolLimitRule
        fs_edit?:  #ToolLimitRule
        fs_del?:   #ToolLimitRule
        exec?:     #ToolLimitRule
    }
}

#ToolLimitRule: {
    // per-tool limits (by matching selectors like permissions)
    maxOutputTokens?: int & >=-1
    maxBatchSize?:    int & >=-1
    maxToolCalls?:    int & >=-1
}

// --- guidance: same scope tree, free-text per limit ------------------------

#Guidance: {
    session: {
        maxOutputTokens?: string
        maxBatchSize?:    string
        maxToolCalls?:    string
        maxSteps?:        string
        maxTurns?:        string
    }
    turn: {
        maxOutputTokens?: string
        maxBatchSize?:    string
        maxToolCalls?:    string
        maxSteps?:        string
    }
    step: {
        maxOutputTokens?: string
        maxToolCalls?:    string
    }
    tools: {
        maxOutputTokens?: string
        maxBatchSize?:    string
        maxToolCalls?:    string
        "*"?:      #ToolGuidanceRule
        "fs_*"?:   #ToolGuidanceRule
        fs_ro?:    #ToolGuidanceRule
        fs_rw?:    #ToolGuidanceRule
        fs_read?:  #ToolGuidanceRule
        fs_list?:  #ToolGuidanceRule
        fs_glob?:  #ToolGuidanceRule
        fs_grep?:  #ToolGuidanceRule
        fs_write?: #ToolGuidanceRule
        fs_edit?:  #ToolGuidanceRule
        fs_del?:   #ToolGuidanceRule
        exec?:     #ToolGuidanceRule
    }
}

#ToolGuidanceRule: #Guidance.tools

// --- trim: how to cut when a limit is hit; inherits upward to session ------

#TrimSpec: {
    unit:  "tokens" | "lines"
    first: int & >0           // keep the first N units of the result
}

#Trim: {
    // optional at every scope; a scope without a trim spec uses the level
    // above it, ending at session
    session?: #TrimSpec
    turn?:    #TrimSpec
    step?:    #TrimSpec
    tools?:   #TrimSpec
}

// --- permissions: unchanged selector/pattern tree (incl. exec extension) ---

#PermissionEffect: "allow" | "deny" | "deny-strict" | "deny-filter"

#Permissions: {
    [string]~(tool, _): {
        patterns: [...[string, #PermissionEffect]]
    }
    // exec-only permission extension
    exec: {
        features?:             #ShellFeatures
        enforceFSPermissions?: bool
    }
}
```

This is a partial schema: the `#ShellFeatures` and `#Tokenizer` definitions are unchanged from the current schema and omitted here. The old `session.limits` / `session.turn` / `session.event` nesting becomes four sibling scopes, and `event` becomes `step`; `#UnitLimits`, `#SessionLimits`, and `#TurnLimits` are removed and each scope declares its own fields.

**2) User config — `.veg/policy.cue`**

Project-level policy (the default for agents without their own):

```cue
package config

import "github.com/verdverm/veg/schemas/agentic"

policy: agentic.#Policy & {
    limits: {
        session: {
            maxTurns:        50
            maxSteps:        500
        }
        turn: {
            maxSteps:        200
            maxOutputTokens: 200000
        }
        step: {
            maxToolCalls: 10
        }
        tools: {
            maxOutputTokens: 5000
            maxBatchSize:    10
            fs_read: maxOutputTokens: 10000
            exec:    maxOutputTokens: 10000
        }
    }
    trim: {
        // group-level or session-level: inherited by every level that does
        // not set its own, walking down from the session
        session: { unit: "lines", first: 200 }
        tools:   { unit: "tokens", first: 4000 }
    }
    guidance: {
        turn: maxSteps: "finish up; the turn is running long"
        tools: {
            maxOutputTokens: "read narrower ranges instead of whole files"
            exec: maxOutputTokens: "narrow the command or filter its output"
        }
    }
    permissions: {
        "fs_*":  patterns: [["**", "allow"]]
        fs_read: patterns: [[".env*", "deny-filter"]]
        exec: {
            patterns: [["^(go|make|git) ", "allow"]]
            features: allowBackground: false
        }
    }
}
```

An agent that replaces the policy (e.g. `.veg/agents.cue`):

```cue
agentic.Agent & {
    name: "readonly"
    policy: agentic.#Policy & {
        limits: {
            tools: { maxOutputTokens: 2000 }
        }
        permissions: {
            "fs_*":  patterns: [["**", "allow"]]
            fs_read: patterns: [[".env*", "deny-strict"]]
            fs_write: patterns: [["**", "deny-strict"]]
            fs_edit:  patterns: [["**", "deny-strict"]]
            fs_del:   patterns: [["**", "deny-strict"]]
        }
    }
}
```

Notes for the user-facing side: an absent `trim` inherits upward to `session`, so setting it only at `session` is enough as a catch-all; limits use `-1` for unlimited and omission for the built-in default; `permissions` is the part users vary most per project/agent.

```go
// in pkg/agent/policy

type Policy struct {                 // compiled, immutable
truncator        Truncator           // tokenizer / output trimmer
limits           compiledLimits      // resolved limits + selectors
permissions      compiledPermissions // selectors with patterns/regexes, features
guidance         compiledGuidance    // resolved guidance
trim             compiledTrim        // trim spec, inherits upward per scope
}
func Compile(c config.Policy, truncator Truncator) (*Policy, error)
func (p *Policy) CheckBatch(tool string, n int) error
func (p *Policy) CheckToolCall(tool string, args map[string]any) Verdict
func (p *Policy) CheckToolResult(ctx context.Context, tool string, out string) Verdict
func (p *Policy) CheckModelResponse(resp *model.LLMResponse, u Usage) Verdict
```

Shape A keeps the authored config blocks recognizable: the limits, permissions, and guidance trees stay as they are (plus the new `trim` peer), all under one `policy` block with one agent-level override that replaces the project policy. At `Compile` they become one object with one check API. (The rejected alternative was Shape B — one selector tree where each selector carries both rule kinds. It removes the duplicated selector precedence logic, but makes the limits config harder to read as a whole and does not match how the two policies are actually configured: permissions per project/agent, limits globally.)

The CUE schema reshape happens in this same pass, and it comes first: CUE is the foundation of veg, so the schema is updated first and the Go code is built up from it (see §7).

### 5.2 Compiled rules are immutable

The compiled object holds only what `Compile` produces; nothing on it changes at runtime:

```go
type compiledLimits struct {
    limits    config.Limits
    selectors map[string]*limitSelector
}

type compiledGuidance struct {
    guidance config.Guidance
    selectors map[string]*guidanceSelector
}

type compiledTrim struct {
    trim map[string]TrimSpec   // keyed by scope: session, turn, step, tools
}
```

The `Truncator` lives on the top-level `Policy` as `truncator` — not `tokens`, and not abbreviated to `toks`. The field implements output truncation and counting (`Truncate`, `CountTokens`), so the name says what it does; `tokens` was the old name and misled. For the same reason the other `Policy` fields use their full names (`truncator`, `limits`, `permissions`), not short forms.

No `SessionFetcher`, no counters, no mutex, no `beginInvocation`, no `sessionUsage`, no `eventUsage`, no `agent.Context` parameter anywhere in the package. Functions that need a context for a tokenizer call take `context.Context` only.

What stays on `*Policy` (all pure):

```go
func (p *Policy) BatchSize(tool string, n int) int
func (p *Policy) CheckBatch(tool string, n int) error
func (p *Policy) LimitItemOutput(ctx context.Context, tool, output string) OutputResult
```

These are tool-local: they depend only on the rules and the single call/result at hand. They are used from tools (`filesys`, `exec`) and context injection exactly as they are today, with the same call sites. `nil`-tolerant receivers can go; `Compile` always returns a usable value.

### 5.3 Checks are pure, idempotent, input validation

The cumulative checks become plain comparisons over supplied numbers. Usage is a small value that the caller already has:

```go
// Usage is a snapshot of accumulated activity, supplied by whoever owns
// accounting. Checks read it; they never produce or mutate it. The sketch is
// illustrative: keep per-scope usage groups small and composed rather than one
// fat struct (the same preference as the scoped schema fields in §2.4).
type Usage struct {
    Turns        int
    Steps        int
    Calls        int
    OutputTokens int
}
```

The checks become pure functions: rules + supplied usage + this payload → verdict. No session, no events, no context-derived session lookup. Running the same check twice with the same inputs gives the same answer and changes nothing.

### 5.4 Verdicts are one vocabulary, handled like errors and interrupts

The single biggest simplification. Today a limit hit or a permission denial can be an `error`, a `map[string]any{"status":"error"}`, a replacement `LLMResponse`, or a truncated result with a `note`; ordinary tool failures and interruptions already have a status vocabulary. The target is **one verdict type** produced by every check, permission or limit, at every level:

```go
type Kind int
const (
    Allow Kind = iota
    Deny                 // refused; nothing ran (or nothing returned)
    Trim                 // ran/completed, but the value must be reduced to a limit
    Stop                 // the turn/invocation should end (e.g. maxTurns reached)
)
type Verdict struct {
    Kind       Kind
    Scope      string    // "session", "turn", "step", "tool", "permission"
    Limit      string    // "maxOutputTokens", "maxTurns", …
    Tool       string
    Resource   string    // path, command, … for permissions
    Detail     string    // human-readable reason
    Notice     string    // Detail + guidance suffix
    Keep       int       // for Trim: tokens or lines to retain; -1 = unchanged
    KeepUnit   string    // "tokens" or "lines" (see §5.5)
    Remaining  int       // how much of the limit is left beyond what was kept; -1 = unknown/unbounded
    Offset     int       // where the next page starts (units consumed so far)
    Truncate   bool      // for Trim on step output
}
```

`Keep`, `Remaining`, and `Offset` form a paging triple: how much is retained, how much budget is left, and where to resume. A consumer that wants to continue later (a follow-up call, a later batch element, the next response) knows exactly what is left and where to pick up, without re-deriving anything.

Rules:

- **Checks return `Verdict` (or `error` for compile-time/validation problems); never a payload.** No `map[string]any`, no replacement `LLMResponse`, no mutation of `args` or `result`.
- **Tool status vocabulary gains terms for these.** `ExecResult.Status` (and the filesys equivalents) can carry `denied` / `limited` alongside `ok` / `error` / `not_run` / `interrupted`, with `Note` carrying the notice and `Resource`/`Limit` identifying the cause. The model sees a limit or denial in the same shape as any other non-success tool outcome.
- **In the model-response layer**, a `Stop` verdict is realized by the existing terminal shape (`TurnComplete: true` with the notice text); a `Trim`/drop plan is applied by the owner before persistence.
- **No silent degradation.** Because checks never load history, "failed lookup == empty usage" cannot happen.
- **One place formats notices.** `notice()` + guidance stay pure in the policy package and fill `Detail`/`Notice` on the verdict; the owner turns a verdict into whatever the surface needs.

### 5.5 Each check covers only its own scope

Only part of a policy is checked at a time. Each check is scoped to the level it runs at and assumes the other levels handle themselves:

| Level | Check | Limits in scope | Permissions in scope | Assumes |
| --- | --- | --- | --- | --- |
| invocation admission | `CheckSession` | `session.*`, `turn.*` (turns/steps/tokens already used) | none | nothing has run yet in this invocation |
| model response | `CheckModelResponse` | `session.*`, `turn.*`, `step.*` (parallel tool-call count, part size) | none | each tool call and tool result was already checked when it ran |
| tool call | `CheckToolCall` | per-tool `maxBatchSize`, per-tool `maxToolCalls`, `step.maxToolCalls` | every batch element's resource authorized | the model response that requested it was already checked |
| tool result | `CheckToolResult` | per-tool and per-element output size; result-level trim to the tool/element cap | none | the call was already authorized; no session-wide budget is rebuilt here |

Consequences of the per-scope rule:

- A tool call check does not inspect session or turn limits.
- A session/turn check does not re-verify individual tool calls — it trusts that each call and result was bounded when it ran.
- A tool result check does not compute a "remaining turn budget" by subtracting the model's usage from the turn cap. Turn and session caps are enforced by the owner at accept time: the owner trims or stops the accepted event when an aggregate cap is crossed, being forgiving of brief overage rather than asking each result how much is left.
- Per-scope limits are **not accumulated across calls** unless the scope says so: `tools.maxOutputTokens` bounds one call/element; `step` bounds one model round trip; `turn` bounds the aggregate of one invocation; `session` bounds the aggregate of the conversation.

**Trimming is its own check, not a side effect of the size check.** After a batch has run, the tool call decides how to present the results for return: keep them all if under the cap, or trim. How to trim is configured as the `trim` peer group under `policy`, with the same `session`, `turn`, `step`, `tools` scope order as `limits`:

```cue
// schematic: trimming configuration, a peer of limits/permissions/guidance
policy: {
    trim: {
        tools?: {                 // one tool call / one batch element
            unit:  "lines"        // or "tokens"
            first: 200            // keep the first N lines/tokens
        }
    }
}
```

For now two units suffice: first N tokens or first N lines, selectable by configuration. Each batch element is bounded by the per-call limit (`tools.maxOutputTokens`), and the call-level presentation (concatenate, trim the largest, drop trailing ones to fit, etc.) is a parameter of that trim spec, not logic scattered in callbacks. Each trim verdict also reports what remains and where to resume (`Keep`/`Remaining`/`Offset` in §5.4), so a caller can page through a large result rather than drop it or push it all through.

**Trimming applies at every level, inherited like a tree.** Trimming is needed above the tool call too: a model response may request several tool calls in parallel, and the response as a whole needs the same kind of bound as the elements of one call; the turn and session scopes bound the aggregate that goes back to a model request. Rather than force every level to declare a trim policy, resolution walks from the most specific level up to the session: if a level does not set a trim policy, it uses the level above it, until the session. This mirrors how the limits themselves inherit a default, and keeps the config minimal — set it once at the scope where it matters, or at the session as a catch-all. Keep the first pass simple and minimal: one `unit` + `first` pair, inherited up the tree.

### 5.6 One higher-level component owns outcomes, accounting, resolution, and persistence

Error, interrupt, limit, and permission are the same category: a request from the lower level to refuse, stop, or trim an operation. Today they are four paths with four shapes. The target is one path, and the review settled where it sits: **the session service's `AppendEvent` boundary** (`pkg/agent/services/session/service.go:712`). That is where the decision of what to keep or discard is made, where persistence happens, and where the canonical truth the client will eventually see is settled (after optimistic updates).

- **Lower levels return the verdict, not the result.** Checks apply nothing. Tool calls return a limit or permission refusal the same way a tool returns an error or an interrupted batch: as a verdict/outcome, not as a pre-shaped payload.
- **One component applies outcomes.** At the session boundary the owner decides what a refusal means and performs the effect: record it in accounting, resolve/deny/trim, produce the final result or terminal event, and persist it.
- **Accounting lives with that owner.** Usage is initialized at session create/load, updated once per accepted event (only after the commit succeeds), and read back as `Usage`. This covers normal runner events, injected project context, and interruption finalization — no special cases in checks.
- **Resolution and persistence are decided there too.** Whether a trimmed result replaces the original, whether excess calls are dropped before execution, whether a denial becomes a tool error in the transcript, and when a turn stops are decisions of the owner, not the validator.

Behavioral contracts the owner must satisfy:

- A new session starts at zero usage.
- `AppendEvent` success means the event is counted exactly once; failure means it is not counted.
- Turn membership is by `InvocationID`; the turn-scoped counters reset when a new invocation begins (first event with a new `InvocationID`).
- The user's text event increments `Turns` (deduped per invocation) but not steps/output.
- `Steps` counts model round trips: one `step` starts with a model response (its thinking, reply, and any tool calls) and ends when the next model request is made. A function call increments `Calls` when its response arrives; it does not add a step of its own.
- Partial events are not counted until finalized into a non-partial event.
- Model output tokens come from `UsageMetadata` (candidates + thoughts) on the event.

### 5.7 `Policy` goes away as a stateful object

After 5.1–5.6 there is nothing left to keep in a stateful `Policy`:

- configuration → compiled, immutable rules (in the one consolidated package)
- mutable counters → accounting (owned at the `AppendEvent` boundary)
- session access → gone (no fetcher, no `ctx.Session()` use)
- `guard*` methods → pure checks taking `Usage` and returning `Verdict`

`compileLimits` / `permissions.Compile` in `pkg/agent/agents/cue.go` collapse to one `policy.Compile(...)` call — no `sess` parameter, no fetcher. `buildTools`, `addCallbacks`, and `injectProjectContext` receive one compiled pointer where they need rules, and nothing in it changes at runtime.

### 5.8 The canonical session handle is kept, not re-fetched

`injectProjectContext`'s `sess.Service.Get` (`pkg/agent/agents/context.go:103`) exists for one reason: the session handle was resolved in `PreparePrompt` (`pkg/agent/runtime/handlers/common/chat.go:64`, which receives `resp.Session`), then discarded — only `Sid` and `Service` were kept on `agents.Session` (`pkg/agent/agents/session.go:14`) — and the callback later re-fetched by identity to get it back. The review's answer to this question is yes: keep the handle rather than throw it away.

Concretely: add a field to `agents.Session` holding the canonical `session.Session` returned by `PreparePrompt` (the same object ADK's invocation context carries and the service appends to). Callbacks captured at agent construction already close over `agents.Session`, so `injectProjectContext` can call `AppendEvent` on the kept handle and read accounting from it directly. No ADK patch is needed: the handle travels through application-owned construction, not through `ctx.Session()`.

Note on ADK: the review prefers **no patch** to `.extern/adk` (forwarding `ctx.Session()` in the wrappers would save a little code, but a local replace target is a maintenance cost). Keeping the handle on `agents.Session` achieves the same result entirely within veg and is the recommended path.

### 5.9 What the callbacks look like afterwards

`addCallbacks` keeps the same five hooks, but each becomes a short adapter: build the input, call the pure check, hand the verdict (and the payload the owner needs) to the component that resolves, accounts, and persists.

```text
BeforeAgent:  usage := owner.SessionUsage(handle); admission check -> Verdict
BeforeModel:  injectProjectContext(...)   (uses kept handle; no Get for identity)
AfterModel:   check response against supplied usage -> Verdict + trim/drop plan
BeforeTool:   per-tool call check + per-element permission checks -> Verdict
AfterTool:    per-call/element output size check -> Verdict (+ trim per config)
```

Every hook has the same structure. No hook mutates state, fetches history, or formats a result.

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
| the `permissions` package as a separate compile/selector tree (folded into `pkg/agent/policy`) | `pkg/agent/tools/permissions/` |
| fetcher/lock/wrapper tests | `limits_test.go` (the fetcher suites, `TestGuardToolResultScansSessionOutsidePolicyLock`, `TestCheckSessionSeesHistoryThroughCallbackWrapper`, etc.) and `permissions_test.go:59` |
| `permissions` in-place mutation of `args`/`result` | `permissions.go:305, 359` |
| `sess.Service.Get` in context injection | `pkg/agent/agents/context.go:103` |

Expected additions:

- One consolidated `pkg/agent/policy` package: compiled rule set (limits, permissions, guidance, trim, and their selectors), pure check functions, `Verdict`/`Usage` types, trimming spec with tree inheritance and paging fields.
- An outcome/accounting component at the session boundary: usage fold (event → delta), outcome resolution (deny, trim, drop, stop), and a `Usage` accessor.
- A canonical session handle field on `agents.Session`.

Tell-tale sign the change succeeded: `pkg/agent/policy` has no `session.Service` reference, no `agent.Context` in its exported API, and a test file that only constructs rules, supplies numbers, and asserts verdicts. (`accounting.go` and `tokenizer.go` do import `sync`: `Account` owns the mutex around its usage, and the tokenizer is a process-wide singleton. That placement is recorded in §11.)

---

## 7. Migration order

Each step is independently testable and reduces code before the next.

1. **Reshape the CUE schema first.** CUE is the foundation of veg. Create `schemas/agentic/policy.cue` with the consolidated Shape A policy definitions (`limits`, `permissions`, `guidance`, `trim` groups; same `session`, `turn`, `step`, `tools` order throughout; the `event`→`step` rename; the trim spec as a peer of guidance with per-level inheritance to the session), add the `policy?` fields on the root config and on `Agent` in `schemas/agentic/agent.cue`, and update the config resolution code. The top-level runtime-wide `tokenizer` block stays where it is. Resolve the Go config types from it.
2. **Extract accounting from history scanning.** Add the per-event fold function and its `Usage` struct, with table-driven tests matching today's `eventUsage` semantics (turn dedup, call/response pairing, partial skipping, metadata tokens). No behavior change yet.
3. **Move accounting and outcome handling to the `AppendEvent` boundary.** Initialize usage on session create/load; fold on successful `AppendEvent`; apply outcome effects (deny, trim, drop, stop) there; expose a snapshot. Verify via tests that replay the same events as today's scan.
4. **Convert limit and permission checks to pure functions returning verdicts.** Replace `Policy` methods with compiled-rule functions taking `Usage` and inputs, returning `Verdict`. Delete the fetcher, the scan, the lock, and the in-check shaping. Rewrite `limits_test.go` around supplied usage.
5. **Consolidate limits, permissions, guidance, and trim into `pkg/agent/policy`.** Replace `pkg/agent/tools/limits` and `pkg/agent/tools/permissions` with the one package (compiled rule sets and the check API per Shape A, §5.1), with the shared `session`, `turn`, `step`, `tools` field order throughout.
6. **Rewire callbacks and tools.** Callbacks read usage from the kept handle, call pure checks, and hand verdicts to the outcome owner; one compiled pointer replaces the two policies in `buildTools`, `addCallbacks`, `injectProjectContext`, `filesys`, `exec`. Keep the canonical session handle on `agents.Session` and drop the `Get` in context injection. Extend the tool status vocabulary with `denied`/`limited`.
7. **Wire the trim spec through the levels.** Apply the inherited trim policy at the tool-element, parallel-response, turn, and session levels, reporting `Keep`/`Remaining`/`Offset` for paging.

After step 5 the `SessionFetcher` concept, the stateful `Policy`, and the duplicate policy package are gone. Steps 6–7 realize the verdict vocabulary and trimming. Everything goes in one pass, starting from CUE.

---

## 8. Behavioral invariants to keep

These are currently encoded in the scan/guard logic and its tests; the new design must preserve them (and can test them more directly):

- First prompt under `maxTurns: 1` is admitted; the second is rejected (the user event is appended before `BeforeAgent` on the ordinary runner path).
- A non-partial model response contributes its provider metadata (candidates + thoughts) before it is committed; after commit it is in committed usage and must not be counted again.
- Not a step: a function call and its response count as one completed call; steps count model round trips.
- A truncated tool result charges/reports the retained amount, not the original.
- User-role events (state deltas, user text) do not count as steps; only user text events start turns.
- Partials are excluded until finalized.
- Injection and interruption finalization follow the same accounting definition as normal events.

---

## 9. Resolved decisions

Every question this plan was opened with has been answered. They are recorded here as decisions.

- **Consolidate limits and permissions.** Yes. They are the same kind of policy and should be one package with one compiled rule set and one verdict vocabulary (§5.1, §5.4). The config uses **Shape A** — one `policy` block with separate `limits` and `permissions` groups — because permissions vary far more across projects, directories, and agents, while limits are not tied to any specific project or agent; they are still compiled and checked together.
- **One pass, CUE first.** The CUE schema reshape happens in this same pass, as the foundation everything else builds on (§7).
- **The outcome owner is the `AppendEvent` boundary.** It is where decisions about what to keep or discard are made, where persistence happens, and where the canonical truth the client eventually sees is settled (§5.6).
- **Limit intent is per-scope, not cross-scope budgets.** A limit is a per-* cap whose scope names what is counted together; there is no subtracting one measurement from another. Individual tools are bounded per call and per batch element; turn/message scopes bound the aggregate mass that goes back to the model (§2.4, §5.5).
- **The config is `policy` with plural groups.** `policy: { limits: {...}, permissions: {...}, guidance: {...}, trim: {...} }` — only the top-level block is singular; the groups stay plural, matching the existing config keys. Each scope in the schema spells out its own fields; no `#definition` mixins, since CUE definitions are closed and embedding one closes the scope.
- **The `event` scope is renamed `step`, and "step" means one model round trip throughout.** In ADK and this document, "event" means a single persisted record (a user message, a model response, a tool result); ADK calls the round trip a step (`Flow.runOneStep`). `maxSteps` on `turn` and `session` counts those round trips; the old part-counting meaning of `maxSteps` is dropped, and `step` is never a field of the step scope itself. The full nesting — session → turn → step → tool call → batch element — is in §2.4.
- **Turn/session caps are forgiving, enforced by the owner.** Each tool result is bounded by its own per-call/element cap. When an aggregate turn or session cap would be exceeded, the owner trims or stops the accepted event at accept time, accepting brief overage. No subtraction into per-result checks. A future "budget alert" system will build on the owner's usage numbers.
- **Trimming is configured, not inferred, and inherited like a tree.** Keep the first N tokens or N lines, selectable, configured as a peer of guidance; applied at the tool-element, parallel-response, turn, and session levels, with each level falling back to the level above until the session (§5.5). First pass stays minimal: one `unit` + `first` pair.
- **Trim verdicts support paging.** `Keep`, `Remaining`, and `Offset` report how much is retained, how much budget is left, and where to resume (§5.4).
- **Tool status vocabulary stays per-tool.** Each tool already carries its own free-form `Status string` on its result types (`exec`, `filesys`, `cache`, …). `denied` and `limited` are added as values of those existing fields, the same way `ok`/`error`/`not_run`/`interrupted` are today. No shared cross-package result type is introduced.
- **No ADK patch.** Keep the canonical session handle on `agents.Session` from `PreparePrompt` so no callback needs to re-`Get` by identity (§5.8).
- **The package is `pkg/agent/policy`.** It is not under `tools`, because the policy is not just about tools: it governs session, turn, and step limits as well as per-tool rules and permissions. Limits and permissions come from `pkg/agent/tools/limits` and `pkg/agent/tools/permissions` into this one agent-level package (§5.1).
- **`policy` has four peer groups.** `policy: { limits: {...}, permissions: {...}, guidance: {...}, trim: {...} }` — guidance is a peer because it already is one today (top-level `guidance` plus per-agent `guidance?`, same override shape as limits and permissions); trim is a peer because it is about how to cut, not how much is allowed. The tokenizer stays a top-level, runtime-wide `tokenizer` block (it is not per agent) and is passed into `Compile`.
- **Field order is consistent.** Wherever the scope tree appears — `limits`, `guidance`, `trim`, config types, compiled structs — the order is `session`, `turn`, `step`, `tools`, biggest scope to smallest.
- **`Usage` is small and composed, not one fat struct.** The sketch in §5.3 is illustrative; the implementation keeps per-scope usage groups small and composes them rather than funneling everything through one struct. Checks take only the numbers they need.

---

## 10. Implementation notes

What actually shipped, mapped onto the design above. The shapes here are the settled ones; earlier sections describe the design intent, this section describes the code.

### 10.1 Config types (`pkg/agent/config/policy.go`)

The old `limits.go`, `guidance.go`, and `limits_json.go` are gone. `policy.go` defines the whole Shape A surface:

```go
type Policy struct {
    Limits      Limits      `json:"limits"`
    Permissions Permissions `json:"permissions,omitempty"`
    Guidance    Guidance    `json:"guidance"`
    Trim        Trim        `json:"trim"`
}
type Limits struct {
    Session SessionLimits   `json:"session"`
    Turn    TurnLimits      `json:"turn"`
    Step    StepLimits      `json:"step"`
    Tools   ToolLimitConfig `json:"tools"`
}
```

- Every scope spells out its own fields (`SessionLimits`, `TurnLimits`, `StepLimits`); no `UnitLimits` embedding. `UnitLimits` survives only inside `ToolLimitConfig.Limits` (the tools-scope default).
- `ToolLimitConfig` and `ToolGuidanceConfig` decode flat selector objects: `maxOutputTokens` / `maxBatchSize` / `maxToolCalls` go to `Limits`, every other key is a per-selector rule (`Rules`). A custom `UnmarshalJSON`/`MarshalJSON` pair handles it because the schema puts the unit fields and the selector keys as siblings in one object.
- `Trim` holds `*TrimSpec` per scope; `TrimSpec` is `{Unit string; First int}`.
- `ResolvePolicy(project, agent)` picks the agent policy when set (replacing the project one) and merges `DefaultLimits()` underneath.
- Validation lives beside the types: `ValidateLimits`, `ValidateGuidance`, `ValidateTrim`, `ValidatePolicy` (called by `Compile`).
- `Config.Policy` and `Agent.Policy` replace the old fields. The runtime's `BackfillAgentic` decodes a `"policy"` node into `cfg.Policy`.

### 10.2 The `pkg/agent/policy` package

File map — named after the concepts, not one grab-bag `policy.go`:

| File | Contents |
| --- | --- |
| `verdict.go` | `Kind` (`Allow`/`Deny`/`Trim`/`Stop`), `Verdict`, `ScopeUsage`, `Usage` |
| `compile.go` | `Policy` (compiled, immutable), `Compile`, `resolveTrim`, `TrimSpec` |
| `limits.go` | Pure cumulative checks and tool-local limit helpers |
| `permissions.go` | Compiled selector tree, `Authorize`, `Decision`, `BatchPlan`, `ApplyBatchPlan`, `DenialMessage` |
| `shell.go` | Shell-parser command extraction and feature checks (moved verbatim from `tools/permissions`) |
| `guidance.go` | Guidance resolution, the one `notice()` formatter, `TrimText`, `TrimUnits`, `FirstLines` |
| `accounting.go` | `EventDelta`, `FoldEvent`, `FoldState`, `Account` |
| `tokenizer.go` | Runtime-wide tokenizer configuration (moved from `tools/limits`) |

`Policy` fields: `truncator`, `limits`, `permissions`, `guidance`, `trim`. No mutex, no session, no fetcher, no `agent.Context` in the API.

**Pure checks (all `func (p *Policy) Check...(inputs) Verdict`):**

| Check | Scope | Signature |
| --- | --- | --- |
| `CheckSession` | admission | `(u Usage) Verdict` |
| `CheckModelResponse` | response + session/turn | `(resp *model.LLMResponse, u Usage) Verdict` |
| `CheckParallelCalls` | step | `(n int) Verdict` (Trim verdict carries `Keep`) |
| `CheckToolLimits` | tools + turn | `(tool string, n int, u Usage) Verdict` |
| `CheckToolCall` | tools + turn + permission plan | `(tool string, args map[string]any, u Usage) (Verdict, *BatchPlan)` |
| `CheckToolResult` | tools | `(ctx context.Context, tool, out string) Verdict` |

**Tool-local helpers (same call sites as before):** `BatchSize`, `CheckBatch` (returns error for tool handlers), `LimitItemOutput`, `LimitText`, `TrimUnits`, `Notice`.

`CheckAuthorization` and `Denial` were dropped during implementation: every caller uses `Authorize` + `Decision` (tools) or `Verdict` (hooks), so the two were dead API. `TrimText` was dropped for the same reason; `TrimUnits` is the effect called after a `Trim` verdict.

**`EventDelta` vs `ResponseUsage`.** Both follow the same counting rules: one step per model round trip (an event carrying thinking/reply text/function calls), a function response completes a call/response pair (`Calls++`), user-role content is never a step, output tokens come from `UsageMetadata` (candidates + thoughts), partials contribute nothing. `ResponseUsage` is the same fold applied to a not-yet-persisted `*model.LLMResponse`.

**`BatchPlan`.** `CheckToolCall` returns the permission answer for a batch as a plain plan: `Kept []int` (original indices), `Denied []DeniedRequest`, `Strict *Decision`, `Malformed string`. It never touches `args`. `ApplyBatchPlan` applies it (mutation belonging to the hook that owns the effect), and `Policy.MergeFilteredResults` restores indices in the result afterwards. This is the one place where the "no effects in checks" rule needed a two-step: the check returns the plan, the callback calls `ApplyBatchPlan`.

### 10.3 Accounting (`accounting.go` + session boundary)

`EventDelta(event)` is the pure single-event fold. `FoldEvent(u, event, *FoldState)` composes it, carrying the one piece of non-usage context: the current invocation ID (to reset turn scope) and a `turnCounted` flag (user text counts one turn per invocation, deduped). `Account` is the stateful owner in the policy package but lives at the boundary:

```go
type Account struct { mu sync.Mutex; usage Usage; state FoldState }
func (a *Account) Rebuild(events []*session.Event)  // load, clone, splice
func (a *Account) Observe(event *session.Event)     // one accepted event
func (a *Account) Snapshot() Usage                  // copy
func (a *Account) Reset()
```

The account is carried by `localSession.account` in `pkg/agent/services/session/session.go`:

- `appendEvent` (called only after `applyEvent` persisted the event) calls `account.Observe(event)` — success means counted once; a failed append never reaches it.
- `replace` (called on `Create`, `Get`, `Clone`, `Splice`, and the splice re-read inside `Splice`) rebuilds the account from the replaced event slice.
- `localSession.Usage()` returns a snapshot; `sessionView` forwards `Usage()` to `core`, and compile-time assertions in `session.go` pin `UsageReader` on both handle types.

### 10.4 The kept session handle

`agents.Session` gained `CanonicalSession session.Session`, set by `PreparePrompt` from the `GetResponse.Session` it already resolved. `injectProjectContext` now appends through `sess.CanonicalSession` directly — the `sess.Service.Get` by identity is gone. `agents.Session.Usage()` reads the snapshot through a small `UsageReader` interface (`Usage() policy.Usage`) that `localSession` implements. This is how callbacks get usage without a session handle in the policy.

### 10.5 Callbacks and outcome helpers (`pkg/agent/agents`)

`addCallbacks` is five short adapters, each: build input → call the pure check → apply the effect with a helper from `outcomes.go`.

| Hook | Check | Effect |
| --- | --- | --- |
| `BeforeAgent` | `CheckSession(sessionUsage(sess))` | non-Allow → `genai.NewContentFromText(verdict.Notice, RoleModel)` |
| `BeforeModel` | — | `injectProjectContext` (kept handle; `CheckToolResult` + `TrimUnits` for trimming) |
| `BeforeTool` | `CheckToolCall(...)` | non-Allow → `verdictResult(verdict)`; filtered plan → `ApplyBatchPlan` |
| `AfterTool` | `CheckToolResult(ctx, tool, json(result))` | Trim → `applyResultTrim` (returns a new map) |
| `AfterModel` | `CheckModelResponse(res, usage)`, then `CheckParallelCalls(n)` | Stop → `terminalResponse(notice)`; Trim → `trimResponseCalls` (copy) |

`outcomes.go` holds the verdict→surface translators:

- `verdictResult(v)` produces the tool-result map: `status` is `"limited"` for a limit refusal and `"denied"` for a permission refusal (the new status vocabulary), plus `error` (the notice), `limit`, `scope`, and `tool`/`resource`/`permission` where relevant.
- `terminalResponse(text)` is the `TurnComplete: true` model response that stops the turn with a notice.
- `trimResponseCalls(ctx, pol, resp, keep)` copies the response, keeps the first `keep` function calls, appends a notice part for the rest. Never mutates the input.
- `applyResultTrim(ctx, pol, tool, result, v, out)` trims via `pol.TrimUnits(ctx, out, v.Keep, v.KeepUnit)`; if the trimmed JSON decodes, that becomes the new result with `truncated`/`note`; otherwise a copy of the map gets `content`/`truncated`/`note`.
- `toolResultText(result)` marshals the result map to JSON — the text the model will see — so the size check measures the right thing.

### 10.6 Tools and wiring

- `filesys` and `exec` functions take a single `*policy.Policy` (down from `(*permissions.Policy, *limits.Policy)`). `boundedOutput`, `execResultsFromResponse`, `FilesysRead/List/Glob/Grep/Edit/Write/Del`, `Exec`, `execFiltered` all follow.
- `buildTools`, `addCallbacks`, `injectProjectContext`, and `buildAgentWithPrompt` thread one pointer; `compileLimits` and the `SessionFetcher` wiring are deleted. One `policy.Compile(config.ResolvePolicy(cfg.Policy, agt.Policy), policy.Tokenizer())` per agent.
- `pkg/agent/tools/limits` and `pkg/agent/tools/permissions` are deleted entirely; their tests live on in `pkg/agent/policy` (rewritten to the new API).

### 10.7 Test coverage added

- `pkg/agent/config/policy_test.go` — decode/validate of limits, guidance, trim; `ResolvePolicy` replacement + defaults; `MergeLimits` per-selector merge; trim validation.
- `pkg/agent/policy/limits_test.go` — batch hierarchy, selector precedence, output prefix/metadata, per-tool guidance, parallel-call step limit, admission checks over supplied usage, provider metadata counting, partials, tool-call pair counting (incl. per-tool), trim verdict paging (`Keep`/`Remaining`/`Offset`), line trim, trim inheritance to session, nil-tokenizer bypass, purity/idempotence.
- `pkg/agent/policy/accounting_test.go` — `EventDelta` per event kind, user-text detection, turn dedup per invocation, turn reset on new invocation, `Account.Rebuild` matching a fold, snapshot copy isolation, reset.
- `pkg/agent/policy/permissions_test.go` / `precedence_test.go` / `scope_test.go` / `shell_test.go` — the prior permission suites ported: compile validation, agent override, precedence, filtering via `BatchPlan` + `ApplyBatchPlan`, malformed args, shell features, exec path authorization.
- `pkg/agent/policy/trim_test.go` — `TrimUnits`, `FirstLines`, no-spec passthrough.
- `pkg/agent/services/session/usage_test.go` — boundary accounting: new session zero, user text is a turn not a step, model response step + metadata tokens, function response is a call not a step, partial skipped, turn reset on new invocation, rebuild after `Get`, failed append not counted, rebuild after `Splice`.
- `pkg/agent/agents/permissions_test.go` / `outcomes_test.go` / `context_test.go` — callback adapters: filtered-batch preservation, batch-over-limit denial (`status: "limited"`), step-limit stop (`TurnComplete`), extra tool-call drop without mutating the response, oversized result trim without mutating the caller map, verdict status vocabulary, `trimResponseCalls`, `parallelCallCount`, context injection through the kept handle (no `Get`).

---

## 11. Actual implementation sequence

The work did not follow §7's order. It went CUE/config → new package → boundary → wiring, with the old packages deleted mid-way and the tests ported last. Steps were not independently committed; the package-level split above is what made each step verifiable (`go test ./pkg/agent/policy/` green before the old packages were removed).

1. **CUE and Go config types first.** The schema reshape (`schemas/agentic/policy.cue`, `agent.cue`, `.veg/policy.cue`) was already committed. The Go side started by replacing `config/limits.go`, `config/guidance.go`, `config/limits_json.go` with a single `config/policy.go` (types, JSON, merge, resolve, validation) and `config/policy_test.go`. `Config`/`Agent` switched to `Policy`. This broke every caller in the repo at once, deliberately: the compile errors gave the complete call-site list.
2. **The new package, before wiring.** `pkg/agent/policy` was written while `tools/limits` and `tools/permissions` still existed, which let the new tests be written and run without touching the rest of the tree. Files were split by concept (`verdict.go`, `compile.go`, `limits.go`, `permissions.go`, `shell.go`, `guidance.go`, `tokenizer.go`), not kept as one `policy.go`; the first draft was a single file and was split once the compiler was green.
3. **Accounting before the boundary.** `accounting.go` (`EventDelta`, `FoldEvent`, `FoldState`, `Account`) came with its own tests before `localSession` learned to use it. While writing those tests the turn-dedup rule was corrected: user text counts a turn once per invocation, not once per event, so `FoldState` carries `turnCounted` rather than the fold counting every user text event.
4. **Old packages deleted, then the rewire.** With the new package building, `pkg/agent/tools/limits` and `pkg/agent/tools/permissions` were removed, and the compiler errors were worked through: `filesys` and `exec` moved to one `*policy.Policy`; `agents/cue.go` compiled one policy and rewired `buildTools`/`addCallbacks`; `injectProjectContext` took the policy and later the kept handle; `runtime.go` decoded `policy` and called `policy.ConfigureTokenizer`.
5. **Boundary integration.** `localSession.account`, `appendEvent` → `Observe`, `replace` → `Rebuild`, `Usage()`; `CanonicalSession` on `agents.Session` set in `PreparePrompt`; `Session.Usage()` via `UsageReader`. `usage_test.go` covers the boundary contracts. `service_test.go` compares whole `localSession` values, so `account` was added to the ignored fields in those diffs — the comparison is about stored state, not the derived account.
6. **Outcomes and helpers.** `agents/outcomes.go` (`verdictResult`, `terminalResponse`, `trimResponseCalls`, `applyResultTrim`, `toolResultText`, `sessionUsage`), then the status vocabulary change to `limited`/`denied` in `verdictResult`, with the callback test asserting `status: "limited"`.
7. **Ported tests and added the missing ones.** The permission suites were copied into `pkg/agent/policy` and mechanically converted (`Compile(config.Policy{Permissions: ...}, nil)`, `CheckToolCall` returning `(Verdict, *BatchPlan)`, `ApplyBatchPlan` + `MergeFilteredResults`). Callback tests were rewritten around the new signatures. New tests were added for the parts the old suites did not cover: accounting (unit and boundary), trimming, `BatchPlan`, verdict paging, trim inheritance. While writing `trim_test.go`, a real bug surfaced and was fixed: the old `CheckToolResult` returned Allow early when the token count was under the cap, ignoring a configured line trim; `CheckToolResult` now evaluates both and the verdict's `KeepUnit` says which applied.
8. **Validation.** `veg env sync veg-cli-local` is the build gate; `go test ./pkg/agent/...` and `go vet ./pkg/agent/...` for the package suites. Unrelated pre-existing vet failures elsewhere in the tree (`pkg/dotpath`, `pkg/env/dag`, `pkg/flow`, `pkg/runtime`, `pkg/structural`) are not from this work.

Things that differed from the plan's sketch, and why:

- **`Compile` signature.** The design sketched `Compile(c config.Policy, truncator Truncator)`; that is what shipped (`policy.Tokenizer()` supplies the truncator), and `permissions` folded into `config.Policy.Permissions` rather than being a separate argument.
- **Effects still need a caller.** "No effects in checks" held for every check, but applying the result still needed a helper on the owning side: `ApplyBatchPlan` on the hook side, `applyResultTrim` / `trimResponseCalls` / `terminalResponse` in the agents package. Those live outside the policy package because they touch ADK types (`map[string]any`, `*model.LLMResponse`).
- **Trimming needed two entry points.** `CheckToolResult` can report a token trim or a line trim (whichever is exceeded); the verdict's `Keep`/`KeepUnit` carry which, and `TrimUnits` is the single applier. `TrimText(scope, ...)` remains for callers that only have the configured spec.
- **`CheckToolCall` returns two values.** The permission plan is returned rather than applied; the existing two-policy call sites collapsed into one `CheckToolCall(tool, args, usage) (Verdict, *BatchPlan)`.
- **The accounting owner is in the policy package.** `Account` lives in `pkg/agent/policy/accounting.go`, but only `localSession` owns an instance and updates it; callbacks only read `Usage()` through the kept handle. The package stays free of `session.Service` and `agent.Context`; it imports `session` only for the event type in the fold.
- **`agents.Session` gained an interface rather than a concrete field type.** `UsageReader` lets the callback code read usage from `CanonicalSession` without importing the session service types into the agents package beyond `session.Session`.
- **The `event`→`step` rename carried into every call site.** `CheckParallelCalls` is no longer part of `GuardModelResponse`; it is its own check returning a Trim verdict with `Keep` set, so the callback can drop excess tool calls with `trimResponseCalls` without the check mutating the response.
- **`responseUsage` mirrors the event fold.** `ResponseUsage(resp)` is `EventDelta` for an unpersisted response, so the two paths can never drift on what counts as a step, a call, or a token.


