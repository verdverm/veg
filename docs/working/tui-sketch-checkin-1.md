# TUI sketch — check-in 1

State of the `pkg/tui` refactor on branch `tui-sketch`, reviewed against git
history, `docs/refs/charm/*`, `docs/working/*`, `TASKS.md`, and the code.
Written from reading the branch as it stands at `a90f2b2`.

Branch: `tui-sketch`, 15 commits ahead of `main`, 72 files changed, ~8.8k
insertions, 69 tracked files under `pkg/tui/` and 24 golden files.
`pkg/agent/cmd/tui/` is untouched. `go build`, `go vet`, `go test ./pkg/tui/...`,
`-race`, and `-count=20` are all clean.

---

## 1. Commit history since `main`

| Commit | What |
|---|---|
| `3ed64fe` | tracer bullet: `pkg/tui` shell + `veg tui`, mock-only |
| `d65f072` | fix: first navigation panicked on empty router history |
| `b892cd1` | test: import-direction lint for core and components (plan step 10) |
| `3fad5d9` | fix: param routes, View purity, palette fit; shell pure-model tests |
| `c979cc4` | fix: forward the page area, stop mutating declared cursors |
| `9efae87` | test: content goldens and headless programs (plan layers 2-3) |
| `7135e84` | review: assess TUI tracer bullet branch (adds `review-tui-refactor-b-1.md`) |
| `0ce913c` | checkpoint: agent filled its context window |
| `2cf83a6` | fix: list/palette selection visible, chat draft owns its keys |
| `a90f2b2` | (human) move the review doc into `docs/working/` |

Two things worth noting about the shape of that history. First, `0ce913c` is a
checkpoint commit, not a reviewable unit. Second, `9efae87` was rebased: the
review at `7135e84` names `37bc832`, which is the pre-rebase hash of the same
tree. That is why the review is one revision stale.

---

## 2. The review is one revision behind

`docs/working/review-tui-refactor-b-1.md` assessed `main...HEAD` at `37bc832`.
`37bc832` is not an ancestor of `HEAD`; the equivalent commit is `9efae87`. The
review therefore predates `2cf83a6`, which is the commit that fixed most of what
it found.

Finding-by-finding against the current tree:

| # | Review finding | Status |
|---|---|---|
| 1 | Test drivers drop `tea.BatchMsg` / `sequenceMsg`; goldens freeze empty pages | **Fixed.** `pkg/tui/internal/cmdtest` is shared by shell and golden drivers. It expands `BatchMsg`, expands the unexported `sequenceMsg` by reflection (test-only, ordered), fails loudly on a `tea.Cmd` arriving as a message, and bounds chains at depth 32. Goldens regenerated and each route now asserts fixture content before comparing, so an empty page can no longer become the baseline. |
| 2 | Choosing an item in a list dialog neither applies nor closes | **Fixed.** The list dialog returns `core.ChooseDialogMsg`; the shell resolves it in `Update` against the registered `DialogSpec.Select` and then closes. `pkg/tui/picker_test.go` drives all three real pickers end to end through the composition root and asserts closed, applied, and reported. |
| 3 | Non-key messages bypass modal isolation (paste reaches a background textarea) | **Fixed.** `core.IsUserInput` (keys, paste, paste-end, mouse, layer hit) goes to the open dialog alone; everything else still reaches the page so a picker cannot stall a load landing underneath it. `shell_contract_test.go` covers modal paste, paste without a dialog, and async results not being broadcast. |
| 4 | Light/dark changes don't reach retained pages or open dialogs | **Fixed.** `core.ThemeReceiver` (`SetTheme`) is pushed to every retained page in `router.Pages()` and to the open dialog via `DialogManager.SetTheme`. The test visits two pages, flips light→dark→light, and asserts both retained instances plus an open dialog followed. |
| 5 | Module selection state mutated inside an async command | **Fixed.** The `Select` callback runs inside the shell's `Update`; the module writes `st.selected` there and returns `core.SetStatus`. |
| 6 | `View` is not side-effect free | **Partial.** `DialogManager` now caches sizing per frame and `TestViewIsRepeatable` pins identical content and cursor across repeated `View()` calls with and without an overlay. `SetSize` still runs from `View` on a frame change — the review's recommendation was to move size forwarding into `Update` on window-size and dialog-open. |
| 7 | Palette and list scrolling do not keep the selection visible | **Fixed.** Both `move` paths call `refresh()` (re-render then `EnsureVisible`); `renderItems` draws every row and lets the viewport own the offset. Both packages now have test files where they previously reported `[no test files]`: visibility past one viewport, scrolling home, clamping, resize, empty result, accept-runs-the-scrolled-selection. |
| 8 | Sessions mouse selection ignores the table header and borders | **Fixed.** `tableHeaderRows` reads the table's own border flags rather than assuming zero; chrome rows select nothing; the viewport offset is part of the mapping. `sessions_click_test.go` covers every chrome row, every data row, past the end, a scrolled offset, another layer, wheel, and the rendered bar agreeing with the mapping. |
| 9 | Cursor works at the shell level but real components are untested | **Fixed as a contract.** Virtual cursors are the pinned decision: `chat_cursor_test.go` asserts blurred reports nothing, focused reports the layer with a nil hardware cursor, the caret is drawn into content, and `SuspendFocus` removes the declaration. The comment records that a later `SetVirtualCursor(false)` would make the offsets wrong. |
| 10 | Async/background work proof unimplemented | **Not done, deliberately.** `core/mock.go` was deleted rather than implemented: it wanted a `*tea.Program`, which is the `SetProgram` reach-back the refactor exists to delete. |

