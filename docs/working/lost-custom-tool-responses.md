# Lost custom tool responses on interrupt

Branch: `fix/exec-interrupt-timeout`

Where ownership is not obvious, a symbol is marked:

- 🥕 defined in this repo
- 🪼 declared by ADK, so changing it costs an ADK patch
- 🪼🥕 ADK-declared, Veg-implemented

## The problem in one example

1. The model calls `exec` with a batch of scripts.
2. Some scripts finish; the user presses `ctrl+x` while another is running.
3. `exec` returns a detailed response containing:
   - `status: "interrupted"`
   - the cancellation cause
   - stdout, stderr, and exit codes from completed scripts
4. ADK tries to save that response using the canceled invocation context. The database rejects the write.
5. Veg's interrupt cleanup saves a fallback response using a context that still works:

```json
{
  "status": "interrupted",
  "error": "Tool execution was interrupted by the user"
}
```

The custom response is created successfully but never reaches session storage. The generic response is what later model turns and the persisted message history receive.

The intended result is a normal-looking tool call in message history, with all recoverable output and an additional `cancelled by user` indication. Only the separate one-line error/status display should be reduced to `prompt interrupted by user`.

## Components involved

| Component | Responsibility |
| --- | --- |
| `pkg/agent/runtime` | Starts the prompt, handles cancellation, and repairs interrupted sessions |
| `pkg/agent/tools/exec` | Runs scripts and builds the custom interrupted response |
| ADK runner and flow | Runs tools, creates events, and appends them to the session |
| `pkg/agent/services/session` | Stores events in SQLite through GORM |

Two terms used below:

- **Invocation context (`runCtx` / `iCtx`)**: the context for the active prompt. `ctrl+x` cancels it.
- **Repair context (`repairCtx`)**: a copy with cancellation removed. Cleanup uses it so database writes can still succeed.

## End-to-end sequence

```text
User presses ctrl+x
    |
    v
Runtime.InterruptPrompt calls StopFunc
    |  Veg UI/runtime only; StopFunc cancels the context shared with ADK
    v
runCtx and its child contexts are canceled
    |
    v
exec observes cancellation
    |  ADK is currently inside its tool dispatch, which called this Veg handler
    +-- builds detailed ExecResults
    +-- returns (results, nil) to ADK's function-tool wrapper
    |
    v
ADK wraps results in a FunctionResponse event
    |
    v
ADK calls AppendEvent(iCtx, event)
    |  This interface call crosses back into Veg's session service
    +-- iCtx is already canceled
    +-- GORM cannot begin the transaction
    +-- detailed response is NOT stored
    +-- error returns to ADK's runner, which yields it to Veg
    |
    v
executeAgent returns to executePrompt
    |  ADK's event iterator is exhausted; Veg regains control
    v
executePrompt runs interrupt cleanup with repairCtx
    +-- saves unfinished partial model output through Veg's session service
    +-- finds no stored FunctionResponse for the tool call
    +-- stores the generic interrupted FunctionResponse
```

This is deterministic for the user-interrupt path: the response append happens after cancellation.

## Step 1: `ctrl+x` cancels the active prompt

`executePrompt` creates the cancelable context and exposes its cancel function as `StopFunc`:

```go
// Veg creates the context later passed to adkRunner.Run.
runCtx, cancel := context.WithCancel(parent)
// Veg's UI entry points retain this function; ADK does not call StopFunc.
s.StopFunc = cancel
```

`session.cancel` reaches `Runtime.InterruptPrompt`, which calls that function. ADK receives `runCtx`, so its invocation context is canceled too.

There are two related entry points:

- Terminal `ctrl+x` triggers the same cancellation through the agent UI.
- WebSocket clients send `session.cancel`, handled by `sessionCancel`.

Locations: `executePrompt` in `pkg/agent/runtime/prompt_execution.go`,
`InterruptPrompt` in `pkg/agent/runtime/prompt.go`, and `sessionCancel` in
`pkg/agent/runtime/handlers/ws/chat.go`.

## Step 2: `exec` builds the custom response

The exec tool creates a child context with a batch timeout, then runs the batch:

```go
// ADK constructed ctx from runCtx and passes it through functiontool.Run
// into this Veg handler. The child timeout cannot cancel ADK's parent ctx.
execCtx, cancel := context.WithTimeout(ctx, batchTimeout(input.TimeoutSeconds))
// This call stays in Veg; ExecBatch is the environment/Dagger boundary.
resp, err := environ.Client().ExecBatch(execCtx, currUri, scripts)
if errors.Is(execCtx.Err(), context.Canceled) ||
    errors.Is(execCtx.Err(), context.DeadlineExceeded) {
    // A nil error sends the detailed result back through ADK's normal
    // response-event path rather than its tool-error callback path.
    return interruptedResults(resp, execCtx.Err()), nil
}
```

Returning a `nil` error is intentional: ADK should treat this as a normal tool result, not convert it into a generic tool error.

`interruptedResults` produces this shape:

```json
{
  "results": [
    {
      "index": 0,
      "exitCode": 0,
      "stdout": "output from the completed script",
      "stderr": "",
      "status": "ok"
    }
  ],
  "status": "interrupted",
  "error": "exec was interrupted: context canceled"
}
```

Location: `Exec` and `interruptedResults` in `pkg/agent/tools/exec/exec.go`.

## Step 3: ADK creates the response event, but storage rejects it

ADK does not save the result inside the tool. After the tool returns, its flow:

```text
ADK flow.callTool
    runs Veg's BeforeTool callbacks, if any
    calls functiontool.Run

functiontool.Run
    decodes/validates arguments
    invokes the handler defined by Veg's exec.Exec
    receives (ExecResults, nil) from that handler

control returns to ADK flow.callTool / finishToolCall
    runs Veg's AfterTool callbacks, if any
    wraps the returned map in FunctionResponse{ID, Name, Response}

creation of the response event remains in ADK
    creates a session event containing that FunctionResponse
    merges parallel tool-response events if necessary
    yields the event to ADK's runner
```

Relevant ADK code:

- `.extern/adk/internal/llminternal/base_flow.go`
  - `runOneStep` yields the tool-call event before running tools
  - `handleFunctionCalls` runs tools and constructs response events
  - response events have content role `"user"` and the agent name as `Author`
- `.extern/adk/runner/runner.go`: the runner persists non-partial events:

```go
if !event.LLMResponse.Partial && !hasInlineData(event) {
    // This is an ADK runner calling Veg's session.Service implementation.
    // The supplied iCtx is the already-canceled context derived from runCtx.
    if err := r.sessionService.AppendEvent(iCtx, storedSession, event); err != nil {
        // ...
    }
}
```

At this point `iCtx` is canceled.

`AppendEvent` is the boundary: 🪼🥕 declared on ADK's `session.Service`, implemented
by Veg's session service. That implementation passes the canceled context into GORM:

```go
err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
    // database work
})
```

The SQL driver rejects the canceled context when the transaction begins. No event is inserted, and the runner reports `failed to add event to session`.

Location: `AppendEvent` and `applyEvent` in `pkg/agent/services/session/service.go`.

## Step 4: interrupt cleanup writes the generic response

After `executeAgent` returns, `executePrompt` notices cancellation and deliberately detaches cleanup from the canceled context:

- The two finalizer calls need their returned errors handled; error handling is omitted from this excerpt.

```go
if runCtx.Err() != nil {
    // Control is back in Veg after the ADK iterator returned. Detach only
    // cleanup writes; this does not retry or revive ADK's failed append.
    repairCtx := context.WithoutCancel(runCtx)
    r.finalizeInterruptedPartials(repairCtx, prompt, partials)
    r.finalizeInterruptedCalls(repairCtx, prompt, invocations)
}
```

`finalizeInterruptedCalls` works entirely from stored events:

```text
load all session events through Veg's session service
    these include ADK-constructed calls and any responses ADK persisted

record every existing FunctionResponse as:
    invocationID + NUL + functionCallID

for each stored FunctionCall without a matching response:
    skip long-running calls
    create the generic interrupted FunctionResponse
    mark that call ID as answered

append one terminal event per invocation/author/branch/scope group:
    Interrupted  = true
    TurnComplete = true
```

