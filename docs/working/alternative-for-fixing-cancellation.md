# Alternative: split execution cancellation from event persistence

This is a minimal-change alternative to
[`alternative-owned-cancellation.md`](alternative-owned-cancellation.md).
Read [`lost-custom-tool-responses.md`](lost-custom-tool-responses.md) for the
full failure sequence and the independent exec batch-result defect.

The central claim is that the lost custom tool response is not fundamentally a
callback or tool-lifecycle problem. Veg gives ADK an execution context, ADK
hands that same context back to Veg's session service, and Veg refuses to
persist an already-constructed event because execution was canceled.

The fix is to separate **canceling active work** from **committing a completed
session event**.

## Root cause and scope

Today these operations share cancellation:

```text
runCtx
    model request
    ADK flow and tool dispatch
    exec's parent context
    ADK session AppendEvent
    Veg's GORM transaction
```

Canceling `runCtx` is correct for the model and tools. It is too broad for the
final event append. The tool has returned and ADK has constructed the event;
there is no more tool work for cancellation to stop. GORM merely rejects the
write before its transaction starts.

The desired contexts are:

```text
runCtx                         appendCtx
    cancel active work             preserve context values
    ADK invocation                 detach execution cancellation
    model and tools                add a short storage deadline
    execCtx child timeout          one GORM append transaction

repairCtx
    existing post-ADK cleanup context
    still used for partials, fallbacks, and terminal interruption events
```

This does not require a cancellation owner, a tool-result registry, callback
changes, ADK patches, new session fields, or new durable state.

## Proposed storage contract

Treat `AppendEvent` as a small commit operation, not as active prompt work:

> Once a caller presents a complete event to `AppendEvent`, the session service
> makes a bounded best effort to commit that event even if the invocation was
> canceled. Database, validation, stale-session, and deadline failures still
> return normally.

Apply this policy uniformly to session event appends. Do not try to recognize
only user-interrupted `exec` responses:

- ADK's detailed tool response has `Interrupted == false`, so event flags do
  not identify it.
- Veg's storage receives no reliable indication of why a context was canceled.
- Selecting only some appends would require run-scoped context markers or an
  interruption owner—the complexity this alternative avoids.
- Other completed events have the same durability problem after cancellation.

This changes only `AppendEvent`. `Get`, `List`, `Delete`, `Splice`, `Clone`,
model calls, tools, queue claiming, and environment creation continue to honor
their callers' cancellation.

## Minimal implementation

The important change is local to `pkg/agent/services/session/service.go`:

```go
const appendEventTimeout = 5 * time.Second

func (s *databaseService) AppendEvent(
    ctx context.Context,
    curSession session.Session,
    event *session.Event,
) error {
    // Cancellation stops prompt execution, not the commit of an event that
    // execution already produced. Keep values for storage instrumentation,
    // but give this short transaction its own lifecycle.
    appendCtx, cancel := context.WithTimeout(
        context.WithoutCancel(ctx),
        appendEventTimeout,
    )
    defer cancel()

    // Existing nil checks, timestamp validation, temp-state trimming,
    // canonical-session lookup, and locking remain unchanged.

    return s.appendEvent(appendCtx, curSession, event)
}
```

The final `return s.appendEvent(...)` is pseudocode for retaining the existing
function body; introducing another helper is optional. The minimal diff can
leave the body in place and pass `appendCtx` only to `applyEvent`:

```diff
 func (s *databaseService) AppendEvent(ctx context.Context, curSession session.Session, event *session.Event) error {
+	appendCtx, cancel := context.WithTimeout(
+		context.WithoutCancel(ctx),
+		appendEventTimeout,
+	)
+	defer cancel()
+
 	// Existing validation and locking are unchanged.
 	// ...
-	err := s.applyEvent(ctx, sess, event)
+	err := s.applyEvent(appendCtx, sess, event)
 	if err != nil {
 		return err
 	}
 	return sess.appendEvent(event)
 }
```

`service.go` already imports both `context` and `time`.

### Why detach at `AppendEvent`, not in `applyEvent`?