The review's "recommended order before phase 2" is complete except items 6 and 9, both of which are now narrower than the review stated.

---

## 3. Tracer-bullet plan status

`docs/working/tui-cmd-and-refactor-plan-1-tracerbullet.md` §5 steps 1–10 have
all landed. §9 records the divergences from §3, and the code matches §9:

- **Shell is its own package.** `core` ← `components` ← `shell` ← `tuiapp`;
  modules → core + components. Shell-in-core was an import cycle, and
  `deps_test.go` enforces both the transitive closure of `core`/`components`
  (allow list, not deny list) and that modules never import each other.
- **No cursor tree-walk.** `lipgloss.Layer` has no child list and `GetX/GetY` are
  parent-relative, so `core.Offsets` records absolute positions during frame
  assembly. Nothing reads geometry back off the compositor.
- **Two cursor interfaces.** Pages use `CursorProvider`; dialogs use
  `DialogCursor`, because the manager knows the centered offset. An open dialog
  wins.
- **`Command.Run` is a `tea.Cmd`.** Chrome takes a `width`. Back/forward are
  `alt+left`/`alt+right` only; bare arrows belong to pages.
- **Goldens use a local helper**, `internal/goldentest` (`Normalize` +
  `RequireEqual` + `-update`), avoiding a new go.mod require. `teatest` is
  confirmed absent; headless tests use native program options and no test
  allocates a PTY.

### §7 acceptance checklist

Every box is still `[ ]` in the plan, which now reads as unfinished. Current
state per criterion:

| Criterion | State |
|---|---|
| `veg tui` opens at `/home` with chrome + lorem content | Met. `DefaultRoute = "home"`, `cmd/veg/cmd/tui.go` joins args into a route, unknown args land on `notfound/:path`. |
| Deep paths resolve; bad paths show not-found | Met. `TestNewResolvesInitialPath` table covers empty, explicit, params, slashes, single bad segment, deep bad path. |
| Palette (ctrl+space), local navigation, back/forward | Met. `TestPaletteOpensFromEveryScope` covers both editor states, toggle, and the gated `ctrl+k` alias. `TestNavigateAndBackAreForwardLeaks` covers branch truncation. |
| Help aggregated from contributors, help text lives with contributors | Met. `FoldHelpSections` drops duplicate titles first-wins so a page's section beats a module's; `HelpSpec` pulls sections at open time. |
| Dialogs open/consume/close/toggle, focus restores, no editor conflicts | Met. Consume-all (`TestOpenDialogConsumesAllInput`), same-key toggle, esc, focus suspend/restore, and the editor-conflict table (`TestFocusedEditorClaimsShellAliases`). |
| All four test layers; `-race` clean; goldens stable at `-count=20` | **Partially.** Layers 1–3 present; layer 4 terminal-byte goldens deliberately skipped. The omission is recorded in §9 as a scope decision, but the checkbox is not true as written. |
| `core` + `components` import zero domain packages | Met and lint-enforced over the transitive closure. |
| `veg agent` and `pkg/agent/cmd/tui` untouched and still working | Met. Zero files changed under `pkg/agent` in `main...HEAD`. |
| (also in §6 targets) async mock stream arrives, revision-guarded, races clean | **Not met.** No producer, no subscription, no revision guard, no shutdown path. |

---

## 4. Reports A/B/C status

All three reports exist and are consistent with each other. C selects Option 2
(core/components/modules/shell, minimal `Page` + capability interfaces, typed
navigation messages, immutable theme, import-direction lint) and that is what
the code implements. C's own refinements over A/B are also honoured:

- No generic typed `Registry` — C §3 rejected it as stringly typed global state,
  and the shell holds modules and pages, not application data.
- Minimal `Page` (three methods) with capabilities discovered by type assertion,
  not B's fat interface plus `BasePage`.
- No dialog stack — C §6 calls one active dialog sufficient for the tracer
  bullet; nesting stays an explicit non-goal.