The check for an existing response is already present:

```go
if _, ok := responses[event.InvocationID+"\x00"+call.ID]; ok {
    continue
}
```

The finalizer is therefore **not overwriting** the custom response. It checks storage, finds nothing because Step 3 failed, and correctly concludes that the call still needs a response.

`RecoverPrompts` uses the same finalizer after a server restart. It passes no invocation filter, so it repairs unanswered calls left by an earlier process without access to any in-memory tool state.

Locations: `executePrompt`, `finalizeInterruptedPartials`, and
`finalizeInterruptedCalls` in `pkg/agent/runtime/prompt_execution.go`;
`RecoverPrompts` in `pkg/agent/runtime/prompt.go`.

## Which writes survive?

| Write | Context used during interrupt | Stored? |
| --- | --- | --- |
| ADK tool-call event | Invocation context | Usually already stored before cancellation |
| ADK custom tool-response event | Canceled invocation context | **No** |
| Accumulated partial model output | Repair context | Yes |
| Finalizer's generic tool response | Repair context | Yes |

## Additional behavior to account for

### Interrupted text-only turns get an empty terminal event

`finalizeInterruptedCalls` creates groups for two reasons:

1. A stored partial model response needs a terminal interrupted event.
2. An unanswered tool call needs a synthetic response.

Only reason 2 adds content parts. Therefore an interrupted text-only turn gets:

```json
{
  "content": { "role": "user", "parts": [] },
  "interrupted": true,
  "turnComplete": true
}
```

That event finalizes the stored partial, but it contains no custom message. If custom interrupt content must cover **all interrupted responses**, not just tools, this path needs handling too. Adding content would change what the next model turn sees; today it sees no message for that interrupted turn.

### The one-line UI error is separate from message history

There are two distinct presentation paths:

- **One-line error/status display:** show only `prompt interrupted by user`. It does not need a wrapped cause, `%w` detail, or file path because the user initiated the interruption.
- **Persisted message history:** show the interrupted tool call like a normal tool call, retain every completed result and any safely recoverable in-flight stdout/stderr, and add a `cancelled by user` indication. Do not hide the detailed response merely to keep the one-line error concise.

The same detailed response must remain available to the model. Persisting it once should supply both message history and subsequent model turns.

Currently `executePrompt` rewrites cancellation-only errors to `prompt interrupted: %w`, so the one-line wording may still need a small, separate cleanup. That cleanup must not strip detail from the stored tool response or message history.

### Timeouts are not proven to fail the same way

`exec` handles `context.DeadlineExceeded` and `context.Canceled` identically when constructing its result. Storage may behave differently:

- User interrupt cancels the invocation context itself, so ADK's append fails.
- A batch timeout cancels only the child `execCtx`.
- Canceling that child does **not** cancel ADK's parent invocation context.

Therefore a timeout response may already persist normally. Verify this before changing timeout behavior; do not assume interrupts and timeouts need the same fix.

## Separate data bug: interrupted batches can contain fake successes

`localEnviron.ExecBatch` preallocates one result per requested script:

```go
resp.Results = make([]ExecResponse, len(scripts))
```

After each successful iteration it truncates the slice:

```go
resp.Results = resp.Results[:i+1]
```

Every early error return skips that truncation. If script 2 of 5 is canceled, the returned slice can still contain five entries. The final three are zero values:

```json
{ "exitCode": 0, "stdout": "", "stderr": "" }
```

`interruptedResults` converts every entry into an `ExecResult`. Those unused entries consequently look like successful commands.

Two decisions are needed before making the custom response durable:

- Truncate results so unfinished and unstarted scripts are not reported as successes.
- Decide how to represent the script that was running when cancellation happened; its output is incomplete and not cleanly attributable as either success or failure.

There is also an error-classification issue: `exec` checks only `execCtx.Err()`. A Dagger infrastructure failure that occurs while the context is canceled takes the interruption branch and discards the wrapped infrastructure error.

