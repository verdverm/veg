# Review: chat TUI component refactor (`1f908e3..086b894`)

Scope: 13 commits, ~4,100 insertions / ~3,300 deletions across
`pkg/agent/cmd/tui` (split into `views/`, `components/{messages,dialogs,alerts}`,
`utils/`), plus a rewrite of `pkg/agent/tools/limits/`. Evaluated against the
Charm v2 reference set in `docs/refs/charm/` and the Elm-architecture rules in
`tui-architecture.md`.

## What the branch does

- Splits the old monolithic `tui` package (root.go 1100+ lines, msgs.go,
  history.go, dialog.go) into:
  - `pkg/agent/cmd/tui/root.go` — thin facade re-exporting `views.Model`.
  - `views/` — shell model (routing, session bookkeeping, costs, git/env
    stats, keymaps, per-page models).
  - `components/messages/` — new transcript component tree:
    `Session > Message > Part` (Text / Thinking / ToolPart), with a per-tool
    registry (`registry.go`, one file per tool), verbosity levels, event
    projection helpers, and render caching.
  - `components/dialogs/` — dialog `Manager`, `Spec` registry, table dialogs
    for model/agent/env selection.
  - `utils/` — selection, layer plumbing, formatting helpers.
- Tests moved under `views/zzz_*_test.go` plus new component tests
  (`session_test.go`, `tool_test.go`).
- `pkg/agent/tools/limits` rewritten: stateless, typed `LimitError`, no more
  mutex/turn-map.

