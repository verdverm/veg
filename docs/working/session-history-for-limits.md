# Session history for limit accounting: where the events live and why the fetcher exists

Status: problem statement, no decision taken. Written after `33da611` ("fix(agent): read session history through a fetcher for limit accounting"). This document is the record of the problem; it proposes nothing and asks the author to choose.

## 1. Summary

The limits policy in `pkg/agent/tools/limits` derives session and turn usage (turns, steps, output tokens, tool call/response pairs) from the durable event list. The events live in the session service and are already in memory in the same process. The policy has no handle on that list, so `33da611` added a `SessionFetcher` that calls `session.Service.Get` before every limit check.

`Get` reads the session row, **all** event rows for the session, and the app and user state rows from the database on every call (`pkg/agent/services/session/service.go:232-305`). That is one full DB round trip for the history, per model response and per tool result. It is not a requirement of ADK or of the limit design; it is the shape that was chosen to bridge a missing handle (nothing in the limit call path holds the session) and a missing accessor (the `session.Service` interface has no way to read the in-memory copy).

There is also a second, independent cost: `sessionUsage` walks the whole event list on every check. That existed before `33da611` and was documented as review finding 10 (lock scope) and in the "consequences" note added to the review doc; the fix did not change it.

## 2. What `33da611` added, exactly

`pkg/agent/tools/limits/limits.go`:

| line | code |
| --- | --- |
| 54 | `Policy.sessions SessionFetcher` field |
| 63-67 | `type SessionFetcher func(ctx agent.Context) session.Session` with the comment about wrappers hiding the session |
| 69-83 | `SessionServiceFetcher(svc session.Service) SessionFetcher` — calls `svc.Get(ctx, &session.GetRequest{AppName, UserID, SessionID})`, returns `resp.Session`; on error or nil response returns nil |
| 88 | `Compile(l config.Limits, guidance config.Guidance, tokens Truncator, sessions SessionFetcher)` — new fourth parameter (was 3 args before; every caller and test updated) |
| 382-395 | `Policy.sessionEvents(ctx)` — if `p.sessions != nil`, call it and return `sess.Events()` (nil on nil session); otherwise fall back to `ctx.Session()` |
| 346-380 | `sessionUsage` now starts with `events := p.sessionEvents(ctx)` and iterates `events.All()` instead of `ctx.Session().Events().All()` |
| 298, 434, 511 | the three call sites that reach `sessionUsage`: `GuardToolResult`, `GuardModelResponse`, `CheckSession` |

`pkg/agent/agents/cue.go`:

| line | what |
| --- | --- |
| 180 | `buildAgentWithPrompt` calls `compileLimits(cfg, agt, sess)` (it has the `*Session` parameter) |
| 224-234 | `compileLimits(cfg, agt, sess)`: builds `limits.SessionServiceFetcher(sess.Service)` when `sess != nil`, then `limits.Compile(..., fetcher)` |
| 131 | `BuildAgent(cfg, agt, ...)` → `buildAgentWithPrompt(..., nil)` — **no `*Session`**, so no fetcher |
| 211, 273 | subagents and `@agent` tools are built through `BuildAgent`, so they get a limits policy with `sessions == nil` |

Tests that pin the shape (in `pkg/agent/tools/limits/limits_test.go`, `pkg/agent/agents/permissions_test.go`): `wrappedCallbackContext`, `wrappedToolContext`, `TestCheckSessionSeesHistoryThroughCallbackWrapper`, `TestGuardModelResponseSeesHistoryThroughToolWrapper`, `TestSessionFetcherFailureDegrades`, `TestSessionServiceFetcherUsesServiceAndDegradesOnError`, `TestCompileLimitsProvidesSessionFetcher`. All existing `Compile(...)` calls in `limits_test.go`, `exec_test.go`, `permissions_test.go` got the fourth `nil` argument.

Also in `33da611`: `pkg/agent/tools/AGENTS.md` bullet describing the fetcher; review doc findings 1 and 2 marked fixed and a "Consequences the fix makes live" list added to finding 1.

## 3. Where the session state lives in the system

