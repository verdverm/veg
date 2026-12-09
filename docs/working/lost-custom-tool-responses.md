# Lost custom tool responses on interrupt

Branch: `fix/exec-interrupt-timeout`

## Summary

A tool that detects its own cancellation and returns a detailed, custom
function response has that response discarded. What survives to the session,
and what the model sees on the next turn, is the hardcoded generic string in
`finalizeInterruptedCalls`.

The custom response is produced correctly. It is lost on the write.

> **Finding (scope).** Requirement 1 covers *all* interrupted responses, not only tool
> responses. There are two sites that currently emit no custom content:
>
> 1. The tool-call fallback at `prompt_execution.go:295` — the hardcoded
>    `{"status": "interrupted", "error": ...}` map. Any per-turn custom message has to
>    become a lookup with this string as fallback, same shape as option 2.
> 2. The **partial-only group** at `prompt_execution.go:258-267` — when an interrupt
>    hits a turn with *no* pending tool call, `finalizeInterruptedCalls` still builds a
>    group from the stored partial and appends a terminal event with **zero parts**
>    (`group.parts` is only populated in the second loop at `:286-295`, which requires a
>    `FunctionCall`). So a text-only interrupted turn currently persists a terminal
>    event with `Interrupted: true, TurnComplete: true` and empty content — no message
>    slot exists at all for the non-tool case. Whatever carry mechanism is chosen must
>    feed both sites, or the "all interrupted responses" requirement is only half met.
>
> Note also `finalizeInterruptedPartials` (`:175-178`) appends the raw partial with
> no message of any kind, and `runErr` is rewritten to the generic
> `"prompt interrupted: %w"` at `prompt_execution.go:75` — the surfaced error text to
> the UI is generic too, if the custom message is meant to reach the user and not just
> the model.

This is not the finalizer overwriting the tool. The finalizer already stands
down when a response exists. The response never reaches storage, because ADK
appends it after the tool returns, using the invocation context that the
interrupt just canceled.

## The two writes

### Write 1 — the tool's custom response (dies)

Producer: `/work/pkg/agent/tools/exec/exec.go`

- `:102` `execCtx, cancel := context.WithTimeout(ctx, batchTimeout(input.TimeoutSeconds))`
- `:105` `resp, err := environ.Client().ExecBatch(execCtx, currUri, scripts)`
- `:106` `if errors.Is(execCtx.Err(), context.Canceled) || errors.Is(execCtx.Err(), context.DeadlineExceeded) {`
- `:109` `return interruptedResults(resp, execCtx.Err()), nil`

`interruptedResults` (`exec.go:55`) builds `ExecResults` with:

- `Status: "interrupted"` (`:72`)
- `Error: fmt.Sprintf("exec was interrupted: %v", cause)` (`:73`)
- per-request `Results` carrying `Index`, `ExitCode`, `Stdout`, `Stderr`, `Status`
  for every request that finished before the cut (`:57-69`)

It returns a nil error deliberately, so the value flows to ADK as a normal
function result rather than a tool error.

Handoff into ADK — `/work/.extern/adk/internal/llminternal/base_flow.go`:

- `:1677` `result = f.callTool(toolCtx, funcTool, args)` — the custom map lands here
- `:1691` `parts := []*genai.Part{{FunctionResponse: &genai.FunctionResponse{ID: fnCall.ID, Name: fnCall.Name, Response: result}}}`
- `:1721` `ev := session.NewEvent(ctx, ctx.InvocationID())` — event built, carries the custom `result`
- `:1758` `platform.RunTasks(ctx, tasks)` — completion barrier for the parallel calls
- `:1759` `mergedEvent, err = mergeParallelFunctionResponseEvents(fnResponseEvents)`

Return to the step loop, same file:

- `:905` `func (f *Flow) runOneStep(...)`
- `:976` `modelResponseEvent := f.finalizeModelResponseEvent(...)`
- `:977` `if !yield(modelResponseEvent, nil)` — **the tool CALL event is yielded and
  appended first**
- `:986` `ev, err := f.handleFunctionCalls(ctx, tools, resp.LLMResponse, nil, nil)` — tools run inside
- `:999` comment: *"Yield function responses before confirmation and credential
  requests so consumers that pause for the user still persist completed tool
  results."*
