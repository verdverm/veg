# TUI sketch — review 2

A self-contained, up-to-date review of the `pkg/tui` refactor on branch
`tui-sketch`, written for an implementation agent picking this up cold. It
supersedes `tui-sketch-review-1.md` (which assessed an older revision) and
`tui-sketch-checkin-1.md` (the prior status snapshot); those two remain as
history. Everything here was verified against the tree at `db7cee4`.

- Branch: `tui-sketch`, 13 commits ahead of `main` (merge base `5363e34`),
  77 files changed, ~9.1k insertions, all under `pkg/tui/` plus
  `cmd/veg/cmd/tui.go`. `pkg/agent/cmd/tui/` is untouched.
- Green: `go build ./pkg/tui/... ./cmd/veg/...` and `go test ./pkg/tui/...`
  (run uncached this pass). `-race` / `-count=20` were clean at `2cf83a6`.

---

## 1. The goal, in one paragraph

Replace the existing `veg agent` TUI (`pkg/agent/cmd/tui`, which grew a
chat-centric single-session design) with a shell/routed architecture: a
runtime-free `core` of contracts, generic `components`, feature `modules` that
register pages/dialogs/commands/help/status, and a single `shell` model that
owns chrome, routing, the dialog overlay, scoped keys, theme, and the one
compositor frame. `veg tui` opens a welcome page; `veg agent` will later open
the same shell at an agent route. Source of truth for the design is
`docs/working/tui-sketch-prompt.md` (the ask) and the three reports
`tui-sketch-report-1-{a,b,c}.md` (report C is the selected Option 2 and its
phase list is the roadmap).

The tracer bullet (report C phase 1, plan steps 1–10) is **done**: a real
shell, real routing, real navigation, mock data, four-ish test layers. Phase 2
(real agent service + keyed store) has not started; phase 3 (port the agent
pages) is what phase 2 feeds.

---

## 2. What exists, as built

```text
pkg/tui/
  app.go             composition root: Modules() + Run(route)/New(route)
  core/              contracts + shell infrastructure, charm + stdlib only
    page.go          Page (3 methods) + capabilities (LayerContributor,
                     MouseHandler, KeyContributor, DialogContributor,
                     HelpContributor, CommandContributor, CursorProvider,
                     FocusSuspend, EditorFocused)
    module.go        Module interface, ModuleDef builder (AddPage/AddDialog/
                     AddCommand/AddHelp/AddStatus), Command, StatusItem
    route.go         Route, RouteTable, Resolve, NavigateMsg/GoTo, BackMsg,
                     ForwardMsg, notFoundPage
    router.go        retained pages keyed by pattern+params, back/forward
    frame.go         LayerHitMsg, StackLayers, IsLeftClick, Offsets
    route.go/keymap.go  GlobalBindings, EditorClaimed, HelpKeyMatches,
                     SpecForKey (scoped key rules live here)
    dialog.go        Dialog, DialogSpec (with Select), DialogManager,
                     ChooseDialogMsg, ThemeReceiver, DialogCursor
    input.go         IsUserInput (the modal routing category test)
    theme.go         immutable Theme via lipgloss.LightDark
    help.go          HelpSection, FoldHelpSections, RenderHelpSections
    msg.go           SetStatusMsg/ErrMsg
  components/
    chrome/          Header, StatusBar — pure string renderers
    dialogs/         Help dialog, single-select List dialog, ListSpec, HelpSpec
    palette/         ctrl+space filterable command palette
  shell/
    app.go           the only model returning tea.View; chrome, routing,
                     overlay, key order, pointer routing, theme push, cursor
    app_test.go      layer-1 pure-model shell contract tests
    shell_contract_test.go  modal paste, theme propagation, View purity
  modules/
    home/            /home welcome, one mock command, status, help
    agent/           /agent/sessions, :sid/chat, :sid/info + 3 pickers
                     (types.go DTOs, mock.go fixtures, keymap.go, agent.go)
    search/          /search/history, /search/search/:q (placeholder)
    info/            /info (placeholder)
  internal/cmdtest   tea.Cmd chain resolver (BatchMsg, unexported sequenceMsg)
  internal/goldentest  golden helper (Normalize + RequireEqual + -update)
  golden_test.go     layer 2: 8 routes × widths 60/80/120 = 24 goldens
  headless_test.go   layer 3: real program, nav/retention/dialog/size
  picker_test.go     end-to-end picker: open→move→choose→applied→closed
  deps_test.go       import-direction lint (transitive, allow-list)
  testdata/*.golden
```