Holders of a session (or of its events) in the process:

| Holder | Type / field | Has events in memory | Lifetime | Reached from the limit call path |
| --- | --- | --- | --- | --- |
| `databaseService.sessions` (`pkg/agent/services/session/service.go:35`) | `map[sessionKey]*localSession` | yes, indirectly through `*localSession` | process | no (unexported) |
| `localSession` (`pkg/agent/services/session/session.go:14`) | canonical object per `(app, user, session)`; `events []*session.Event` at `:24` | yes | process | no |
| `GetResponse.Session` (`service.go:239`) | **the same `*localSession` pointer** from `s.canonical(...)` | yes | until the next `replace`/invalidate | no |
| ADK runner `storedSession` (`runner.go:693`) | the pointer returned by `getOrCreateSession` → `Service.Get` | yes | the invocation | not reachable from veg callbacks |
| `agents.Session` (`pkg/agent/agents/session.go:14`) | veg's session record: `Sid`, `StopFunc`, `ActivityChan`, `Agentic`, `Service session.Service` (`:27`), `PendingEnv`, `InjectedContextFiles`, prompt state | **no events** | process | yes — it is the `sess` argument to `addCallbacks`/`buildTools`/`injectProjectContext` |
| `Runtime.sessions` (`pkg/agent/runtime/session.go:11`) | `map[sid]*agents.Session` | **no events** | process | via `agents.Session` |
| `runtime.PreparedPrompt.Session` (`handlers/common/chat.go:54`) | `*agents.Session` | **no events** | per prompt | passed to `BuildAgentWithSystemPrompt` |
| TUI `Model.session` (`cmd/tui/views/root.go:95`) | ADK `session.Session` interface | yes | per view | no |
| `sessionView` (`services/session/session.go:73`) | filtered wrapper around the canonical; returned by `Get` when `After`/`NumRecentEvents` set | yes (filters on each `Events()` call) | per call | not used by the fetcher (it sends an empty `GetRequest` filter) |

Observations that matter:

1. **`Get` does not copy events out of memory — it refreshes them from the DB.** It locks the canonical (`responseSession.opMu.Lock()`, `:240`), reads the session row, then reads every event row (`:259-293`), then `responseSession.replace(state, responseEvents, updateTime)` (`:294-298`). The returned session is the canonical object. So a fetcher call is a write to in-memory state (it replaces the slice) disguised as a read.
2. **`AppendEvent` writes the DB row first, then appends in memory** (`service.go:712-762`: `applyEvent` transaction, then `sess.appendEvent(event)`). After any append the canonical in-memory slice and the DB rows agree for that event.
3. **The canonical pointer is shared.** `Get` returns it (`:239`), so ADK's `storedSession`, the `resp.Session` in `PreparePrompt` (`chat.go:68`), and anything else calling `Get` all hold the same object and see each other's appends.
4. **Using the canonical pointer is not unconditionally safe.** `Splice` replaces the tail of the canonical's slice (`service.go:601-708`), `Delete` removes the canonical from the map (`invalidate`, `:127-136`, called at `:476`), `Clone` creates a new canonical under a new id, and any other `Get` reapplies the slice from the DB. A handle captured once per invocation is stable for that invocation as long as nobody splices or deletes, but it is not a snapshot of a fixed length.
5. **`session.Service` is the ADK interface** (`google.golang.org/adk/v2/session/service.go`): `Create`, `Get`, `List`, `Delete`, `AppendEvent`, `Clone`, `Splice`. There is no method to read the in-memory copy without a DB read. The concrete veg type `*databaseService` has `canonical(app, user, sid)` and `localSession.EventsSnapshot()` (`session.go:48`), both unexported-use only; `EventsSnapshot` is not on any interface.
6. **`agents.Session` holds `Service` but not the session id's ADK session object.** It has `Sid string`; it asks the service by id.

## 4. The ADK facts the fetcher was introduced for

Only one fact is forced by ADK: the `agent.Context` handed to our callbacks does not expose the session.