Either location fixes the GORM failure. `AppendEvent` is the better contract
boundary because it makes the behavior visible to every caller and provides one
place to document and test it. `applyEvent` remains an implementation detail
whose supplied context governs the whole transaction.

The timeout covers the canonical-session lock wait as well as the transaction
because it starts before locking. The mutex itself is not context-aware, so the
timeout cannot interrupt a goroutine blocked on `lockCanonical`; it does bound
the database operations once the lock is acquired. Do not claim that this small
change makes lock acquisition cancelable.

### Why use a new timeout?

`context.WithoutCancel(ctx)` removes both cancellation and the caller's
deadline. A bare detached context could wait indefinitely on database trouble.
The new deadline replaces the removed deadline rather than extending the
original prompt deadline.

Five seconds is an initial storage-operation bound, not a prompt or tool
budget. If the repository has a standard database timeout, use that instead.
The constant can remain package-local; no configuration surface is needed for
this fix.

### Error behavior

Do not add code like this:

```go
// Wrong: hides actual persistence failures.
if err := s.applyEvent(appendCtx, sess, event); err != nil {
    if ctx.Err() != nil {
        return nil
    }
    return err
}
```

Cancellation of the old execution context is expected. Failure of the new
storage context is not. Return all validation, database, stale-session, and
append-deadline errors exactly as before. This also means
`executeAgent` needs no error-string filtering.

## Before and after

### Before

```text
exec returns detailed results with nil error
    ADK constructs a FunctionResponse event
    ADK calls Veg AppendEvent(canceled runCtx, event)
    GORM rejects the canceled transaction
    ADK yields failed to add event to session
    Veg publishes the storage/cancellation error
    Veg runs the finalizer with repairCtx
    finalizer finds no stored response
    finalizer stores a generic interrupted response
    detailed stdout/stderr is lost
```

### After

```text
exec returns detailed results with nil error
    ADK constructs the same FunctionResponse event
    ADK calls Veg AppendEvent(canceled runCtx, event)
    AppendEvent derives a live, bounded appendCtx
    GORM commits the detailed response
    ADK yields the ordinary response event
    Veg publishes that event
    Veg runs the existing finalizer with repairCtx
    finalizer indexes the stored invocationID + call ID response
    finalizer does not create a generic fallback
    finalizer adds the terminal interruption marker
```

ADK still owns tool dispatch, response construction, and parallel response
merging. The existing finalizer remains the idempotency guard and crash
recovery mechanism. No component has to transport an additional copy of the
custom response in memory.

## Required companion fix: preserve the terminal interruption event

Detaching the append exposes a small assumption in
`finalizeInterruptedCalls` in `pkg/agent/runtime/prompt_execution.go`.

Today terminal groups are created only for:

1. stored partial model events; or
2. stored function calls that have no response.

After this fix, an interrupted tool response is stored. If there is no partial
event, the existing response check skips the call and no group exists. The
detailed response survives, but no terminal event with `Interrupted = true` and
`TurnComplete = true` is appended.

Seed a terminal group for responses belonging to the active canceled
invocations. Preserve restart-recovery behavior by doing this only when
`len(invocations) > 0`; `RecoverPrompts` passes `nil` and must not append new
terminal events for every historical answered call.

Conceptual patch:

```go
func (r *Runtime) finalizeInterruptedCalls(
    ctx context.Context,
    prompt *vegsession.Prompt,
    invocations map[string]struct{},
) error {
    resp, err := r.S.Get(ctx, getRequest(prompt))
    if err != nil {
        return err
    }
    events := slices.Collect(resp.Session.Events().All())
    groups := make(map[string]*interruptedCallGroup)

    // Existing helpers are illustrative; keep key construction identical to
    // the current partial/call grouping code.
    groupFor := func(event *session.Event) *interruptedCallGroup {
        key := event.InvocationID + "\x00" + event.Author + "\x00" +
            event.Branch + "\x00" + event.IsolationScope
        if groups[key] == nil {
            groups[key] = &interruptedCallGroup{
                invocationID: event.InvocationID,
                event:        event,
            }
        }
        return groups[key]
    }

    responses := make(map[string]struct{})
    for _, event := range events {
        if event.Content == nil {
            continue
        }
        for _, part := range event.Content.Parts {
            if part == nil || part.FunctionResponse == nil ||
                part.FunctionResponse.ID == "" {
                continue
            }
            responses[event.InvocationID+"\x00"+part.FunctionResponse.ID] = struct{}{}

            // An answered call in this canceled run still needs a terminal
            // interruption marker. Recovery with nil invocations is excluded.
            if len(invocations) > 0 && hasInvocation(invocations, event.InvocationID) {
                groupFor(event)
            }
        }
    }

    // Keep the existing partial-group loop.
    // Keep the existing unanswered-call loop and responded-set guard.
    // Keep the existing terminal append/publish loop unchanged.
    return nil
}
```

