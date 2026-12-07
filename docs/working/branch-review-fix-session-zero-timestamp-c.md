# Review c: `fix/session-zero-timestamp`

Reviewed: clean working tree at `0fd7861`, against `main` (`3655687`).

## Verdict

The branch still has one root bug: **the database service manufactures independent mutable `localSession` objects for the same stored session**.

The fix is to make the service canonicalize those objects by `(app_name, user_id, session_id)`:

> **Within one `databaseService`, there is exactly one mutable `*localSession` for each composite session key. Every operation for that key uses it. Filtered reads are views of it, not copies of it.**

Do not bypass the stale check using event timestamps. That leaves duplicate state, history, and locking in place and merely hides this failure. Do not patch ADK or delay mid-turn persistence.

## Confirmed failure

The committed test is red:

```text
$ go test ./pkg/agent/services/session/ -run '^Test_databaseService_AppendEvent_TwoWritersPoisonRunnerSession$' -count=1
--- FAIL: Test_databaseService_AppendEvent_TwoWritersPoisonRunnerSession (0.00s)
    two_writers_test.go:71: runner append 2 poisoned by out-of-band appends:
    stale session error: last update time from request (...) is older than in database (...)
FAIL
```

The mechanism is direct:

1. `PreparePrompt` calls `Get` (`pkg/agent/runtime/handlers/common/chat.go:64`).
2. ADK obtains its invocation session at `.extern/adk/runner/runner.go:693`; project-context injection calls `Get` again at `pkg/agent/agents/context.go:88`.
3. Every `Get` calls `createSessionFromStorageSession` (`service.go:240`), which allocates a new `localSession` with its own `updatedAt`, state map, event slice, and mutex (`storage_session.go:60-67`, `session.go:28-38`).
4. Injection appends advance the database timestamp and only the injection object's timestamp (`service.go:865-871`). The invocation object remains old.
5. The invocation's next append compares its old timestamp with storage (`service.go:727-735`) and fails. ADK terminates the run on that error (`.extern/adk/runner/runner.go:936-939`).

The two-writers test models this correctly. Keep it.

## Commit review

- `e155f11`: keep. `time.UnixMicro` correctly formats values compared as Unix microseconds; the zero-timestamp guard is independently valid.
- `915aa8d`: keep the removal of `agents.Session.Session`, but it is not the root fix. It removes an unused runtime reference, not duplicate service-owned objects.
- `0532359`: `Get` is a reasonable way for the callback to locate the session because callback contexts expose no session. A fresh **copy** is the bug, not the lookup.
- `2cfc517`: keep. It respects ADK's callback contract but retains the duplicate-object failure.
- `30479ac`/`c0270ae`/`0fd7861`: the reproduction is valuable. The proposed timestamp bypass in review b §3.1 should be rejected and superseded by this document.

## Required implementation

### 1. One registry, keyed by the full database identity

Add service-owned canonical storage conceptually equivalent to:

```go
type sessionKey struct {
    appName   string
    userID    string
    sessionID string
}

type databaseService struct {
    db       *gorm.DB
    mu       sync.Mutex
    sessions map[sessionKey]*sessionEntry
}
```

Initialize it in **both** constructors. `sessionEntry` owns the canonical `*localSession` and its initialization/operation synchronization. Do not key only by session ID: IDs are scoped by app and user.

All same-key constructors/read paths must resolve through this registry: `Create`, `Get`, `List`, `ListSessionSummaries`, and `Splice`. `Clone` returns the canonical object for its **new** key. `Delete` removes that key only when it is safe to do so. There must be no path that returns a separately allocated mutable object for an already registered key.

Do not add a TTL, LRU, global singleton, or process-wide cache. The invariant is scoped to one shared service instance. Separate services or processes still require database concurrency protection.

### 2. Serialize each session's operations

Pointer identity alone is insufficient: two goroutines appending through the same pointer can still race on `updatedAt` and interleave database and in-memory updates.

Use one per-session operation lock to cover the read/modify/write sequence for `AppendEvent`, including `applyEvent` and `appendEvent`, and to prevent a concurrent `Get` refresh from overwriting newer canonical state with an older database read. Retain the `localSession` RW mutex for readers of state, events, and timestamps.

The service registry lock must only protect registry lookup/insertion/removal; never hold it across database operations. Session operations for different keys must remain independent.

### 3. Reads refresh or view the canonical object; they never clone its mutable state

A full `Get` may refresh the canonical object from storage under its locks, but it returns the same pointer every time. Its `state`, `events`, and `updatedAt` must remain coherent.

`After`, `NumRecentEvents`, and other response filters must not temporarily replace the canonical history. If a filtered response cannot use the canonical `Session` directly, return a lightweight read view that delegates to the same canonical core and filters only `Events()`. The view must not own another state map, event backing store, timestamp, or mutex. `AppendEvent` must resolve a view back to its canonical core rather than rejecting it or minting another object.

The same rule applies to list responses and `Splice`: no per-response copies of mutable session state.

### 4. Preserve the stale-session guard

Canonical service-local objects no longer poison one another, so the existing check remains useful for writes originating outside this service instance. No event-timestamp exception is needed.

The timestamp-bypass proposal in review b is not an alternative singleton implementation. It would still leave the invocation object's `Events()` and `State()` unaware of injection events, and it changes optimistic-concurrency semantics without fixing ownership.

### 5. Leave the callback and ADK alone

After canonicalization, `injectProjectContext` can keep its `Get` and two immediate appends. Both it and the runner then resolve to the same object. No callback-session API is required, no ADK patch is required, and no persistence is deferred.

Do not bundle the earlier suggestion to swallow injection persistence errors into this fix. Losing durable events is a separate policy decision, not part of restoring the singleton invariant.

## Required tests

1. **Keep the existing two-writers regression.** Create → runner append → `Get` → two injection appends → runner append succeeds. Also assert `created.Session == got.Session`; otherwise the test can pass through another workaround while duplication remains.
2. **Repeated reads are canonical.** Two full `Get` calls return the identical `*localSession`, including after appends. Cover `List`, summaries, and `Splice` paths changed to use the registry.
3. **State and history are shared.** After an append through the injection result, the runner result immediately observes the injected event and any state delta. `LastUpdateTime()` agrees on both references.
4. **Filtered reads do not fork state.** `After`/`NumRecentEvents` return only the requested events in that response, leave the canonical full history intact, and continue to observe subsequent appends. Appending through a supported filtered view updates the same canonical core.
5. **Concurrent appends are safe.** Exercise two goroutines using previously obtained references and run with `-race`; verify all events and final state/timestamp, not just absence of stale errors.
6. **Key isolation and lifecycle.** Same session ID under different app/user keys gets different canonical objects; clone gets a new-key object; delete/recreate cannot resurrect the deleted object.
7. Run the existing session and agent suites to catch assumptions that `Get` returns a private copy.

## Keep the fix narrow

This is not a request to redesign ADK sessions. It is a service-boundary ownership correction:

```text
before: key -> Get -> new mutable localSession (every time)
after:  key -> service registry -> one canonical localSession
                                  -> filtered read views as needed
```

Until that invariant is enforced and identity-tested, the branch only moves the stale timestamp between duplicate objects; it does not remove the duplication.
