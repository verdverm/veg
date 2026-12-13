# Status: review findings vs. current code

Checked `c7aedfa fix(tui): address chat refactor review findings` and the tree after it against `docs/temp/review.md` (T1–T8, C1–C8) and `docs/temp/review-fusion.md`. Build clean; `go test ./pkg/agent/cmd/tui/...` passes.

## Summary

| ID | Finding | Status in c7aedfa / current tree |
| --- | --- | --- |
| T1 | stale render cache (`CurrEnv` missing) | **Fixed** — signature includes `%q` of `Deps.CurrEnv`; regression test `TestCurrEnvInvalidatesTranscriptCache` |
| T2 | `fs_write` gated on thought verbosity | **Fixed** — now `ToolVerbosity`; matrix test `TestFSWriteUsesToolVerbosity`; help text and keymap help updated; fusion's "StandaloneToolResponse parity" covered since both entries go through `renderTool` |
| T3 | bare type assertions in `setSession` | **Fixed** — all five converted to comma-ok; corrupt-state test added. Note: `list.go updateRows` title assertion was also fixed, but the safe form keeps an empty-string default where `origEnv` etc. keep prior values — a subtle inconsistency, acceptable |
| T4 | unknown view teleports via modulo | **Fixed** — early `return`; test `TestUnknownViewDoesNotNavigate` |
| T5 | dead `dashKeymap`, inert `a/m/e/o`, placeholder dialogs | **Partially fixed** — `dashKeymap` deleted, bindings removed from struct and `FullHelp`. But `dialogs.Settings`/`dialogs.History` still exist in `registry.go` as `NewMessageDialog("hello from ...")` placeholders; only their use in `chatModel.DialogSpecs()` was dropped. Fusion asked to mark or remove them — not done |
| T6 | `SetContext` comment overstates behavior | **Fixed** — comment reworded to say it rebuilds |
| T7 | `ForKey` help special-case; `modelsDialog*` chrome names | **Not addressed** — `spec.ID == "help"` loop and `modelsDialogMinWidth`-style names in `agents.go`/`envs.go` unchanged |
| T8 | full part-tree rebuild per stream delta | **Not addressed** — `rebuildParts` still allocates fresh parts on every `setEvents`; acknowledged cost remains |
| C1 | glamour renderer per render | **Fixed** — `markdownRenderer(width)` `sync.Map` cache keyed by width. Caveats: style path hardcoded `"dark"` (theme-independent), cache never evicts on width change beyond new keys (unbounded growth across resizes). Acceptable, matches rule 1 partially |
| C2 | spinner ticks force full re-render | **Mostly fixed** — `spinner.TickMsg` no longer calls `chat.updateProcessing()`; `TickMsg` case is a no-op comment. The `!ctx.Processing` cache-bypass guard was removed so settled content stays cached during processing (test `TestProcessingKeepsSettledMessageCached`). Volatile overlay was *not* split into a separate layer, but the tick path no longer drives re-render at all. Leftover: `chatModel.updateProcessing()` is now unreferenced (dead) — should be deleted |
| C3 | blocking service calls on Update thread | **Fixed for the main paths** — create/delete/state-set/list-refresh all return `tea.Cmd`s with typed msgs (`sessionCreatedMsg`, `sessionDeletedMsg`, `sessionListMsg`, `stateSavedMsg`), pending flag guards concurrent creates, list construction no longer does I/O. Bugs below |
| C4 | stringly-typed help | **Not addressed** — `HelpText() string` prose remains; `fullHelpText` concatenation remains; `key.Binding` groups still not folded into help. T2/T5-help holes closed manually rather than structurally |
| C5 | pages reach back into shell state | **Partially addressed** — session lifecycle now message-driven, but `chat.go`/`list.go` still call `m.root.updateCurrName`, `m.root.clearSession`, and write `m.root.currAgent/err/msg` directly |
| C6 | root god-switch | **Not addressed** — `Model.Update` grew further (~20 message cases now) |
| C7 | global mutable theme state | **Not addressed** — `applyTheme`/`applyConfigTheme` still mutate package-level styles |
| C8 | no page/route registry | **Not addressed** — `pageNames` slice + index arithmetic remains (T4 fix mitigates the worst symptom) |

## Bugs introduced by c7aedfa

1. **`Model.CreateSession()` calls `createSession()` twice** (root.go:835–841):

   ```go
   func (m *Model) CreateSession() error {
       if err := m.createSession(); err != nil { ... }
       return m.createSession()
   }
   ```

   Two synchronous Dagger `SessionCreate` calls on the UI thread — exactly what C3 banned — and this entry point is live: `pkg/agent/cmd/chat.go:53` calls it. Delete the duplicate (keep one call), or route through the async path.

2. **Dead code left behind**: sync `delSession`, sync `createSession`, and `chatModel.updateProcessing` are now unreferenced. Delete them or the next reader will assume they're live paths.

3. **`requestSessionDelete` never clears a deleted-but-current session**. Old `delSession` called `m.clearSession()`; the async `sessionDeletedMsg` handler only sets a message and refreshes the list. If the deleted sid equals `m.currSid`, stale transcript/session state survives until another action navigates away.

4. **Double batched `setState`** (chat.go `$preset` path): `stateCmd = m.root.setState(...)` is reassigned three times in a row, so only the last (`envName`) reaches `tea.Batch`. Previous synchronous code persisted all three. Should collect cmds and batch, e.g. `stateCmds = append(...)`.

5. **`updateCurrName("chat")` no longer guarantees focus ordering with creation** — minor: the `n` binding now returns before focusing the textarea on create-failure paths differs from before; behavior looks OK on inspection, worth a manual check.

## Fusion items not yet covered

- Remove/mark Settings & History placeholders (see T5).
- Table-driven cache-invalidation tests per dependency (only `CurrEnv` covered; verbosity/width/partial toggles untested, though fs_write matrix covers verbosity output).
- Completed-turn range sharing across stats/cost calcs ("avoid repeated event scans") — not touched.
- Child-update contract cleanup (`Update(msg) (child, tea.Cmd)` shape) — not touched.
- Background pointer gating while modal dialogs open — not verified.
- Headless session-list fixtures via injected services — `subscribeSession`'s new `m.AR == nil` guard and corrupt-state test move toward injectability, but no empty/populated/error list fixtures exist.
- `go vet`/`veg env sync veg-cli-local` not run here — run before merge.

## Suggested remaining patch (small)

1. Delete `CreateSession` double-call (or the whole method), `delSession`, `updateProcessing`.
2. Clear current session on `sessionDeletedMsg` when `msg.sid == m.currSid`.
3. Batch all three preset `setState` commands.
4. Decide Settings/History: drop from registry until real.
5. Optionally: rename `modelsDialog*` chrome constants, delete `ForKey` help special-case.