- `callbackContextWrapper.Session()` (`agent/callback_context_wrapper.go:125`) logs and returns nil. Used for before/after agent and model callbacks (`agent/agent.go:294`, `:377`).
- `toolContextWrapper.Session()` (`agent/tool_context_wrapper.go:123`) logs and returns nil. Used for tool callbacks and tool handlers (`internal/llminternal/base_flow.go:1570`).
- The embedded `*commonContext.Session()` does return the session (`agent/common_context.go:474`), but both wrappers and the `commonContext` are unexported; their fields are unexported. There is no `Unwrap`. So veg cannot reach the session through the context by any exported API.
- The wrappers **do** forward the three identifiers the fetcher needs: `AppName()` (`:198`), `SessionID()` (`:238`), `UserID()` (`:253`) on the callback wrapper; `AppName()` (`:185`), `SessionID()` (`:225`), `UserID()` (`:240`) on the tool wrapper. Those resolve through `commonContext`, which reads them from `invocationContext.Session()` (`common_context.go:556-570`). So the identifiers come from the session the wrapper is hiding — they work because the wrapper does not hide them, only the object itself.
- `agent.Context.Value(adkcontext.IdentityKey)` answers with an identity (user), not the session object or its events (`common_context.go:572-640`). Useless here.

The wrapper is the reason a fetcher (or any other indirection) is needed. It is not a reason for the fetcher to live in `limits`, to be a `func` type, or to go through the service on every check.

## 5. The current call chain and its cost, per check

```
ADK run loop
  └ afterModel  (llmagent after-model callback)
      └ cue.go closure                     pkg/agent/agents/cue.go:335 addCallbacks
          └ limits.Policy.GuardModelResponse   limits.go:429
              └ p.sessionUsage(ctx)             limits.go:346
                  └ p.sessionEvents(ctx)        limits.go:382
                      └ p.sessions(ctx)         limits.go:88  (SessionServiceFetcher closure)
                          └ svc.Get             services/session/service.go:232
                              canonical()       :83   (creates map entry if absent)
                              opMu.Lock()       :240  (serialises with AppendEvent)
                              SELECT session    :244
                              SELECT events     :259-293   ← all rows, every check
                              SELECT app state  :274
                              SELECT user state :278
                              replace(...)      :294     ← mutates the canonical
                      └ sess.Events()           session.go:54  (slices.Clone under RLock)
                  └ events.All() iter        limits.go:347-379  O(history) parts scan
```

The same chain runs for:

- `GuardToolResult` (`limits.go:282`, via `:298`) — **per tool result**
- `GuardModelResponse` (`:429`, via `:434`) — **per model response**
- `CheckSession` (`:506`, via `:511`) — once per invocation (`BeforeAgent`)

So for one turn with N tool calls and M model steps, the DB is read 1 + N + M times, each time fetching the full event history plus app and user state, and the history is walked 1 + N + M times.

Notes on that cost:

- `Get` takes the canonical's `opMu` (`:240`) and holds it for the whole DB read. `AppendEvent` takes the same lock (`lockCanonical`, `:109-125`). So every limit check serialises against every event append on that session. Event appends are what write the durable history; a limit check that runs while a tool handler is appending waits, and vice versa.
- The fetcher is unconditional: `sessionUsage` is called by `GuardModelResponse` even when every session/turn limit is unlimited, and by `GuardToolResult` whenever `Session.Turn.MaxOutputTokens` is set (the default is 62500, so it is always set in practice). `CheckSession` always calls it.
- A failed `Get` (e.g. the session row is missing) returns nil from the fetcher and the check silently proceeds with zero history. That was chosen so a lookup failure never fails a tool call, but it means a broken session service makes all session/turn limits inert again, silently.
- `Get` inserts a canonical entry into `databaseService.sessions` for a key it has never seen before the DB lookup fails (`canonical()` at `:83` runs before the `Find` at `:243`). A fetch for a nonexistent session leaves an empty `localSession` in the map.