Overall direction is right: the component tree is domain-free, fed data via a
`Deps` closure struct and `SetEvents` reconciliation keyed by event ID, with
render caching — matching `tui-architecture.md` §7 ("cache derived renderings,
key content by event ID"). The tool registry replaces the switch-based renderer
with exactly the pattern the reference docs recommend ("compose with
interfaces, not switches"). Layer IDs + `OnMouse` hit routing
(`utils.LayerHitMsg`) follows the canonical `clickable` pattern.

That said, several real defects and some dead machinery turned up.

---

## Defects

### 1. High — `Thinking` never streams: spinner state is dead code
`components/messages/thinking.go`: `Thinking.streaming` and `SetStreaming`
existed to render a spinner while a thought is arriving, but **nothing ever
calls `SetStreaming`** (verified: only hit is inside thinking.go itself). The
marker therefore permanently shows `IconCheck` even mid-stream — thinking
blocks are distinguished from settled text only by line count.

The same file's contract is contradicted at its own doc comment:

```go
// Update refreshes the deps the part reads and invalidates on the messages
// that change its output.
func (t *Thinking) Update(msg tea.Msg) (Part, tea.Cmd) { ... }
```

It doesn't refresh deps; `Update` only clears the cache. A streaming-aware
marker needs the shell to flip it (e.g. `SetStreaming(evt.Partial)` whenever
`SetEvent` runs, or driving it via the never-sent `StatusMsg`). See also #4 —
the whole downstream-message channel is currently unwired.

### 2. High — dialog input is swallowed after the first selection
`components/dialogs/models.go` (`Update`), and identically `agents.go`,
`envs.go`:

```go
switch msg := msg.(type) {
case tea.KeyPressMsg:
    if key.Matches(msg, d.enterKey) {
        ...
        return func() tea.Msg { return SelectMsg{...} }
    }
}
t, _ := d.table.Update(msg)   // result written...
d.table = t
return nil                    // ...and the command is DISCARDED here
```

The keypress branch `return`s only on enter; for every other message the
table consumes it and its returned `tea.Cmd` is dropped via `return nil`.
Inside Bubbles, `table.Update` handles keypresses directly (no commands needed),
so navigation works — but any future move to an input-driven list (the obvious
next step for these dialogs) breaks silently. More concretely today: the
tables have `WithFocused(true)` yet the parent root forwards keys as
`tea.KeyPressMsg` regardless of focus and there is no `FocusMsg`/`BlurMsg`
surfacing — the dialog table keymap (`tea.MouseWheelMsg` etc.) and the
textarea-style focus contract from `bubbletea.md` are muddled here.

The `d.table.Update(msg)` value-discard pattern (`t, _ := ...` then assign)
also appears in `list.go` where at least the cmd is returned; keep one shape.

### 3. Medium — limits: turn budget is now a per-result check, not a budget
`pkg/agent/tools/limits/limits.go`: `RecordOutput(_ string, size int)` drops
the invocation ID and checks `size <= MaxTurnOutputBytes` for a *single*
result. Previously the counter accumulated across a turn, so N small results
that sum past the budget were withheld. Now the per-turn budget can be
exceeded arbitrarily many times without tripping — a single 9KB result passes
against a 10KB "per-turn budget", and 10 such results in one invocation reach
90KB unimpeded. Commit message ("fix(agent): preserve configured tool limits")
claims a fix; this is a semantic regression of the configured meaning unless
intentional, in which case the config key `MaxTurnOutputBytes` and the error
text ("per-turn budget") are now misleading. `NoteFullRead` became a no-op
stub — the call in `filesys.go:221` is dead weight, and `MaxReadsPerTurn` in
config is silently ignored (no deprecation path in the schema was added).

Also: the configurable `Guidance` field lost its only consumer — limit
messages changed user-visible guidance behavior, and the removed
default guidance text is now commented out at the top of the file.

### 4. Medium — the downstream message protocol is declared but never sent
`components/messages/messages.go` defines `StatusMsg`, `VerbosityMsg`,
`ClockMsg`, `ThemeMsg`, `SetContentMsg` and documents each as "sent by the
shell". Grep confirms **the views package sends none of them** (only the type
declarations match). Consequences:

- Every part's `Update` has four dead branches ("The shell pushes fresh
  closures through SetDeps; only invalidate") that can never fire; all cache
  invalidation actually happens because the shell calls `SetDeps`/
  `SetStyles` unconditionally each render — see #5 for the cost.
- `messages.Event.Cost` is computed in `transcriptEvents` (`history.go`) but
  never read by `InfoLine.Render` (it renders the literal `evt.Cost`... which
  *is* set — fine) — but `ClockMsg`'s stated purpose ("drives the elapsed-time
  counter") is instead served by `updateProcessing()` rebuilding everything
  per tick. The architecture doc's "volatile vs stable content" split (#3 in
  glamour-and-rendering.md, anti-pattern "spinner ticks make full re-render
  worse") is not implemented.
- `Signature()` exists on `Part`/`Message` and is carefully defined, but no
  consumer compares signatures between renders — pure dead code.

This looks like an interface designed for the messaging idiom and abandoned
halfway. Either wire it (it's cheap and would fix #5 and the clock problem)
or delete the declarations.

### 5. Medium — unconditional cache-busting defeats the render cache
`Session.SetDeps`, `Session.SetStyles`, and `Session.SetEvents` unconditionally
set `s.lines = nil`; `syncTranscript` (`views/history.go`) calls all three on
every render (every tick, every batch, verbosity toggle, resize). Inside,
`Message.SetStyles` → parts' `SetStyles` → `rendered = ""` per part. So the
300 ms `TickMsg` during processing rebuilds every message and every tool body
in the session, six minutes into a long chat, regardless of whether anything
changed. The per-part caches still help for intra-frame steady state (e.g.
`Lines()` called twice), but the cross-render retention the doc comments claim
("settled history keeps its rendered cache") does not hold: styles/deps are
re-stamped every time and wipe it. Guard `SetDeps`/`SetStyles` on actual
change (darkness, verbosity) before clearing.

### 6. Medium — `recordStreamEvent` discards non-partial events' content
`views/stream.go`: when `!event.Partial`, the event is deleted from
`streamingEvents` and nothing else happens — rendering then relies on the
later terminal DB reload (`requestSessionLoad`). Between the final delta and
the reload landing, the settled event renders from `m.session.Events()` only.
If the subscription's final partial and the persisted final event race, the
UI can briefly show the merged-stream version and then swap; the design may
accept this, but there is no revision/staleness tag on `sessionUpdatesMsg`
beyond `sid`, contradicting the reference rule "tag async results with a
revision or ID so Update can drop stale ones" (applied to sessions and queues,
but not to event batches — see also #7).

### 7. Low-medium — `subscribeSession` goroutine races subscription replacement
`views/root.go subscribeSession` closes the old `promptSub` and spawns a
listener goroutine keyed by the sid captured in the closure. `clearSession()`
sets `promptSub = nil` after calling `Close()` — good; but `subscribeSession`
returns early when `m.promptSubSid == sid && m.promptSub != nil` — after
`clearSession` resets both, reopening the same session spawns a new goroutine
correctly. However the old goroutine's exit depends on `sub.Done()` being
closed by `Close()`; if any future path sets `m.promptSub = nil` without
`Close()`, goroutines leak. Today the two paths (`clearSession`,
`subscribeSession`) both close, but the coupling is implicit — worth a comment
or moving Close into a helper. Also: `promptStatuses` map grows for the life of
the subscription; bounded in practice, still unbounded across a very long
session with many prompts.

### 8. Low — selection cleared on every content update (documented, but)
`chatModel.updateMessagesFromEvents` starts with `m.sel = utils.Selection{}`.
Any streaming batch wipes a selection the user is holding. The comment explains
offsets go stale, and that's true, but during a long tool-output stream the
user cannot select anything at all until the turn ends. Preserving the anchor
row/col and re-clamping after content swap would keep drag-selection alive; at
minimum this deserves a TODO rather than a clean reset.

### 9. Low — `MessageAt` row accounting can drift from `Lines()`
`session.go MessageAt` duplicates the separator arithmetic that `Lines()`
performs (blank line + extra blank after user). They agree today (including
the `i < len-1` distinction — `MessageAt` applies the trailing separators
unconditionally, `Lines` only between messages, so the *last* message's
separator handling differs: `MessageAt` adds 2 after a trailing user message,
`Lines` adds none — harmless because nothing lies after the last message, but
it means `UserTextAt(lastRowOfUserOnlyTranscript)` behavior depends on this
accident). Extract one shared helper for row spans, or compute offsets once
when caching `lines`.

### 10. Low — copy-on-double-click path silently depends on viewport offset
`chatModel.userPromptTextAt` maps `relY` (layer-relative) to content row via
`m.viewport.YOffset() + relY` — correct only while the mouse layer
(`chatLayerMessages`) matches the viewport's visible area. It does today, but
if padding/borders are ever added to the viewport layer the double-click will
hit the wrong message with no test guarding it. One fixture test
(click → UserTextAt) would pin this.

---

## Quality / duplication

### 11. Dialog table boilerplate, triplicated
`models.go`, `agents.go`, `envs.go` repeat the same constructor (styles block
— 14 identical lines each), `SetSize` chrome math (now shared via
`modelsDialog*` consts — good), and the footer `Render`. A shared
`newSelectTable(cols)` helper plus one embedded `selectDialog` base would cut
~150 lines and kill the class of bugs in #2 happening in three places.

### 12. Per-part update/dep boilerplate, repeated five times
Every part repeats:

```go
switch msg.(type) {
case StatusMsg, VerbosityMsg, ClockMsg:
    t.rendered = ""
}
return t, nil
```

five times verbatim, none reachable (see #4). Same for the
`SetDeps`/`SetStyles`/`SetWidth`/`Init` quartet — could be an embedded struct
or one shared `partBase`.

### 13. Style globals
`views/styles.go` keeps package-level mutable theme vars
(`activeTabStyle`, `chatTheme`, `infoSrcStyle`, ...) mutated by
`applyTheme`/`applyConfigTheme` — exactly the "global mutable style/theme
state" anti-pattern `testing.md` warns about (`tui-test-validation.md` §6.3
documented the hazard pre-refactor; it survived). Tests already fabricate
`Model{isDark:true}` directly instead, so the coupling is one-way pain.
`messages.DefaultStyles(isDark)` is the correct shape — thread it everywhere
and delete the globals.

### 14. Dead and placeholder code carried forward
- `views/keymaps.go`: `dashKeymap`/`dashKeymapDefaults` with
  `key.WithKeys("doesnotexist")` — leftover from the deleted `dash.go`.
- `dialogs.Settings` and `dialogs.History` specs are
  `NewMessageDialog("hello from settings")` stubs, yet `HelpText` claims
  `ctrl+p settings` and `ctrl+t history` work; the settings binding
  (`ctrl+p`) contradicts the chat help text's own "ctrl+p settings" vs the
  keymap list. Placeholders are fine but shouldn't be advertised as working
  bindings.
- `parts.go` `Init()` on every part returns nil and is never called through the
  Session (Session has no Init) — fine, but the `tea.Model`-shaped methods
  (`Init`, `Update` returning `(Part, tea.Cmd)`) are only useful if something
  forwards commands; nothing folds child cmds anywhere.
- `views/chat.go` retains large commented-out blocks (`ta.KeyMap.InsertNewline`,
  the `SoftWrap` experiment, `// m.root.msg = msg.String()` debug line) and the
  `createSession` TODO self-flagged as "SLOPPY BOT" — those belong in issue
  trackers, not shipped code.
- `info.go`: `renderTabState` builds `KVPair` values and formats only the key
  (`p.Value` unused — it prints index + key); the info tab and files tab are
  placeholders (`"ipsum lorum"`, `"tbd..."`). Fine for now, but flag: the
  `Value` field and JSON tags are dead.
- `msgDeps().Spinner: m.processingMarker` etc. is rebuilt every render; trivial
  cost, but it also means the *function identity* changes every render, which
  is why #5's unconditional invalidation is invisible — Deps closures are not
  comparable, so a cheap `reflect`-free equality check isn't possible without
  restructuring. Consider passing stable accessors (an interface value or
  pointer to the model snapshot) instead of fresh closures.

### 15. `list.go` sorter
- Sorting logic uses `fmt.Printf("WARN: unknown sort field %q ignored", s)` —
  a TUI must not print to stdout (owns the terminal; see `bubbletea.md`
  debugging section). Use the alerts component or `m.root.err`.
- `"-id"` case duplicates `"id"` (both ascending) — copy/paste bug.
- The comparator loop is inside a `sort.Slice` less function, lowercasing per
  comparison; hoist and validate sort fields once in `updateRows`.
- `InitialModel` in `views/root.go` uses `w := 50; h := 25` as pre-WindowSize
  defaults — arbitrary; harmless since WindowSizeMsg overwrites, but
  `listModel` construction calls `common.SessionListSummaries` synchronously in
  `initialSessionsModel` → constructor I/O, the exact blocker
  `tui-test-validation.md` §6.1 names. The refactor kept the seam problem.

### 16. Missing seams / testing gaps
Tests improved (component tests are good: markers, pairing, verbosity,
batched entries). Still absent, relative to the plan in
`tui-test-validation.md`:

- No headless program tests (`runHeadless` never materialized); routing, dialog
  open/close/focus-restore, and root key routing are untested.
- `initialSessionsModel` still performs I/O, so no empty/populated/error list
  fixtures exist.
- `status_placement_test.go` (old) deleted; `zzz_copy_click_test.go` covers
  click routing but not the double-click/user-text mapping (#10).
- `mergeStreamEvent` (tricky merging logic in `stream.go`) has no direct test.

---

## Minor nits

- `views/root.go`: `case ErrMsg: m.err = msg` assigns the wrapped `utils.ErrMsg`
  value; `errMsg.Error()` returns the inner error — fine, but `ErrMsg` living in
  `utils` while `sendMessage` failures set `m.root.err` directly is two error
  channels for one status slot; pick one.
- `fullHelpText()` hardcodes the general bindings while `chatKeymap`/`listKeymap`
  define their own — stringly-typed help where `key.Binding` aggregation is
  available (architecture doc §4); duplicate maintenance guaranteed to drift.
- `updateCurrName` sets `m.msg = "unknown view"` then falls through to
  `m.updateCurr(-1)`, which wraps `-1 % 3` into the last page — an unknown
  name silently lands on "chat".
- `m.chat.textarea.Focus()` after failed createSession (root.go ~line 530):
  creation failure still focuses the new-session textarea and switches view —
  questionable UX; also dereferences `m.chat` after the branch checked it
  inside the `if` (safe today because the condition guarantees it, fragile).
- `alerts.NewAlerts(50)` width fixed while everything else measures; overlay
  cut math (`cutLeft`/`cutRight`) hand-rolls ANSI slicing already provided by
  `charmbracelet/x/ansi` (`ansi.Truncate`, used elsewhere).
- `softWrapLines` in message.go byte-slices on rune boundaries via
  width-decrement loop — O(n·width) per overlong line; `ansi.Hardwrap` or the
  x/ansi equivalent would be linear and already vendored.
- `ToolPart.progress map[int]string` never pruned per call ID change
  (`applyQueueState` invalidates the transcript cache, but the maps live on
  parts across `SetEvents` reuse — a reused ToolPart keeps stale progress
  entries when the same call streams a second prompt; low impact since entries
  are indexed 0..n).
- `costs.go computeSessionCosts` iterates `completedTurns` a second time
  (also computed in `refreshSessionStats` and `syncTranscript`) — three
  recomputations of the same O(events) scan per event batch; acceptable, but
  cache the turn ranges once per stats refresh.
- `views/doc.go` (8 lines) vs `components/messages/doc.go` — good; extend the
  same treatment to `views` explaining the retained-model map and the
  `curr`/`currName`/`currIdx` triple (three representations of one fact —
  collapse to the index or the name).
- Comment quality in `components/messages` is genuinely strong (why-comments
  throughout); the weaknesses above are mostly "designed interface not wired
  end-to-end" and carried-over legacy files in `views/`.

---

## Verdict

The refactor moves the TUI clearly toward the documented architecture:
registry-based tools and dialogs, domain-free components with dependency
injection via `Deps`, layer-ID mouse routing, measured layout stacking, and
real component tests. The best code is `components/messages/tool_render.go`,
`part_item.go`, and the pairing logic in `session.go`.

Before this settles, the priority order:

1. Fix or delete the unwired message protocol (#4) — it's masking real bugs
   (#1, #5) and lying in comments.
2. Decide the limits semantics (#3): either restore per-turn accumulation or
   rename/re-document `MaxTurnOutputBytes`; remove the dead `NoteFullRead`
   call.
3. Wire streaming state into `Thinking` (#1).
4. Make `syncTranscript` stop wiping caches every tick (#5).
5. Consolidate dialog boilerplate (#11) and remove stdout printf from the
   list sorter (#15).
