# Session and turn limits: direct state instead of history lookup

Status: architectural analysis only. No implementation decision is made here. This document explains how session and turn limit accounting currently flows through veg and ADK, and how direct application-owned state changes the shape of the problem. It provides the system background needed without prior knowledge of the agent runtime, ADK callbacks, or session service.

## 1. Executive summary

The limit checks do not lack information. The application already has, or directly produces, every piece of information they need:

- Limits and guidance are resolved from configuration when the agent is built. [pkg/agent/config/limits.go:110](../../pkg/agent/config/limits.go#L110), [pkg/agent/agents/cue.go:229](../../pkg/agent/agents/cue.go#L229)
- `PreparePrompt` calls `Get` and receives the canonical ADK session object before callbacks and tools are constructed. [pkg/agent/runtime/handlers/common/chat.go:63](../../pkg/agent/runtime/handlers/common/chat.go#L63)
- Every persisted event passes through the application-owned session service's `AppendEvent`. [pkg/agent/services/session/service.go:712](../../pkg/agent/services/session/service.go#L712)
- Each complete model response passed to `GuardModelResponse` can carry its own provider `UsageMetadata`. [pkg/agent/tools/limits/limits.go:429](../../pkg/agent/tools/limits/limits.go#L429)
- Tool calls and their results pass through application-owned callbacks. [pkg/agent/agents/cue.go:380](../../pkg/agent/agents/cue.go#L380), [pkg/agent/agents/cue.go:398](../../pkg/agent/agents/cue.go#L398)
- The runtime consumes the model and tool events emitted by the runner after ADK persists non-partial events. [pkg/agent/runtime/prompt_execution.go:131](../../pkg/agent/runtime/prompt_execution.go#L131)

The fetcher does not supply intrinsically missing information. It compensates for two earlier choices:

1. Invocation preparation discards the session handle it already received, retaining only its string ID and the service used to find it again. [pkg/agent/runtime/handlers/common/chat.go:64](../../pkg/agent/runtime/handlers/common/chat.go#L64), [pkg/agent/runtime/handlers/common/chat.go:145](../../pkg/agent/runtime/handlers/common/chat.go#L145)
2. The policy reconstructs aggregate usage by walking durable history rather than reading usage maintained by session bookkeeping. [pkg/agent/tools/limits/limits.go:346](../../pkg/agent/tools/limits/limits.go#L346)

Making that compensation call `session.Service.Get` [pkg/agent/services/session/service.go:232](../../pkg/agent/services/session/service.go#L232) adds database queries, replacement of canonical in-memory state, persistence-lock contention, failure handling, and a new abstraction to what should be ordinary access to application state.

The central architectural issue is therefore not "fetch history more efficiently." It is that history retrieval and mutable invocation accounting have become inputs to routine limit enforcement. The resolved configuration is immutable, but `Policy` also owns invocation counters, so the object is not immutable as a whole. [pkg/agent/tools/limits/limits.go:50](../../pkg/agent/tools/limits/limits.go#L50) That mixture is what creates `Policy.mu` [pkg/agent/tools/limits/limits.go:57](../../pkg/agent/tools/limits/limits.go#L57); it is not required by the configuration itself. The code already supplies current model/tool deltas in their payloads, and the runtime owns the session lifecycle. Those facts make policy-owned mutable accounting unnecessary.

There are three separate concerns in the current `limits.Policy` [pkg/agent/tools/limits/limits.go:50](../../pkg/agent/tools/limits/limits.go#L50), not one "session history" problem:

1. **Local input/result policy:** batch size, per-event size, per-tool call count, and truncation. These operate on the call or response at hand.
2. **Cumulative policy:** session turns, steps, output tokens, and completed tool call/response pairs, plus the corresponding turn counters. These need current counters and the current response delta.
3. **Access to session state:** obtaining the session for state reads or event persistence. The application already has the appropriate handle when it prepares the invocation.

Combining all three in `sessionUsage` [pkg/agent/tools/limits/limits.go:346](../../pkg/agent/tools/limits/limits.go#L346) is why an `AfterTool` callback appears to need the entire session history. That is a consequence of the current placement and representation of accounting, not a requirement of limits.

## 2. System background: the objects and what "session" means in each

Several different types are called a session. Conflating them makes the fetcher look more necessary than it is.

| Object | Concrete type and role | What it contains | Why it matters here |
| --- | --- | --- | --- |
| ADK session interface | `google.golang.org/adk/v2/session.Session` [.extern/adk/session/session.go:41](../../.extern/adk/session/session.go#L41) | Identity, key/value state, event history, last-update time | This is the handle hidden by callback wrappers and returned by the service |
| Veg canonical session | `*localSession` in `pkg/agent/services/session/session.go` [pkg/agent/services/session/session.go:15](../../pkg/agent/services/session/session.go#L15) | The in-process implementation of the ADK interface, including `events []*session.Event` [pkg/agent/services/session/session.go:24](../../pkg/agent/services/session/session.go#L24) | `Get`, `Create`, and the runner all use this same object for an unfiltered session |
| Session view | `*sessionView` [pkg/agent/services/session/session.go:75](../../pkg/agent/services/session/session.go#L75) | A filtered view over the canonical session | Used for `After`/`NumRecentEvents`; not returned by the fetcher's empty `GetRequest` |
| Veg runtime session | `*agents.Session` [pkg/agent/agents/session.go:14](../../pkg/agent/agents/session.go#L14), aliased through runtime handler packages | `Sid`, `Service`, agent configuration, environment state, prompt queue state | Long-lived application state already captured by callback closures, but missing the ADK session handle |
| ADK invocation context | `agent.InvocationContext` [.extern/adk/agent/context.go:63](../../.extern/adk/agent/context.go#L63) and derived `agent.Context` [.extern/adk/agent/context.go:142](../../.extern/adk/agent/context.go#L142) | Current agent, invocation ID, branch, user content, and the ADK session | The framework already resolves the session before invoking agent code |
| Durable storage | GORM session/event/app-state/user-state rows [pkg/agent/services/session/storage_session.go:15](../../pkg/agent/services/session/storage_session.go#L15), [pkg/agent/services/session/storage_session.go:46](../../pkg/agent/services/session/storage_session.go#L46) | Persistent representation used to initialize and recover state | Needed at storage boundaries, not as a policy data source on every check |

The ADK `session.Service` interface [.extern/adk/session/service.go:47](../../.extern/adk/session/service.go#L47) has `Create`, `Get`, `List`, `Delete`, `AppendEvent` [.extern/adk/session/service.go:81](../../.extern/adk/session/service.go#L81), `Clone` [.extern/adk/session/service.go:86](../../.extern/adk/session/service.go#L86), and `Splice` [.extern/adk/session/service.go:91](../../.extern/adk/session/service.go#L91). It has no separate "read the cached canonical object" method. That interface fact is often presented as the reason for the fetcher. It is only relevant after deciding to resolve the session through the service again.

Veg constructs its own database-backed implementation in `Runtime.initServices` [pkg/agent/runtime/runtime.go:291](../../pkg/agent/runtime/runtime.go#L291) using `NewSessionServiceGorm` [pkg/agent/runtime/runtime.go:303](../../pkg/agent/runtime/runtime.go#L303), [pkg/agent/services/session/service.go:61](../../pkg/agent/services/session/service.go#L61). This is not an opaque remote session store. Its canonical map, event updates, and persistence behavior are application code and can be reasoned about directly.

### 2.1 Configuration lifecycle

`config.ResolveLimits` [pkg/agent/config/limits.go:110](../../pkg/agent/config/limits.go#L110) starts with built-in defaults [pkg/agent/config/limits.go:98](../../pkg/agent/config/limits.go#L98) and merges either the project policy or the selected agent's replacement policy. Agent construction passes the resolved value to `limits.Compile` [pkg/agent/tools/limits/limits.go:88](../../pkg/agent/tools/limits/limits.go#L88), which validates it [pkg/agent/tools/limits/limits.go:89](../../pkg/agent/tools/limits/limits.go#L89) and stores it on `Policy.config` [pkg/agent/tools/limits/limits.go:95](../../pkg/agent/tools/limits/limits.go#L95). Guidance and tokenizer selection are handled similarly [pkg/agent/config/limits.go:117](../../pkg/agent/config/limits.go#L117), [pkg/agent/tools/limits/tokenizer.go:29](../../pkg/agent/tools/limits/tokenizer.go#L29).

```text
application configuration
  -> built-in defaults
  -> merge project limits, or selected agent replacement limits
  -> ResolveLimits
  -> limits.Compile
       -> validate limits and guidance
       -> build tool selectors
       -> store resolved values on Policy
  -> later callbacks read those resolved fields
```

Thus the limit values are not session data and do not need to be loaded from the database or looked up through `agent.Context`. At callback time they are already fields in memory. A nil limit or a negative value means unlimited; zero permits none of the measured quantity.

The configured limit families are [schemas/agentic/agent.cue:68](../../schemas/agentic/agent.cue#L68):

- `session.limits`: cumulative session output tokens, batch size, tool call/response pairs, steps, and user/assistant turns [schemas/agentic/agent.cue:46](../../schemas/agentic/agent.cue#L46).
- `session.turn`: corresponding limits for one invocation [schemas/agentic/agent.cue:54](../../schemas/agentic/agent.cue#L54).
- `session.event`: limits on an individual model event or tool interaction [schemas/agentic/agent.cue:77](../../schemas/agentic/agent.cue#L77).
- `tools`: default and selector-specific tool limits [schemas/agentic/agent.cue:82](../../schemas/agentic/agent.cue#L82), [schemas/agentic/agent.cue:102](../../schemas/agentic/agent.cue#L102).

Only some of these require cumulative usage. Batch cardinality and individual output truncation do not.

### 2.2 The important ownership boundaries

The codebase crosses several ownership boundaries during one prompt. The boundaries are not network boundaries; they are changes in which component is expected to hold and interpret state.

```text
Configuration owner
  loads CUE and resolves limits
       |
       v
Agent construction owner
  compiles Policy and installs callbacks
       |
       v
Runtime prompt owner
  prepares session, constructs runner, consumes events
       |
       v
ADK invocation owner
  stores session in invocation context and drives callbacks
       |
       v
Session service owner
  commits events and maintains canonical session memory
```

The current accounting path crosses these boundaries in the opposite direction during enforcement. A callback asks the session service to resolve and reload state [pkg/agent/tools/limits/limits.go:382](../../pkg/agent/tools/limits/limits.go#L382) that the runtime and ADK already resolved on the way in.

There are also two kinds of state with different lifetimes:

| State | Lifetime | Mutation source | Natural consumer |
| --- | --- | --- | --- |
| Resolved limits | Agent/policy lifetime | Configuration resolution | Pure comparisons |
| Canonical session | Session service/process lifetime | Load, append, splice, replacement | ADK/runtime/session operations |
| Invocation identity | One ADK invocation | Runner [.extern/adk/runner/runner.go:866](../../.extern/adk/runner/runner.go#L866) | Turn selection |
| Current response | One model/tool callback | Provider/tool execution | Delta computation and result shaping |
| Invocation tool counters | One invocation, currently stored on `Policy` [pkg/agent/tools/limits/limits.go:58](../../pkg/agent/tools/limits/limits.go#L58) | `GuardToolCall`/`GuardToolResult` | Turn/tool checks |
| Cumulative session usage | Session lifetime, currently recomputed | Event history reconstruction [pkg/agent/tools/limits/limits.go:346](../../pkg/agent/tools/limits/limits.go#L346) | Session/turn checks |

A large part of the complexity comes from putting state with different lifetimes into one object and then reconstructing another lifetime's state at each callback.

## 3. What the limits code currently computes

Understanding the fetcher [pkg/agent/tools/limits/limits.go:67](../../pkg/agent/tools/limits/limits.go#L67) requires understanding the accounting it was built to serve [pkg/agent/tools/limits/limits.go:346](../../pkg/agent/tools/limits/limits.go#L346).

### 3.1 The `usage` representation

`sessionUsage` [pkg/agent/tools/limits/limits.go:346](../../pkg/agent/tools/limits/limits.go#L346) returns:

- `turns`: distinct invocation IDs associated with a non-empty user text event;
- `session.steps` and `turn.steps`: non-user content parts, with function calls and their later responses paired into one step;
- `session.calls` and `turn.calls`: function-response parts, used as completed tool call/response pairs;
- `session.requests` and `turn.requests`: internally tracked unmatched function calls;
- `session.outputTokens` and `turn.outputTokens`: the sum of `CandidatesTokenCount + ThoughtsTokenCount` on non-partial events [pkg/agent/tools/limits/limits.go:424](../../pkg/agent/tools/limits/limits.go#L424).

Turn usage includes events whose `InvocationID` equals `ctx.InvocationID()`, excluding the initial user message [pkg/agent/tools/limits/limits.go:357](../../pkg/agent/tools/limits/limits.go#L357). Session usage includes non-user events across the visible history [pkg/agent/tools/limits/limits.go:371](../../pkg/agent/tools/limits/limits.go#L371). Partial events are skipped [pkg/agent/tools/limits/limits.go:354](../../pkg/agent/tools/limits/limits.go#L354).

```text
each non-partial event in history
  -> user text event?
       -> add unseen InvocationID to session turn count
  -> same InvocationID as current callback?
       -> include non-user event in turn usage
  -> non-user event?
       -> include event in session usage
  -> inspect each content part
       -> FunctionCall: increment unmatched requests
       -> FunctionResponse: pair with a request and increment completed calls
       -> other content: increment steps
  -> UsageMetadata present?
       -> add candidates + thoughts to output tokens
  -> after all events: add remaining unmatched requests to steps
```

These are aggregate facts. None inherently requires re-reading the raw event list at the moment a limit is checked.

### 3.2 Current model response as a delta

`GuardModelResponse` [pkg/agent/tools/limits/limits.go:429](../../pkg/agent/tools/limits/limits.go#L429) first derives historical `u := p.sessionUsage(ctx)` [pkg/agent/tools/limits/limits.go:434](../../pkg/agent/tools/limits/limits.go#L434). It then runs `eventUsage` [pkg/agent/tools/limits/limits.go:404](../../pkg/agent/tools/limits/limits.go#L404) over a synthetic event containing the response passed to the callback, producing `current` [pkg/agent/tools/limits/limits.go:435](../../pkg/agent/tools/limits/limits.go#L435). Checks generally compare historical usage plus `current` against a limit [pkg/agent/tools/limits/limits.go:437](../../pkg/agent/tools/limits/limits.go#L437).

```text
current callback inputs
  -> persisted history
       -> sessionUsage(ctx) = prior u
  -> not-yet-persisted LLMResponse
       -> eventUsage(response) = current
  -> evaluate
       -> u.session + current against session limits
       -> u.turn + current against turn limits
       -> current response parts against event limits
```

This structure already demonstrates the desired data shape:

```text
previous bookkeeping + current response delta -> limit decision
```

Only the first term is obtained by querying and scanning history. The second is already supplied directly by ADK. Provider usage is on the current response, and ADK preserves original `UsageMetadata` when a callback replaces a response without supplying its own metadata [.extern/adk/internal/llminternal/base_flow.go:1238](../../.extern/adk/internal/llminternal/base_flow.go#L1238).

### 3.3 Tool counters are a second, parallel accounting mechanism

`Policy` separately stores `invocationID`, `toolCalls`, and `toolOutputTokens` behind `Policy.mu` [pkg/agent/tools/limits/limits.go:50](../../pkg/agent/tools/limits/limits.go#L50).

- `GuardToolCall` [pkg/agent/tools/limits/limits.go:258](../../pkg/agent/tools/limits/limits.go#L258) increments `toolCalls` [pkg/agent/tools/limits/limits.go:269](../../pkg/agent/tools/limits/limits.go#L269) before tool side effects and resets both counters when the invocation ID changes [pkg/agent/tools/limits/limits.go:264](../../pkg/agent/tools/limits/limits.go#L264).
- `GuardToolResult` [pkg/agent/tools/limits/limits.go:282](../../pkg/agent/tools/limits/limits.go#L282) JSON-encodes the result [pkg/agent/tools/limits/limits.go:290](../../pkg/agent/tools/limits/limits.go#L290), tokenizes it, and increments `toolOutputTokens` by either the complete count [pkg/agent/tools/limits/limits.go:321](../../pkg/agent/tools/limits/limits.go#L321) or the retained count after truncation [pkg/agent/tools/limits/limits.go:328](../../pkg/agent/tools/limits/limits.go#L328).
- These counters do not come from durable history, unlike the similarly named counters in `usage`.

```text
first callback with a new InvocationID
  -> reset Policy.invocationID, toolCalls, toolOutputTokens

BeforeTool
  -> lock Policy.mu
  -> increment toolCalls
  -> compare with turn/tool limits
  -> unlock

AfterTool
  -> encode and count result
  -> lock Policy.mu
  -> add full or retained token count to toolOutputTokens
  -> unlock
```

The mutex exists specifically because these mutable counters share an object with otherwise immutable policy configuration. Nothing about resolving or reading limits requires it. The mutex therefore locates an ownership problem in the current implementation rather than demonstrating a synchronization requirement of limit decisions.

### 3.4 Worked accounting example

Consider a session with one completed invocation, `inv-old`, followed by the beginning of `inv-new` [pkg/agent/tools/limits/limits_test.go:336](../../pkg/agent/tools/limits/limits_test.go#L336). The old invocation has:

1. A user text event.
2. A model response containing one text part and usage metadata with 8 candidate tokens and 3 thought tokens.
3. A model response containing one function call and usage metadata with 5 candidate tokens.
4. A user-authored function response for that call.

The new invocation begins with its user text event already appended. Ignoring partials, the history scan processes the events as follows:

| Event | Session turns | Session steps | Session calls | Session model output | Turn usage for `inv-new` |
| --- | ---: | ---: | ---: | ---: | --- |
| Old user text | 1 | 0 | 0 | 0 | Excluded: old invocation and user content |
| Old model text | 1 | 1 | 0 | 11 | Excluded: old invocation |
| Old function call | 1 | 1 pending request | 0 | 16 total | Excluded: old invocation |
| Old function response | 1 | 1 completed pair | 1 | 16 | Excluded: old invocation |
| New user text | 2 | unchanged | unchanged | 16 | Excluded from turn steps as user content; included in turn count |

The aggregate result is two turns, one completed step/pair, one completed tool call, and sixteen model-output tokens. The function call is not counted as one step and its response as another: the request/response pairing logic collapses them into one accounted pair.

```text
inv-old user text
  -> turns = 1

inv-old model text + usage(8 candidates, 3 thoughts)
  -> steps += 1
  -> outputTokens += 11

inv-old model function call + usage(5 candidates)
  -> requests += 1
  -> outputTokens += 5

inv-old function response
  -> requests -= 1
  -> calls += 1
  -> steps += 1 for the completed pair

inv-new user text
  -> turns = 2
  -> current turn usage remains empty until non-user activity
```

If the next model response in `inv-new` contains text and metadata for four candidate tokens, `GuardModelResponse` [pkg/agent/tools/limits/limits.go:429](../../pkg/agent/tools/limits/limits.go#L429) does not expect that response in the fetched history. It computes a separate delta of one step and four output tokens, then compares prior totals plus that delta.

This example exposes three different data sources that the current implementation treats as if they belonged to one callback-time history query:

- **Session identity and turn membership:** invocation IDs already attached to events/context.
- **Prior committed usage:** known from previously accepted events.
- **Current response delta:** directly present in the `LLMResponse` argument.

It also shows why recomputation is not just redundant I/O. The policy needs semantics for user roles, authors, invocation IDs, part types, partials, unmatched calls, and token metadata on every check. Those semantics belong to an accounting definition, not to a storage retrieval strategy.

### 3.5 Partial and malformed-history behavior

The scan silently ignores nil events and partial events [pkg/agent/tools/limits/limits.go:354](../../pkg/agent/tools/limits/limits.go#L354). It identifies user turns by a conjunction of `Author == "user"`, `Content.Role == genai.RoleUser`, and a non-empty text part [pkg/agent/tools/limits/limits.go:360](../../pkg/agent/tools/limits/limits.go#L360). State-only user events do not create turns. Function-response content with a user role does not create turns.

Unmatched function calls remain in `requests` until the final step adjustment [pkg/agent/tools/limits/limits.go:375](../../pkg/agent/tools/limits/limits.go#L375). Responses without a visible earlier request reduce `requests`, but the value is clamped at zero [pkg/agent/tools/limits/limits.go:420](../../pkg/agent/tools/limits/limits.go#L420) while the response still contributes a step and completed call.

These details are relevant to any maintained accounting model. Initialization and updates must reproduce intentionally defined behavior, not accidentally inherit whatever an event traversal happens to do.

## 4. End-to-end execution and persistence timeline

The timing of callbacks relative to event persistence is essential context [pkg/agent/agents/cue.go:335](../../pkg/agent/agents/cue.go#L335), [.extern/adk/runner/runner.go:936](../../.extern/adk/runner/runner.go#L936).

### 4.1 Session creation and prompt preparation

`SessionCreate` [pkg/agent/runtime/handlers/common/create.go:25](../../pkg/agent/runtime/handlers/common/create.go#L25) calls the service's `Create` [pkg/agent/runtime/handlers/common/create.go:91](../../pkg/agent/runtime/handlers/common/create.go#L91) and receives an ADK session. It stores a veg runtime session containing `Sid`, `Service`, configuration, and environment state [pkg/agent/runtime/handlers/common/create.go:103](../../pkg/agent/runtime/handlers/common/create.go#L103), but does not retain the returned ADK session handle.

For a prompt, the runtime dispatcher executes this path:

```text
SessionChat / NotifyPrompt
  -> runPrompts (one draining loop per session)
  -> executePrompt
  -> executeAgent
  -> common.PreparePrompt
       -> Service.Get(app, user, sid)
       -> resp.Session is the canonical ADK session
       -> read agent/model/systemPrompt from its state
       -> possibly append environment state to that same object
       -> retain veg *agents.Session, not resp.Session
  -> BuildAgentWithSystemPrompt
       -> compileLimits creates SessionServiceFetcher(sess.Service)
       -> addCallbacks captures veg session and policy
  -> runner.New + runner.Run
```

The runner then calls its own `getOrCreateSession` [.extern/adk/runner/runner.go:630](../../.extern/adk/runner/runner.go#L630), which performs another `Get`. Preparation and the runner therefore each resolve the same session before any limit callback runs. The fetcher adds further resolutions later.

### 4.2 User message and admission check

On the ordinary runner path, ADK creates an invocation context containing `storedSession` [.extern/adk/runner/runner.go:861](../../.extern/adk/runner/runner.go#L861), appends the user event [.extern/adk/runner/runner.go:870](../../.extern/adk/runner/runner.go#L870), and only then calls the agent. The agent's `BeforeAgent` callbacks consequently run after that user event has been persisted and appended to canonical memory [.extern/adk/agent/agent.go:194](../../.extern/adk/agent/agent.go#L194).

Veg's `BeforeAgent` callback calls `CheckSession` [pkg/agent/agents/cue.go:345](../../pkg/agent/agents/cue.go#L345). With the fetcher installed, `CheckSession` [pkg/agent/tools/limits/limits.go:506](../../pkg/agent/tools/limits/limits.go#L506) calls `Get` again and scans all events. It checks the already-recorded `u.turns` without adding another turn because the current user event is present [pkg/agent/tools/limits/limits.go:512](../../pkg/agent/tools/limits/limits.go#L512). The existing regression test for first and second prompts verifies this behavior on this path [pkg/agent/tools/limits/limits_test.go:211](../../pkg/agent/tools/limits/limits_test.go#L211).

```text
runner.Run(userMessage)
  -> getOrCreateSession
       -> storedSession is already resolved
  -> create invocation context with storedSession
  -> appendMessageToSession(userMessage)
       -> Service.AppendEvent(storedSession, userEvent)
       -> database commit
       -> canonical in-memory append
  -> agent.Run(invocationContext)
       -> BeforeAgent callback
            -> CheckSession
                 -> SessionServiceFetcher.Get (second resolution in this flow)
                 -> scan all events, including current userEvent
                 -> check u.turns and cumulative session output
```

This ordering explains why a pre-invocation admission check already has current session state without a special callback lookup: the runtime and ADK have both loaded the session, and the user-event append has updated it.

### 4.3 Model request and response

Before each model call, Veg's `BeforeModel` callback may invoke `injectProjectContext` [pkg/agent/agents/context.go:24](../../pkg/agent/agents/context.go#L24). That function can append a synthetic filesystem call/response pair [pkg/agent/agents/context.go:124](../../pkg/agent/agents/context.go#L124) and add the same contents to the model request [pkg/agent/agents/context.go:144](../../pkg/agent/agents/context.go#L144).

After a model response arrives:

```text
ADK AfterModel callback
  -> GuardModelResponse(ctx, response)
       -> historical sessionUsage
       -> current response delta
       -> reject, truncate, or drop excess calls
  -> ADK yields resulting event to runner
  -> runner AppendEvent for non-partial events
  -> executeAgent receives and publishes the event
```

At the callback point the current response has not yet been appended. This is why `GuardModelResponse` explicitly computes `current` [pkg/agent/tools/limits/limits.go:435](../../pkg/agent/tools/limits/limits.go#L435). It does not explain why all previous responses need to be reloaded; those have already passed through application-owned persistence.

### 4.4 Tool execution and result

For a function call, ADK invokes Veg's `BeforeTool` callbacks before the tool runs and `AfterTool` after it returns [.extern/adk/internal/llminternal/base_flow.go:1597](../../.extern/adk/internal/llminternal/base_flow.go#L1597), [.extern/adk/internal/llminternal/base_flow.go:1879](../../.extern/adk/internal/llminternal/base_flow.go#L1879). `AfterTool` merges permission-filtered results [pkg/agent/agents/cue.go:403](../../pkg/agent/agents/cue.go#L403) and calls `GuardToolResult` [pkg/agent/agents/cue.go:406](../../pkg/agent/agents/cue.go#L406).

```text
model event containing FunctionCall
  -> runner persists model event
  -> ADK prepares tool context
  -> BeforeTool callback
       -> permissions.GuardToolCall
       -> limits.GuardToolCall
            -> reset/read/increment Policy-owned invocation counters
       -> GuardBatchArgs
  -> tool.Run(args)
       -> result or error
  -> AfterTool callback (on success)
       -> permissions.MergeFilteredResults
       -> limits.GuardToolResult(result)
            -> SessionServiceFetcher.Get
            -> scan prior history
            -> tokenize current result
            -> update Policy.toolOutputTokens
            -> return original or truncated result
  -> ADK constructs FunctionResponse from result
  -> downstream function-response event
  -> runner persists non-partial response event
```

The function-response event is downstream of this callback. Consequently, `GuardToolResult` [pkg/agent/tools/limits/limits.go:282](../../pkg/agent/tools/limits/limits.go#L282) sees the current tool result directly but not as a persisted event yet. Its current implementation nonetheless reloads all prior history [pkg/agent/tools/limits/limits.go:298](../../pkg/agent/tools/limits/limits.go#L298) to determine a remaining aggregate output budget.

This is the misplaced dependency: a tool result is local data, while cumulative model/session usage belongs to higher-level accounting. The callback should not become a session-history query point merely because it is a convenient final place to truncate output.

### 4.5 Interruption and other application writes

Not every write is a normal runner-emitted non-partial event:

- `injectProjectContext` directly appends two events [pkg/agent/agents/context.go:124](../../pkg/agent/agents/context.go#L124).
- `finalizeInterruptedPartials` persists accumulated partial content [pkg/agent/runtime/prompt_execution.go:167](../../pkg/agent/runtime/prompt_execution.go#L167).
- `finalizeInterruptedCalls` appends terminal interrupted tool responses [pkg/agent/runtime/prompt_execution.go:254](../../pkg/agent/runtime/prompt_execution.go#L254).
- session state APIs append state-delta events [pkg/agent/services/session/service.go:712](../../pkg/agent/services/session/service.go#L712).
- ADK runner compaction has additional reload/append behavior [.extern/adk/runner/runner.go:456](../../.extern/adk/runner/runner.go#L456).

```text
Normal response path
  model/tool execution
    -> ADK emits non-partial event
    -> runner AppendEvent
    -> executeAgent observes event

Project-context path
  BeforeModel
    -> injectProjectContext
    -> Service.Get
    -> AppendEvent(synthetic call)
    -> AppendEvent(synthetic response)
    -> append both contents to current model request

Interrupted-partial path
  executeAgent accumulates partial stream deltas
    -> cancellation
    -> executePrompt finalization
    -> Service.Get
    -> finalizeInterruptedPartials appends accumulated partials

Interrupted-tool path
  executeAgent records invocation IDs
    -> cancellation
    -> executePrompt finalization
    -> Service.Get and scan history
    -> finalizeInterruptedCalls appends unanswered-call responses

State/compaction paths
  session state operation or ADK compaction
    -> service-specific append/reload sequence
```

Any accounting architecture must define which of these transitions affect usage and ensure exactly-once updates. This is why merely moving a counter increment into `executeAgent`'s event loop would not be a complete design. It is also why service-level bookkeeping is a plausible ownership boundary to analyze, though this document does not select it.

## 5. Current history-access mechanism

Real ADK callback/tool wrappers return nil from `ctx.Session()`. The policy therefore carries a `SessionFetcher`, built over the session service, to obtain history independently of the callback context.

```text
callback/tool context
  -> ctx.Session() returns nil
  -> SessionFetcher(app, user, sid)
  -> session.Service.Get
  -> fetched session events
  -> sessionUsage reconstructs totals
  -> cumulative checks evaluate prior totals + current delta
```

The mechanism consists of:

- `Policy.sessions SessionFetcher` [pkg/agent/tools/limits/limits.go:54](../../pkg/agent/tools/limits/limits.go#L54);
- `SessionServiceFetcher(svc)` [pkg/agent/tools/limits/limits.go:71](../../pkg/agent/tools/limits/limits.go#L71), which calls `svc.Get` using `ctx.AppName()`, `ctx.UserID()`, and `ctx.SessionID()` [pkg/agent/tools/limits/limits.go:76](../../pkg/agent/tools/limits/limits.go#L76);
- a fetcher argument to `limits.Compile` [pkg/agent/tools/limits/limits.go:88](../../pkg/agent/tools/limits/limits.go#L88);
- `Policy.sessionEvents`, preferring the fetcher [pkg/agent/tools/limits/limits.go:382](../../pkg/agent/tools/limits/limits.go#L382) and otherwise falling back to `ctx.Session()` [pkg/agent/tools/limits/limits.go:389](../../pkg/agent/tools/limits/limits.go#L389);
- production wiring in `agents.compileLimits` [pkg/agent/agents/cue.go:229](../../pkg/agent/agents/cue.go#L229);
- wrapped-context tests and tests pinning lookup-failure degradation [pkg/agent/tools/limits/limits_test.go:417](../../pkg/agent/tools/limits/limits_test.go#L417), [pkg/agent/tools/limits/limits_test.go:475](../../pkg/agent/tools/limits/limits_test.go#L475), [pkg/agent/tools/limits/limits_test.go:495](../../pkg/agent/tools/limits/limits_test.go#L495).

The tests establish that real wrapped contexts hide the session, that a fetcher can independently return history, and that service errors become nil. They describe the behavior of this mechanism; they do not imply that a service lookup is intrinsic to limit accounting.

## 6. What one fetcher call actually does

`SessionServiceFetcher` [pkg/agent/tools/limits/limits.go:71](../../pkg/agent/tools/limits/limits.go#L71) uses an empty `GetRequest`, so it receives the canonical object rather than a filtered view. The database service [pkg/agent/services/session/service.go:232](../../pkg/agent/services/session/service.go#L232) then:

1. Resolves or creates the canonical map entry for `(app, user, session)` [pkg/agent/services/session/service.go:239](../../pkg/agent/services/session/service.go#L239).
2. Locks that session's `opMu` [pkg/agent/services/session/service.go:240](../../pkg/agent/services/session/service.go#L240).
3. Queries the session row [pkg/agent/services/session/service.go:244](../../pkg/agent/services/session/service.go#L244).
4. Queries all event rows, ordered by timestamp [pkg/agent/services/session/service.go:268](../../pkg/agent/services/session/service.go#L268).
5. Fetches app state [pkg/agent/services/session/service.go:274](../../pkg/agent/services/session/service.go#L274).
6. Fetches user state [pkg/agent/services/session/service.go:278](../../pkg/agent/services/session/service.go#L278).
7. Decodes every event [pkg/agent/services/session/service.go:288](../../pkg/agent/services/session/service.go#L288).
8. Calls `replace` to replace canonical state, event slice, and update time [pkg/agent/services/session/service.go:294](../../pkg/agent/services/session/service.go#L294), [pkg/agent/services/session/session.go:65](../../pkg/agent/services/session/session.go#L65).
9. Returns the canonical pointer [pkg/agent/services/session/service.go:299](../../pkg/agent/services/session/service.go#L299).
10. `Events()` takes the session `mu` read lock and clones the event-pointer slice [pkg/agent/services/session/session.go:54](../../pkg/agent/services/session/session.go#L54), [pkg/agent/services/session/session.go:48](../../pkg/agent/services/session/session.go#L48).
11. `sessionUsage` walks the clone and reconstructs all counters [pkg/agent/tools/limits/limits.go:346](../../pkg/agent/tools/limits/limits.go#L346).

```text
CheckSession / GuardModelResponse / GuardToolResult
  -> p.sessionUsage(ctx)
       -> p.sessionEvents(ctx)
            -> p.sessions(ctx)
                 -> svc.Get(app, user, sid)
                      -> canonical(app, user, sid)
                      -> opMu.Lock
                      -> SELECT session
                      -> SELECT all events
                      -> SELECT app state
                      -> SELECT user state
                      -> decode events
                      -> canonical.replace(state, events, updateTime)
                      -> return canonical pointer
                      -> opMu.Unlock
            -> sess.Events()
                 -> mu.RLock and clone event-pointer slice
       -> iterate every event
       -> return aggregate usage
  -> compare usage and current payload with configured limits
```

One fetcher call performs multiple database queries before returning data to the policy. Their exact number matters less than the fact that a policy decision crosses the persistence layer at all.

This also means `Get` is not a passive read from the perspective of application memory. It is a refresh that writes the canonical object. A limit check can therefore serialize with appends and other refreshes and can replace event-pointer slices observed by other holders.

A failed lookup returns nil from the fetcher [pkg/agent/tools/limits/limits.go:81](../../pkg/agent/tools/limits/limits.go#L81). `sessionUsage` treats nil exactly like an empty history [pkg/agent/tools/limits/limits.go:349](../../pkg/agent/tools/limits/limits.go#L349). An unreachable or inconsistent store therefore makes cumulative limits silently pass instead of producing an observable accounting failure.

### 6.1 What changes across one ordinary turn

The same sequence is repeated at each history-derived check [pkg/agent/agents/cue.go:345](../../pkg/agent/agents/cue.go#L345), [pkg/agent/agents/cue.go:398](../../pkg/agent/agents/cue.go#L398), [pkg/agent/agents/cue.go:410](../../pkg/agent/agents/cue.go#L410). For an invocation with one admission check, two model responses, and one tool result, the retrieval timeline is:

```text
BeforeAgent: CheckSession
  -> Get + decode all prior/current events + scan

AfterModel response 1: GuardModelResponse
  -> Get + decode all prior/current events + scan
  -> response 1 itself is evaluated separately as current

AfterTool result 1: GuardToolResult
  -> Get + decode all events including response 1 + scan
  -> tool result itself is evaluated separately

AfterModel response 2: GuardModelResponse
  -> Get + decode all events including response 1/tool result + scan
  -> response 2 itself is evaluated separately as current
```

Each point has a different amount of durable history, but the operation performed by the policy is the same aggregate computation. Meanwhile, the service already updated canonical memory after every successful append [pkg/agent/services/session/service.go:762](../../pkg/agent/services/session/service.go#L762). The repeated `Get` is therefore not discovering new kinds of information; it is refreshing and re-deriving state at every decision.

### 6.2 Read, refresh, and replacement are distinct operations

Calling `Get` has three effects that are easy to conflate:

| Effect | What happens | Why it matters |
| --- | --- | --- |
| Resolve | Find/create canonical entry for identity [pkg/agent/services/session/service.go:239](../../pkg/agent/services/session/service.go#L239) | Repeats resolution already done by preparation and runner |
| Refresh | Query durable rows and decode them [pkg/agent/services/session/service.go:244](../../pkg/agent/services/session/service.go#L244) | Crosses storage boundary during enforcement |
| Replace | Assign refreshed state/events/update time to canonical object [pkg/agent/services/session/service.go:294](../../pkg/agent/services/session/service.go#L294) | Mutates shared application memory during a nominal read |

The policy only wants the resulting usage. It does not need any of those operations to be its responsibility.

### 6.3 Failure is converted into a different semantic state

A session with zero accounted activity and a session whose history could not be loaded both produce zero-valued `usage`:

```text
valid empty session
  -> Events() is empty
  -> usage = zero

failed Get
  -> fetcher returns nil
  -> sessionEvents returns nil
  -> usage = zero
```

The downstream comparison cannot distinguish those cases. This is not simply an error-handling preference; it destroys the distinction between "known no usage" and "usage unknown." A direct bookkeeping model can preserve that distinction without introducing a second lookup error channel into every check.

## 7. Direct state and lifecycle facts

Several implementation facts define the actual design space independently of how history is currently fetched [pkg/agent/tools/limits/limits.go:382](../../pkg/agent/tools/limits/limits.go#L382), [pkg/agent/services/session/session.go:54](../../pkg/agent/services/session/session.go#L54).

### 7.1 The callback wrapper restricts one accessor, not access to the object

`ctx.Session()` is unavailable through callback/tool wrappers [.extern/adk/agent/callback_context_wrapper.go:125](../../.extern/adk/agent/callback_context_wrapper.go#L125), [.extern/adk/agent/tool_context_wrapper.go:123](../../.extern/adk/agent/tool_context_wrapper.go#L123). `PreparePrompt` nevertheless receives the canonical session before agent construction [pkg/agent/runtime/handlers/common/chat.go:64](../../pkg/agent/runtime/handlers/common/chat.go#L64), and callback construction already captures veg's runtime session [pkg/agent/agents/cue.go:335](../../pkg/agent/agents/cue.go#L335). The object can therefore be retained through application-owned construction paths without resolving its identity again.

A service-side in-memory accessor would still require an identity lookup after setup has already resolved that identity to an object. It would also leave history-based aggregate reconstruction unchanged.

### 7.2 Canonical state is live application memory

`Create` and unfiltered `Get` return the canonical object [pkg/agent/services/session/service.go:162](../../pkg/agent/services/session/service.go#L162), [pkg/agent/services/session/service.go:299](../../pkg/agent/services/session/service.go#L299). Successful `AppendEvent` calls commit to storage and then append to that object's in-memory history [pkg/agent/services/session/service.go:756](../../pkg/agent/services/session/service.go#L756), [pkg/agent/services/session/service.go:762](../../pkg/agent/services/session/service.go#L762). `Splice` replaces its contents [pkg/agent/services/session/service.go:584](../../pkg/agent/services/session/service.go#L584). A retained canonical reference is therefore different from an invocation-start snapshot: it reflects subsequent mutations to the same canonical object.

```text
Service.AppendEvent(canonical, event)
  -> database transaction succeeds
  -> canonical.appendEvent(event)
  -> existing canonical observers see the appended event

Service.Get(identity)
  -> reread stored rows
  -> canonical.replace(...)
  -> return the same canonical identity
```

This behavior means direct access and history snapshots are separate choices. Retaining the object does not itself choose snapshot semantics.

### 7.3 Policy locking and session locking have different causes

`Policy.mu` [pkg/agent/tools/limits/limits.go:57](../../pkg/agent/tools/limits/limits.go#L57) protects invocation counters stored in `Policy`; it does not protect the resolved limits. Its presence follows from the policy object's ownership of mutable accounting.

The session service's locks [pkg/agent/services/session/session.go:21](../../pkg/agent/services/session/session.go#L21), [pkg/agent/services/session/session.go:23](../../pkg/agent/services/session/session.go#L23) coordinate canonical state and persistence operations. Fetching history through `Get` makes a policy decision enter that persistence coordination, even though the resulting decision only needs usage data.

### 7.4 Observation points are not interchangeable

`executeAgent` observes normal non-partial events after runner persistence [pkg/agent/runtime/prompt_execution.go:131](../../pkg/agent/runtime/prompt_execution.go#L131). `AfterModel` observes a response before persistence [pkg/agent/agents/cue.go:410](../../pkg/agent/agents/cue.go#L410). `AfterTool` observes a result before its function-response event exists [pkg/agent/agents/cue.go:398](../../pkg/agent/agents/cue.go#L398). Interrupted partials and direct application writes follow additional paths.

Consequently, no single callback or event-stream observation point describes every accounting transition. These timing facts constrain where bookkeeping can be authoritative; they do not require callbacks to call `Get`.

### 7.5 Runner ordering applies to the path where it was established

On the ordinary runner path, the current user event is appended before `BeforeAgent` [.extern/adk/runner/runner.go:870](../../.extern/adk/runner/runner.go#L870), which explains the current `maxTurns` check [pkg/agent/tools/limits/limits.go:515](../../pkg/agent/tools/limits/limits.go#L515). Other ADK execution modes should not inherit that assumption without corresponding evidence. The important distinction is between a path-specific ordering fact and a universal callback guarantee.

## 8. The discard-and-relookup cycle

The most direct evidence of misplaced data ownership is this sequence in `PreparePrompt` [pkg/agent/runtime/handlers/common/chat.go:63](../../pkg/agent/runtime/handlers/common/chat.go#L63):

```text
Get(app, user, sid)
  -> resp.Session (canonical ADK session)
  -> read agent/model/systemPrompt state
  -> use the same object for environment AppendEvent
  -> return PreparedPrompt containing only veg's *agents.Session
```

`agents.Session` [pkg/agent/agents/session.go:14](../../pkg/agent/agents/session.go#L14) retains `Sid`, `Service`, configuration, and prompt bookkeeping, but not `resp.Session`. Agent construction then creates a `SessionServiceFetcher` from `Service` [pkg/agent/agents/cue.go:229](../../pkg/agent/agents/cue.go#L229), allowing callbacks to resolve identity back to the object preparation just had.

In plain data-flow terms:

```text
resolved object
  -> discard object, retain its ID and repository
  -> callback receives the same identity through ADK
  -> repository lookup
  -> resolved object again
```

There is no distributed-system boundary in that loop. It is one process, one runtime, one canonical session implementation, and application-owned callbacks.

The service's append behavior confirms why subsequent policy reads do not require reconciliation with storage. After a successful append, both durable state and canonical memory include the event. Reloading all rows does not reveal an application event that the canonical object lacks; it introduces another write and another failure mode.

The direct inputs available at enforcement are:

| Information | Existing producer or holder | Required form at check time |
| --- | --- | --- |
| Policy values | Resolved config captured by `Policy` | Immutable fields |
| Session object | `Create` [pkg/agent/services/session/service.go:162](../../pkg/agent/services/session/service.go#L162), `PreparePrompt` [pkg/agent/runtime/handlers/common/chat.go:64](../../pkg/agent/runtime/handlers/common/chat.go#L64), ADK invocation context [.extern/adk/runner/runner.go:861](../../.extern/adk/runner/runner.go#L861) | Retained reference, not identity re-resolution |
| Prior committed activity | Canonical session and application-owned append path [pkg/agent/services/session/service.go:762](../../pkg/agent/services/session/service.go#L762) | Session bookkeeping |
| Current model delta | `GuardModelResponse`'s `LLMResponse` [pkg/agent/tools/limits/limits.go:429](../../pkg/agent/tools/limits/limits.go#L429) | Content parts and `UsageMetadata` |
| Current tool call/result | Tool callback arguments and return value | Local call/result data |
| Current invocation | `ctx.InvocationID()` | Selection/reset of turn bookkeeping |

None requires a database query during enforcement.

### 8.1 Direct data flow compared with reconstruction

The two flows below operate over the same underlying activity. The difference is when aggregate state is produced [pkg/agent/tools/limits/limits.go:346](../../pkg/agent/tools/limits/limits.go#L346).

```text
Current reconstruction flow
  event accepted
    -> persisted and appended to canonical history
    -> no usage retained
  later limit decision
    -> reload all events
    -> derive all usage again
    -> add current callback delta
    -> decide

Direct state flow
  event accepted
    -> persisted and appended to canonical history
    -> accounting owner applies event delta once
  later limit decision
    -> read current usage
    -> add current callback delta
    -> decide
```

The direct flow does not introduce another source of truth for the conversation. Durable events remain the conversation record. Usage is derived bookkeeping whose updates follow accepted transitions. The distinction is between deriving at transition time and deriving at every read.

### 8.2 Why identity is not the required input

App name, user ID, and session ID are coordinates for finding a session [pkg/agent/services/session/service.go:239](../../pkg/agent/services/session/service.go#L239). They are necessary at initial resolution. Once preparation or the runner has a `session.Session`, the callback's policy question no longer needs those coordinates.

```text
Initial resolution requires coordinates
  (app, user, sid) -> canonical session

Subsequent decision requires values
  (current usage, resolved limits, current payload) -> result
```

Reintroducing coordinates at every decision turns object access into repository access. Retaining an object or its bookkeeping is not an optimization of that lookup; it removes a lookup that the decision never needed.

## 9. Accounting should follow state transitions, not audit-log searches

The current policy treats durable events as an audit log from which all counters are repeatedly derived. That conflates two valid but different uses of history:

- **Audit/replay:** reconstructing state when a session is first loaded or when deliberate history mutation requires reconciliation.
- **Routine enforcement:** reading current usage and applying the current delta.

A direct accounting lifecycle has two moments:

1. **Establish state:** initial session creation starts with empty usage; loading an existing session initializes its bookkeeping from stored state.
2. **Apply a delta:** accepting/committing a model response, tool interaction, or other accounted transition updates usage exactly once.

```text
create or load session
  -> initialize session usage

begin invocation
  -> initialize or select turn usage

receive model response / tool result
  -> derive current delta directly from payload
  -> evaluate current usage + delta

accept the resulting transition
  -> update usage exactly once at its accounting boundary
  -> next decision sees updated usage
```

Enforcement then reads current usage and evaluates a proposed or newly arrived delta. This is ordinary bookkeeping, not a cache optimization layered over `sessionUsage` [pkg/agent/tools/limits/limits.go:346](../../pkg/agent/tools/limits/limits.go#L346).

### 9.1 Correctness questions that replace fetch freshness questions

- Is usage initialized exactly once when a session enters the runtime?
- Is every committed accounting delta applied exactly once, including application-injected events and interruption finalization?
- Are failed persistence operations excluded from committed usage?
- Are partial responses excluded or finalized according to one consistent rule?
- Do splice/clone/replacement operations rebuild or adjust bookkeeping at their owning boundary?
- Is the current model response counted once, rather than once in a callback and again after persistence?
- Are session totals and in-flight turn totals updated at clearly distinguished transitions?

These are lifecycle invariants. A snapshot accessor or moving `sessionUsage` to another package answers none of them.

The comment above `CheckSession` [pkg/agent/tools/limits/limits.go:504](../../pkg/agent/tools/limits/limits.go#L504) says deriving from durable events prevents stale aggregate counters after clone/splice. That avoids mutation-aware bookkeeping by paying for full derivation on each check. If bookkeeping becomes authoritative, mutation operations need explicit reconciliation semantics instead. That is an architectural requirement to define, not a reason to retain callback queries.

### 9.2 Lifecycle transition matrix

The application already has named operations for every important lifecycle change. Maintained accounting needs a defined relationship to each operation rather than a fallback full scan at arbitrary callback points.

| Transition | Existing information at that boundary | Accounting question |
| --- | --- | --- |
| Create session | New empty canonical session [pkg/agent/services/session/service.go:162](../../pkg/agent/services/session/service.go#L162) | Initialize empty usage |
| Load session | Stored events and state [pkg/agent/services/session/service.go:232](../../pkg/agent/services/session/service.go#L232) | Initialize or reconstruct usage once |
| Append user event | Exact event and invocation ID | Does it create/count a turn? |
| Accept model event | Response content and usage metadata | Apply steps, requests, output usage once |
| Accept function response | Function-response parts | Complete pending pairs and update calls/steps |
| Inject context | Exact synthetic call and response | Include or exclude by the same accounting definition |
| Persist interrupted partial | Accumulated partial event | Define whether partial usage is excluded until finalized |
| Finalize interrupted call | Synthetic terminal response | Close outstanding pair without duplicating prior call |
| Splice history | Removed and inserted events [pkg/agent/services/session/service.go:585](../../pkg/agent/services/session/service.go#L585) | Reconcile/rebuild usage at mutation boundary |
| Clone session | Copied history under new identity [pkg/agent/services/session/service.go:482](../../pkg/agent/services/session/service.go#L482) | Initialize cloned bookkeeping consistently |
| Delete session | Removed canonical identity | End lifecycle; no later policy decision should resolve it |

This matrix is not a demand to hand-write unrelated counter updates everywhere. It identifies the small set of lifecycle operations whose semantics must be centralized. A coherent owner can cover them without exposing storage details to policy checks.

### 9.3 Exactly-once is an ordering property, not a cache property

Suppose a model response is counted in `AfterModel` [pkg/agent/agents/cue.go:410](../../pkg/agent/agents/cue.go#L410), and the resulting event is counted again in `AppendEvent` [pkg/agent/services/session/service.go:712](../../pkg/agent/services/session/service.go#L712). The same response contributes twice. Conversely, counting only normal runner events misses direct context injection unless that path also updates accounting.

```text
Incorrect: two independent increments
  AfterModel(response)       -> usage += response
  AppendEvent(responseEvent) -> usage += response again

Incorrect: incomplete observation
  executeAgent(event stream) -> usage += event
  injectProjectContext       -> appends events outside normal stream observation

Required semantic rule
  one accepted transition
    -> one accounting delta
    -> all observation paths converge on that rule
```

This is why moving counters alone is insufficient. Ownership and transition definitions determine correctness; a counter location by itself does not.

### 9.4 Committed versus in-flight usage

The current callback order naturally distinguishes two categories:

- **Committed usage:** prior events accepted into the session.
- **In-flight delta:** the current model response or tool result, which has not yet been persisted.

```text
prior committed events
  -> committed session/turn usage

AfterModel or AfterTool payload
  -> in-flight delta, not yet committed
  -> decision uses committed usage + in-flight delta

successful persistence
  -> that delta becomes committed
  -> it must not also remain as a second in-flight charge
```

`GuardModelResponse` already computes the latter separately [pkg/agent/tools/limits/limits.go:435](../../pkg/agent/tools/limits/limits.go#L435). A coherent design needs to state when in-flight usage becomes committed and which checks see which category. Without that statement, naïvely adding counters to both callbacks and `AppendEvent` would double-count. This timing issue deserves more attention than history size.

### 9.5 Worked end-to-end usage progression

Using the earlier `inv-new` example, suppose committed session usage starts at 16 model-output tokens. A new response contributes 4, followed by a tool result charged at 20 locally counted tokens.

| Point | Committed model output | In-flight model delta | Locally charged tool output | Decision input |
| --- | ---: | ---: | ---: | --- |
| Before response | 16 | 0 | 0 | Session/turn admission totals |
| `AfterModel` [pkg/agent/agents/cue.go:410](../../pkg/agent/agents/cue.go#L410) | 16 | 4 | 0 | 16 + 4 against model-output budget |
| Model event committed | 20 | 0 | 0 | Next check sees committed 20 |
| `AfterTool` [pkg/agent/agents/cue.go:398](../../pkg/agent/agents/cue.go#L398) | 20 | 0 | current result 20 | Tool shaping and any defined aggregate budget |
| Tool response committed | 20 | 0 | 20 under applicable tool accounting | Next model/invocation check |

The key point is that the current model delta stops being in-flight once its event is committed. A second increment at that point would be double-counting unless the accounting model deliberately transfers rather than duplicates the delta.

## 10. Enforcement points have different jobs

The callbacks referenced here are installed in `addCallbacks` [pkg/agent/agents/cue.go:335](../../pkg/agent/agents/cue.go#L335).

### 10.1 Invocation admission

Session admission checks such as maximum turns or already-exhausted cumulative budgets belong at the invocation boundary. Preparation already loads the session and configuration. There is no reason for this check to rediscover either through an ADK callback.

```text
session prepared + current user event accepted
  -> read current session usage
  -> compare with maxTurns and session budgets
  -> allow invocation, or return admission limit result
```

The current user event is appended before `BeforeAgent` on the ordinary path [.extern/adk/runner/runner.go:870](../../.extern/adk/runner/runner.go#L870). Admission semantics must explicitly account for whether the current turn is included, as the existing `maxTurns` regression [pkg/agent/tools/limits/limits_test.go:211](../../pkg/agent/tools/limits/limits_test.go#L211) demonstrates.

### 10.2 Model response gate

The complete response contains new content parts and, when supplied by the provider, usage metadata. Session and turn checks can be expressed as current totals plus this response delta. History is not an input.

```text
prior session/turn usage + response payload
  -> derive steps, calls, and output tokens from response
  -> check cumulative limits
  -> shape individual response parts
  -> emit accepted response for persistence
```

This callback [pkg/agent/tools/limits/limits.go:429](../../pkg/agent/tools/limits/limits.go#L429) also drops excess function calls before execution [pkg/agent/tools/limits/limits.go:461](../../pkg/agent/tools/limits/limits.go#L461) and truncates individual response parts [pkg/agent/tools/limits/limits.go:471](../../pkg/agent/tools/limits/limits.go#L471). Those response-shaping responsibilities are conceptually separate from cumulative accounting even if they remain in nearby code.

### 10.3 Tool call and result shaping

Tool-local concerns are directly available:

- permission checks and per-tool call limits before side effects [pkg/agent/agents/cue.go:380](../../pkg/agent/agents/cue.go#L380);
- batch cardinality before execution [pkg/agent/tools/limits/limits.go:246](../../pkg/agent/tools/limits/limits.go#L246);
- per-result truncation after execution [pkg/agent/tools/limits/limits.go:314](../../pkg/agent/tools/limits/limits.go#L314).

```text
BeforeTool: tool + args + relevant current counts
  -> authorize call
  -> check call/batch limits
  -> execute or reject before side effects

AfterTool: tool + result + applicable output limits
  -> shape/truncate this result
  -> return FunctionResponse data
```

An overall session token limit is not a tool-local concern. Even the current turn-output calculation is not truly local: it combines provider model-output metadata, tokenizer-derived tool-result size, and callback-mutated policy counters. Adding full history access to `AfterTool` deepens that coupling.

This does not prescribe whether an aggregate budget should gate the next model request, be checked at invocation admission, or be enforced at another higher-level point. It establishes that reconstructing overall session usage inside a per-tool callback is the wrong dependency.

### 10.4 Persistence boundary

The application owns `AppendEvent` [pkg/agent/services/session/service.go:712](../../pkg/agent/services/session/service.go#L712) and has the exact event being committed. That is a natural accounting transition if session bookkeeping is service-owned. Callback and runtime response payloads offer the same deltas before persistence if bookkeeping is runtime-owned.

```text
candidate event
  -> persistence/accounting owner receives exact event
  -> commit succeeds
  -> committed bookkeeping reflects event once
  -> later enforcement sees updated totals

commit fails
  -> committed bookkeeping does not include event
  -> failure remains observable
```

Ownership remains open here. Both models can avoid lookups and history scans; both need explicit exactly-once and failure semantics.

## 11. What `Policy.mu` actually demonstrates

`Policy` [pkg/agent/tools/limits/limits.go:50](../../pkg/agent/tools/limits/limits.go#L50) contains resolved configuration, guidance, selector data, and a tokenizer reference. Those inputs are established during compilation. It also contains `invocationID`, `toolCalls`, and `toolOutputTokens` [pkg/agent/tools/limits/limits.go:58](../../pkg/agent/tools/limits/limits.go#L58), which change during execution. `Policy.mu` exists for the second group, not the first.

The distinction matters: a mutex around concurrent counter mutation can be technically necessary for the code as written without being inherent to limit policy. Here it is a consequence of placing invocation accounting in the configuration object.

The current path connects two separate workarounds:

```text
policy decision
  -> session lookup through persistence locks
  -> history reconstruction
  -> invocation-counter mutation inside Policy under Policy.mu
```

The data-flow facts already established above support a different boundary without requiring any additional synchronization policy:

```text
resolved limits + current session/turn accounting + current payload
  -> decision
```

Resolved limits do not change during these calls. The current accounting belongs to the session/invocation lifecycle rather than to the policy object. With that ownership separation, `Policy` has no mutable fields and therefore nothing for `Policy.mu` to protect. This conclusion follows from removing policy-owned state; it does not assume that all session implementations or callbacks are single-threaded.

The session service's `mu` and `opMu` are separate persistence concerns. They neither justify `Policy.mu` nor need to participate in a decision that consumes current in-memory accounting.

### 11.1 Read-only configuration versus execution state

The fields on `Policy` can be divided by whether they change after `Compile`:

| Field group | Changes after compilation? | Reason for existence |
| --- | --- | --- |
| `config`, `guidance`, `tokens`, `selectors` | No | Resolved policy and its supporting operations [pkg/agent/tools/limits/limits.go:51](../../pkg/agent/tools/limits/limits.go#L51) |
| `sessions` | No after construction | Access strategy injected into policy [pkg/agent/tools/limits/limits.go:54](../../pkg/agent/tools/limits/limits.go#L54) |
| `invocationID` | Yes, when invocation changes | Tracks ownership of following counters [pkg/agent/tools/limits/limits.go:58](../../pkg/agent/tools/limits/limits.go#L58) |
| `toolCalls` | Yes, before each tool | Invocation accounting [pkg/agent/tools/limits/limits.go:59](../../pkg/agent/tools/limits/limits.go#L59) |
| `toolOutputTokens` | Yes, after each result | Invocation accounting [pkg/agent/tools/limits/limits.go:60](../../pkg/agent/tools/limits/limits.go#L60) |
| `mu` | Actively used | Protects the preceding mutable fields [pkg/agent/tools/limits/limits.go:57](../../pkg/agent/tools/limits/limits.go#L57) |

The mutex is not guarding a dynamically updated ruleset. It is guarding execution state that happens to share an allocation with the ruleset.

### 11.2 Invocation reset is implicit and distributed

The current invocation lifecycle is not initialized by one explicit accounting call. `beginInvocation` compares IDs in multiple guard paths, while `GuardToolCall` has its own equivalent reset logic under the lock [pkg/agent/tools/limits/limits.go:264](../../pkg/agent/tools/limits/limits.go#L264).

```text
CheckSession
  -> beginInvocation(current ID)

GuardToolCall
  -> compare current ID and reset if changed
  -> increment calls

GuardToolResult
  -> beginInvocation(current ID)
  -> later increment output tokens
```

This distributes lifecycle responsibility across enforcement methods. The policy is not merely deciding; it is detecting invocation boundaries and mutating counters. That role confusion persists independently of whether history is fetched through a service or exposed directly by ADK.

### 11.3 Why removing only the mutex would be incorrect

The current callbacks can share a `Policy` pointer [pkg/agent/agents/cue.go:335](../../pkg/agent/agents/cue.go#L335), so deleting `Policy.mu` [pkg/agent/tools/limits/limits.go:57](../../pkg/agent/tools/limits/limits.go#L57) while leaving the counters in place would remove protection without fixing ownership. The architectural point is not that synchronization can simply be deleted from the existing statements. It is that these statements do not belong in the policy object.

```text
Not sufficient
  remove Policy.mu
  keep shared mutable invocation counters in Policy

Ownership correction
  remove invocation counters from Policy
  maintain them in the invocation/session lifecycle
  supply current values to decisions
  Policy has no mutable state left to guard
```

This distinction keeps the conclusion grounded in the implementation rather than treating all concurrency control as unnecessary.

## 12. Token accounting is not one uniform quantity

`GuardModelResponse` uses provider metadata: candidates plus thoughts [pkg/agent/tools/limits/limits.go:424](../../pkg/agent/tools/limits/limits.go#L424). `GuardToolResult` uses a tokenizer over JSON-encoded tool results [pkg/agent/tools/limits/limits.go:316](../../pkg/agent/tools/limits/limits.go#L316). Both feed the same remaining turn budget.

```text
model response
  -> provider UsageMetadata
  -> CandidatesTokenCount + ThoughtsTokenCount
  -> session/turn model-output usage

tool result
  -> json.Marshal(result)
  -> tokenizer.CountTokens(encoded result)
       -> HTTP provider request when configured
       -> local tokenizer fallback on provider failure
  -> truncation if needed
  -> Policy.toolOutputTokens

GuardToolResult remaining budget
  = turn.maxOutputTokens
    - sessionUsage().turn.outputTokens
    - Policy.toolOutputTokens
```

This raises semantic questions independent of the fetcher:

- Is the budget provider-reported model output only, or all content sent back into a model?
- Does a locally tokenized function response use the same model/encoding as the provider metadata?
- Is truncation intended to cap each result, total tool content, or total invocation output?
- Are retained tokens or originally produced tokens charged? Current code charges retained tokens for tool results.

With `provider: "http"` [pkg/agent/tools/limits/tokenizer.go:42](../../pkg/agent/tools/limits/tokenizer.go#L42), `countTokens` [pkg/agent/tools/limits/limits.go:336](../../pkg/agent/tools/limits/limits.go#L336) first asks the remote tokenizer and falls back locally on failure [pkg/agent/tools/limits/limits.go:340](../../pkg/agent/tools/limits/limits.go#L340). Thus a per-tool callback can perform network I/O even after the session database read is removed. This is another reason to distinguish local result shaping from cumulative token accounting rather than optimize the fetcher alone.

### 12.1 Two measurement paths in one subtraction

The model and tool paths are not measuring the same object:

| Aspect | Model output | Tool output |
| --- | --- | --- |
| Input | Provider response metadata [pkg/agent/tools/limits/limits.go:423](../../pkg/agent/tools/limits/limits.go#L423) | JSON serialization of result map [pkg/agent/tools/limits/limits.go:290](../../pkg/agent/tools/limits/limits.go#L290) |
| Authority | Model/provider usage response | Configured local or HTTP tokenizer [pkg/agent/tools/limits/tokenizer.go:29](../../pkg/agent/tools/limits/tokenizer.go#L29) |
| Token fields | Candidates plus thoughts | Count of encoded JSON text |
| Timing | `AfterModel`, before persistence [pkg/agent/agents/cue.go:410](../../pkg/agent/agents/cue.go#L410) | `AfterTool`, before function-response persistence [pkg/agent/agents/cue.go:398](../../pkg/agent/agents/cue.go#L398) |
| Storage | Current counter in `Policy.toolOutputTokens` [pkg/agent/tools/limits/limits.go:60](../../pkg/agent/tools/limits/limits.go#L60) | Same remaining turn budget |

The remaining-budget formula assumes these quantities are commensurate. That assumption needs an explicit semantic justification; direct state access does not resolve it.

### 12.2 Local truncation and cumulative charging are different decisions

For one tool result [pkg/agent/tools/limits/limits.go:282](../../pkg/agent/tools/limits/limits.go#L282), the code can:

1. Determine a per-event or remaining-turn maximum.
2. Serialize the result.
3. Truncate the serialized text.
4. Return a replacement response map if truncation occurred.
5. Charge either full or retained tokens to mutable tool accounting.

```text
tool result
  -> choose maximum
  -> serialize
  -> truncate?
       |- no  -> charge counted full result -> return nil (keep original result)
       `- yes -> charge retained prefix   -> return replacement map
```

Only steps 1 and 5 require cumulative accounting. Serialization and per-result truncation are local. Splitting those responsibilities conceptually makes clear why an overall session history lookup is not a natural prerequisite for returning a bounded tool result.

### 12.3 The HTTP tokenizer adds another external dependency

Even with no session `Get`, the no-truncation branch can make an HTTP count request [pkg/agent/tools/limits/limits.go:316](../../pkg/agent/tools/limits/limits.go#L316). The callback path can therefore contain:

```text
AfterTool
  -> database reads for session history
  -> full history scan
  -> HTTP tokenizer request
  -> local fallback if request fails
  -> policy counter update
```

These are independent external/state dependencies accumulated around one local result. Direct accounting removes the first two; it does not answer whether remote counting belongs in the third.

## 13. The small ADK patch

Yes: a very small ADK patch would remove the callback-context obstacle itself.

In:

- `.extern/adk/agent/callback_context_wrapper.go` [.extern/adk/agent/callback_context_wrapper.go:125](../../.extern/adk/agent/callback_context_wrapper.go#L125)
- `.extern/adk/agent/tool_context_wrapper.go` [.extern/adk/agent/tool_context_wrapper.go:123](../../.extern/adk/agent/tool_context_wrapper.go#L123)

`Session()` currently logs and returns nil [.extern/adk/agent/callback_context_wrapper.go:125](../../.extern/adk/agent/callback_context_wrapper.go#L125), [.extern/adk/agent/tool_context_wrapper.go:123](../../.extern/adk/agent/tool_context_wrapper.go#L123). Each wrapper's underlying `Context` already exposes `Session()`, and `commonContext.Session()` forwards to its invocation context [.extern/adk/agent/common_context.go:474](../../.extern/adk/agent/common_context.go#L474). Forwarding this one method, as the wrappers already do for `AppName`, `UserID`, `SessionID`, `State`, and `ReadonlyState`, would expose the session already carried by the invocation through the public callback API.

```text
current behavior
  invocationContext.Session = storedSession
    -> commonContext.Session() forwards storedSession
    -> callback/tool wrapper.Session()
         -> log "not supported"
         -> return nil
    -> veg falls back to identity-based Service.Get

with two forwarding methods
  invocationContext.Session = storedSession
    -> commonContext.Session() forwards storedSession
    -> callback/tool wrapper.Session() forwards to underlying context
    -> callback receives storedSession directly
```

Conceptually, the entire production change is two forwarding method bodies, plus updating tests that currently assert nil.

Useful effects:

1. Callback code could access the invocation's session instead of using identifiers for a service lookup.
2. `injectProjectContext` [pkg/agent/agents/context.go:24](../../pkg/agent/agents/context.go#L24) could potentially use the invocation session for appends rather than calling `Get` [pkg/agent/agents/context.go:103](../../pkg/agent/agents/context.go#L103) solely to recover a handle and freshness token.
3. Tests could exercise real wrapped contexts without manufacturing a separate session source.

The patch would **not**, by itself, define usage ownership, remove aggregate scans, fix mixed token bases, or establish accounting around every persistence path. Nor is it a prerequisite for direct callback access: callbacks are constructed where the canonical handle can already be retained.

Its value is narrow and real: it removes an artificial API restriction. It should not be used to justify retaining history-derived accounting.

### 13.1 Why forwarding is coherent with the existing wrappers

The wrappers already forward methods whose implementations consult the invocation session ([.extern/adk/agent/common_context.go:556](../../.extern/adk/agent/common_context.go#L556), [.extern/adk/agent/common_context.go:564](../../.extern/adk/agent/common_context.go#L564), [.extern/adk/agent/common_context.go:568](../../.extern/adk/agent/common_context.go#L568), [.extern/adk/agent/common_context.go:537](../../.extern/adk/agent/common_context.go#L537)):

```text
wrapper.AppName()
  -> commonContext.AppName()
  -> invocationContext.Session().AppName()

wrapper.UserID()
  -> commonContext.UserID()
  -> invocationContext.Session().UserID()

wrapper.SessionID()
  -> commonContext.SessionID()
  -> invocationContext.Session().ID()

wrapper.State()
  -> commonContext.State()
  -> invocationContext.Session().State()
```

Thus the current API exposes values derived from the session while hiding the session object itself. Forwarding `Session()` removes that asymmetry; it does not create a new session or introduce a second source of session state.

### 13.2 Scope of the ADK change

| Concern | Affected by forwarding `Session()`? | Reason |
| --- | --- | --- |
| Callback access to invocation session | Yes | Existing object becomes reachable |
| Identity-based fetch in context injection | Can become unnecessary | Append can use the invocation handle |
| Policy history scan | No | `sessionUsage` [pkg/agent/tools/limits/limits.go:346](../../pkg/agent/tools/limits/limits.go#L346) would still traverse events if left unchanged |
| Mutable counters in `Policy` | No | Those fields and lifecycle are veg code [pkg/agent/tools/limits/limits.go:58](../../pkg/agent/tools/limits/limits.go#L58) |
| Usage bookkeeping ownership | No | Still requires an application decision |
| Token semantics | No | Provider and tokenizer measurements are unchanged |
| Direct/interrupted writes | No | Their paths still need accounting rules |

This narrow scope is useful because it allows ADK API coherence and veg accounting architecture to be evaluated independently.

### 13.3 Direct ADK access is not the only direct path

Even without changing ADK, the application constructs callbacks after `PreparePrompt` [pkg/agent/runtime/handlers/common/chat.go:63](../../pkg/agent/runtime/handlers/common/chat.go#L63) has returned the canonical handle to the runtime. The callback closures can capture application-owned state supplied during construction.

```text
Path through ADK patch
  invocation context -> wrapper.Session() -> callback

Path through application construction
  PreparePrompt session handle
    -> retained runtime session state
    -> callback closure already capturing that state
```

The ADK patch is therefore helpful but not a prerequisite for eliminating the service lookup. Conversely, applying it without changing accounting only replaces how raw history reaches the scan.

## 14. Lookup-centered and state-flow-centered designs

Two different starting points lead to very different implementations. The first starts from the callback's need for history and asks where retrieval should live. The second starts from the session lifecycle and asks how current accounting reaches a decision.

```text
lookup-centered framing
  callback needs history
    -> choose fetcher / service / snapshot / accessor owner
    -> reconstruct usage
    -> decide

state-flow framing
  session/invocation lifecycle maintains usage
    -> callback supplies current usage + current payload
    -> decide
```

| Mechanism | Direct effect | Remaining data flow |
| --- | --- | --- |
| `SessionFetcher` [pkg/agent/tools/limits/limits.go:67](../../pkg/agent/tools/limits/limits.go#L67) | Makes hidden history visible | Service lookup, failure degradation, scans, policy/session coupling |
| `session.Service` directly in policy | Removes a function type | The same `Get` and storage dependency |
| Fetch in callback and pass events | Moves retrieval out of `limits` | Repeated retrieval and history-derived accounting |
| Fetch once and snapshot | Reduces reads | Snapshot freshness semantics and scans |
| Add service `Events`/`Snapshot` method | Avoids DB query | Identity lookup, event copying, scans, wrong-layer dependency |
| Count from runtime event stream only | Uses direct deltas | Callback timing, direct writes, and interruption paths still need definitions |
| Forward ADK `Session()` [.extern/adk/agent/callback_context_wrapper.go:125](../../.extern/adk/agent/callback_context_wrapper.go#L125) | Removes wrapper restriction | Accounting ownership is unchanged |

The meaningful distinction is not fetcher versus service versus snapshot. It is whether routine enforcement consumes maintained state or reconstructs state from storage/history.

### 14.1 Why moving the fetch does not move ownership enough

If `AfterTool` [pkg/agent/agents/cue.go:398](../../pkg/agent/agents/cue.go#L398) stops calling the fetcher but `BeforeModel` [pkg/agent/agents/cue.go:354](../../pkg/agent/agents/cue.go#L354) performs the same `Get`, the policy still reconstructs usage from durable history. If a service `Snapshot` method returns the in-memory slice, the database query disappears but the identity lookup, event copy, and aggregate scan remain.

```text
Get moved to another callback
  same storage dependency, different location

Snapshot returned without DB
  no database query
  still identity -> events -> aggregate reconstruction

Current usage supplied directly
  no identity resolution
  no event retrieval
  current values + current delta
```

These are materially different changes. Grouping them all as "avoid the database" hides the more consequential ownership difference.

### 14.2 A live handle is useful but is not an accounting model

Retaining the canonical session can eliminate redundant resolution and reloads. It can also provide current state for context injection. But a policy that calls `sess.Events().All()` [pkg/agent/tools/limits/limits.go:353](../../pkg/agent/tools/limits/limits.go#L353) still reconstructs aggregate counters.

```text
canonical handle retained
  -> direct session access achieved
  -> next question remains: raw history or current usage?
```

The handle is therefore an enabling fact, not the endpoint of the analysis. Current usage bookkeeping and payload deltas are what remove repeated history derivation.

### 14.3 Runtime observation and service observation answer different questions

The runtime stream is useful for observing events after normal persistence. The service append boundary sees every event passed to it, including direct application writes. The model/tool callbacks see pre-persistence deltas.

No one of these is universally "the state":

| Observation point | Best-suited fact | Limitation |
| --- | --- | --- |
| `AfterModel` [pkg/agent/agents/cue.go:410](../../pkg/agent/agents/cue.go#L410) | Current model response and usage metadata | Not committed yet |
| `AfterTool` [pkg/agent/agents/cue.go:398](../../pkg/agent/agents/cue.go#L398) | Current tool result | Function response not committed yet |
| Runtime event stream [pkg/agent/runtime/prompt_execution.go:131](../../pkg/agent/runtime/prompt_execution.go#L131) | Normal event after runner persistence | Additional direct/finalization paths exist |
| `AppendEvent` [pkg/agent/services/session/service.go:712](../../pkg/agent/services/session/service.go#L712) | Exact candidate event at application persistence boundary | Must distinguish commit success/failure and avoid duplicate pre-counting |
| Canonical session [pkg/agent/services/session/session.go:15](../../pkg/agent/services/session/session.go#L15) | Current stored conversation/state | Raw history, not maintained aggregate usage |

A coherent design can use these facts together without treating every callback as a database query point.

## 15. Requirements versus compensating mechanisms

The required inputs to a decision are resolved limits, current session/turn accounting, and the current payload. Several mechanisms in the current path exist only to compensate for how those inputs are represented and accessed:

- `SessionFetcher` as a policy dependency [pkg/agent/tools/limits/limits.go:54](../../pkg/agent/tools/limits/limits.go#L54).
- Fetching app/user/session state during a limit check.
- An in-memory service lookup by identity after invocation setup resolved that identity.
- Per-check reconstruction of cumulative counters from all events.
- Silent conversion of state-access failure into zero usage [pkg/agent/tools/limits/limits.go:81](../../pkg/agent/tools/limits/limits.go#L81).
- Overall session/turn accounting inside a per-tool result callback [pkg/agent/tools/limits/limits.go:298](../../pkg/agent/tools/limits/limits.go#L298).
- Treating snapshot freshness as the central design choice.

Session size, scan complexity, and snapshot algorithms are secondary. The primary issue is that enforcement is separated from state the application already owns, then reconnected through storage and history traversal.

## 16. Constraints for any subsequent design

No solution is selected here, but a credible design should be evaluated against these constraints:

1. **No database access in enforcement.** Configuration and current usage are application memory at that point.
2. **No identity lookup for data already resolved.** Preparation and invocation own a session object, not merely three strings used to find it again.
3. **No history traversal in cumulative checks.** Checks consume counters and a current delta.
4. **One accounting definition.** Model response usage, persisted events, injected interactions, and interruption finalization must not be double-counted or silently omitted.
5. **No silent fail-open caused by bookkeeping.** Missing or inconsistent accounting is distinguishable from an empty session.
6. **Local policy remains local.** Tool and event shaping need not depend on aggregate session state.
7. **Keep policy ownership separate from accounting ownership.** The resolved policy does not need mutable invocation fields [pkg/agent/tools/limits/limits.go:50](../../pkg/agent/tools/limits/limits.go#L50). With those fields owned by the session/invocation lifecycle, `Policy` has no state requiring `Policy.mu` [pkg/agent/tools/limits/limits.go:57](../../pkg/agent/tools/limits/limits.go#L57).
8. **Mutation-aware lifecycle.** Creation, loading, append, splice, deletion, and replacement have defined effects on bookkeeping.
9. **Consistent token meaning.** Provider usage metadata and locally tokenized tool output are not implicitly treated as interchangeable measurements.
10. **ADK context coherence is assessed separately.** Forwarding `Session()` is useful on its own and should not smuggle in an accounting decision.

## 17. Questions that remain architectural, not implementation choices

- Which application boundary is authoritative for committed usage: the session service that commits events [pkg/agent/services/session/service.go:712](../../pkg/agent/services/session/service.go#L712), or the runtime that accepts responses and drives persistence [pkg/agent/runtime/prompt_execution.go:131](../../pkg/agent/runtime/prompt_execution.go#L131)?
- What exact event/response transitions constitute a turn, step, and completed tool call/response pair?
- Which usage belongs to committed history versus an in-flight invocation, and when does the latter become the former?
- What behavior is required when bookkeeping and persistence disagree?
- Which limits are admission checks, which gate the next model operation, and which only shape the current event?
- How should externally supplied session mutation or another writer affect the assumption that canonical memory is current?
- What provider/tokenizer semantics should an aggregate output budget represent?

These questions concern ownership and semantics. Adding fetchers, snapshots, caches, or scan optimizations before answering them preserves the current architectural confusion.

### 17.1 What must remain true regardless of ownership

Whichever component owns accounting, the following behavioral statements need to remain testable:

- A new session starts with zero usage [pkg/agent/services/session/service.go:162](../../pkg/agent/services/session/service.go#L162).
- The first prompt under `maxTurns: 1` is admitted on the ordinary runner path, and the next prompt is rejected [pkg/agent/tools/limits/limits_test.go:211](../../pkg/agent/tools/limits/limits_test.go#L211).
- A function call and its response count as one pair rather than unrelated work [pkg/agent/tools/limits/limits.go:404](../../pkg/agent/tools/limits/limits.go#L404).
- The current non-partial model response contributes its provider metadata before persistence [pkg/agent/tools/limits/limits.go:435](../../pkg/agent/tools/limits/limits.go#L435).
- A truncated tool result charges the retained amount under the current tool-output rule [pkg/agent/tools/limits/limits.go:328](../../pkg/agent/tools/limits/limits.go#L328).
- A failed history load is not indistinguishable from valid zero usage [pkg/agent/tools/limits/limits.go:81](../../pkg/agent/tools/limits/limits.go#L81).
- Direct context injection is handled according to the same event accounting definition.
- Interrupted partials and interrupted calls do not duplicate finalized usage.
- Splice/clone behavior cannot leave usage belonging to a different history.

These are semantic checks, not implementation prescriptions for a particular struct or interface.

### 17.2 What becomes unnecessary to test at the policy boundary

If decisions receive current accounting directly, the policy package no longer needs tests whose purpose is to prove it can resolve sessions through ADK identity wrappers [pkg/agent/tools/limits/limits_test.go:417](../../pkg/agent/tools/limits/limits_test.go#L417), [pkg/agent/agents/permissions_test.go:59](../../pkg/agent/agents/permissions_test.go#L59). Session/context behavior remains testable in the runtime and session service, while policy tests can focus on comparisons and result shaping.

```text
Policy tests
  resolved limits + supplied usage + payload
    -> expected decision

Runtime/session tests
  lifecycle transition
    -> expected current usage and canonical state

ADK tests
  invocation session
    -> forwarded through callback/tool wrapper
```

That separation mirrors the ownership boundaries described throughout this analysis.

## 18. Evidence map

The principal source locations used for this analysis:

| Area | Source |
| --- | --- |
| Limit configuration/defaults | [pkg/agent/config/limits.go:110](../../pkg/agent/config/limits.go#L110), [.veg/limits.cue:7](../../.veg/limits.cue#L7), [schemas/agentic/agent.cue:68](../../schemas/agentic/agent.cue#L68) |
| Policy and history scan | [pkg/agent/tools/limits/limits.go:50](../../pkg/agent/tools/limits/limits.go#L50), [pkg/agent/tools/limits/limits.go:346](../../pkg/agent/tools/limits/limits.go#L346) |
| Fetcher tests | [pkg/agent/tools/limits/limits_test.go:417](../../pkg/agent/tools/limits/limits_test.go#L417) |
| Agent/callback construction | [pkg/agent/agents/cue.go:335](../../pkg/agent/agents/cue.go#L335) |
| Direct context-injection appends | [pkg/agent/agents/context.go:24](../../pkg/agent/agents/context.go#L24) |
| Runtime session record | [pkg/agent/agents/session.go:14](../../pkg/agent/agents/session.go#L14) |
| Preparation and discarded handle | [pkg/agent/runtime/handlers/common/chat.go:63](../../pkg/agent/runtime/handlers/common/chat.go#L63) |
| Prompt serialization and event consumption | [pkg/agent/runtime/prompt.go:55](../../pkg/agent/runtime/prompt.go#L55), [pkg/agent/runtime/prompt_execution.go:110](../../pkg/agent/runtime/prompt_execution.go#L110) |
| Canonical session and locking | [pkg/agent/services/session/session.go:15](../../pkg/agent/services/session/session.go#L15), [pkg/agent/services/session/service.go:232](../../pkg/agent/services/session/service.go#L232) |
| ADK service/session interfaces | [.extern/adk/session/service.go:47](../../.extern/adk/session/service.go#L47), [.extern/adk/session/session.go:41](../../.extern/adk/session/session.go#L41) |
| ADK wrapper behavior | [.extern/adk/agent/callback_context_wrapper.go:125](../../.extern/adk/agent/callback_context_wrapper.go#L125), [.extern/adk/agent/tool_context_wrapper.go:123](../../.extern/adk/agent/tool_context_wrapper.go#L123), [.extern/adk/agent/common_context.go:474](../../.extern/adk/agent/common_context.go#L474) |
| Runner ordering and persistence | [.extern/adk/runner/runner.go:630](../../.extern/adk/runner/runner.go#L630) |
| Model callback ordering/metadata inheritance | [.extern/adk/internal/llminternal/base_flow.go:1238](../../.extern/adk/internal/llminternal/base_flow.go#L1238) |