Import direction (enforced by `deps_test.go`):
`core` ← `components` ← `shell` ← `tuiapp` (this package); modules import
core+components and never each other. `core`+`components` are asserted to
import only Charm and stdlib over the transitive closure.

### Decisions to preserve (don't "fix" these)

- **Shell is its own package.** Shell-in-core was an import cycle.
- **No cursor tree-walk.** `lipgloss.Layer` has no child list and `GetX/GetY`
  are parent-relative; `core.Offsets` records absolute positions while the
  frame is assembled. Never read geometry back off the compositor.
- **Two cursor interfaces:** pages `CursorProvider`, dialogs `DialogCursor`
  (manager adds the centered offset). An open dialog wins.
- **Page area, not window.** The shell forwards `width × (window − measured
  chrome)`. Pages trust the `WindowSizeMsg` they receive.
- **`Command.Run` is a `tea.Cmd`.** Back/forward are `alt+left/right` only.
  `q`/`ctrl+d`/`ctrl+k` are gated on no focused editor; `ctrl+space` always.
- **One active dialog, no stacking.** Explicit non-goal.
- **Modal ownership is by category** (`core.IsUserInput`): user input goes to
  the dialog alone; everything else still reaches the page.
- **Virtual cursors** are the pinned chat contract (`chat_cursor_test.go`).
- **Goldens are local** (`internal/goldentest`), no new go.mod require;
  **no teatest**; no test allocates a PTY.
- **`core/mock.go` was deleted on purpose**: a fake background stream wanted a
  `*tea.Program`, which is exactly the `SetProgram` reach-back the refactor
  exists to remove. A real background subscription must be a module-owned
  `tea.Cmd`, not a program handle.
- **Test drivers must expand command chains.** Hand-driving `Update` and
  ignoring the returned `tea.Cmd` silently drops `tea.BatchMsg` and the
  unexported `sequenceMsg`; that is what made goldens freeze empty pages. Use
  `cmdtest.Run` / `cmdtest.InitRun` in any new driver.

---

## 3. Prior findings: status

`tui-sketch-review-1.md` raised 10 findings; `tui-sketch-checkin-1.md`
followed up. Against this tree:

| # | Finding | Status |
|---|---|---|
| 1 | Drivers drop BatchMsg/sequenceMsg, goldens freeze empty pages | **Fixed** — `internal/cmdtest` shared; goldens assert fixture content before comparing |
| 2 | Choosing a list item neither applies nor closes | **Fixed** — `ChooseDialogMsg` resolved in shell `Update` against `DialogSpec.Select`; `picker_test.go` covers all three pickers |
| 3 | Non-key messages bypass modal isolation (paste leaks) | **Fixed** — `IsUserInput` covers KeyPress, KeyRelease, all three Paste messages, Mouse, LayerHit (was missing `PasteStartMsg`/`KeyReleaseMsg`, see §4.3) |
| 4 | Light/dark changes don't reach retained pages/dialogs | **Fixed** — push reaches retained pages, an open dialog, and (via `Router.SetTheme`) pages built after the flip (was stale, see §4.1) |
| 5 | Module selection state mutated inside an async command | **Fixed** — `Select` runs in shell `Update` |
| 6 | `View` is not side-effect free | **Fixed** — pages are clean; dialog sizing moved out of `Layer` into `WindowSizeMsg` (see §4.4) |
| 7 | Palette/list scrolling don't keep selection visible | **Fixed** — both re-render then `EnsureVisible`; both packages now have tests |
| 8 | Sessions mouse selection ignores header/borders | **Fixed** — `tableHeaderRows` reads the table's border flags; `sessions_click_test.go` |
| 9 | Real components untested for cursor | **Fixed as a contract** — `chat_cursor_test.go` pins virtual cursors |
| 10 | Async/background mock stream unimplemented | **Deferred deliberately** — `core/mock.go` deleted; still the one open §6 test target, see §5 |

Also already fixed since the earlier docs: `sessionsPage`/`palette` selection
visibility, chat draft stealing `i`, router forward-history truncation, cursor
aliasing in `pageCursor` and `DialogManager.Cursor`, page-area forwarding.

---

## 4. Open defects found in this pass