- `:1001` `if !yieldWithAuthRequest(ctx, ev, yield)` — **the response event is yielded
  after the tools finish**

Persistence: `/work/.extern/adk/runner/runner.go`

- `:1293-1294`

  ```go
  if !event.LLMResponse.Partial && !hasInlineData(event) {
      if err := r.sessionService.AppendEvent(iCtx, storedSession, event); err != nil {
  ```

  `iCtx` is the invocation context. `ctrl+x` calls the runtime's `StopFunc`,
  which is the `cancel` from
  `/work/pkg/agent/runtime/prompt_execution.go:29` `runCtx, cancel := context.WithCancel(parent)`.
  So `iCtx` is canceled at exactly the moment this append matters.

Rejection: `/work/pkg/agent/services/session/service.go`

- `:724` `func (s *databaseService) AppendEvent(ctx context.Context, curSession session.Session, event *session.Event) error`
- `:773` `func (s *databaseService) applyEvent(ctx context.Context, sess *localSession, event *session.Event) error`
- `:775` `err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {`

GORM propagates the context to the driver. `sql` rejects a canceled context on
the transaction's very first `BeginTx`. `applyEvent` returns before any of its
queries run, `AppendEvent` propagates the error, and the runner yields
`"failed to add event to session"`.

Net effect: the custom response is constructed, handed to ADK, yielded, and
then thrown away by the database layer.

### Write 2 — the finalizer's generic response (survives)

`/work/pkg/agent/runtime/prompt_execution.go`

- `:66` `if runCtx.Err() != nil {`
- `:67` `repairCtx := context.WithoutCancel(runCtx)` — **detached**
- `:68` `r.finalizeInterruptedPartials(repairCtx, prompt, partials)`
- `:71` `r.finalizeInterruptedCalls(repairCtx, prompt, invocations)`

`finalizeInterruptedCalls` (`:241`) reads stored events and builds a
responded-set:

- `:250-256` — indexes `part.FunctionResponse.ID` per `event.InvocationID + "\x00" + part.FunctionResponse.ID`
- `:286` `if _, ok := responses[event.InvocationID+"\x00"+call.ID]; ok { continue }` — **already conditional**
- `:295` the fallback, reached only when no stored response exists:

  ```go
  group.parts = append(group.parts, &genai.Part{FunctionResponse: &genai.FunctionResponse{
      ID: call.ID, Name: call.Name,
      Response: map[string]any{"status": "interrupted", "error": "Tool execution was interrupted by the user"},
  }})
  ```

- `:296` marks it responded, making the pass idempotent
- `:299-311` appends the group event with `Interrupted: true, TurnComplete: true`,
  on `repairCtx` — writes succeed

Second call site, same function, on a detached context:

- `/work/pkg/agent/runtime/prompt.go:167` `r.finalizeInterruptedCalls(context.WithoutCancel(ctx), prompt, nil)`
  in `RecoverPrompts`, for rows left running by a previous process

## Why only the generic survives

Every write during cancellation except `repairCtx` is issued on a context that
is already done:

| Write | Context | Outcome |
| --- | --- | --- |
| ADK tool-call event, `runner.go:1294` | `iCtx` (canceled) | lost — often already stored pre-cancel for the streaming turn |
| ADK tool-response event, `runner.go:1294` | `iCtx` (canceled) | **lost — this is the custom response** |
| `finalizeInterruptedPartials`, `prompt_execution.go:68` | `repairCtx` | survives |
| `finalizeInterruptedCalls`, `prompt_execution.go:71` | `repairCtx` | survives |

The one write path guaranteed to reach the database is the one holding the
hardcoded string. Its `:286` conditional is real, but it reads storage, and the
custom response never got there. The guard can only stand down for a response
that already landed.

This also means the bug is deterministic for tool responses, not a race: the
response append is always downstream of the cancel.

## Timeout takes the same path

`exec.go:106` treats `context.DeadlineExceeded` the same as `context.Canceled`,
and the tool's parent chain reaches the same `runner.go:1294` append.

A batch that hits the 5m `defaultTimeout` (`exec.go:42`) or an explicit
`timeoutSeconds` produces the same custom `interruptedResults` — with the
completed requests' stdout and stderr attached — and loses it the same way.
The partial progress `interruptedResults` was written to preserve is exactly
what gets dropped.

