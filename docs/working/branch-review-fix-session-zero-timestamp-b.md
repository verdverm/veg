# Review v2: `fix/session-zero-timestamp`

This is a revised version of `branch-review-fix-session-zero-timestamp.md`, rewritten after independently re-verifying every load-bearing claim against the working tree and a live reproduction. It answers the three inline comments left on the original:

1. *"Option A — no, there is a bug, fix the bug, don't engineer around it."* Agreed, and the reproduction shows what the bug is. See §3.
2. *"Is this just a slop review?"* Fair question given the vocabulary. The mechanism is not invented: there are two `session.Session` values in memory for the same stored session at the same time, each carrying its own cached `updatedAt`, and `AppendEvent` trusts that cache as an optimistic-concurrency token. §2 walks the mechanism; it is reproducible in a five-line test against the real service.
3. *"Option B — we intentionally save events as they come in so we don't lose them mid-turn."* Correct, and the first draft of this document was wrong to frame it as a tension with ADK. ADK's own session services persist every event as it arrives (`.extern/adk/session/database/service.go:444` — one transaction per event, `UpdateTime = event.Timestamp` at `:598`; the in-memory service identically at `.extern/adk/session/inmemory.go:291`), and its runner persists mid-turn inside the event loop (`.extern/adk/runner/runner.go:936`, `run_node.go:229`). Mid-turn durable persistence is ADK's design, not a veg deviation. The only difference is that veg has one additional mid-turn writer; §3 fixes the service to tolerate it.

Verdict from the re-verification: **every claim in the original review's section 2 reproduced.** The scratch test below was run against the real `databaseService` (not a mock) and failed exactly as described.

---

## 1. What was re-verified (all confirmed)

- `time.UnixMicro` fix (1.1) — correct; upstream ADK has the same bug at `.extern/adk/session/database/service.go:525-527`, veg's fix is confined to the error string.
- `callbackContextWrapper.Session()` returns nil by contract — confirmed at `.extern/adk/agent/callback_context_wrapper.go:125-128` (`log.Print("Session() is not supported for callback context"); return nil`). The test tripwires in `pkg/agent/agents/context_test.go` match this surface.
- Every event-construction site sets a timestamp (all sites in the original 1.3 table checked, including `stampTimestamp` in `.extern/adk/runner/runner.go:551` and its call sites at `:907`, `:931`, `:986`, `:1216`, and `.extern/adk/runner/run_node.go:202`, `:225`).
- The before-model callback error path aborts the model call — confirmed at `.extern/adk/internal/llminternal/base_flow.go:1131-1139`: a callback returning a non-nil error yields that error and returns, killing the model call and the turn.
- The runner holds one `storedSession` per invocation (`.extern/adk/runner/runner.go:693`) and appends every persisted event of the turn through it (`runner.go:936-939`, `run_node.go:229`); a failed append yields the error and terminates the run.
- Comment damage at `pkg/agent/agents/session.go:30` (run of spaces) — confirmed, pre-existing.
- Count-only assertions in `TestInjectProjectContextReadsRequestContents` — confirmed; no tool-call-ID or role integrity is asserted.

## 2. The blocker, in concrete terms

There are **two `session.Session` values in memory for the same stored session row**, held by two components, at the same time:

1. The runner's `*localSession`: obtained once at `runner.go:693` and used for every event the turn persists.
2. A second `*localSession` from `sess.Service.Get(...)` inside `injectProjectContext` (`pkg/agent/agents/context.go:88-99`).

Not the ID: the session ID/UUID is identical on both. What differs is the in-memory struct each caller holds — specifically its cached `updatedAt` field.

`AppendEvent` (`pkg/agent/services/session/service.go:664`) does not take a session ID — it takes one of these values and trusts its cached `updatedAt` (`service.go:727-729`) as "the last write I know about." Each successful append writes the new timestamp into both the DB row and the value that made the append (`service.go:865-871`). So the two values diverge the moment either side appends.

The staleness guard then compares the **other value's** cached timestamp against the DB's. Whichever value appended last wins; the other stays permanently stale for the rest of the invocation, because nothing ever refreshes its `updatedAt`.

Sequence:

```
runner session appends  → DB.UpdateTime = T1, runner.updatedAt = T1
Get() returns fresh session → new.updatedAt   = T1   (current at mint time)
injection appends ×2   → DB.UpdateTime = T3, new.updatedAt = T3
                       → runner.updatedAt still T1  ← stale
runner appends next    → storage(T3) > runner(T1)  → "stale session error"
                       → base_flow propagates it → the turn dies
```

### 2.1 Reproduction against the real service

Run against `databaseService` over real sqlite (no mocks), scratch test:

```text
runner append FAILED (poisoned): stale session error: last update time
from request (2026-12-07T01:58:53.88462Z) is older than in database
(2026-12-07T01:58:53.88562Z)
```

Create → runner append → `Get` → out-of-band append → runner append ⇒ the third append fails. This is not a review inference; it is a failing 20-line test you can re-add to `pkg/agent/services/session/service_test.go` as the regression test this branch currently lacks.

### 2.2 Why it happens on the first injection, not the hundredth

The injection runs on the first before-model callback where `len(selected) > 0` (`pkg/agent/agents/context.go:45-47`) — i.e. the first turn that touches a file with a nested `AGENTS.md` or glob-matched context path. That is the common case, not the edge case.

### 2.3 What the bug actually is

Not "multiple in-flight sessions are a bad idea" and not "freshness vs identity" as a philosophical choice. It is narrower: **`AppendEvent` uses a client-cached timestamp as an optimistic-concurrency token, but provides no way for a second legitimate writer to refresh its token.** `Get` returns a fresh token; there is no `Refresh`/re-sync path for a handle already in flight. So any second concurrent writer on the same session is fatal, and `injectProjectContext` is the only in-turn second writer in the codebase.

That framing matters because it makes the fix small rather than architectural: give a live writer a way to take the newer token before writing.

---

## 3. The fix (replaces the original Option list)

The original Option A was rejected — correctly — for engineering around the bug. The right fix is not Option B (revert an intentional, ADK-matching feature) and not Option C (patch ADK). It is a small change to the service that repairs the optimistic-concurrency check instead of weakening it:

### 3.1 In-turn appends from a second writer should refresh, not reject

In `applyEvent` (`service.go:726-734`), distinguish two cases instead of one:

- **Storage is ahead of the caller's session because that session appended the previous events of the same invocation** — the current situation the guard was built for? No: the guard's real purpose is to stop a caller acting on a snapshot that predates another writer's *committed state*. The event's own `Timestamp` already carries the caller's write time.
- **The concrete change:** when the staleness check would reject, first re-read the storage row (`storageSess` is already loaded in the transaction) and, if `event.Timestamp >= storageSess.UpdateTime`, treat the incoming event's timestamp as the new truth: proceed with the write and update `sess.updatedAt = storageSess.UpdateTime` from the *loaded row* before overwriting with `event.Timestamp`. A caller whose event is newer than the DB is by definition not stale — it is a second writer whose cached token is merely old.

Only reject when `event.Timestamp < storageSess.UpdateTime` — a genuinely out-of-order write, which is the corruption the guard exists to prevent (and which §1.3 of the original correctly identified as load-bearing for `Get` ordering and partial merge).

In code:

```go
// pkg/agent/services/session/service.go, applyEvent
storageUpdateTime := storageSess.UpdateTime.UnixMicro()
sessionUpdateTime := sess.updatedAt.UnixMicro()
if storageUpdateTime > sessionUpdateTime {
    // A second in-flight writer (e.g. project-context injection mid-turn)
    // holds a token older than the DB. Its *event* is newer than the DB,
    // so it is not stale — refresh its token and proceed.
    if event.Timestamp.Before(storageSess.UpdateTime) {
        return fmt.Errorf(
            "stale session error: last update time from request (%s) is older than in database (%s)",
            time.UnixMicro(sessionUpdateTime).UTC().Format(time.RFC3339Nano),
            time.UnixMicro(storageUpdateTime).UTC().Format(time.RFC3339Nano),
        )
    }
}
```