Existing `Get` calls elsewhere (so the pattern is not unique to limits): `agents/context.go:103` (`injectProjectContext`, to append injected read events and get the current update time), `runtime/prompt_execution.go:171` (`finalizeInterruptedPartials`) and `:255` (post-run bookkeeping), `handlers/common/chat.go:64` (`PreparePrompt`).

## 6. Known gaps in `33da611` that are independent of the shape question

1. **Subagents and `@agent` tools have no history.** `BuildAgent` (`cue.go:131`) passes `nil` for `sess` → `compileLimits` builds a nil fetcher → `sessionEvents` falls back to `ctx.Session()`, which is always nil in callbacks. So the limits policy of any subagent (or agent-as-tool) sees zero turns and zero tokens, exactly the state finding 1 described for the top-level agent. Fixing that needs a `*Session` (or the equivalent) at `BuildAgent` time, which the `@agent` path inside `buildTools` (`:273`) also does not have — `buildTools` receives `sess` but `BuildAgent` is not given it.
2. **`TestCompileLimitsProvidesSessionFetcher` covers only the top-level path.** There is no test that a subagent's policy sees history; adding one would fail today.
3. **Fetcher failure is silent** (see section 5). There is no counter, log, or notice when a limit check runs with zero history because `Get` failed.
4. **The O(history) scan per check remains.** `sessionUsage` builds a `seenTurns` map and walks every event, grouping parts (`limits.go:347-379`). Finding 10 only moved the scan out of the mutex.
5. **Mixed token bases.** With history visible, `GuardToolResult` computes `budget = turn.maxOutputTokens − sessionUsage(ctx).turn.outputTokens − p.toolOutputTokens`. The first term of the subtraction is provider `UsageMetadata` (model tokens, `CandidatesTokenCount + ThoughtsTokenCount`, `limits.go:412-414`); the second is `CountTokens` over the JSON-encoded tool result (`limits.go:310-317`). Two different bases compare against one budget. Under `provider: "http"`, `countTokens` is one `/tokenize` POST per tool result (`limits.go:321-327`), adding a network round trip to the same per-tool-result path.
6. **`sessionUsage` treats a nil session as zero usage.** The degrade-to-zero behaviour is the same as "no history", so there is no way to distinguish "session has no events" from "could not fetch".

## 7. What was verified correct (so it does not get re-litigated)

- ADK callback and tool contexts return nil from `Session()` — verified in `.extern/adk/agent/callback_context_wrapper.go:125` and `tool_context_wrapper.go:123`, and by assertion in the wrapper tests (`if wrapped.Session() != nil { t.Fatal }`).
- The wrappers forward `AppName`/`UserID`/`SessionID` — verified by reading the wrapper methods and by `TestSessionServiceFetcherUsesServiceAndDegradesOnError` going through a real `session.InMemoryService` via a wrapped callback context.
- The runner appends the user event before `BeforeAgent` runs (`runner.go:870` `appendMessageToSession`, then `agentToRun.Run(ctx)`), which is why `CheckSession` compares `u.turns` and not `u.turns + 1` after `cb5c90b`.
- `Get` returns the canonical pointer and does a full DB read: `service.go:239` and `:259-298`. `Get` with `After`/`NumRecentEvents` unchanged returns a `*sessionView` wrapper; the fetcher sends neither, so it gets the canonical directly.
- `AppendEvent` keeps memory and DB in step: `service.go:712-762`.
- `session.Service` (ADK interface, `.extern/adk/session/service.go`) has no in-memory accessor.
- Removing the fetcher from `sessionEvents` (forcing the `ctx.Session()` path) makes four tests fail: `TestCheckSessionSeesHistoryThroughCallbackWrapper`, `TestGuardModelResponseSeesHistoryThroughToolWrapper`, `TestSessionServiceFetcherUsesServiceAndDegradesOnError`, `TestCompileLimitsProvidesSessionFetcher`. That was run while developing `33da611`.

## 8. The decision to make

Three questions, in order. Each answer constrains the next.

### Q1. Who owns the lookup?

