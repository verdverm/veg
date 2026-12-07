# Review: `fix/session-zero-timestamp`

Range reviewed: `main` (`3655687`) → `fix/session-zero-timestamp` (`2cfc517`)
Diff size: 7 files, +256/−19

| Commit | Subject |
| --- | --- |
| `e155f11` | fix(session): timestamp struct-literal events |
| `915aa8d` | fix(agent): use invocation session for context events |
| `0532359` | fix(agent): fetch session for project-context injection |
| `2cfc517` | fix(agent): drop unsupported Session() call from before-model callback |

Files touched:

- `pkg/agent/agents/context.go`
- `pkg/agent/agents/context_test.go` (new)
- `pkg/agent/agents/session.go`
- `pkg/agent/runtime/handlers/common/chat.go`
- `pkg/agent/runtime/handlers/common/create.go`
- `pkg/agent/services/session/service.go`
- `pkg/agent/services/session/service_test.go`

ADK reference source consulted lives under `.extern/adk/` (the `go.mod` replacement for `google.golang.org/adk/v2`). All line numbers below are from this working tree.

---

## 1. Correct, and worth keeping

### 1.1 `time.Unix(0, unixMicro)` → `time.UnixMicro(...)` in the stale-session error

`pkg/agent/services/session/service.go:732-733`

```go
// before: time.Unix(0, sessionUpdateTime) — second argument is nanoseconds
// after:  time.UnixMicro(sessionUpdateTime).UTC().Format(time.RFC3339Nano)
```

The compared values are `UnixMicro()` microseconds (`pkg/agent/services/session/service.go:727-729`). Passing microseconds into the *nanoseconds* argument of `time.Unix` is off by 1000×, so every real 2026 timestamp rendered as `1970-01-2x`. Debug output that says "your session is from 1970" is worse than no output. This is a genuine correctness fix in the error path.

Upstream ADK has the identical bug at `.extern/adk/session/database/service.go:524-525`, and upstream documents it as a known defect in its own test at `.extern/adk/session/database/service_test.go:250-252`:

```go
// ~1970 dates. The values compared are UnixMicro() microseconds, so formatting
// them via time.Unix(0, x) (whose second arg is nanoseconds) is off by 1000x
// and collapses every real timestamp to 1970-01-2x. See issue #1170.
```

veg is ahead of upstream here. Two notes:

- veg adds `.UTC()`; upstream intentionally does not, and its test mirrors the code's formatting so the assertion is timezone-independent (`pkg/agent/services/session/service_test.go:843`, `Test_databaseService_AppendEvent_StaleErrorFormatsTimestamps`). With `.UTC()` the expected string in that test is timezone-independent too, so this is fine — just be aware it is a deliberate divergence from the ported code, worth a one-line comment so a future re-port does not "fix" it back.
- The fix is confined to the error message. It changes no comparison. Good blast radius.

### 1.2 Dropping `Session.Session` is the right ownership change

`pkg/agent/agents/session.go` removes:

```go
Session *session.Session
```

and its two writers: `pkg/agent/runtime/handlers/common/chat.go` (`s.Session = &sess`) and `pkg/agent/runtime/handlers/common/create.go` (`Session: &resp.Session`).

Storing a pointer to an ADK `session.Session` interface value inside veg's own runtime session struct was wrong on two counts: it implied veg owns a handle owned by the session service, and a struct-typed copy of an interface invites exactly the aliasing confusion that this branch was chasing. Grepped for remaining readers of the field — none. Clean removal.

### 1.3 Zero-timestamp rejection is safe, and the reasoning is load-bearing

`pkg/agent/services/session/service.go:676-678`

```go
if event.Timestamp.IsZero() {
    return fmt.Errorf("event timestamp is required")
}
```

Verified safe against current callers. Every event-construction site in the repo sets a timestamp explicitly:

| Site | Timestamp source |
| --- | --- |
| `pkg/agent/agents/context.go:106`, `:117` | `time.Now().UTC()` |
| `pkg/agent/runtime/handlers/common/chat.go:134` | inline `time.Now().UTC()` |
| `pkg/agent/runtime/handlers/common/session_ops.go:97` | `time.Now().UTC()` |
| `pkg/agent/runtime/prompt_execution.go:179` | assigned before the append at `:180` |
| `pkg/agent/runtime/prompt_execution.go:302` | inline `time.Now().UTC()` |
| `.extern/adk/runner/runner.go:907`, `:931`, `:986`, `:1216` | `stampTimestamp` (`.extern/adk/runner/runner.go:551`) |
| `.extern/adk/runner/run_node.go:202`, `:225` | `stampTimestamp` |
| ADK `session.NewEvent` (`.extern/adk/session/session.go:245`) | `platform.Now(ctx)` |
| ADK compaction (`.extern/adk/internal/compactioninternal/compactor.go:229-230`) | `platform.Now(ctx)` fallback |

What is missing is *why* a zero timestamp is fatal rather than merely untidy. Two mechanisms make it so, both silent:

1. **History ordering.** `Get` fetches events `ORDER BY timestamp DESC` and reverses them (`pkg/agent/services/session/service.go:218`, `:250`); the event re-reads in `Clone` and `Splice` use `ORDER BY timestamp ASC` (`pkg/agent/services/session/service.go:476`, `:550`, `:641`). A zero timestamp stores as `0001-01-01T00:00:00Z`, so that event sorts to the front of every session, permanently, no matter when it was written.
2. **Partial accumulation.** `applyEvent` locates its merge target with `Order("timestamp DESC").Limit(1)` (`pkg/agent/services/session/service.go:755-756`). Mis-ordered history means a partial merges into the wrong record, and `lastEvent.Timestamp = event.Timestamp` (`pkg/agent/services/session/service.go:800`) then writes that record's timestamp forward.

Neither produces an error. Both corrupt stored history. Please state that on the guard so the check is not read as pedantry and later relaxed.

A sentinel (`ErrTimestampRequired`) is worth considering over `fmt.Errorf`, matching how `session.ErrNotFound` is used elsewhere in this file, but it is not required by any current caller.

### 1.4 Reading tool paths off the assembled request is better than the session snapshot

`latestToolPaths` changed from `session.Session` traversal to `[]*genai.Content` (`pkg/agent/agents/context.go:135`), called with `req.Contents` (`pkg/agent/agents/context.go:34`).

On `main` the function read the final event of a session snapshot captured at session-create time — stale by construction, and, worse, it excluded the newest content. `req.Contents` is what the request processor chain just assembled and is definitionally the freshest history available at the moment the callback runs. This is also the fix that makes the callback-context constraint survivable (see 1.5). Correct call, and the comment at `pkg/agent/agents/context.go:31-33` says why.

### 1.5 `ctx.Session()` was correctly rejected, and the test now enforces it

Commit `0532359` fetched a session via `ctx.Session()`. Commit `2cfc517` removed it. `0532359`'s message is right that it was wrong, and its body is right that it *wrapped* an illegal probe rather than removing it — good self-review.

The constraint is real and now verified against source. ADK's before-model callbacks receive a `callbackContextWrapper` (constructed at `.extern/adk/agent/common_context.go:296`/`:315`, used at `.extern/adk/agent/agent.go:294`/`:377`), whose session accessor is a tripwire:

```go
// .extern/adk/agent/callback_context_wrapper.go:125
func (c *callbackContextWrapper) Session() session.Session {
    log.Print("Session() is not supported for callback context")
    return nil
}
```

The mock behaves the same way (`.extern/adk/agent/common_context_mock.go:165-167`), which is what makes the new test's shape meaningful. `pkg/agent/agents/context_test.go` is well-constructed on this point:

- `contextTestSession.Events()` **panics** (`pkg/agent/agents/context_test.go:28-31`) — a regression that reintroduces session traversal fails loudly instead of passing quietly.
- `contextTestAgentContext` embeds `*agent.ContextMock` and deliberately does **not** override `Session()`, so it reproduces the real callback context's nil session.
- `contextTestService.AppendEvent` (`pkg/agent/agents/context_test.go:55-60`) asserts the handle passed is the one it handed out, i.e. it encodes the identity requirement.

Overriding only `AppName`/`UserID`/`SessionID`/`AgentName`/`InvocationID`/`State` matches the callback wrapper's supported surface (`.extern/adk/agent/callback_context_wrapper.go:193`, `:198`, `:208`, `:228`, `:238`, `:253`).