Whether a timeout cancels `iCtx` is a separate question from an interrupt: a
leaf `WithTimeout` child expiring does not cancel its parent, so the step may
continue to the next model call and the append may land on a live context. If
so, timeouts behave differently from interrupts and `:286` does its job. This
needs to be established, not assumed — the two paths may need separate fixes.

## Related defect: batch truncation on error paths

`/work/pkg/agent/services/environ/dagger_exec.go`

- `:56` `resp.Results = make([]ExecResponse, len(scripts))` — full length, zero-valued
- `:78` `resp.Results = resp.Results[:i+1]` — trims to completed count, but only at the
  end of a **successful** iteration
- `:66`, `:71`, `:74`, `:77` — each error path does `return resp, fmt.Errorf(...)` with the
  **untruncated** slice

A canceled context is the most common cause of those errors. On the interrupt
path `exec.go:106` checks `execCtx.Err()` and ignores `err`, then passes `resp`
to `interruptedResults`, which reports one `ExecResult` per entry
(`exec.go:57-69`). Trailing entries are zero-valued: `ExitCode: 0`, `Status: ""`.

So a batch interrupted at request 2 of 5 currently describes 5 results, three
of which read as clean successes. Two consequences for any fix that makes this
response survive:

1. Fixing delivery without fixing truncation preserves a wrong payload.
2. Truncating at the failing index attributes nothing to the request that was
   actually running. It is neither complete nor cleanly attributable, and a
   consumer keying on `Status == "ok"` cannot tell it apart from the completed ones.

Also note `exec.go:106` gates on `execCtx.Err()` only. A genuine Dagger
infrastructure failure that happens to carry a cancellation cause takes the
interrupted branch, and its wrapped error is dropped in favour of
`execCtx.Err()`.

## Constraint: the partial event machinery

Partial event preservation is intentional. ADK discards partials; veg keeps
them for crash durability. Any fix must not disturb it, and cancellation must
not introduce new partial-state problems.

`/work/pkg/agent/services/session/service.go`

- `:736-738` comment: *"veg persists partial events for crash durability: a system
  recovering from downtime wants the most recent state it can get, and the
  final event finalizes the stored records."*
- `:816-821` accumulation probe: last stored event for the session, by
  `timestamp DESC`
- `:823` `if isPartial && lastEvent.Author == event.Author {` — merge predicate
- `:826` `merged = true` — content parts appended (`:829-843`), state deltas merged
  (`:846-860`), timestamp advanced, and `Interrupted`/`TurnComplete` propagated
  only when set (`:867-870`)
- `:903-920` finalize-on-terminal, inside `if !merged`:

  ```go
  if !event.Partial {
      partials := tx.Where("... author = ? AND invocation_id = ? AND partial = ?", ...)
      if event.Interrupted {
          updated := partials.Model(&storageEvent{}).Updates(map[string]any{
              "partial": false, "turn_complete": true, "interrupted": true})
      } else {
          deleted := partials.Delete(&storageEvent{})
      }
  }
  ```

Interruption selects `Updates` over `Delete`: no completed model response
exists to replace the partials, so they are preserved and marked terminal.

Relevant shapes:

- The tool-response event ADK appends is non-partial, `Role: genai.RoleUser`
  (`base_flow.go:1691-1697` sets the content role to `"user"`), and **`Author` is the
  agent name** — `base_flow.go:1729`-ish sets `ev.Author = ctx.Agent().Name()`. Author
  and Role differ. The merge predicate at `:823` compares **Author**.
- A function response event from the same agent as a live partial stream would
  satisfy `lastEvent.Author == event.Author` and merge into the partial record
  instead of creating its own. This is a live hazard for anything that changes
  when tool responses are appended, independent of cancellation. Confirm against
  the current tree before relying on it.

Constraints any option must satisfy:

1. Tool responses survive cancellation, custom content intact.
2. Partials are never deleted by an interrupted turn. Guard: `:908` only runs for
   `event.Interrupted` on a non-partial, non-merged event.
3. A tool response must not merge into an unrelated partial record.
4. `finalizeInterruptedCalls:286` must still see a delivered response so the generic
   string stops firing, rather than producing a second response for the same
   call ID.
5. `RecoverPrompts` (`prompt.go:167`), which runs with a `nil` invocation set, still
   finalizes calls from an earlier process. It has no tool-side state available.