- The service seam is narrow and the DTOs are shaped for the later adapter.

Against C §7's phases:

| Phase | State |
|---|---|
| 0 — characterization and measurements | Done as part of the tracer bullet (`msgs_test.go`, `stream_test.go` in the old tree; the new tree's goldens and headless programs). The timing instrumentation was not done and is no longer the priority it was. |
| 1 — runtime-free core and welcome route | Done. |
| 2 — agent service and keyed store | **Not started.** `modules/agent/types.go` has the DTOs (`SessionSummary`, `SessionSnapshot`, `Message`, `Usage`, `Service`) shaped for a swap, but there is no `store.go`, no `local.go`, no subscription, no contexts on the interface, no revisions. The interface is `ListSessions()`, `GetSession(id)`, `DeleteSession(id)`, `Agents()`, `Models()`, `Environs()` — no `ctx`, no `error` on the dialogs' providers. |
| 3 — port agent pages | Not started. The existing `pkg/agent/cmd/tui` is untouched. |
| 4 — composable interaction | Partially pre-built: palette, help folding, dialog specs, and status items already exist as contributions. Transcript component, `$` command parsing, autocomplete, optimistic prompts, input history are not started. |
| 5 — remote frontend readiness | Not started. |

`TASKS.md` agrees: under "Current: tui refactor", "sketch out proper code and
file organization" and "get tracerbullet experience in place" are `[@]`, and
"implement real first modules" is `[ ]`. It also records the intended order —
"Want to get the TUI refresh in first, port chat over, then move forward on
improvements" — which matches C's phase 2 → 3.

---

## 5. What the code review found that the written review did not

### 5.1 The light theme is broken

`pkg/tui/core/theme.go` derives seven colors through `ld := lipgloss.LightDark(isDark)`
but two are hardcoded to a single value:

```go
text := lipgloss.Color("#F2F0FF")   // near-white, no LightDark
dim  := lipgloss.Color("#8A88A0")   // mid grey, no LightDark
```

`Text()` is the foreground for most content in the app, `Dim()` for help keys,
placeholder text, the status bar, and hints. On a light terminal the whole UI
renders near-white on white. `docs/refs/charm/lipgloss.md` is explicit that
light/dark must cover every color, and `AGENTS.md` rule 7 says the same.

The theme tests do not see it: they assert `ActiveTheme().IsDark()` and that a
retained page received a `Theme`, never that the rendered colors differ. This
is the highest-value fix before phase 2, because phase 2 ports real pages on
top of a theme that only works in one mode.

### 5.2 `IsUserInput` misses the bracketed-paste start

`core/input.go` routes `tea.PasteMsg` and `tea.PasteEndMsg` to an open dialog but
not `tea.PasteStartMsg`. `docs/refs/charm/messages-and-keys.md` states the
bracket emits all three, and that apps must decide the behavior for blurred and
modal states explicitly. As written, `PasteStartMsg` falls through to
`a.forward(msg)` and reaches the background page while a modal is open.

`tea.KeyReleaseMsg` is the same shape and will matter the moment
`KeyboardEnhancements.ReportEventTypes` is requested. Both are one-line
additions to the type switch, plus a contract test per message.

### 5.3 Dialog sizing still happens in `View`

The review's item 6 asked for size forwarding to move into `Update`.
`DialogManager.Layer(width, height)` calls `active.SetSize` when the frame size
changed and caches the result, so it no longer mutates on every frame — but it
still mutates during a render. `chatPage.relayout`, `sessionsPage.relayout`, and
`infoPage.relayout` are all `Update`-driven, so dialogs are the only remaining
holders of the old pattern. Moving the size to the `WindowSizeMsg` and
`OpenDialogMsg` paths would make the frame assembly read-only.

### 5.4 Smaller observations

- `components/chrome` has no test file. Header and status alignment are pure
  string functions and get exercised only through the shell goldens.
- `core.HelpSections` on the shell folds page sections at call time, which is
  correct for the open-time pull, but `App.help` is folded once at construction
  with `staticHelp()`, so a module that contributes help after `New` would be
  missed. No module does today; the comment should say which contract it is.
- `sessionsPage.KeyBindings` appends to the package-level `navBindings` slice,
  which aliases it. Harmless while nothing else appends, but `append` on a
  shared slice is the kind of thing that breaks later when a second page does
  the same.
- `search` and `info` modules have no test files; they are placeholders, so this
  is consistent with their purpose, but it means a regression in route
  registration would only be caught by the golden test that assembles every
  route.

---

## 6. Documentation rot

The working docs were written before the tree moved and still point at paths
that do not exist. Each of these is a one-line fix, and they will get worse the
longer they sit:

| Referenced | Actual | Cited by |
|---|---|---|
| `docs/refs/charm/tui-testing.md` | `docs/refs/charm/testing.md` | plan §6, report B §3.4 |
| `docs/research/tui-test-validation.md` | `docs/refs/charm/tui-test-validation.md` | reports A/B/C, plan |
| `docs/refs/charm/tui-lipgloss.md` | `docs/refs/charm/lipgloss.md` | plan §2 |
| `docs/working/charm-v2-report.md` | does not exist | review, AGENTS.md |
| `docs/working/charm-v2-layout-migration-plan.md` | does not exist | review |
| `docs/working/charm-v2-missed-changes.md` | does not exist | review |
| `docs/working/charm-v2-layout-mouse-gap.md` | does not exist | report B |
| `docs/working/hof-port-report.md` | does not exist | AGENTS.md |
| `TASKS.md` (as "the questions in TASKS.md") | exists, answers the same questions | report C §1 |

Also stale on content, not just path:

- Plan §9 says "Branch `tui-refactor-b-1`"; the branch is `tui-sketch`.
- `tui-test-validation.md` is the pre-refactor research doc. Its §6 test seams
  and §7 coverage tables target `pkg/agent/cmd/tui`, `applyTheme`, and
  `initialSessionsModel`, none of which exist in the new tree. Its §2 program
  options and §5 harness shape are still accurate and were followed.
- Plan §6 lists `tui-testing.md` §5 as the headless helper shape; the current
  helper is `headless_test.go:runProgram`, which keeps the default signal
  handler rather than `WithoutSignalHandler()`. §9 of the review noted the
  mismatch and neither doc has been reconciled.

---

## 7. What is between here and phase 2

In dependency order, smallest first:

1. **`core/theme.go`** — put `text` and `dim` through `LightDark`, and add a test
   that renders a page in both modes and asserts the content styles differ.
2. **`core/input.go`** — add `tea.PasteStartMsg` (and `tea.KeyReleaseMsg` when
   keyboard enhancements land) to `IsUserInput`, with a contract test each.
3. **`core/dialog.go`** — move `SetSize` out of `Layer` into the `WindowSizeMsg`
   and `OpenDialogMsg` paths so `View` is read-only everywhere.
4. **Plan §7** — tick what is met, and record layer 4 and the async proof as
   accepted deferrals rather than leaving eight unticked boxes. The plan's own
   §9 already says most of this in prose.
5. **Doc paths** — the table in §6 above.
6. **Decide the async proof.** Either build the revision-guarded subscription
   (a module-owned `tea.Cmd` emitting tagged messages, dropped when stale, plus
   a shutdown test) or write down that the tracer bullet deferred it. It is the
   one §6 test target with no code behind it, and phase 2 needs the pattern
   decided before the real subscription is written.

Then report C phase 2: `context` on the service, the keyed session store, the
local adapter over `common`, and moving constructor and update-thread I/O into
commands. The mock DTOs were shaped for that swap, so the pages should not need
rewriting.

---

## 8. Evidence

Files read for this check-in:

- Git: `git log`, `git status`, `git diff --stat main...HEAD`, `git diff 37bc832 HEAD -- pkg/tui`
- `docs/working/tui-cmd-and-refactor.md`
- `docs/working/tui-cmd-and-refactor-plan-1-tracerbullet.md` (including §9)
- `docs/working/tui-cmd-and-refactor-report-a.md`, `-b.md`, `-c.md`
- `docs/working/review-tui-refactor-b-1.md`
- `docs/refs/charm/{AGENTS,bubbletea,lipgloss,components,messages-and-keys,glamour-and-rendering,testing,tui-architecture,tui-test-validation}.md`
- `TASKS.md`
- `pkg/tui/app.go`, `app_test.go`, `golden_test.go`, `headless_test.go`, `deps_test.go`, `picker_test.go`
- `pkg/tui/core/{page,module,msg,route,router,router_key,dialog,frame,input,keymap,theme,help}.go`, `router_test.go`
- `pkg/tui/shell/{app,app_test,shell_contract_test}.go`
- `pkg/tui/components/chrome/chrome.go`, `dialogs/{dialogs,help,list,list_spec,list_test}.go`, `palette/{palette,palette_test}.go`
- `pkg/tui/modules/{home/home,info/info,search/search}.go`, `agent/{agent,chat,chat_cursor_test,info,keymap,mock,sessions,sessions_click_test,types}.go`
- `pkg/tui/internal/{cmdtest/cmdtest.go,cmdtest/cmdtest_test.go,goldentest/goldentest.go}`
- `cmd/veg/cmd/tui.go`
- Validation run: `go build ./pkg/tui/... ./cmd/veg/...`, `go test ./pkg/tui/...`, `go test -race ./pkg/tui/...`