---

## 2. Blocker: appending through a freshly fetched handle poisons the runner's handle and aborts the turn

### 2.1 The mechanism

`injectProjectContext` runs from the before-model callback (`pkg/agent/agents/cue.go:323`), i.e. **mid-invocation**. It now fetches its own handle and appends through it:

```go
// pkg/agent/agents/context.go:88-99
resp, err := sess.Service.Get(ctx, &session.GetRequest{...})
...
agentSession := resp.Session
// :109, :120
sess.Service.AppendEvent(ctx, agentSession, callEvent)
```

Meanwhile the ADK runner holds **one** `storedSession` for the entire invocation, obtained once at `.extern/adk/runner/runner.go:693` (and `:1092` for live runs), and appends every event of the turn through it:

- `.extern/adk/runner/runner.go:936` — agent event loop
- `.extern/adk/runner/run_node.go:229` — workflow node event loop
- `.extern/adk/runner/runner.go:988`, `:1047`, `:1267`, `:1278`, `:1294`, `:1315`, `:1397`

Each successful append sets `storageSess.UpdateTime = event.Timestamp` (`pkg/agent/services/session/service.go:865`) and mirrors it into the handle: `sess.updatedAt = storageSess.UpdateTime` (`:871`, same transaction). The staleness guard then compares DB against handle:

```go
// pkg/agent/services/session/service.go:727-729
storageUpdateTime := storageSess.UpdateTime.UnixMicro()
sessionUpdateTime := sess.updatedAt.UnixMicro()
if storageUpdateTime > sessionUpdateTime {
```

`Get` returns a fresh `*localSession` with `updatedAt` from storage (`pkg/agent/services/session/storage_session.go:60-67`), so the injected append succeeds and advances DB `update_time` **past** the runner's still-held `updatedAt`. The runner's next append is therefore "stale":

```go
// .extern/adk/runner/runner.go:936-939
if err := r.sessionService.AppendEvent(ctx, storedSession, event); err != nil {
    yield(nil, fmt.Errorf("failed to add event to session: %w", err))
    return
}
```

That `return` terminates the whole run. The turn does not degrade — it dies, mid-tool-loop, with the tool results already executed but never persisted.

### 2.2 Confirmed against the real service

Verified with a throwaway test in `pkg/agent/services/session/` (runner handle from `Create`, out-of-band handle from `Get`, then a runner append):

```sh
go test ./pkg/agent/services/session/ -run TestScratch_OutOfBandAppendPoisonsRunnerHandle -v
```

```text
scratch_stale_test.go:35: runner append FAILED (poisoned): stale session error: last update time
from request (2026-12-06T23:54:05.24502Z) is older than in database (2026-12-06T23:54:05.245399Z)
--- PASS: TestScratch_OutOfBandAppendPoisonsRunnerHandle (0.00s)
```

The scratch file has been removed. Reproduce with:

```sh
# create → append via runner handle → Get → append via fresh handle → append via runner handle
```

The gap is 400µs — sub-millisecond. No retry, sleep, or ordering discipline closes it. This fires on the **first** injection, not the hundredth.

### 2.3 This is the same class of bug `0532359` set out to fix, moved to a worse victim

`0532359`'s message describes a regression where "a cached session pointer ... regressed it on the second append of a turn," and fixes it by fetching fresh. But freshness of the handle is only relative: at the moment of `Get`, the fresh handle is current; one append later it is the stale one. The branch moved the casualty from the second *injection* append (which aborted the before-model callback, failing the model call) to the runner's next append (which aborts the invocation after side-effecting tools have run). Strictly worse.

It is also **pre-existing on `main`**. `PreparePrompt` assigned `s.Session = &sess` from its own `Get` (`pkg/agent/runtime/handlers/common/chat.go:64` and `:85` at `main`), which is likewise not the runner's handle. Removing the field (1.2) removed the leak, but 2.1 re-introduces the identical condition one layer down. Neither commit addresses the root cause.

### 2.4 ADK already documents this trap, deliberately

The ported compaction processor chose identity over freshness, and says so at `.extern/adk/internal/llminternal/compaction_processor.go:53-60`:

```go
// Unwrapping rather than re-reading keeps object identity with the
// session the wrapper reads through, so the summary appended below
// reaches the prompt this processor runs ahead of. A freshly read
// session would be a different object and the summary would miss it.
```

and, on why a re-read is a comparison and never the append target (`compaction_processor.go:156-159`):

```go
// The read is only a comparison. The append below still goes to sess,
// for the identity reason above.
```

Upstream's rule, from a code path that runs mid-turn for exactly this reason: **re-read to compare, never to append.** Out-of-band appends in this codebase additionally do a `Get` *only* for identity, e.g. `finalizeInterruptedPartials` (`pkg/agent/runtime/prompt_execution.go:169-182`) and the interrupted-call group writer (`pkg/agent/runtime/prompt_execution.go:309`). Those are safe only because they run *outside* a live invocation, where no runner holds a handle. `injectProjectContext` is the one place that appends while one does.

### 2.5 Blast radius

The guard is `len(selected) > 0` (`pkg/agent/agents/context.go:45-47`): the write path runs only when a tool touches a path whose nested `AGENTS.md` has not yet been injected, or a glob match yields a new context path. So every session that actually uses nested instruction files hits this. Per `TASKS.md:88`, that feature is precisely the point of the branch.

### 2.6 Error severity regressed, in the opposite direction from 2.1

On `main` the early return was a **silent no-op** (`pkg/agent/agents/context.go:24` at `main`: `sess.Session == nil` → `return nil`). Now a `Get` failure returns an error from the before-model callback (`pkg/agent/agents/context.go:89-95`), and the callback propagates it (`pkg/agent/agents/cue.go:323-326`) — so a transient DB read failure kills the model call.

Project-context injection is a context-enrichment nicety. It should degrade — log via `ctx`, skip injection, let the turn proceed — not abort it. Combine with 2.5 and the net behavior of this branch on the happy path is "breaks the turn that uses the feature, and newly breaks turns on transient I/O."

---

## 3. Options

Three ways out. They are alternatives, not additive. None is a small patch, which is why this is a stop-and-decide rather than a drive-by fix.

### Option A — Gate on event timestamp instead of handle freshness

<!-- NO, THIS SHOULD NOT HAPPEN, THERE IS A BUG, LET'S NOT ENGINEER THINGS FOR THE BUG, LETS FIX THE BUG -->

<!-- WHAT THE FUCK IS A HANDLE??? THIS MAKES NO SENSE ... is this just a fucking slop review??? -->

Replace the handle-identity comparison in `pkg/agent/services/session/service.go:727-734` with a monotonicity requirement on the incoming event (`event.Timestamp >= storageSess.UpdateTime`).

- Directly serves veg's multi-handle reality: `Create`/`Get`/`Clone`/`Splice` each mint a new `*localSession`, so handle identity was always a weak proxy for "nobody else wrote."
- Keeps the durable guarantee the guard was for — events land in timestamp order — which is what `Get`'s ordering and the partial-merge lookup actually depend on (see 1.3).
- Cost: a deliberate, documented divergence from the ported ADK semantic, and it weakens protection against two callers writing the *same* timestamp. Needs the deviation comment and a test both ways. Also re-examines `updatedAt`'s role, which nothing else in the service depends on besides this check and `LastUpdateTime()`.

### Option B — Do not persist mid-turn; inject into the request only

<!-- REFECTED, WE INTIONALLY SAVE EVENTS AS THEY COME IN SO WE DO NOT LOSE THEM MID TERM -->

Keep the `req.Contents` append (`pkg/agent/agents/context.go:129`), drop the two `AppendEvent` calls and the `Get`, and persist the call/response pair where the runtime already owns out-of-band writes — the post-turn path in `pkg/agent/runtime/prompt_execution.go` (near `:180`/`:309`), outside any live invocation.

- Smallest change, no service semantics touched, no new divergence from ADK.
- Matches the ADK rule in 2.4 rather than arguing with it.
- Cost: the injected pair is not durable until the turn ends. A crash between injection and persistence loses it, which sits at odds with veg's stated partial-event durability stance (`pkg/agent/services/session/service.go:671-673`). Needs a decision on whether that window matters; if the pair is re-derived next turn, it probably does not.
- Also needs `InjectedContextFiles` to be the source of truth for "already injected," so a failed turn does not claim paths it never persisted.