Locations: `ExecBatch` in `pkg/agent/services/environ/dagger_exec.go`;
cancellation handling and `interruptedResults` in `pkg/agent/tools/exec/exec.go`.

## Partial-event constraints

Veg intentionally stores partial events for crash durability. ADK normally discards them; Veg must preserve them during interruption.

When `applyEvent` receives an event:

```text
find the most recently stored event in the session

if that event is partial and has the same Author:   # 🪼 event fields
    merge the incoming content and state into it
else:
    insert a new event

if inserting a non-partial event:
    if Interrupted:                                # 🪼 event field
        mark matching stored partials terminal; keep their content
    else:
        delete matching stored partials; the final response replaces them
```

The merge decision is 🥕 code reading 🪼 field names, which is why these details
matter:

- Partial merging compares **Author**, not content role.
- ADK tool responses and model responses can both have the agent name as Author.
- A tool response could therefore merge into an unrelated live partial if one is the latest event. Confirm whether this is reachable on the current branch.
- `lockCanonical` serializes appends per session, and `applyEvent` uses one transaction.
- `finalizeInterruptedPartials` runs before `finalizeInterruptedCalls`; any new write must preserve that ordering.

Location: `applyEvent` in `pkg/agent/services/session/service.go`.

## Requirements for a fix

1. Persist the tool's custom response and every safely recoverable detail for both message history and subsequent model turns.
2. Never delete partial model output while finalizing an interrupted turn.
3. Do not merge a tool response into an unrelated partial event.
4. Store exactly one response per call ID; the finalizer's existing-response check must suppress its generic fallback.
5. Keep `RecoverPrompts` working when no tool-side memory exists.
6. Preserve event ordering relative to partial finalization.
7. Correct the batch-result shape so durable responses do not report unrun scripts as successful.

## Implementation options

No option is selected yet.

### Option 1: detach cancellation in Veg's session storage

Allow event appends to finish even when their caller's context was canceled:

```diff
 // 🥕 Veg's own session service: the receiver and session type are local,
 // the event parameter is ADK's type. Only the GORM context changes.
 func (s *databaseService) applyEvent(
     ctx context.Context,
     sess *localSession,
     event *session.Event,
 ) error {
-	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
+	err := s.db.WithContext(context.WithoutCancel(ctx)).Transaction(func(tx *gorm.DB) error {
```

Placement choices:

- **1a:** detach at the start of `AppendEvent`; all append callers get the behavior, while reads and deletes still honor cancellation.
- **1b:** detach only in `applyEvent`; narrower implementation site with effectively the same append coverage.
- **1c:** detach only for interrupted terminal events; currently impractical because ADK's tool-response event has `Interrupted == false`.

Tradeoffs:

- No tool registry or ADK patch required.
- `WithoutCancel` retains context values but removes cancellation and deadlines.
- The session lock and transaction keep finalizer writes serialized.
- A detached write has no time bound unless one is added explicitly.
- This changes cancellation semantics for **all** session appends, not only interrupts.
- It should also fix timeout appends if they are actually failing.

Open decisions: 1a vs. 1b, whether to add a write deadline, and whether any caller depends on canceled appends failing.

### Option 2: carry custom responses to the finalizer in memory

Keep the finalizer as the only cancellation-time writer, but give it the custom payload.

```text
tool returns from an interrupted call:
    // ADK invoked this Veg handler and will independently try to persist
    // the same returned response; on user interrupt, that append fails.
    registry[invocationID + NUL + functionCallID] = customResponse
    return customResponse to ADK

ADK exhausts its event stream and returns control to Veg

finalizer handles an unanswered call:
    if registry contains its key:
        response = registry[key]
    else:
        response = genericInterruptedResponse
    append response using repairCtx
```

ADK tool contexts provide `InvocationID()` and `FunctionCallID()`, so the tool and finalizer can construct the same key.

Tradeoffs:

- Session append behavior remains unchanged.
- Every tool wanting custom interruption details must publish to the registry.
- Registry ownership, synchronization, and entry cleanup need definitions.
- Keys must exactly match the finalizer's format or the generic response silently remains.
- Recovery after process restart has no registry entries and must use the generic fallback.
- The same mechanism could carry custom content for interrupted non-tool responses.

