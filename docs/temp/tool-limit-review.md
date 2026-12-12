# Review of tool limits changes (`pkg/agent/tools/limits/`)

## Human Commentary

Covers `[dbb79eb..HEAD]`

The primary goal here is to have more structured types and errors - while reducing uneeded complexity from over defensive programming from not understanding higher level flow

flow:
  - `veg` binary starts
  - `veg` loads all config one time, it is read-only from now on
  - `veg` delegates the user command to the proper subsystem

we should not redo expensive decoding, parsing, and the like - nor should we need locks on read-only config data

There are further inline comments in this document, they are all mine.

## Clanker Review


### F1 (blocker) — `MaxTurnOutputBytes` semantics inverted, enforcement gutted

<!--
I do not understand this "per-invocation turn counter" - not sure if it is slop prose or a real issue

The goal here is to limit agents wasting time and tokens when unattended.
The user sends a message for some work and the agents often go on side quests, blowing up context and billing.
Thus, we want to limit how long they can go on like this by:
1. Max *tokens* per turn
2. Max *toolcalls* per turn

This should be user configurable, -1 means no limit

The check should receive the full message data, in fact ever check should receive the proper data,
rather than leaking implementation and details into caller sites.
-->

Before the branch, `RecordOutput(invocationID, size)` accumulated bytes into a per-invocation turn counter (`turnState.outputBytes`) and withheld once the *cumulative* turn budget was spent. `363a1e5` replaced this with:

```go
// RecordOutput checks output against the configured output budget without
// retaining per-invocation state.
func RecordOutput(_ string, size int) error {
    max := Get().MaxTurnOutputBytes
    if allowed(size, max) { return nil }
    return &LimitError{Kind: "maxTurnOutputBytes", Value: size, Limit: max}
}
```

This checks each result *individually*. A thousand 9KB results against a 100KB turn budget now pass untouched; only a single result over the whole budget trips. The context-blowout protection the guard existed to provide is gone, while `config.ToolLimits.MaxTurnOutputBytes` (default set in `pkg/agent/config/types.go:82`) still reads as a per-turn budget. `GuardToolResult` in `pkg/agent/agents/cue.go:373` and `RecordOutput` in `pkg/agent/agents/context.go:80` are the live call sites and inherit the weakened behavior.

Either restore accumulation (the old code was ~40 lines and worked), or rename/redefine the config field to `maxResultBytes` and delete the turn-budget docs. Status quo is the worst option.

### F2 (blocker) — `NoteFullRead` is a no-op, callers and config still act like it isn't

<!-- this was supposed to be fully deleted -->

`363a1e5` replaced the whole-file-read counter with:

```go
// NoteFullRead is retained for compatibility; whole-file reads have no separate limit.
func NoteFullRead(string, string) error { return nil }
```

But:
- `pkg/agent/tools/filesys/filesys.go:221` still gates whole-file reads on it (`countFullReads && StartLine == 0 && EndLine == 0`). The surrounding comment even explains why the limit exists ("the pattern that turns a glob into a context blowout") — the rationale stands, the enforcement doesn't.
- `config.ToolLimits.MaxReadsPerTurn` (default 10, `types.go:84,97`) is still merged by `MergeToolLimits` and still documented as "bounds full-file reads per invocation." Users configuring it get silent non-compliance.

Delete the stub + call site + config field together, or restore the counter. There is no middle ground where a no-op is "retained for compatibility."

### F3 (blocker) — two failing tests at HEAD

<!-- these are the tests for the incomplete removal of NoteFullRead - they should be deleted as well -->

```
$ go test ./pkg/agent/tools/limits/
--- FAIL: TestConfigureOverride
      error missing configured guidance: limit exceeded (maxOutputBytes): ...
--- FAIL: TestPerInvocationCounters
      second read past maxReadsPerTurn: want error
```

These are direct evidence for F1/F2: the tests encode the removed semantics and were left red. Whatever direction F1/F2 resolve, the tests must be reconciled in the same change — they are currently the only executable spec of the intended behavior.

### F4 (high) — configured `Guidance` silently dropped

<!-- another thing that was supposed to be removed... -->
<!-- there is NO common or default guidance - each needs a unique message - we are putting them directly in source for now, config can come later -->

`fead046` routed messages through `notice()`, which honored `Get().Guidance` with a `defaultGuidance` fallback. `d1b256d` deleted `defaultGuidance` entirely (leaving it commented out with a `TODO, we really want more specific feedback per tool call type`) and stopped appending any guidance, so:

- `config.ToolLimits.Guidance` is dead config — merged, documented, read by nothing.
- All five limit messages lost their actionable closing advice ("read line ranges instead of whole files", etc.) in favor of ad-hoc inline suffixes on two of the kinds only. `maxBatchRequests`, `maxToolCalls`, and the default branch carry no advice at all.
- The TODO is a reasonable goal (per-tool-type feedback), but it should land as structured `LimitError` data the tools can format against — not as deletion plus a comment.

### F5 (medium) — data race on package-global `limits`

<!-- limits are loaded the same as config, thus they are read-only and should not require a lock -->

`363a1e5` deleted the `sync.Mutex` guarding `limits`; `ecd2bf8` restored retention but not the mutex:

```go
var limits = config.DefaultToolLimits()

func Configure(l config.ToolLimits) { limits = config.MergeToolLimits(...) }
func Get() config.ToolLimits        { return limits }
```

`pkg/agent/agents/cue.go:172` calls `limits.Configure(...)` on every agent build. Any concurrent agent build (or a `Configure` racing in-flight `Check*`/`Get()` calls from running sessions) is an unsynchronized read/write on the same variable. Beyond the race, one global means agent A's limits apply to agent B's session. If the goal was less state, resolve limits per-agent and thread them through the guards; at minimum restore the mutex.

### F6 (medium) — `GuardToolResult` now withholds on measurement failure

<!-- this review of this work was done from another branch that is also refactoring the tui rendering into components - ignore the opaqueness and do not worry about figuring it out - understand my intent throughout my commentary and do the right thing -->

Pre-refactor, an error marshaling the result for size-measurement let the result pass through. The refactor flipped this:

```go
size, err := resultSize(result)
if err != nil {
    return withheld(fmt.Errorf("measure tool result: %w", err))
}
```

Withholding real tool output because a size probe failed is a new failure mode — a tool's output disappearing for an encoding reason nobody can act on. Marshal of `map[string]any` rarely fails, but the safe default here is pass-through with a log, not silent replacement.

### F7 (low) — commit churn inside the stream

<!-- yup... you clankers are bad at following instructions and doing what is asked - ignore this, stop guessing or deciding what my intent is, ask instead -->

`fead046` centralized messages keeping the mutex → `363a1e5` deleted the counters and the mutex and deprecated `Configure` into a no-op (a functional regression introduced deliberately?) → `ecd2bf8` reverted the deprecation 12 minutes later. Three commits describing an arc where the package briefly stopped honoring configuration at all. Squash this stream before merge so the history doesn't contain a window where `Configure` was a no-op.

### What's genuinely better here

- `LimitError` with structured `Kind/ToolName/Value/Limit/Dropped` is a real improvement over `fmt.Errorf("%s", notice(...))` stringly-typed plumbing, and it's the right substrate for the per-tool feedback TODO.
- `LimitToolCalls` building a copied response (`limited := *resp; content := *resp.Content`) without mutating the input is cleaner than before and covered by a non-mutation test.
- Dropping the turn-state map + LRU-style pruning heuristic removes a chunk of subtle code — provided F1 is resolved honestly (restore accumulation or kill the knob).