6. Ordering: `finalizeInterruptedPartials` runs before `finalizeInterruptedCalls`
   (`prompt_execution.go:68` then `:71`). Writes made after a cancel must not land
   out of order relative to that pair, since `:816-821` picks "last event" by
   timestamp.

Serialization available to any option: `lockCanonical`
(`/work/pkg/agent/services/session/service.go:121`) holds `opMu` per session across
`AppendEvent`, and `applyEvent` wraps its work in one transaction.

---

> **Finding (constraint 6 revisited).** With the partial-only group empty-parts gap
> above, ordering still holds: the empty-parts event is the terminal record either
> way. But any fix that adds *content* to that event changes what the next model turn
> sees after an interrupt of a text-only response — today the model sees nothing for
> that turn. This is a behavior change to state explicitly, not a side effect.

## Options

None of these is endorsed. They are the paths available, with what each
changes and breaks.

### Option 1 — detach cancellation at the storage boundary

Stop the DB layer from rejecting writes whose context was canceled by the
interrupt, so the append ADK already issues succeeds.

Sites:

- `/work/pkg/agent/services/session/service.go:775` `applyEvent`: `s.db.WithContext(ctx).Transaction(...)`
- `/work/pkg/agent/services/session/service.go:724` `AppendEvent`, which also calls
  `fetchStorageAppState`/equivalents via `applyEvent` and `sess.appendEvent(event)` at `:768`

Shape:

```go
func (s *databaseService) applyEvent(ctx context.Context, sess *localSession, event *session.Event) error {
    err := s.db.WithContext(context.WithoutCancel(ctx)).Transaction(func(tx *gorm.DB) error {
```

Variants, narrowing outward:

- **1a** — at the top of `AppendEvent` only. Covers every event append, which is
  what the ADK path needs. Leaves `Get`/`List`/`Delete` (`:198`, `:256`, `:271`,
  `:329`, `:416`, `:472`, `:504`, `:611`) honoring cancellation normally.
- **1b** — inside `applyEvent` only. Same reach for appends, since it is the sole
  caller path that needs it.
- **1c** — conditional, keyed on something identifying the event as a terminal
  record for an interrupted turn. Needs a predicate; nothing currently available
  on the event distinguishes it, since `event.Interrupted` is false on the ADK
  tool-response event.

Properties:

- No registry, no tool changes, no ADK change.
- One line at each chosen site; `WithoutCancel` preserves values, so anything
  downstream reading context values still sees them.
- Applies to all sessions and all callers of `AppendEvent`, not just
  interrupted turns.
- In-flight queries are not affected — `WithoutCancel` detaches from the
  cancel signal, it does not abort what is running.
- Bounded by `lockCanonical` + the single transaction, so a detached append
  cannot interleave mid-transaction with the finalizer's writes.
- Unbounded duration is possible: a detached transaction no longer aborts on
  cancel and has no deadline of its own. A replacement bound is a decision,
  not a default.
- Partial machinery untouched: the merge and finalize predicates never read
  ctx. Delivery ordering does shift, since a response previously lost now
  creates a stored row where none existed. That is the point of the option, and
  it interacts with constraint 3.
- Also repairs the timeout path if that path is in fact losing appends.

Open questions:

- Which of 1a/1b is the intended blast radius.
- Whether a detached write needs a deadline.
- Whether any non-append caller relies on `AppendEvent` aborting on cancel.
- Whether constraint 3 (author collision with a live partial) is reachable on
  this branch.

### Option 2 — per-invocation carry, drained by the finalizer

Keep the finalizer as the sole writer on cancellation, and give it the custom
payload instead of the constant.

The tool context carries both keys the finalizer needs —
`/work/.extern/adk/agent/context.go:78` `InvocationID()` and `:158` `FunctionCallID()`
(the latter on the tool `Context` section, documented at `:156-158`; the callback
context logs and returns empty for `FunctionCallID`, per
`/work/.extern/adk/agent/callback_context_wrapper.go:157-161`).

Shape:

- A map keyed by `invocationID + "\x00" + callID`, value the tool's custom
  `map[string]any`, held somewhere shared between the tool and the runtime.
- Tool publishes before returning its interrupted result.
- `prompt_execution.go:295` becomes a lookup with the current string as the
  fallback.

