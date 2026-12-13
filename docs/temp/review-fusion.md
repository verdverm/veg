# Fused review: chat TUI merge readiness and Charm architecture

## Perspective

This synthesis evaluates the branch as a **merge candidate**. The decomposition is directionally sound and the moved TUI tests provide useful coverage, but a handful of small correctness fixes should land before merge. Larger shell and component-architecture changes can follow if they are tracked explicitly rather than blocking every improvement.

The original branch review remains the snapshot-specific checklist. This document incorporates complementary findings from other refactor generations where they describe durable risks; it does not assume their older component implementations are identical to this branch.

## Merge posture

Preserve the current package structure and batched request/result pairing work. The new tool registry, dialog registry, semantic layer IDs, revision-tagged async results, and component-level tests are all improvements over the monolithic renderer.

Before merge, prioritize:

1. Complete cache invalidation inputs.
2. Correct tool verbosity and persisted-state decoding.
3. Fix unknown-route behavior.
4. Remove inert keybindings and visibly unfinished features.
5. Stop per-frame renderer construction and tick-driven stable-content rendering.
6. Move blocking service calls out of `Init`, `Update`, `View`, and constructors.
7. Reconcile help with actual keymaps.

The remaining god-root and child-protocol issues are architectural debt worth addressing immediately after correctness, but they need not all be solved in the same patch.

## Required correctness fixes

### Render cache completeness

The message signature must include `Deps.CurrEnv`, because environment fallback text can change without a new session event. More generally, every value consulted during rendering must either participate in the signature or explicitly invalidate the cache through a setter.

Add table-driven invalidation tests that toggle each dependency, style, verbosity, width, processing, and partial-state input. A single missing field otherwise freezes valid old output indefinitely.

Other generations also show unconditional setter-based cache clearing. Guard against both failure modes: incomplete signatures that retain stale lines and unconditional restamping that throws away valid lines.

### Tool output policy

`fs_write` content visibility is gated by thought verbosity while other tool bodies use tool verbosity. Route call arguments and responses through one consistent policy. If file content intentionally belongs to thought verbosity, expose that clearly in help and tests; otherwise use tool verbosity.

Add a test matrix across compact, preview, and full modes for read, write, edit, exec, and fallback tools. Include both batched and single calls.

### Defensive state restoration

Persisted session state is arbitrary `any`. Replace bare `.(string)` assertions for title, agent, model, environment name, and current URI with comma-ok decoding. Bad persisted data should produce a recoverable default or UI error, never panic the update goroutine.

### Routing

`updateCurrName` must return early when a name is not found. Passing `-1` through modulo arithmetic silently navigates to a valid but unrelated page. Keep the error message and current route unchanged.

### Honest interactive surface

- Delete the obsolete dashboard keymap.
- Wire or remove inactive `a/m/e/o` chat bindings.
- Mark Settings and History as unimplemented or remove them from selectable dialog specs until ready.
- Clean up placeholder comments and commit-message debris.
- Ensure `StandaloneToolResponse` and retained transcript rendering use the same verbosity and styling behavior where both entry points exist.

## Performance requirements

### Cache glamour construction

Do not call `glamour.NewTermRenderer` for every text part on every frame. Cache by style and width and invalidate on theme or width changes. Markdown rendering should be tied to content identity, not spinner activity.

### Isolate volatile state

Spinner ticks, elapsed time, and progress markers should not rebuild settled history. Render volatile markers separately from stable message content. During streaming, reuse unaffected messages and parts rather than reconstructing the full tree.

Measure this with a long transcript: a processing tick should not invoke markdown rendering for settled messages. A correctness cache that is cleared each tick is not an effective cache.

### Avoid repeated event scans

Compute completed-turn ranges once per stats refresh and share them across work and cost calculations. This avoids repeated full-event scans on every stream batch.

## Bubble Tea and Charm compliance

### Asynchronous commands

Move session creation, deletion, state persistence, and list refresh behind `tea.Cmd`s. Return typed completion messages carrying the operation ID or revision. Disable or reconcile conflicting actions while operations are pending.

Constructors should not perform session-list I/O. Inject service interfaces or function values so tests can create empty, populated, slow, and failing models deterministically.

### Message-based shell ownership

Pages should emit navigation and lifecycle messages instead of calling `m.root.updateCurrName`, clearing sessions, or writing root error fields. Root remains the owner of shell state. Use one current-route representation and, if useful, a small `Page` interface.

This can be incremental: start with navigation and session creation, then move state selection and error reporting. Avoid a simultaneous rewrite of every page.

### Child update contract

If message components expose `Update(msg) (child, tea.Cmd)`, parents must forward relevant messages and batch returned commands. If children are only synchronous renderers, simplify their API and remove unused model-shaped methods. Other review snapshots show both retained and construct-and-render implementations; either is valid when honestly expressed, but fake lifecycle plumbing is not.

### Dialogs

The dialog `Spec` registry and manager are worth preserving. Ensure child table commands are returned, all pointer input is captured while modal, and focus is restored on close. Consolidate model/agent/environment table setup to prevent behavioral drift.

### Styling and help

Move mutable package theme variables into model-owned styles built from `DefaultStyles(isDark)`. Feed existing `ShortHelp`/`FullHelp` groups into a help component rather than maintaining separate prose. This directly prevents inert or mismatched bindings from being advertised.

### Mouse and geometry

Keep semantic layer IDs and compositor hit testing. Gate background pointer routing while dialogs are active. Avoid hand-derived cursor border offsets, and verify drag selection against the terminal mouse mode actually requested.

## Additional regression coverage

- Cache changes for every render dependency, especially current environment.
- Verbosity behavior for all tool entry points and batch shapes.
- Corrupt persisted-state values.
- Unknown navigation names.
- Batched exec request bodies and settled-versus-interrupted per-entry markers, using complementary older-generation bugs as regression cases even if this implementation already handles them.
- Final streamed event versus persisted reload ordering.
- Dialog open/close, focus restore, and background mouse capture.
- Double-click user-text mapping with viewport offset and trailing user messages.
- Headless empty/populated/error session-list fixtures through injected services.

Run the focused TUI suites and repository validation after the fixes:

```sh
go test ./pkg/agent/cmd/tui/...
veg env sync veg-cli-local
```

## Suggested landing plan

### Merge-blocking patch

Small, isolated fixes for cache inputs, verbosity, state assertions, routing, dead bindings, and placeholders. Add focused tests for each.

### Responsiveness and rendering patch

Cache glamour renderers, isolate spinner/progress updates, and move service calls into commands. Preserve the public behavior tested by the moved suite.

### Follow-up architecture patch

Introduce navigation messages, collapse route state, clarify child component APIs, consolidate dialogs, and make theme/help model-driven. Add headless integration coverage as these seams appear.

This ordering keeps the valuable refactor intact while preventing architectural cleanup from hiding small user-visible regressions.
