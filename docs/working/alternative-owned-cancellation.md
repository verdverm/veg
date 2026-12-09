# Alternative: Veg-owned cancellation lifecycle

This is an alternative to the storage-detachment options in
[`lost-custom-tool-responses.md`](lost-custom-tool-responses.md).
Read that document first for the current failure sequence. This document focuses
on a design where Veg owns the interruption from the user signal through final
persistence and presentation.

No implementation or concrete data schema is prescribed here. The pseudocode
shows responsibilities and ordering, not a required API.

## Where changes can live

Veg's runtime, tools, callbacks, and session service are the ordinary change
surface. ADK is a replaceable, locally patched dependency: its flow and runner
are also modifiable when that is the right boundary, but those changes add
upgrade and upstream-maintenance cost. The designs below distinguish those
costs rather than treating ADK as untouchable.

Symbols that cross the boundary are marked where they first matter:

- 🥕 defined and owned in this repo
- 🪼 declared by ADK, so changing it costs an ADK patch
- 🪼🥕 an ADK-declared thing that Veg implements and controls at runtime

## What this approach is trying to achieve

When the user interrupts a prompt:

- Stop the active model request and tool work promptly.
- Preserve as much valid output as possible.
- Let each tool describe its own completed, in-flight, and unstarted work.
- Preserve partial assistant messages and thinking without adding UI prose.
- Store the ordinary tool calls and detailed responses in session history.
- Add one terminal interruption indication to the history.
- Show the detailed tool activity in history, followed by `cancelled by user`.
- Show only `prompt interrupted by user` in the separate one-line UI status.
- Avoid duplicate responses for the same function-call ID.
- Avoid writing the UI messages into model content or tool-output payloads.
- Keep timeout, infrastructure failure, and user interruption distinguishable.

The important separation is:

```text
Execution facts
    What ran, what finished, what was interrupted, and what output exists

Session/history facts
    The ordinary events plus terminal Interrupted / TurnComplete state

Presentation
    Render those facts appropriately in history or the one-line status
```

Do not create several independently stored descriptions of the same interrupt.
Derive the two UI labels from the session's interruption state.

## Core idea

Create one interruption owner for each active prompt execution. Give that owner
two responsibilities:

1. Receive and classify the user-interrupt signal.
2. Connect tool/model execution outcomes with Veg's existing repair pass.

The owner is process-local and lives only for the active prompt. It is not a new
durable event stream and not a replacement for session storage.

```text
create prompt execution
    Veg executePrompt
    create interruption owner
    create cancelable run context
    associate owner with run context
    make owner available to agent callbacks and built-in tools
    register StopFunc as the user's entry point

Veg executeAgent passes runCtx to ADK runner.Run
    control remains in ADK until its event iterator is drained

run prompt normally

user interrupts
    Veg UI calls InterruptPrompt; this does not go through ADK
    owner records that this was a user interruption
    owner triggers cancellation of active work

model / tools return
    ADK invokes Veg model/tool callbacks and tool handlers
    Veg preserves ordinary results or detailed partial results
    Veg records details that the repair pass may need
    control returns to ADK, which continues its normal event path

ADK append after cancellation
    ADK calls Veg's session service through AppendEvent
    expected to fail for events still using the canceled context
    append error returns to ADK and is yielded to Veg's executeAgent

ADK iterator ends; executeAgent returns to executePrompt
    Veg retains useful accumulated partials and invocation IDs
    Veg separates expected interrupt fallout from unrelated failures

Veg repair pass
    use a non-canceled repair context
    persist partial assistant content
    persist detailed tool responses obtained from the owner
    use the generic fallback only when no details exist
    append the existing terminal interrupted event

presentation
    render stored history normally
    derive cancellation labels from terminal interruption state
```

This keeps Veg's finalizer as the sole writer for responses that could not be
stored after cancellation. It does not require globally detaching session
appends or patching ADK's runner.

## Why callbacks alone are insufficient

ADK callbacks can classify or replace results, but they do not control the
subsequent session append.

For a tool response, the order remains:

```text
ADK invokes a Veg callback, which classifies or replaces the result
control returns to ADK
ADK builds a FunctionResponse event
ADK runner calls Veg's AppendEvent implementation with the canceled invocation context
Veg session storage rejects the append and returns the error to ADK
ADK yields the append error to Veg's executeAgent
```

Therefore, a successful callback does not prove that its payload was persisted.
The repair pass is still needed unless one of the storage-detachment options is
also adopted.

Model callbacks have additional limits. Each is a 🪼 type: Veg installs the
handler, ADK decides whether and when it runs.