> **Status: all four resolved.** 4.1 (`Router.SetTheme` + a push to every newly
> built page), 4.2 (`text`/`dim` through `LightDark`), 4.3 (`IsUserInput` adds
> `PasteStartMsg`/`KeyReleaseMsg`), 4.4 (`DialogManager.SetSize` called from
> `WindowSizeMsg`, `Layer` read-only). The smaller notes in 4.5 are done too:
> `chrome_test.go`, a fresh `KeyBindings` slice, construction-time help
> documented on `App`. Tests: `core/theme_test.go` (mode colors, router
> `SetTheme`, `IsUserInput` set), `shell/shell_contract_test.go`
> (`TestModalDialogConsumesPasteStartAndKeyRelease`,
> `TestViewDoesNotSizeTheDialog`,
> `TestPageBuiltAfterAThemeFlipGetsTheCurrentTheme`).

### 4.1 A page constructed after a theme flip gets the startup theme (new, real)

The shell pushes theme changes to *existing* retained pages (`forwardTheme`),
but a page is created lazily in `Router.page()` from the `PageCtx` the router
captured **once** in `shell.New` (`core.NewRouter(table, PageCtx{Theme: a.theme})`
with the default dark theme). So any page first visited after a
`BackgroundColorMsg` builds dark on a light terminal.

Verified with a throwaway test: construct app, send
`BackgroundColorMsg{Color: color.White}`, navigate to a previously unvisited
route, and the new page's theme is still dark. `notFoundPage` is built the
same way, so a bad CLI path after a flip is stale too.

Fix direction: either (a) give the router a theme provider / refresh
`PageCtx.Theme` on `BackgroundColorMsg`, or (b) `SetTheme` every newly built
page in `resolve`/`show` (cheap; the factory can stay pure and the push makes
it uniform). Add a shell test for "page built after a flip".

### 4.2 `core/theme.go` still hardcodes two colors (`text`, `dim`)

`NewTheme` derives seven colors through `lipgloss.LightDark(isDark)` but
`text := lipgloss.Color("#F2F0FF")` and `dim := lipgloss.Color("#8A88A0")` are
single values. `Text()` is most content and `Dim()` is help keys, hints, and
the status bar — on a light terminal the UI renders near-white on white.
`docs/refs/charm/lipgloss.md` and the repo AGENTS rule both require every
color to go through `LightDark`. Tests don't see it because they assert
`IsDark()` and theme propagation, never that rendered colors differ between
modes. Fix + add a test that renders a page in both modes and asserts the
styled output differs.

### 4.3 `IsUserInput` misses `tea.PasteStartMsg` / `tea.KeyReleaseMsg`

`core/input.go` routes `PasteMsg` and `PasteEndMsg` to an open dialog but not
`PasteStartMsg`. A bracketed paste emits all three; as written `PasteStartMsg`
falls through to `forward` and can reach a background page under a modal.
`KeyReleaseMsg` is the same shape and matters once
`KeyboardEnhancements.ReportEventTypes` is requested. One-line switch
additions plus a contract test each (extend `fakePage`/`fakeDialog` paste
counters).

### 4.4 Dialog sizing still mutates during `View`

`DialogManager.Layer(width,height)` calls `active.SetSize` when the frame size
changed and caches it, so it no longer mutates every frame — but it still
mutates during render. Move the size into the `WindowSizeMsg` and
`OpenDialogMsg` paths so frame assembly is fully read-only, and delete the
`layoutW/layoutH` cache comment when it goes.

### 4.5 Smaller notes

- `components/chrome` has no test file; its alignment is pure string functions
  exercised only indirectly by the goldens.
- `sessionsPage.KeyBindings` appends to the package-level `navBindings` slice,
  aliasing it. Harmless today; a second page doing the same will corrupt it.
  Return a fresh slice.
- `modules/{home,info,search}` and `internal/goldentest` have no test files
  (placeholders/pure helper) — a regression in route registration is caught
  only by the golden test that assembles every route.
- `App.help` is folded once at construction with `staticHelp()`; a module
  contributing help after `New` would be missed. Document the contract
  (construction-time contributions only) or fold at open time.

---

## 5. What's left before phase 2

In dependency order, smallest first:

1. Fix §4.2 (theme colors) and §4.1 (stale `PageCtx` theme) together — both
   are "theme only works in one mode" and phase 2 builds pages on top of it.
2. Fix §4.3 (`IsUserInput` additions) and §4.4 (dialog size out of `View`).
3. Tick plan §7 acceptance boxes that are met, and record layer 4 (terminal
   byte goldens) and the async proof as accepted deferrals rather than leaving
   them unticked.