### Option C — Reach the runner's handle through `.extern/adk`

<!-- Maybe, we already maintain a patch, I still don't understand why this is so complicated -->

Expose the live session to callbacks via a patch.

Against upstream's callback design (`callbackContextWrapper.Session()` returns nil by contract, 1.5), widens the local patch surface, and makes every future ADK bump pay for it. Least appealing; listed for completeness.

---

## 4. Secondary findings

### 4.1 Injection is self-feeding; dedup is load-bearing and untested

`injectProjectContext` appends the synthetic `fs_read` response to `req.Contents` (`pkg/agent/agents/context.go:129`). That response is a `FunctionResponse` named `fs_read` with `status: "ok"` results, so on the **next** model call it is `contents[len(contents)-1]` and `latestToolPaths` parses it as freshly touched paths (`pkg/agent/agents/context.go:146-155`). Its output is the *content* of the injected `AGENTS.md` files, which then re-enters path selection.

`sess.InjectedContextFiles` (checked at `pkg/agent/agents/context.go:41-45`, set at `:123-125`) is what stops the loop. It works, but:

- No test covers it. `TestInjectProjectContextReadsRequestContents` (`pkg/agent/agents/context_test.go:96`) runs one call and asserts counts; a second call with the first call's response as the final content would be the actual regression test.
- No comment states that the function exists to break this cycle.
- The map is per-`Session` (`pkg/agent/agents/session.go:28`) and rebuilt when absent (`pkg/agent/agents/context.go:27-29`), while persistence lives in the DB. A process restart with a session mid-turn re-injects everything, adding a second copy of each document to history with a different call ID. Worth a stated position.

### 4.2 Tests assert counts, not tool-call integrity

`pkg/agent/agents/context_test.go:100-121` asserts `len(service.events) == 2`, `service.got == 1`, non-zero timestamps, and `len(request.Contents) == 4`. The invariant that actually matters for a function call/response pair — **matching call ID between the appended call event, the appended response event, and the two appended request contents**, plus `Name == "fs_read"` and role correctness (`genai.RoleModel` for the call, `genai.RoleUser` for the response) — is asserted nowhere. A refactor that appends two unrelated contents and passes the count check is a green build with a broken prompt.

Also `service.got != 1` and the panic-based `Events()` tripwire are good and should stay.

### 4.3 Comment damage in a file being touched

`pkg/agent/agents/session.go:30`:

```go
// Runtime-owned prompt execution state. These fields are guarded by the        runtime session mutex.
```

A run of spaces mid-sentence (`the        runtime session`). Not introduced by this branch, but it sits two lines below the field `915aa8d` deleted. Worth fixing while here — this is the comment that documents which lock guards `LastPrompt`/`PromptRunning`/`PromptPending`, so it should be readable.

---

## 5. Validation performed

```sh
go build ./...                      # clean
go vet ./pkg/agent/...              # clean
gofmt -l pkg/agent/agents pkg/agent/services/session   # clean
go test ./pkg/agent/agents/... ./pkg/agent/services/session/...
# ok  github.com/verdverm/veg/pkg/agent/agents
# ok  github.com/verdverm/veg/pkg/agent/services/session
```

The green suite is the point of concern: 2.1 reproduces against the real service and no test in this branch exercises two handles on one session, because the injection test fakes the service. `contextTestService` hands out one session and accepts it, so the exact condition that breaks production is defined away.

## 6. Recommendation

Merge `e155f11`'s `time.UnixMicro` fix (1.1) on its own — it is independent, correct, and already has a good test.

Hold the injection changes (`915aa8d`, `0532359`, `2cfc517`) until section 3 is decided. On the current tip, every turn that successfully injects a nested instruction file aborts the invocation, and a transient `Get` failure now aborts turns that would previously have skipped injection. Add a service-level test with two independent handles on one session (`pkg/agent/services/session/service_test.go`) plus an `agents`-level test asserting the runner's handle stays appendable after injection, whichever option is chosen.