| option | where the session is obtained | what changes |
| --- | --- | --- |
| **A. In `limits` via a fetcher (today)** | `Policy.sessions`, called from `sessionEvents` | `Compile` signature; every test that passes a fetcher; `limits` knows about ADK contexts and `session.Session` |
| **B. In `limits` via `session.Service`** | `Policy` holds the service | `limits` then depends on the service interface and still calls `Get` per check; there is no in-memory accessor on the interface, so this buys nothing over A except fewer types |
| **C. In the callbacks (`cue.go`)** | `addCallbacks` closure fetches (it has `sess.Service`) and passes events or usage into the limits calls | `CheckSession`/`GuardModelResponse`/`GuardToolResult` change signature or gain `…Events` twins; four call sites (`cue.go:335` closures plus `injectProjectContext` in `agents/context.go:69` which also calls `GuardToolResult`) |
| **D. In the runtime (`prompt_execution.go`)** | runtime already consumes the full event stream from `adkRunner.Run` (`:131`) and has `r.S` | usage counters or an event snapshot handed to the policy at build/prompt time; the policy stops deriving from events |
| **E. In the session service** | add a read method on veg's service (e.g. `Events(app, user, sid) session.Events` or `Snapshot`) that returns `localSession.EventsSnapshot()` without a DB read, and have the fetcher call it | new method on `*databaseService` (type-asserted or a veg-owned interface); fetcher stays |

### Q2. Should the lookup hit the database every time?

- **As data, once per invocation.** Option C or D with a snapshot taken at invocation start. Removes the per-check DB read. Changes: how `CheckSession` etc. take history; `injectProjectContext`'s `GuardToolResult` call; subagent plumbing.
- **As a live handle.** Option E. No DB read. The canonical can still be replaced by `Splice`/`Delete`/another `Get`; the handle reflects in-process appends immediately because `AppendEvent` mutates it (`service.go:762`). Needs a written answer to whether staleness across a splice matters for limit accounting.
- **As a DB read per check (today).** Correct, simple, slow, serialises with appends. Fine if checks are rare relative to events; not fine if a session has thousands of events and many tool calls per turn.

### Q3. Does the same change also address the scan and the token bases?

- Incremental counters (option D) remove the scan too but lose "derived from durable events, so splice/clone cannot leave stale counters" (the comment above `CheckSession`, `limits.go:504-505`).
- Keeping derivation from events keeps that property and pays O(history) per check.
- The mixed-basis subtraction (finding 1's consequences note) and the `/tokenize` POST per tool result under `provider: "http"` are separate, smaller decisions about the accounting, but they live on the same code path.

## 9. Concrete things to check before choosing

- How large do session event lists actually get in veg? `runtime/prompt_execution.go` and the TUI both hold the list; the TUI `Model.session` (`cmd/tui/views/root.go:95`) is already an ADK `session.Session` handle that a widget could answer from without a DB read — is that the same object the runtime could hold for a session?
- Does anything in veg call `Splice` or `Delete` during a running invocation? `services/session/session_test.go`, `two_writers_test.go`, `canonical_session_test.go` cover the service; `handlers/common/session_ops.go:20` calls `Clone`. If nothing splices mid-invocation, a per-invocation handle is safe in practice.
- Does `sessionUsage` actually need the full event list, or only per-invocation aggregation? It reads: turns (count of distinct invocation IDs with user text events), session/turn steps (parts), session/turn output tokens (`UsageMetadata`), session/turn tool call/response pairs. All of these could be maintained as counters when the runner yields events, which `prompt_execution.go:131` already sees.
- What should a subagent's limits count against: the parent session's whole event list, or only events on its branch? `session.Event.Branch` exists; `sessionUsage` does not filter on it today (neither does the ADK runner's own history construction for subagents).

## 10. Open questions for the author

1. Should `limits` ever call `session.Service`, or should history always arrive as data from the layer that already holds it?
2. Is a per-invocation snapshot acceptable, or must the limits always see the canonical live list?
3. Is the per-check DB read the actual concern, or is it the O(history) scan, or both?
4. Should the subagent gap (section 6.1) be fixed as part of the same change, and if so against which event list?
5. Should the turn-budget token basis (provider usage vs. `CountTokens`) be unified in the same change?