4. **Decide the async/background proof** (finding 10). Either build the
   revision-guarded subscription pattern a module will actually use — a
   module-owned `tea.Cmd` emitting tagged messages, dropped when stale, with a
   shutdown/drain test and `-race` — or write down that the tracer bullet
   deferred it. Phase 2 needs the pattern decided *before* the real
   subscription is written.
5. Then report C phase 2: add `context`/`error` to the agent service interface
   in `modules/agent/types.go`, add a keyed session store (`store.go`) with
   independent per-session subscriptions, add a local adapter over the existing
   `common` package, and move constructor/update-thread I/O into commands. The
   mock DTOs (`SessionSummary`, `SessionSnapshot`, `Message`, `Usage`) were
   shaped for this swap, so pages shouldn't need rewriting.
6. Then phase 3: port the existing `pkg/agent/cmd/tui` pages one at a time
   onto the new contract, replacing root reach-backs with typed messages, and
   centralize program setup so `veg tui` and `veg agent` share it. Remove the
   old package once navigation, streaming, queue, dialogs and multi-session
   tests pass.

Phases 4 (composable interaction: `$` commands, autocomplete, optimistic
prompts, itemized transcript) and 5 (remote adapter) are later; report C §5–7
and §9 define what they cover and what is deliberately excluded.

---

## 6. Doc rot (fixed)

Commit `db7cee4` fixed the renamed working-doc references. The rest were fixed
in this pass: plan/prompt/AGENTS now point at
`docs/refs/charm/{testing,lipgloss,tui-test-validation}.md`, the AGENTS table
of contents drops the two nonexistent docs, reports A and B mark the
`charm-v2-*.md` notes as no longer in the tree, review-1 does the same for its
sources and its paste citation, and plan §9 already names branch `tui-sketch`.

| Referenced | Actual |
|---|---|
| `docs/refs/charm/tui-testing.md` (plan §6) | `docs/refs/charm/testing.md` |
| `docs/refs/charm/tui-lipgloss.md` (plan §2) | `docs/refs/charm/lipgloss.md` |
| `docs/research/tui-test-validation.md` (reports A/B/C, plan, prompt) | `docs/refs/charm/tui-test-validation.md` |
| `docs/working/charm-v2-*.md`, `hof-port-report.md` (review-1, report B, AGENTS.md) | do not exist |
| `TASKS.md` → `docs/working/tui-cmd-and-refactor*.md` | now `tui-sketch-*.md` (TASKS.md is user-owned; do not edit) |

Still content-stale: `tui-test-validation.md` is the pre-refactor research doc
— its §6/§7 coverage tables target the old `pkg/agent/cmd/tui` tree; its §2
program options and §5 harness shape remain accurate.

---

## 7. How to validate

- `veg env sync veg-cli-local` is the primary validation (builds through the
  shared Dagger engine). In-container, `go build ./pkg/tui/... ./cmd/veg/...`
  and `go test ./pkg/tui/...` are fast and equivalent for this tree.
- Test layers currently present:
  - **L1 pure model:** `shell/app_test.go`, `shell/shell_contract_test.go`,
    `core/router_test.go`, `app_test.go`, component tests.
  - **L2 content goldens:** `golden_test.go` + 24 goldens; update with
    `go test ./pkg/tui -run TestPageGoldens -update`, always review the diff.
  - **L3 headless program:** `headless_test.go` (real loop, no TTY).
  - **L4 terminal-byte goldens:** intentionally skipped (see plan §9).
- Flake hunting: `go test -race ./pkg/tui/...` and `-count=20`.
- The import-direction lint is `pkg/tui/deps_test.go`; keep any new dependency
  on the allow list deliberately.

When adding a page, the checklist is: implement `core.Page`, return
`NavigateMsg`/`SetStatus` commands (never mutate shell state), implement
`SetTheme` if it renders stored content, declare `Layers()` if it needs hit
regions, add help/commands/status via the module builder, and add a route to
`goldenRoutes`.

---

## 8. Evidence

Read this pass: `TASKS.md`; `docs/working/tui-sketch-{prompt,plan-1,report-1-a,report-1-b,report-1-c,review-1,checkin-1}.md`;
all of `pkg/tui/**/*.go`; `cmd/veg/cmd/tui.go`; `git log`/`git show --stat` for
`29ee0b9` and `db7cee4`. Empirical: build + `go test ./pkg/tui/... -count=1`;
a throwaway test proving §4.1 (removed after confirming).
