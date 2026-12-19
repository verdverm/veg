# Local Extensions to This Checkout

Source: `session/inmemory.go`, `session/service.go`, `session/database/`,
`session/vertexai/`, `server/adkrest/internal/fakes/`. Paths are relative to the
ADK repo root.

This checkout is upstream `google.adk/v2` (2.x, after v2.8.0) plus a small set of
local API additions. They are **not** upstream; code written against them will
not compile against a stock upstream checkout. Everything else in these docs is
upstream unless noted here.

## session.Service gains Clone and Splice

Two methods were added to the `session.Service` interface:

```go
type Service interface {
    // ... upstream methods ...

    // Clone returns a copy of the stored session with a new generated session
    // ID and a copy of its events and state. It reports an error if the session
    // does not exist.
    Clone(context.Context, Session) (Session, error)

    // Splice modifies the stored session's event list in place: it removes
    // [start, start+count) and inserts the fill events there. It reports an
    // error if the session does not exist.
    Splice(ctx context.Context, sess Session, start, count int, fill Events) (Session, error)
}
```

Motivation: rewriting a session's history — cloning a session as a branch point,
and cutting/replacing a range of events (e.g. to trim or substitute a
compaction window) — without going through the generic Create/AppendEvent API.

### Backend status

| Backend | Clone | Splice |
|---|---|---|
| `session.InMemoryService()` (`session/inmemory.go`) | implemented | implemented |
| `session/database` (`session/database/service.go`) | returns error "not implemented" | returns error |
| `session/vertexai` (`session/vertexai/vertexai.go`) | returns error "not implemented" | returns error |
| `server/adkrest` test fake (`server/adkrest/internal/fakes/testsessionservice.go`, `FakeSessionService`) | returns error "not implemented" | returns error |

### In-memory semantics

- **Clone**: locks the service, looks up the stored session by
  `(appName, userID, sessionID)` (returns `ErrNotFound`-wrapped error if
  missing), makes a new `session` with a fresh `platform.NewUUID(ctx)` ID, deep
  copies the events slice (`slices.Clone`) and state map (`maps.Clone`), keeps
  the source's `updatedAt`, stores the clone, and returns a copy with merged
  state and a cloned event slice. The new session does not share mutable state
  with the original.
- **Splice**: locks the service, looks up the stored session, clamps
  `start`/`count` into `[0, len(events)]` (`start = min(max(start,0),n)`,
  `count = min(max(count,0), n-start)`), materializes the `fill` events via
  `fill.All()` (nil fill = pure delete), builds the new slice as
  `events[:start] + fill + events[start+count:]`, updates `updatedAt`, and
  returns a copy with merged state and cloned events.

Both mutate the stored session in place (the returned `Session` is a copy for
the caller). Note that the clamps mean an out-of-range `start`/`count` is not an
error; it silently becomes a boundary operation.

### What you must do if you add a backend

Any new `session.Service` implementation must implement both methods (the
interface requires them). The shared conformance suite in
`session/sessiontestsuite` does **not** currently exercise `Clone`/`Splice` —
the existing fakes and backends satisfy the compile-time requirement by
returning "not implemented" — so backend coverage for these is up to you.