- 🪼 `OnModelErrorCallback` runs only when the model iterator actually returns an
  error to the flow. Cancellation may instead end the stream.
- 🪼 `AfterModelCallback` is not guaranteed to run after abrupt cancellation.
- Neither callback owns Veg's accumulated partial-event state.
- 🪼 `OnAgentError` is notification-only and ADK deliberately suppresses ordinary
  cancellation errors there.

Use callbacks as adaptation points, not as the complete cancellation mechanism.

## Signal path: connecting the user action to execution

Veg already has the necessary top-level connection:

```text
TUI ctrl+x
    pkg/agent/cmd/tui/chat.go
        Runtime.InterruptPrompt

WebSocket session.cancel
    pkg/agent/runtime/handlers/ws/chat.go
        sessionCancel
        Runtime.InterruptPrompt

Runtime.InterruptPrompt
    pkg/agent/runtime/prompt.go
        lookup Session.StopFunc   # 🥕 field, typed ADK's context.CancelFunc
        invoke StopFunc
        this stays in Veg; StopFunc cancels runCtx shared with ADK

executePrompt
    pkg/agent/runtime/prompt_execution.go
        runCtx, cancel := context.WithCancel(parent)
        Session.StopFunc = cancel
```

The alternative changes what `StopFunc` invokes conceptually:

```text
on user interrupt(sessionID):
    execution = active execution for sessionID
    if none exists:
        return existing "no active prompt" error

    execution.interruption.noteUserRequestedOnce()
    execution.interruption.cancelActiveWork()
    acknowledge the interrupt request
```

The cancellation cause should distinguish at least:

- explicit user interruption
- batch deadline
- parent/server shutdown
- ordinary model/tool/infrastructure failure

Go's `context.WithCancelCause` and `context.Cause` are relevant if the existing
context path is used. `Session.StopFunc` currently has type `context.CancelFunc`,
so a cancel-cause function would need adaptation rather than direct assignment.

A tool's child timeout does not have to become a user interrupt. The tool can
observe its own deadline while the prompt-level owner remains un-interrupted.

## Making the owner available where work happens

A new ADK agent is built for each prompt execution. This provides a natural
run-scoped wiring point; no process-global mutable registry is needed.

Existing construction path:

```text
Runtime.executeAgent
    pkg/agent/runtime/prompt_execution.go

agents.BuildAgentWithSystemPrompt
    pkg/agent/agents/cue.go

buildAgentWithPrompt
    builds llmagent.Config
    builds built-in tools
    builds MCP toolsets
    installs callbacks
    returns an ADK llmagent; subsequent callback/tool dispatch is ADK-controlled

buildTools
    pkg/agent/agents/cue.go
    exec.Exec(...), filesys constructors, agent tools

addCallbacks
    pkg/agent/agents/cue.go
    BeforeTool / AfterTool / OnModelError / other callbacks
```

The owner can be made available through the existing paths without prescribing
one mechanism:

- Pass it through agent/tool construction for built-in tools that need to report
  detailed progress.
- Carry it as a value on the prompt context for callbacks and tools constructed
  outside Veg's direct constructors, including MCP tools.
- Use both if useful: constructor wiring for built-ins, context lookup for
  generic callbacks.

`context.WithoutCancel` preserves values, so a value attached to the run context
remains accessible in the repair context. Cancellation state should nevertheless
be synchronized explicitly because the user interrupt, tools, and repair pass
can execute on different goroutines.

Tool and sub-agent construction needs an audit before implementation:

- `buildAgentWithPrompt` creates sub-agents through `BuildAgent`.
- `buildTools` creates agent-as-tool agents through `BuildAgent`.
- Those paths currently rebuild agents rather than forwarding the parent's
  `Session` argument.
- `buildMcp` initializes MCP toolsets independently of built-in constructors.

Do not assume that injecting only into `exec.Exec` covers the whole agent tree.

## Associating details with the correct call

The existing finalizer identifies a response by:

```text
invocationID + NUL + functionCallID
```

ADK tool contexts expose both required values:

- 🪼 `InvocationID()` and `FunctionCallID()` from `.extern/adk/agent/context.go`

The call ID belongs to the actual ADK tool invocation, not to tool construction.
Tools are built once per prompt, but the model can invoke the same tool multiple
times, including in parallel.

Conceptual call tracking:

```text
when ADK starts a tool call:
    ADK invokes Veg BeforeTool callbacks and then the Veg tool handler
    Veg associates invocationID + functionCallID with running work

as Veg execution produces results:
    retain only information needed for a correct final response
    distinguish completed, currently running, and unstarted work

when the Veg call returns:
    finalize its execution facts
    make those facts available to the repair pass
    return control and the result to ADK

when ADK finishes and Veg repair completes:
    discard process-local execution state for the prompt
```