This is pseudocode: the real implementation should avoid duplicating the group
key expression three times if the local helper is introduced. Do not seed
terminal groups from every stored event; in particular, avoid the user-input
event and old invocations.

For an ordinary interrupted tool turn, the resulting order is:

```text
stored FunctionCall
stored detailed FunctionResponse
new empty-content terminal event for the response's group
    Interrupted  = true
    TurnComplete = true
```

The existing unanswered-call path still adds fallback response parts to its
terminal group. Partial finalization must still run before
`finalizeInterruptedCalls`.

## Where else contexts should be fragmented

Only split a context when two operations have genuinely different lifetimes.
Do not add detached contexts throughout the agent.

| Operation | Context policy | Change needed? |
| --- | --- | --- |
| ADK model/tool execution | `runCtx`; user interrupt cancels it | No |
| Exec batch | Existing `execCtx` child timeout; batch timeout must not cancel the prompt | No |
| ADK and Veg session event appends | Bounded `appendCtx` detached inside `AppendEvent` | **Yes, core fix** |
| Partial and fallback repair | Existing `repairCtx := context.WithoutCancel(runCtx)` | Already split |
| Restart recovery | Existing detached context in `RecoverPrompts` | Already split |
| Session reads and normal setup | Honor caller cancellation | No |
| Queue complete/fail bookkeeping | Currently detached without a deadline | Separate hardening opportunity, not required here |
| Server shutdown versus user interrupt | Currently indistinguishable through `runCtx.Err()` | Optional cause propagation later, not required to store responses |

The queue bookkeeping calls in `executePrompt` are worth a later, separate
bounded-cleanup helper because `context.WithoutCancel(parent)` is unbounded.
They should not be folded into this bug fix unless storage-timeout behavior is
being standardized across the service.

## Management overhead

There is no persistent lifecycle manager in this design.

- `runCtx` and its cancel function remain local to `executePrompt`; the existing
  `Session.StopFunc` only exposes cancellation to the UI.
- `execCtx` remains local to the exec handler.
- `appendCtx` and its cancel function are local to each `AppendEvent` call and
  released with `defer cancel()`.
- `repairCtx` remains local to interruption cleanup.
- No registry, mutex, owner object, goroutine, callback payload, or cleanup pass
  is added.
- The only new package-level item is the append timeout constant.

This is ordinary context composition. The policy cost is real but small:
`AppendEvent` now has commit semantics rather than ordinary cancelable-request
semantics, so that contract and its timeout need focused tests.

## What this does not fix

Keep these as independent follow-ups:

1. **Fake successful batch entries:**
   `pkg/agent/services/environ/dagger_exec.go` can return zero-valued results
   for scripts that never started. Persistence makes those incorrect details
   durable; it does not create them. Fix result truncation and explicit
   completed/in-flight/unstarted semantics separately.
2. **Partial-event collision:** `applyEvent` can merge an incoming event into
   the latest same-author partial. Detaching appends may make a response reach
   this code where it previously failed, so retain the partial-finalization
   ordering and add the collision regression test.
3. **Concise UI wording:** `executePrompt` currently reports
   `prompt interrupted: context canceled`. If the desired one-line text is
   `prompt interrupted by user`, that is presentation/cause classification,
   not a prerequisite for durable tool responses.
4. **Crash recovery:** a process crash before an append cannot recover an
   in-memory custom response. `RecoverPrompts` must retain its generic
   fallback.
