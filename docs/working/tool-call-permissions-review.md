# Tool-call permissions: code review

## Verdict

Request changes. The core architecture and tested strict/filter mechanics are sound, but one configured exec control is bypassed and selector evaluation is nondeterministic. Filtered exec also drops established timeout behavior.

## Findings

### P1 — Features-only exec policies never reach shell authorization

**Locations**

- `pkg/agent/tools/permissions/permissions.go:296-299`
- `pkg/agent/tools/permissions/permissions.go:49-60`
- `pkg/agent/tools/permissions/shell.go`

**Problem**

`GuardToolCall` returns before calling `Authorize` whenever no selector with patterns governs the tool:

```go
if p == nil || (!p.governed(toolName)) {
    return nil
}
```

`governed` deliberately ignores `features`. That is correct for deciding whether unmatched patterns should deny, but incorrect for deciding whether exec authorization must run at all. `Authorize` contains the feature-only path and its tests call it directly; the actual ADK callback never reaches it when exec has no patterns.

A configuration such as:

```cue
exec: {
    features: {
        allowDefault: false
    }
}
```

therefore permits real callback-driven calls using pipelines, redirections, substitutions, background jobs, and other constructs the configuration disables.

**Reproduction**

A direct callback invocation with a features-only policy and `echo x | cat` returned `nil`, meaning continue execution. This contradicts both the documentation and `TestExecFeaturesOnlyStillChecksShellFeatures`, which tests the lower-level method rather than the callback.

**Required change**

For `exec`, invoke feature/syntax authorization whenever exec features or patterns are configured, while preserving unrestricted exec for a completely empty policy. Avoid using `governed` as the sole early-return condition. Add a regression test at the `GuardToolCall` or ADK callback boundary, not only `Authorize`.

### P1 — Matching across selectors is map-order dependent

**Locations**

- `pkg/agent/tools/permissions/permissions.go:205-240`
- `pkg/agent/tools/permissions/permissions.go:251-279`

**Problem**

Both filesystem and exec authorization iterate:

```go
for _, sel := range p.selectors {
    for i := range sel.rules {
        // matchedRule = rule
    }
}
```

`p.selectors` is a Go map. When matching rules have equal precedence, "last match" depends on randomized map iteration rather than configuration order.

Filesystem: equal-specificity allow and filter rules can yield either result, unless a strict deny supplies a deterministic winner.

Exec: matching allow and filter rules across `exec` and `*` can yield either result. Strict deny remains deterministic because it returns immediately.

**Reproduction**

Ten thousand decisions with matching `exec: allow` and `*: deny-filter` produced both outcomes:

```text
exec decisions: map[false/true:1220 true/false:8780]
filesystem decisions: map[false/true:8809 true/false:1191]
```

Counts vary by process; the defect is outcome variability, not the particular distribution.

**Required change**

Define total ordering across selectors. Options include:

- Compile selectors into a deterministic ordered slice and preserve that order everywhere.
- Define explicit selector precedence (`*`, then `fs_*`, then exact tool; `exec` as appropriate) and apply it before within-selector order.

Keep the existing path-specificity tier as the primary filesystem criterion. Document cross-selector tie-breaking and add repeated mixed-selector tests that require one outcome.

### P1 — Filtered exec drops `timeoutSeconds` and cancellation results

**Locations**

- `pkg/agent/tools/exec/exec.go:113-115`
- `pkg/agent/tools/exec/filtered.go:24-27`

**Problem**

The normal path wraps execution in `batchTimeout(input.TimeoutSeconds)` and translates deadline/cancellation into `interruptedResults`. The filtered path receives neither timeout nor derived context and invokes:

```go
resp, err := run(ctx, current, []string{script}, nil)
```

Consequences:

- Any filter rule anywhere in the policy selects this path for every exec batch, even when exec itself has no filter rule.
- `timeoutSeconds` is ignored.
- The default five-minute bound is absent.
- Parent cancellation can return an infrastructure error instead of the standard structured interrupted results.
- The longest-running/unbounded behavior depends on an unrelated filesystem permission rule.

`TestFilteredExecStopsAndPublishesOnlyAllowed` does not cover deadlines, cancellation, or caller timeout propagation.

**Required change**

Apply one derived timeout context around the filtered batch and pass it to every single-item runner. Preserve the existing interrupted-result translation and original request indices. Add filtered tests for explicit timeout, default timeout, and cancellation, including no publication of an interrupted candidate.

### P2 — Denied exec results return stderr but discard stdout

**Location**

- `pkg/agent/tools/exec/exec.go:87-94`

**Problem**

`execResultsFromResponse` handles output-limit errors by clearing only `Stdout`:

```go
results.Results[i].Stdout = ""
results.Results[i].Status = environ.StatusError
results.Results[i].Error = err.Error()
```

`Stderr` remains. A post-exec permission denial uses this same conversion, so an oversized denied command can return all stderr while clearing stdout for an output limit, replacing/overwriting the item-level error semantics unevenly.

This is not a reliable data boundary: stderr may contain the same denied/sensitive information and can itself exceed the configured item limit.

**Required change**