Not every tool needs this tracking. A tool that can construct its entire
interrupted response when it returns can simply hand that response to the shared
adapter/finalizer path.

## Tool path: preserving detailed output

The exec tool already builds the desired kind of result in
`pkg/agent/tools/exec/exec.go`:

- `interruptedResults` includes the batch status and cause.
- Completed entries include stdout, stderr, exit code, and status.
- The handler returns the result with a nil error on cancellation or deadline.

There are two possible adaptation shapes; choose one during implementation
rather than supporting both unnecessarily.

### Shape A: tool returns its detailed result directly

```text
ADK invokes the Veg exec handler
    run batch with child timeout context

    if work ended because user interrupted:
        result = detailed execution facts, including partial output
        publish result for possible repair
        return result as a normal tool result to ADK

    if batch deadline expired:
        result = detailed timeout facts
        return result through the normal live-context path

    if infrastructure failed:
        return the actual failure
```

A common tool wrapper or `AfterToolCallback` can perform the publishing step so
individual tools do not each need to know about finalization.

### Shape B: tool returns a recognizable interruption carrying its result

```text
ADK invokes the Veg exec handler
    run batch

    if user interrupted:
        stop with an interruption outcome that retains detailed execution facts

control returns to ADK's OnToolError / AfterTool dispatch
    ADK invokes the Veg adapter callback
    if this is the execution's own user interruption:
        recover the detailed execution facts
        publish them for possible repair
        return them as the function-response payload

    otherwise:
        preserve normal ADK error behavior
```

Relevant ADK flow:

- `.extern/adk/internal/llminternal/base_flow.go`:
  - `callTool`
  - `finishToolCall`
  - `runOnToolErrorCallbacks`
  - `invokeAfterToolCallbacks`
- `.extern/adk/tool/functiontool/function.go`: `Run`

The current exec behavior follows Shape A, so `OnToolErrorCallback` does not run
for its interrupted result. Introducing an error solely to activate that
callback is not inherently better; it is an implementation choice.

In either shape, ADK will normally construct and yield a response event. The
repair pass must be prepared for that event's database append to fail.

## Correct the exec result before relying on it

Owning cancellation does not fix the independent batch-shape defect.

`pkg/agent/services/environ/dagger_exec.go` preallocates results for all scripts
and truncates only after successful iterations. Early error returns can expose
zero-valued entries for scripts that never ran.

Before delivering an interrupted response:

```text
for each requested script:
    if execution completed and all result reads completed:
        include its actual exit code / stdout / stderr

    else if it was actively running when interruption began:
        include only output and status that can be obtained reliably
        do not invent an exit code
        do not label incomplete output as complete

    else if it never started:
        do not report a successful result
        either omit it or represent it explicitly as unstarted
```

Capturing in-flight stdout/stderr may require additional work in the Dagger
execution path. Do not claim it is available until the container API behavior
on cancellation has been verified. Completed output is the immediate reliable
minimum; safely recoverable in-flight output is desirable.

The current exec branch also ignores `ExecBatch`'s returned error whenever
`execCtx.Err()` is non-nil. The owned signal path should not discard a genuine
Dagger failure merely because cancellation occurred nearby.

## Model messages and thinking

The existing runtime already accumulates streamed events in `executeAgent`:

- Partials with the same event ID are merged in memory.
- Non-partial events mark matching partial IDs as finalized.
- Unfinalized partials are returned to `executePrompt`.
- `finalizeInterruptedPartials` re-appends them on the repair context.
- The terminal interrupted event finalizes their stored records in place.

That machinery should remain the owner of partial message/thinking recovery.

```text
if ADK's model cancellation reaches Veg's OnModelErrorCallback:
    classify it using the prompt interruption owner
    do not insert UI prose into model content
    do not assume a replacement response will persist
    return to ADK; it still owns event construction and normal persistence

if the ADK model stream merely ends on cancellation:
    ADK eventually exhausts its iterator and returns control to Veg
    rely on accumulated partials and the repair pass

Veg repair pass:
    persist accumulated message/thinking content unchanged
    append the terminal interrupted state separately
```

A text-only interrupted turn currently gets a terminal event with zero content
parts. That event can remain the interruption marker for presentation. If the
next model turn also needs an explicit semantic explanation beyond stored
partial content and interruption flags, specify that behavior separately; do not
smuggle a UI error string into the partial assistant response.

References:

- `pkg/agent/runtime/prompt_execution.go`:
  - `executeAgent`
  - `mergePartialEvent`
  - `finalizeInterruptedPartials`
  - `finalizeInterruptedCalls`
- `.extern/adk/internal/llminternal/base_flow.go`:
  - `callLLM`
  - `runOnModelErrorCallbacks`
  - `generateContent`

## Repair-pass pseudocode

The finalizer already reads storage and suppresses fallback responses when a
response exists. The main change is the source of the payload used when storage
has no response.

```text
executePrompt after ADK's iterator ends and executeAgent returns:

if run context ended because this execution was interrupted:
    repairCtx = existing context without cancellation

    finalizeInterruptedPartials(repairCtx, accumulated partials)
        Veg writes through its session service; ADK is no longer active

    storedEvents = reload session
    answered = index all stored 🪼 FunctionResponses by invocation + call ID

    for each relevant stored 🪼 FunctionCall:
        skip long-running calls according to existing behavior

        if answered contains invocation + call ID:
            continue

        if interruption owner has finalized execution details for this key:
            response = those execution details
        else:
            response = existing generic interrupted fallback

        attach response to the appropriate terminal group
        mark invocation + call ID answered

    for each relevant partial-only group without a tool response:
        preserve its terminal group even though it has no response parts

    for each terminal group:
        append event with 🪼 Interrupted = true and 🪼 TurnComplete = true
        publish that event to history subscribers

    release process-local interruption state
```

This ordering is intentional:

1. Preserve partial assistant content.
2. Reload and calculate missing tool responses.
3. Append terminal interruption records.
4. Drop run-scoped state only after persistence succeeds or failure is reported.

The existing responded-set logic must remain. It provides idempotency and also
handles cases where ADK did manage to store the response, such as a timeout on a
still-live invocation context.

`RecoverPrompts` in `pkg/agent/runtime/prompt.go` has no process-local owner from
the previous process. It must continue to use stored events and the generic
fallback. Durable history cannot depend on recovering in-memory payloads after a
crash.

## Handling ADK's expected append error

`executeAgent` currently publishes every iterator error immediately. On the
owned-interrupt path, ADK may emit an error like `failed to add event to session`
for the response that Veg is about to repair.

Conceptual handling:

```text
for each error yielded by ADK to Veg executeAgent:

    if this execution is known to be user-interrupted
       and the error is the expected cancellation of session append:
        defer it to the repair result
        do not present a low-level storage error as the user's interrupt status
        continue draining execution so ADK can finish and return control

    otherwise:
        preserve and report the actual error
```

Use error identity/unwrapping and the owner's interruption state. Do not match
an entire formatted error string. Do not suppress all session errors merely
because an interrupt occurred; a real database failure can happen during the
same turn.

After repair:

```text
if repair succeeded and no unrelated failure remains:
    finish as a user interruption

if repair failed or an unrelated failure remains:
    report that failure accurately
    keep any events that did persist
    do not claim that detailed recovery completed
```

The existing `executePrompt` cancellation handling and `errors.Join` behavior
need review together with this filtering. Avoid publishing a transient generic
error and then replacing it with a second UI-only interruption object.

## History and one-line UI status

The desired presentation can use events that already exist:

- The original tool-call event renders the tool call.
- The detailed function-response event supplies the ordinary expandable output.
- The terminal event has 🪼 `Interrupted = true` and 🪼 `TurnComplete = true`.
- Prompt failure/status provides the separate one-line status path, which is 🥕
  `PromptUpdate`.

Relevant UI code:

- `pkg/agent/runtime/handlers/ws/chat.go`:
  - sends `chat.event` for session events
  - sends `chat.event.error` for `PromptUpdate.Err`
- `pkg/agent/runtime/prompt.go`:
  - defines `PromptUpdate`

The history label and one-line status should be renderings of the same
interrupted execution, not two separately persisted messages.

```text
history renderer:
    render model/tool content normally
    if terminal event is interrupted:
        render the existing stop/cancel indicator

one-line status renderer:
    if prompt ended from user interruption:
        display the concise user-facing status

neither renderer:
    scan tool stdout/stderr for UI messages
    inject UI prose into thinking or assistant text
    require a duplicate interruption notice in the tool response
```

The event paths already distinguish ordinary events from `chat.event.error`.
Inspect the TUI's rendering before changing shared event shapes.

## Concurrency and lifecycle considerations

The implementation must define these behaviors before coding is complete:

### Interrupt while a tool is starting or finishing

- A call may finish successfully just before cancellation.
- Cancellation may occur after the tool returns but before ADK appends.
- The recorded result should reflect what the tool actually observed, not merely
  the fact that an interrupt was requested later.