5. **Late or cancellation-ignoring tools:** this change persists events only
   after ADK presents them. It does not bound tool shutdown or manufacture a
   result for a tool that never returns.

## Focused tests

### 1. Canceled append commits and preserves values

Add a test beside `Test_databaseService_AppendEvent`:

```go
func TestDatabaseServiceAppendEventAfterCallerCancellation(t *testing.T) {
    s := emptyService(t)
    created, err := s.Create(t.Context(), createRequest("app", "user", "s1"))
    if err != nil {
        t.Fatal(err)
    }

    type contextKey struct{}
    runCtx, cancelRun := context.WithCancel(
        context.WithValue(t.Context(), contextKey{}, "retained"),
    )
    cancelRun()

    event := &session.Event{
        ID:           "detailed-response",
        InvocationID: "invocation-1",
        Author:       "agent",
        Timestamp:    time.Now().UTC(),
        Content: &genai.Content{Parts: []*genai.Part{{
            FunctionResponse: &genai.FunctionResponse{
                ID: "call-1", Name: "exec",
                Response: map[string]any{
                    "status": "interrupted",
                    "stdout": "completed output",
                },
            },
        }}},
    }
    if err := s.AppendEvent(runCtx, created.Session, event); err != nil {
        t.Fatalf("canceled execution rejected completed append: %v", err)
    }

    // Get with a live context; assert exactly one event and inspect the
    // FunctionResponse payload rather than only counting rows.
}
```

The value in this sketch demonstrates the intended `WithoutCancel` behavior;
assert it through a small storage hook only if such a hook already exists.
Do not add production instrumentation solely to test context values. The
payload assertion is the required behavior.

Also retain a test that `Get` with an already-canceled context fails. This
prevents accidentally applying detached semantics to all session operations.

### 2. Real append failures remain errors

Use an invalid/missing session or an existing storage failure injection. Cancel
the caller first, call `AppendEvent`, and assert the validation/not-found error
is returned. The test must prove detachment is not error suppression.

### 3. Existing finalizer does not duplicate the detailed response

Construct stored history containing:

```text
invocation-1: FunctionCall exec/call-1
invocation-1: detailed FunctionResponse exec/call-1
```

Run `finalizeInterruptedCalls` with `invocations = {"invocation-1": {}}`.
Assert:

- exactly one response for `invocation-1 + call-1`;
- its detailed payload is unchanged;
- no generic `Tool execution was interrupted by the user` response appears;
- one terminal interrupted/turn-complete event exists for the group.

Run the same setup with the detailed response absent and assert the generic
fallback still appears exactly once. This covers both sides of the existing
responded-set guard.

### 4. Recovery does not mark old answered invocations

Call `finalizeInterruptedCalls` with `invocations == nil` on history containing
an old answered call. Assert it adds no terminal group for that call. Keep the
existing unanswered-call recovery case as a separate assertion.

### 5. End-to-end interrupt regression

Interrupt an exec batch after at least one script completes. Verify durable
history and the next model request contain the detailed response exactly once,
followed by one interruption indication. Exercise parallel calls if practical;
ADK's response merge and the invocation/call-ID responded set should remain
unchanged.

Run the existing session tests, including timestamp, canonical-session, and
two-writer cases. Race coverage is useful but no new shared mutable state is
introduced by the core change.

## Implementation order

1. Add the canceled-append and real-error tests; confirm canceled append fails
   before the fix.
2. Add bounded detached cancellation inside `AppendEvent` only.
3. Add finalizer tests for answered and unanswered calls in a canceled active
   invocation.
4. Seed terminal groups for stored responses from active invocations, while
   excluding restart recovery and old invocations.
5. Verify partial-before-response ordering and the no-duplicate response
   invariant.
6. Handle the exec batch-shape and partial-collision defects independently;
   do not expand this fix into an interruption-owner framework.

The expected production change is two localized edits: one context derivation
in `AppendEvent`, and one grouping adjustment in `finalizeInterruptedCalls`.
The runtime cancellation signal, tools, callbacks, and ADK remain unchanged.