Define one consistent policy for combined stdout/stderr overflow. If the combined result exceeds the limit, withhold both fields (or withhold only the measured fields under an explicit, documented contract). Preserve the permission error separately from output-limit details and test both streams.

### P2 — Empty filtered exec results can panic

**Locations**

- `pkg/agent/tools/exec/filtered.go:27`
- `pkg/agent/services/environ/dagger_exec.go:59-61`

**Problem**

`execFiltered` assumes every successful runner response contains at least one result:

```go
item := execResultsFromResponse(name, resp).Results[0]
```

The environment contract already treats zero-script batches as valid and returns zero results. The current caller supplies one script, so real `ExecBatch` should normally satisfy the assumption; the injected runner boundary does not enforce it. A malformed or failed adapter response with `err == nil` causes a panic rather than a controlled error.

**Required change**

Validate the single-item response before indexing and return an environment/protocol error without changing `currEnv`. Add a fake-runner test for an empty successful response.

### P2 — Filtered exec can leave activity stuck at `running`

**Locations**

- `pkg/agent/tools/exec/filtered.go:20-26`
- `pkg/agent/tools/exec/filtered.go:29-36`

**Problem**

The filtered path emits `running` before execution, but emits no terminal permission status when a change is denied and no `interrupted` status on cancellation/error. The strict path uses environment callbacks and translates interruption in returned results.

For a denied filtered request, the TUI last receives `running` even though the returned item has `status: "error"` and later requests remain `not_run`.

**Required change**

Emit the denied request's terminal error state and appropriate state for unexecuted/interrupted items. Centralize status mapping if possible so strict and filtered execution cannot drift. Cover progress events in filtered_runner tests.

### P2 — Documentation understates post-exec security limitations

**Location**

- `docs/agent/tool_permissions.md:186-196`

**Problem**

The user guide says offending changes are not published, but does not explain that execution has already occurred or enumerate the side effects and writability boundaries. `pkg/agent/tools/AGENTS.md` does state that this is not a sandbox or rollback; the main user-facing guide should not rely on readers finding that separate file.

Without this qualification, "permissions" can be read as prevention of denied command side effects.

**Required change**

Document explicitly:

- Denied changes have already happened inside a candidate Dagger environment.
- Non-publication is not rollback.
- Network, process, secret, mount, and external side effects are not undone.
- Only changes under the compared `working.Directory(".")` are observed.
- Internal candidate tags may exist even when session `currEnv` does not advance.

Also update the first permission paragraph in `pkg/agent/tools/AGENTS.md`, which still describes flat `{tool, pattern, effect}` rules instead of selector maps containing pattern pairs.

## Test-quality notes

### What is covered well

- Empty policy and per-agent replacement.
- Selector independence at the lower authorization boundary.
- Filesystem specificity, normalization, and unmatched denial.
- Shell AST decomposition and individual feature flags.
- Strict batch rejection without request mutation.
- Filtered result merging and original-index restoration.
- Strict exec non-publication and allowed publication with fake responses.
- Filtered exec stopping before later scripts build on denied state.
- Independent compiled policies and ordered-pair JSON decoding.

### Missing regression coverage tied to findings

| Gap | Needed assertion |
| --- | --- |
| Features-only callback | Disabled construct is denied before the handler. |
| Cross-selector ties | Identical configuration always produces the documented outcome. |
| Filtered timeout/cancellation | Caller timeout honored; interrupted results and no denied publication. |
| Output overflow | stdout and stderr obey one consistent limit. |
| Empty runner response | Controlled error, no panic, no publication. |
| Filtered progress | Terminal status for denied/interrupted items. |

### Integration gaps

- No `dagger_exec_test.go` for changed-path enumeration and redirect exclusions.
- No direct tests for list/glob/grep discovered-result handlers.
- No real CUE loading tests through both configuration paths.
- No real ADK callback test executing a short-circuited tool.
- No real Dagger exec test proving session non-publication.
- No recorded `veg agent chat` manual verification.

## Maintainability notes

- `AuthorizeExecPaths` returns a `strict` flag, but both exec callers discard it because any denial already prevents/stops publication. Either use the distinction in result semantics or simplify the API.
- `HasFilterRules` changes global exec batching based on a filter rule for any tool, even one irrelevant to exec. A scoped post-exec filtering decision would avoid unrelated policy changes affecting timeout and execution strategy.
- `deniedCount`/`allowedCount` merging appends denied results rather than restoring complete original order. Indices preserve correlation, but consumers must not assume result order equals request order; document or normalize this.
- `filtered.go` import grouping does not follow the surrounding standard-library/project/external layout; run `gofmt` after subsequent edits.

## Validation performed

```sh
veg env sync veg-cli-local
```

Passed.

```sh
go test ./pkg/agent/tools/permissions ./pkg/agent/tools/exec ./pkg/agent/agents ./pkg/agent/config
```

All four packages passed. Passing tests do not cover the three P1 paths above.

Two small probes directly instantiated compiled policies and repeated authorization/callback calls; these reproduced the features-only bypass and nondeterministic selector decisions. No source implementation was modified during review.