### Parallel tool calls

- Each call needs its own invocation/call-ID association.
- Shared run state needs synchronization.
- One call may complete while another is interrupted.
- The finalizer's grouped event must preserve all response parts without
  duplicates.

### Finalizer timing

Normally `executePrompt` starts repair after `executeAgent` returns, and tools
return before that. The design should not depend on an unbounded wait for a tool
that ignores cancellation. If late results are possible, state whether they are
ignored, persisted separately, or awaited with a bound.

### Reentrant or repeated interrupts

- The first user interrupt should establish the reason.
- Repeated ctrl+x/session.cancel calls should not replace execution details or
  launch duplicate repair passes.
- Queued prompts remain untouched, matching `InterruptPrompt`'s current contract.

### Cleanup

- Run-scoped state must be released after repair.
- A later prompt in the same session must not see entries from the previous run.
- Restart recovery must not require this memory.

### Partial-event ordering

`finalizeInterruptedPartials` currently runs before
`finalizeInterruptedCalls`. Preserve that order. The session service chooses its
merge target by the latest stored event, and a response must not merge into an
unrelated partial with the same author.

References:

- `pkg/agent/services/session/service.go`:
  - `AppendEvent` is 🪼🥕: declared by ADK's `session.Service`, implemented here
  - `applyEvent`
  - partial merge predicate
  - interrupted partial finalization
  - `lockCanonical`

## What this approach owns, and what it does not

Veg owns:

- classifying the user signal
- propagating cancellation with a meaningful cause
- collecting detailed tool outcomes
- preserving accumulated model partials
- repairing missing responses after ADK returns
- terminal interruption state
- concise versus detailed presentation

ADK continues to own:

- model/tool callback sequencing
- function-call and function-response event construction
- parallel tool response merging
- normal event persistence while the invocation context is live

This approach does **not** make ADK callbacks reliable post-cancel writers. It
also does not eliminate the need for the exec batch fix or the partial-merge
audit.

## Tradeoffs compared with the earlier options

Advantages:

- Keeps cancellation policy in Veg rather than spreading it across ADK and SQL.
- Does not change cancellation behavior for every session append.
- Does not increase the local ADK patch surface.
- Gives tools a common route for detailed partial responses.
- Uses the existing finalizer and recovery model.
- Keeps UI status, model content, and execution output conceptually separate.

Costs:

- More moving parts than detaching one storage append.
- Requires run-scoped lifecycle and synchronization.
- Generic tools without custom interruption outcomes still need a fallback.
- Detailed behavior for built-ins, MCP tools, and sub-agents needs consistent
  wiring.
- Expected ADK cancellation errors must be classified without hiding real
  failures.
- RecoverPrompts still cannot recover output that only existed in a dead
  process.

## Suggested implementation sequence

1. Add focused tests around `finalizeInterruptedCalls` with a supplied detailed
   response and an absent-response fallback.
2. Define the run-scoped ownership and cause propagation at `executePrompt` and
   `InterruptPrompt`.
3. Wire the owner through agent construction and callbacks; audit sub-agents and
   MCP paths.
4. Adapt exec without changing its public tool-call schema unnecessarily.
5. Fix batch truncation and define completed/in-flight/unstarted result
   semantics.
6. Drain detailed outcomes in the repair pass while retaining the responded-set
   guard.
7. Handle expected ADK canceled-append errors narrowly.
8. Preserve partial-only behavior and verify no same-author partial merge.
9. Verify the TUI derives both labels from the persisted/live
   interruption state without inserting UI prose into content.
10. Exercise restart recovery with no in-memory owner.

## Verification scenarios

- Interrupt an exec batch after one script completes; history contains the
  original call, actual completed output, and one cancellation indicator.
- Confirm the next model turn receives the detailed function response exactly
  once.
- Confirm the one-line UI status contains only the concise interruption text.
- Confirm no UI prose appears in thinking, assistant content, stdout, stderr, or
  structured execution results.
- Interrupt while several tools run in parallel; retain each result under the
  correct call ID.
- Interrupt after a tool returns but before its response append; do not
  duplicate the response.
- Interrupt a text-only stream; preserve message and thinking content and append
  one terminal interruption event.
- Exercise a batch timeout separately; do not label it as a user cancellation.
- Trigger a genuine storage or Dagger failure near cancellation; preserve the
  real failure.
- Restart with a running prompt; `RecoverPrompts` still produces a valid
  terminal fallback without process-local details.
- Verify no unstarted batch entries appear as exit-code-zero successes.
- Run the session partial-event tests and focused race coverage for the new
  run-scoped state.