Properties:

- Storage behaviour unchanged: the finalizer stays the only cancellation writer.
- Tool must know about the carrier; every tool wanting custom interrupt detail
  needs wiring.
- Needs lifetime rules: when entries are pruned, who owns the map, and what
  happens when the finalizer runs before the tool returns (the normal ordering,
  since the finalizer runs after `executeAgent` returns but each tool returns
  earlier). Also `RecoverPrompts` (`prompt.go:167`), where no entries exist.
- Keying has to match the finalizer's own key format at `:286` exactly, or the
  lookup silently misses and the generic string is kept — a failure indistinguishable
  from today's.

### Option 3 — minimal ADK patch

Fix the append site in the source tree we already maintain a patch against.

Site: `/work/.extern/adk/runner/runner.go:1294` `r.sessionService.AppendEvent(iCtx, storedSession, event)`.

ADK already establishes this precedent in its own tree — detached contexts for
terminate-persistence paths:

- `/work/.extern/adk/runner/runner.go:479` `AppendEvent(repairCtx, current, repair)`
- `/work/.extern/adk/runner/runner.go:1315` `AppendEvent(flushCtx, storedSession, bufferedEvent)`,
  at `:1310`: *"Detach cancellation so session teardown can still persist that
  buffer."*
- `/work/.extern/adk/internal/llminternal/compaction_processor.go:169` `AppendEvent(repairCtx, sess, repair)`

Variants:

- **3a** — detach at the single append site `:1294`.
- **3b** — detach at all three live-path appends (`:1267`, `:1278`, `:1294`),
  matching ADK's own flush treatment.
- **3c** — the option-1 equivalent placed at the append site instead of the
  storage layer.

Properties:

- Does not require an upstream PR; `.extern/adk` is a local tree with an
  existing patch.
- Grows the patch surface that must be re-applied on every ADK version bump.
- Same runtime effect as option 1 for this path, differing in which layer the
  detach lives.

### Option 4 — tool persists its own terminal response

The tool writes its interrupted response directly through the session service
on a detached context before returning.

Properties:

- Keeps the decision local to the tool that has the detail.
- Bypasses the ADK response event entirely, so the event does not get ADK's
  `Actions` handling (`base_flow.go:1732` and the `Compaction = nil` reset) or
  `mergeParallelFunctionResponseEvents` (`:1759`).
- Runs mid-step, ahead of `finalizeInterruptedPartials` (`prompt_execution.go:68`),
  changing what "last event" is at `service.go:816-821`.
- ADK's own append still fails, and the runner still yields
  `"failed to add event to session"`, unless suppressed elsewhere.
- `:286` does suppress the generic response once the tool's row exists, so
  double-answer avoidance holds.
- Per-tool: each tool wanting this writes it again.

### Option 5 — carry on the event, append in the repair pass

The finalizer already reads stored events and can see the tool call at
`prompt_execution.go:278-290`. A variant of option 2 stores the custom payload
in event state rather than a separate map, so the repair pass reconstructs it
from session data.

Properties:

- No new long-lived state.
- Requires the payload to reach storage, which is the thing currently failing;
  so this only works for payloads that land by some other route (temp state
  deltas are trimmed before persisting, `AppendEvent` `:746` `trimTempDeltaState`).
- Same key-matching requirement as option 2.

---

## Establish before implementing