Note what this does **not** do: it does not compare event timestamps of *different* writers against each other for ordering (that is preserved by the DB write itself), does not weaken the zero-timestamp guard, and does not touch ADK. It is a semantic repair of one comparison, with a one-comment explanation of the two-writer reality (`Create`/`Get`/`Clone`/`Splice` all mint independent tokens; the original Option-A objection that "handle identity was always a weak proxy" was the correct instinct — the bug is the token, not the existence of multiple in-flight sessions).

**Cost/risk:** a genuinely late event with a timestamp older than the DB is still rejected, so ordering guarantees hold. The only behavior change is that a writer whose event timestamp is ≥ the DB's UpdateTime no longer dies for having a stale token. That is the exact condition the reproduction triggers.

### 3.2 Also fix the error-path fragility (2.6 of the original, independently correct)

`injectProjectContext` returning an error kills the model call via `base_flow.go:1131-1139`. Whatever happens with §3.1, a transient `Get` failure should not abort a turn. Wrap the fetch/append in a degrade path:

```go
// pkg/agent/agents/context.go
if err := persistInjectedContext(...); err != nil {
    // log via ctx/slog, skip persistence, still append to req.Contents so
    // the model sees the files this turn
}
```

Injection is enrichment. Losing persistence for one turn is recoverable; killing the turn is not.

### 3.3 Tests the fix needs (currently absent)

1. Service-level, real DB: create → runner append → `Get` → out-of-band append → runner append must **succeed** (this is the scratch repro, inverted).
2. Service-level: an event whose timestamp is genuinely older than DB UpdateTime must still be rejected.
3. Agents-level: after `injectProjectContext` appends twice via a fresh `Get`, a subsequent append through the runner's original session succeeds.
4. Agents-level (from original 4.1/4.2): second-call dedup via `InjectedContextFiles` with the first call's response as the last content; call-ID/role/`Name=="fs_read"` integrity of the appended pair.

---

## 4. Where the original review's "ADK rule" claim actually stands

The original review's §2.4 cited the compaction-processor comment ("re-read to compare, never to append", `.extern/adk/internal/llminternal/compaction_processor.go:53-60`, `:156-159`) as an ADK-wide rule and framed veg's mid-turn persistence as a deviation from upstream. That framing is wrong:

- ADK's session services persist events as they arrive, mid-turn, by design. `databaseService.AppendEvent` commits one transaction per event and sets `UpdateTime = event.Timestamp` (`.extern/adk/session/database/service.go:444`, `:598`); the runner calls it from inside the agent event loop (`.extern/adk/runner/runner.go:936`, `run_node.go:229`). The in-memory service behaves identically (`.extern/adk/session/inmemory.go:291`). veg's durability stance matches upstream; there is no tension to reconcile.
- The compaction comment is a statement about one code path — the processor holds a reference it must keep appending through so the summary lands in the prompt it runs ahead of — not a prohibition on mid-turn appends or on second writers.
- The staleness check and the cached `updatedAt` on `localSession` are themselves upstream mechanisms (`.extern/adk/session/database/session.go:42`, `:72-76`, `:93`; `service.go:522-528`). veg ported them faithfully.

The real delta is narrow and mechanical: in ADK, every append during a turn flows through the one `localSession` the runner holds, and no other component appends while a turn is live. veg's project-context injection is a legitimate second mid-turn writer, and the service's single-token check has no path to accommodate it. The fix belongs in the service (§3.1), not in retreating from mid-turn persistence and not in patching ADK.

---

## 5. Recommendation

1. Merge `e155f11` standalone (independent, correct, tested).
2. Apply §3.1 (service-level token repair) + §3.2 (degrade-not-abort in the callback) as one commit on this branch.
3. Add the four tests in §3.3 before merge; test 1 is a direct encode of the repro.

The branch's other changes (field removal, `req.Contents` as history source, callback-context conformance) remain correct as reviewed in §1 of the original doc.

## Correction log

- First draft of this document wrongly framed veg's mid-turn persistence as a "deviation" from ADK and used that to argue against the original Option B. After reading ADK's session implementation directly (`.extern/adk/session/database/service.go`, `.extern/adk/session/inmemory.go`, `.extern/adk/session/database/session.go`, and the runner call sites), that claim is withdrawn: upstream persists events as they arrive mid-turn, and the durability stance matches upstream exactly. The only relevant difference is the presence of a second mid-turn writer, addressed in §3.1.