### Option 3: detach cancellation at ADK's append site

Change the ADK runner to append the response with `context.WithoutCancel(iCtx)`.

ADK already uses detached contexts for compaction repair and buffered-event teardown, so this follows an existing pattern in that tree.

Variants:

- **3a:** detach only at the main non-partial append.
- **3b:** detach at all live-path append sites.
- **3c:** apply Option 1's behavior at the ADK boundary rather than in Veg storage.

Tradeoffs:

- Runtime effect is similar to Option 1 for this path.
- No upstream PR is required because `.extern/adk` is already a locally patched tree.
- It increases the patch surface maintained across ADK upgrades.

### Option 4: let the tool save its own response

The tool would construct and append its terminal response on a detached context before returning.

Tradeoffs:

- The tool that owns the details controls persistence.
- Each tool must implement the behavior separately.
- It bypasses ADK's response-event construction, action handling, and parallel-response merging.
- It runs before Veg's partial finalizer, changing which event is considered latest.
- ADK still attempts its own append and still reports a storage error unless that path is changed too.
- Once the tool's row exists, the finalizer suppresses its generic response.

### Option 5: store the payload in event state for repair

Instead of a separate registry, reconstruct the custom response from event data during finalization.

This does not solve the current delivery problem by itself: the payload must first reach storage, which is exactly what the canceled append prevents. Temporary state deltas are also trimmed before persistence. It would require another successful delivery route and has the same key-matching concerns as Option 2.

## Custom tool rejection is a separate feature

Rejecting a tool call or replacing its response normally happens on a **live** context. ADK can save that response, so the lost-write bug does not apply.

Existing ADK hooks:

- `BeforeToolCallback`: return a non-nil result to skip the tool and use that result as its response.
- `AfterToolCallback`: replace the result after the tool runs.
- `OnToolErrorCallback`: replace a tool error response.

Veg already installs these callback slots in `addCallbacks` in
`pkg/agent/agents/cue.go`; they currently make no policy decisions. ADK invokes
the callbacks during `callTool` and `finishToolCall`, then resumes ownership of
response construction and persistence.

What is missing is Veg-side behavior:

- rules for when to reject or replace a call
- the custom response text
- a client protocol if rejection is user-initiated rather than policy-initiated

Today the client exposes `session.cancel`, not a separate reject/decision operation.

If rejection is implemented as a synchronous callback, none of the interrupt fixes are needed. If it is implemented as **cancel plus a custom finalizer message**, it uses the machinery described in this document and Option 2 becomes relevant.

## Verify before implementing

1. **Interrupt loss:** interrupt a long-running exec and confirm no stored `FunctionResponse` with the custom payload exists for that call ID.
2. **Timeout behavior:** expire only `execCtx` and check whether ADK's append succeeds on the live parent context.
3. **Partial collision:** determine whether a same-author tool response can merge into a live partial in `applyEvent`.
4. **Partial finalization:** confirm the sequence of re-appending partials and adding the terminal event leaves the intended records, including if another response arrives between those steps.
5. **Batch shape:** define completed, in-flight, and unstarted result semantics before fixing delivery.

## Tests to add or preserve

Add focused coverage for:

- an interrupted exec storing its custom status, cause, and completed output
- no second generic response for the same invocation and call ID
- correct results for completed, in-flight, and unstarted scripts
- interrupted text-only turns
- timeout behavior, once its expected semantics are confirmed
- no tool-response merge into an unrelated partial
- process recovery without in-memory custom responses

Existing session tests to keep passing:

- `Test_databaseService_AppendEvent`
- `Test_databaseService_AppendEvent_RejectsZeroTimestamp`
- `Test_databaseService_AppendEvent_StaleErrorFormatsTimestamps`
- `Test_databaseService_AppendEvent_TwoWritersShareCanonicalSession`

There is currently no matching `finalizeInterruptedCalls` test in `pkg/agent/runtime`.

For detached-write and locking changes, run:

```sh
go test -race ./pkg/agent/...
```