> **Finding (requirement 2 — reject tool call or response with a custom message).**
> This is largely **orthogonal to the lost-write bug in this doc**, because rejection
> happens on a *live* invocation context: no cancel is involved, so ADK's
> `runner.go:1294` append succeeds and nothing is thrown away at the DB boundary.
>
> What already exists, at the ADK layer (`/work/.extern/adk/agent/llmagent/llmagent.go:464-486`):
>
> - **Reject a tool call**: `BeforeToolCallback` — *"If a callback returns a non-nil
>   result or an error: execution of remaining callbacks stops, the actual tool call
>   is skipped, the returned result is used as the tool result."* A custom rejection
>   message is therefore just a non-nil `map[string]any` returned from the callback.
>   The tool never runs; the function-response event carries the custom message and
>   persists normally.
> - **Reject/replace a tool response**: `AfterToolCallback` — a non-nil result and/or
>   error *replaces the final tool output* after the tool ran. `OnToolErrorCallback`
>   (`llmagent.go:473`) similarly replaces a tool error response.
>
> Veg already has the wiring point: `pkg/agent/agents/cue.go:302 addCallbacks` installs
> all callback slots (`:345` `BeforeToolCallbacks`, `:356` `AfterToolCallbacks`),
> currently no-op passthroughs. So the mechanism "works already" in the sense that
> the hook points exist and the write survives — what's missing is the *decision
> plumbing*: nothing in veg decides *when* to reject or supplies the custom text.
>
> Open design questions, matching "very open and undetermined":
>
> 1. Who rejects and when — a policy callback (token budget, file-read count) wired
>    through `addCallbacks` needs no ADK change at all. A *user*-initiated reject
>    (pause, review, reject) does not exist as a message type: the only client
>    control surface today is `session.cancel` in
>    `pkg/agent/runtime/handlers/ws/chat.go:65-75`, which is the interrupt path, not a
>    reject path. There is no confirm/decision protocol between the client and the
>    flow, despite `base_flow.go:999`'s comment about consumers that "pause for the
>    user" — the yield ordering anticipates one, but veg implements none of it.
> 2. Rejected-response persistence: a `BeforeToolCallback` rejection result still
>    creates a normal function-response event on a live `iCtx`, so the model sees the
>    custom message on the next turn with no involvement of the finalizer or the
>    repair pass. Constraint 4's idempotency guard is untouched.
> 3. Interaction with this doc's bug is only at the edges: if a user reject is
>    implemented as *cancel + custom finalizer content* (the cheapest UI path, since
>    `session.cancel` already exists), then it lands squarely on the interrupt
>    machinery above and the options in this doc apply verbatim — the custom reject
>    message becomes another payload the finalizer must be able to carry (option 2's
>    registry, extended beyond tools to match requirement 1). If instead reject is
>    implemented as a synchronous pre-tool gate, none of this doc's fixes are needed
>    for it.
>
> Net: rejecting a call/response with custom content is supported today by ADK
> callbacks and requires only veg-side decision logic; the changes in this doc are
> involved **only if** reject rides the interrupt/cancel path rather than the
> callback path.

1. **Is the tool-response loss deterministic on this branch?** The `iCtx` is
   canceled before the response append in every interrupt, so it reads as
   deterministic. Confirm by interrupting a long-running exec and inspecting
   stored events for a `FunctionResponse` matching the call ID.
2. **Does the timeout path also lose the append?** A leaf `WithTimeout` child
   expiring does not cancel `iCtx`, so `runner.go:1294` may still write. If so,
   timeout and interrupt need different treatment.
3. **Is constraint 3 reachable?** Does a tool-response event ever merge into a
   live partial at `service.go:823`, given both carry the agent name as Author?
4. **Are partials correct today on interrupt?** `finalizeInterruptedPartials`
   re-appends with `Partial = true`, `Interrupted = false`, `TurnComplete = false`
   (`prompt_execution.go:175-178`), then `finalizeInterruptedCalls`' terminal event
   flips them via `:908-912`. Confirm a second response event arriving between
   those two does not retrigger `:903-920` differently.
5. **Batch shape** — decide the truncation and in-flight-attribution questions
   in `dagger_exec.go:78` / `exec.go:57-69` before delivering a payload that is
   wrong in a new way.

## Verification

- testscript coverage for CLI behaviour; focused Go tests for package behaviour.
- Existing partial/interrupt tests to keep green:
  `/work/pkg/agent/services/session/service_test.go:478` `Test_databaseService_AppendEvent`,
  `:815` `Test_databaseService_AppendEvent_RejectsZeroTimestamp`,
  `:843` `Test_databaseService_AppendEvent_StaleErrorFormatsTimestamps`,
  `/work/pkg/agent/services/session/two_writers_test.go:31`
  `Test_databaseService_AppendEvent_TwoWritersShareCanonicalSession`.
- No current test covers `finalizeInterruptedCalls` behaviour (`pkg/agent/runtime`
  has no matching test).
- Focused test target: an interrupted exec batch asserting the stored
  `FunctionResponse` carries `Status: "interrupted"`, the cause, and the completed
  requests' output, and that no generic response was appended for the same call ID.
- `go test -race ./pkg/agent/...` for the detached-write and lock interaction.
