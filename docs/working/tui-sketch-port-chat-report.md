# Porting the existing chat TUI into the new `pkg/tui` shell

What it takes to move `pkg/agent/cmd/tui` (the `veg agent` / `veg chat` TUI) onto
the `pkg/tui` shell, page/module contracts, and theme. Based on reading the old
tree (`pkg/agent/cmd/tui`, ~7.2k non-test lines), the new tree (`pkg/tui`, ~8.1k
lines), `docs/refs/charm/*`, and the `tui-sketch-*` working docs.

It is a port sketch, not a task list with estimates. The order of sections
matches the order of the work: what exists, how it maps, what the contracts are
missing, then a phased plan.

---

## 0. TL;DR

- The **contracts cover ~70%** of the old chat TUI directly: pages, layered
  rendering, pointer routing by layer ID, dialog specs + a manager, structured
  help, page-owned keymaps, retained per-route state, immutable theme, the shell
  frame. Much of `views/root.go` (channels, reach-backs, `currName` switches)
  simply disappears rather than being ported.
- **One architectural gap blocks the interesting half**: the shell forwards
  every non-user message to the *active page only*, and `core.Module` has no
  `Update`. Background session events (streaming, activity, queue state) arrive
  while a different route is on screen. There is no place to deliver them until
  either modules gain a message handler or the shell broadcasts.
- **A second gap is the deferred finding 10**: the old subscription uses
  `m.program.Send` from a ticker-flushing goroutine. That reach-back is exactly
  what the refactor deleted (`core/mock.go`). The replacement pattern (a
  module-owned, self-re-issuing `tea.Cmd` reading a channel) has to be decided
  *before* the port, not during it.
- **Three concrete contract conflicts** turn up in the key path: `ctrl+c` quits
  in the shell before the focused-editor rule (the old chat uses `ctrl+c` to
  copy a selection), the shell's virtual-cursor contract contradicts the old
  chat's `SetVirtualCursor(false)` + `+1` border offset, and old dialog bindings
  (`ctrl+a/m/e`) rely on the “no focused editor” gate that the new shell
  provides implicitly — parity is preserved, but it is worth a test that pins
  it.
- Everything else is mechanical: move `components/messages` to a transcript
  renderer, `utils/selection` to `components`, `views/*` into
  `modules/agent`, split `views/root.go` into shell (gone) + module store +
  service adapter.

---

## 1. What the old tree is

### 1.1 Structure and sizes

| Path | Lines | What |
|---|---:|---|
| `views/root.go` | 1304 | the god model: runtimes, sizing, keymap, dialogs, views, session bookkeeping, costs, caches, program handle, revisions |
| `views/chat.go` | 941 | chat page: 5 stacked layers, input, selection, `$` command parsing, send, status/info lines |
| `views/list.go` | 351 | sessions table + sort input |
| `views/info.go` | 252 | 4 tabs (`info/msgs/files/state`) |
| `views/gitinfo.go` | 365 | env diff stats + git working-tree stats (Dagger in `tea.Cmd`, caches, turn summaries) |
| `views/costs.go` | 181 | cost rates, per-event/per-turn/total cost, context window |
| `views/stream.go` | 195 | partial-event merge, `chatEvents()`, session stats, message union |
| `views/keymaps.go` | 208 | root/list/info/chat keymaps |
| `views/styles.go` | 176 | mutable package-level styles + CUE `config.ChatTheme` info colors |
| `views/history.go`, `messages.go`, `doc.go` | ~110 | `renderMessages`, `msgDeps`, `messageSummaries` |
| `components/messages/*` | 1634 | ADK-event transcript renderer: `Session > Message > Part`, tools, thinking, glamour text, verbosity, `UserPromptTextAt` row mapping |
| `components/dialogs/*` | ~650 | registry, manager, models/agents/envs dialogs, help, message |
| `components/alerts/*` | 379 | bottom-right toast overlay |
| `utils/*` | ~450 | `selection.go` (drag/block select + clipboard), format, layout, `LayerHitMsg`, `StackLayers` |
| `root.go`, `cmd/chat.go` | ~130 | composition root; `veg chat` builds the model, calls `SetProgram`, `RequestSessionLoad` / `CreateSession` *before* `Run` |

### 1.2 What the old root owns that the new shell already owns

The split is the useful lens. Old `views/root.go` mixes five jobs:

1. **Shell jobs** — header layer, one compositor, `OnMouse` hit routing,
   dialog overlay + consume-all, key dispatch order, light/dark, status/error
   message slots, a 300 ms frame tick. All of this exists in `shell.App` +
   `core`; the port deletes it from the agent code.
2. **Module/feature state** — session bookkeeping (`currSid`, `session`,
   `asession`, `usage`, costs, `contextWindow`, streaming maps, transcript,
   queue state, `currAgent/Model/EnvName/Dir/Preset`, env/git caches). This
   becomes the agent module's store, *keyed by session ID*.
3. **Service calls** — `common.SessionCreate/Get/Del/StatePut/Chat/ListSummaries`,
   `AR.SubscribeSession`, `AR.InterruptPrompt`, `AR.GetPromptQueue()`, model
   metadata lookups. These become one `Service` interface with a local adapter.
4. **Page UI** — chat/list/info layouts, inputs, focus, selection, verbosity,
   per-page keymaps. These become `core.Page` implementations.
5. **Reach-backs** — `m.root.updateCurrName("chat")`, `m.root.clearSession()`,
   `m.root.program.Send`, `m.root.requestSessionCreate()` from a page, package-
   level `applyTheme`. These are deleted, replaced by navigation messages,
   module messages, and `ThemeReceiver`.

### 1.3 Behaviours that must survive the port

These are the user-visible features, easy to drop accidentally since they are
buried in `root.go`/`chat.go`:

- Chat: markdown-rendered agent text under a `┃` rail, thinking blocks, tool
  calls with per-tool renderers and cache/edit/exec/fs special cases,
  compact/preview/full verbosity (`ctrl+o`, `ctrl+T`), per-message info line
  (env, cache tokens, duration, turn counters, cost), per-turn summary lines,
  follow-bottom with a slack band, drag/block selection, `ctrl+c` copy of input
  **or** history, double-click a user prompt to copy its original text, click
  the error line to copy it, `alt+enter` send, `ctrl+x` interrupt, `esc`
  blur-then-leave, `i` info, `tab`/`enter` focus input.
- `$` commands typed into the input: `$chat`, `$agent`, `$model`, `$env`, `$dir`,
  `$preset`, `$title`, multi-line `$` blocks, `!` and `/` prefixes reserved,
  error text for unknown commands. Each mutating command persists via
  `SessionStatePut`.
- Two-line chat status area: title · src · git, then agent · model · env, plus
  right-aligned state (`running/thinking/tooling/replying`), elapsed, turn
  counters, context gauge, token/cost line. Plus a transient local status line
  (`m.msg` + activity) and a local error line.
- Sessions list: table, `D` delete, `i` info, `c`/`enter` chat, `r` refresh,
  `>` sort with a text input and a field vocabulary, wheel scrolling.
- Info: 4 tabs, tab-cycling keys, drag selection, `c` back to chat.
- Dialogs: `ctrl+m` models (table with metadata and current-selection
  highlight), `ctrl+a` agents, `ctrl+e` envs, `ctrl+?` help, `ctrl+p` settings
  placeholder, `ctrl+t` history placeholder; selecting applies + persists via
  `setState`; focus restore.
- Alerts: 4-second Nerd Font toast bottom-right (`Copied!`).
- CLI: `veg chat --agent --model --env --src --sid` seeds options and either
  loads a session or creates one before the loop starts.

---

## 2. What the new tree gives, and how the old pieces map

### 2.1 Map, piece by piece

| Old | New home | Verdict |
|---|---|---|
| `views/root.go` header layer + compositor + `OnMouse` | `shell.App.View`, `core.LayerHitMsg`, `core.StackLayers`, `core.Offsets` | Delete. Identical design; the new one also handles the page area, status bar, cursor offsets. |
| `root.Update` god-switch (~40 cases) | shell for shell messages; **module store** for session/session-list/queue/env/git messages | Split; the module half needs a contract (see §3.1) |
| `currName`/`currIdx`/`pageNames`/`updateCurrName` | `core.Router` + `core.GoTo(path, params)` | Delete; routes are `agent/sessions`, `agent/sessions/:sid/chat`, `agent/sessions/:sid/info` |
| `list`/`info`/`chat` retained singleton pointers | router retention keyed by pattern+params | Free. Chat for two sessions no longer poisons each other. |
| `dialogs.Manager` + `registry.go` | `core.DialogManager`, `core.DialogSpec`, `ChooseDialogMsg`, `components/dialogs` | Mostly reuse; models dialog needs a richer component (§2.3) |
| `rootKeymap`/`chatKeymap`/`listKeymap`/`infoKeymap` + `ShortHelp/FullHelp` | `core.KeyContributor` (`KeyBindings`) per page + `core.GlobalBindings` + `HelpContributor` sections | Port as bindings; delete `HelpText()` prose (§2.4) |
| `SuspendFocus` on views | `core.FocusSuspend` | Identical |
| `applyTheme` + `config.ChatTheme` globals (`styles.go`) | `core.Theme` value + module-owned palette derived from `IsDark` | **Rewrite**: no package-level mutable styles; all colors through `LightDark` |
| `m.err`/`m.msg` | `core.ErrMsg`/`core.SetStatusMsg`, shell status bar | Free for global errors; per-page error/status needs a small addition (§3.4) |
| `m.spinner`, `TickMsg` every 300 ms, `runTick` | page-owned `tea.Every` tick + `spinner.Tick` in that page's `Init` | Rework: the old tick also drove env/git refresh in the root; that becomes a module-owned command. Ticks must not re-render transcript content. |
| `alerts.Alerts` overlay | `pkg/tui/components/alerts` + a shell hook or a page layer | Needs a decision (§3.4) |
| `components/messages/*` (ADK events) | transcript renderer, ADK-free read model (report C §4.1) | Port with a boundary conversion; see §4. |
| `utils/selection.go` | `components/selection` | Generic; also used by info today. Add `atotto/clipboard` usage is already allow-listed. |
| `components/dialogs/{agents,envs,models}.go` | `components/dialogs` (agents/envs → `dialogs.ListSpec`) ; models → new table dialog | Agents/envs collapse into `ListSpec`; models does not |
| `views/list.go` | `modules/agent/sessions.go` (exists, mock-backed) | Extend: sorting, filter input, real service |
| `views/info.go` tabs + `renderTabInfo/State/Messages` | `modules/agent/info.go` (exists, mock-backed) | Merge tab sets (`info/msgs/files/state` vs `summary/messages/state/usage`) |
| `views/chat.go` | `modules/agent/chat.go` (exists, mock draft) | The main rewrite |
| `views/costs.go`, `gitinfo.go`, `stream.go`, `history.go`, `messages.go` | `modules/agent/{costs,gitinfo,stream,transcript}.go` (module-owned, feature logic) | Move, then convert from `*Model` methods to store functions |
| `root.go`, `cmd/chat.go` (`SetProgram`, `RequestSessionLoad`, `CreateSession`) | composition root `pkg/tui/app.go` + a CLI/route adapter | Redesign (§3.5) |

### 2.2 What the new shell does *not* need any more

- `SetProgram`. Gone by design; see §3.2.
- `m.root.*` reach-backs from pages: `updateCurrName`, `clearSession`,
  `requestSessionCreate`, `requestSessionLoad`, `refreshQueueStateCmd`. Each
  becomes either a `core.GoTo` message or a message the shell routes to the
  module.
- The `currName == "chat" && m.chat != nil` guards. Pages do not exist until
  routed to, and a retained page that is not active simply does not receive
  messages — which is the problem in §3.1 rather than a feature.
- `m.currDims()` fan-out. The shell forwards the measured *page area* as a
  `WindowSizeMsg`.
- Manual header height arithmetic in `root.View` (`if m.currName != "chat"`).
  The shell always renders the header; the old chat hid it. **This is a UX
  change to decide on**: chat currently has no header and its status area plays
  that role. Under the shell there is a breadcrumb header, a status bar, *and*
  the chat's own two-line info area. Either accept three bands, or move the
  chat info lines into shell-contributed status items (they are per-session
  state, so a module `StatusItem` closure over the store can render them — but
  `StatusItem` renders one line, not two, and has no right-alignment). Decide
  before porting, because it determines the chat page's layout budget.

---

## 3. Gaps and conflicts — the real content of this port

### 3.1 Background message delivery: the shell has no module-level handler (blocker)

`shell.App.Update` ends with `return a, a.forward(msg)`, which calls
`a.active.Update(msg)` — the active page, and only the active page. Nothing else
sees the message. `core.Module` is
`Name/Pages/DialogSpecs/Commands/HelpSections/StatusItems`; it has no `Update`,
no registry for message handlers, no observers.

The old tree handles session events *in the root*, independent of which view is
showing (`sessionUpdatesMsg`, `sessionLoadedMsg`, `queueStateMsg`, `envStatsMsg`,
`gitStatsMsg`, `activityMsg`, `TickMsg`). In the new tree those arrive while the
user is on the sessions list or the info page or the palette, and by then the
only receiver is that page — which knows nothing about the chat's store.

This is not a small fudge: report C §2.2 is explicit that subscriptions deliver
to the store regardless of route, and phase 2's keyed store cannot work without
a delivery point.

**Options, in order of preference:**

1. **Module-level message handler contract.** Add an optional capability that
   `core.Module` (or a module-level registration) contributes, e.g.

   ```go
   // core/page.go or core/module.go
   type UpdateHandler interface {
       Update(tea.Msg) tea.Cmd   // or: Handle(msg) (handled bool, cmd tea.Cmd)
   }
   ```

   Shell order for non-user messages: `handled, cmd := moduleHandler.Update(msg)`
   first (or after) the active page. A `bool` return keeps it from swallowing
   messages the page needs; without it, modules must type-switch on only their own
   message types, which is fine but means two modules cannot disagree. Simplest
   version: shell forwards to the active page, then to every registered module
   handler, batching commands. Since `ModuleDef` is a builder, add
   `ModuleDef.AddUpdater(fn)`.
2. **Message forwarding to all retained pages.** `router.Pages()` already
   exists for the theme push. Forward non-user messages to every retained page.
   Cheap, no new contract, but a retained chat page for session A would also
   react to session B's events — the store would need per-ID filtering anyway
   (it needs it already), and a retained page that is never opened misses
   nothing only because nothing is retained until visited.
3. **Store-owned goroutine.** Reject. It is the `SetProgram` problem again in
   different clothes: the store would need a `*tea.Program` or its own send path.

Recommendation: option 1 with the simplest signature, plus a shell test
(`shell_contract_test.go`) asserting that a module-handler message reaches the
handler while another route is active and does **not** reach the active page
unless the page also asked for it. This is the one contract change the port
needs; do it first, in its own commit, before any agent code moves.

### 3.2 Subscriptions and the deleted `SetProgram` (blocker)

Old pattern (`views/root.go`):

```go
m.promptSub = m.AR.SubscribeSession(sid)
go func() {
    ticker := time.NewTicker(time.Second / 120)
    for { select { case <-sub.Done(): return
                case u := <-sub.Updates: batch = merge(batch, u)
                case <-ticker.C: if m.program != nil { m.program.Send(batch) } } }
}()
```

plus `sendMessage`'s `OnActivity` callback doing `m.program.Send(activityMsg{...})`.

New tree: `core/mock.go` was deleted precisely because a fake stream wanted
`*tea.Program`; review 2 §5 item 4 says the pattern must be *decided* before the
real subscription is written. It is still undecided.

The idiomatic Bubble Tea v2 replacement is a **self-re-issuing command**:

```go
// module-owned, no program handle
func waitUpdate(sub Subscription, rev uint64) tea.Cmd {
    return func() tea.Msg {
        u, ok := <-sub.Updates
        if !ok { return subClosedMsg{sid: sub.SessionID()} }
        return sessionUpdateMsg{sid: sub.SessionID(), rev: rev, u: u}
    }
}
```

`Update` handles the message, updates the store, and returns `waitUpdate(...)`
again. Coalescing (the old 120 Hz ticker) becomes either a buffered channel in
the adapter or a ticker-owned flush command; without coalescing, a token stream
produces one message per SSE event, which the loop can take but which makes the
“render only changed items” work mandatory rather than nice.

Open questions to settle here:
- cancellation: when does the reader goroutine exit? (channel close on `close(sub)`
  / store dispose; the old code closes the subscription on `clearSession` and on
  session switch — the keyed store changes that to dispose-on-close or
  dispose-on-evict)
- revision guard placement: old code compares `msg.sid != m.currSid` and
  `msg.revision != m.sessionRevision` in the root; new: per-session revision in
  the store, dropped there.
- whether `OnActivity` is still needed at all — the old subscription delivers
  `update.Activity` too, so the callback is redundant once the subscription path
  is the only path.

### 3.3 `ctrl+c` quits before the focused-editor rule

`shell.App.updateKey` step 2:

```go
if key.Matches(msg, a.globals.Quit) && msg.String() == "ctrl+c" { return a, tea.Quit }
```

That runs *before* the `pageHasFocusedEditor()` check. The old chat binds
`ctrl+c` to copy-selection (input selection via `textarea.CopySelection`, else
history selection) and uses `ctrl+d` to quit. Under the new shell, `ctrl+c`
would always quit, so copy-selection is unreachable.

Direction: gate `ctrl+c` on `!a.pageHasFocusedEditor() && !pageMatchesBinding(...)`
the same way `q`/`ctrl+d`/`ctrl+k` already are — i.e. move it into step 5, and
keep `ctrl+c` as an always-available escape *only when a dialog is open* (where
the shell already handles it). `ctrl+d` keeps quitting everywhere. Add a
key-conflict test to `shell/app_test.go`:
`TestFocusedChatEditorClaimsCtrlC` (copy, not quit) and
`TestDialogOpenCtrlCQuits`.

Related, same table: the old chat textarea rebinds `LineStart=home`,
`SelectAll=ctrl+a`, `CopySelection=ctrl+c`, and `alt+enter` sends (default
newline stays on `enter`). The new shell's `EditorClaimed` already covers
`d/k/q`; `ctrl+a`/`ctrl+m`/`ctrl+e` are textarea defaults and the new shell's
step 3 (focused editor owns the keyboard) makes dialog bindings unreachable
while focused — which is the same parity the old chat had via
`chatInputFocused`, but now it is a property of the shell rather than per-page
code. Pin it with a test on the new chat page (`ctrl+a` selects all in the
draft, does not open agents; `esc` blurs, then `ctrl+a` opens agents).

### 3.4 Per-page chrome: local status, local error, alerts, chat info band

The shell has one status bar, built from `StatusItem` closures (module-level,
`Render(t Theme) string`, single line, left-aligned) plus `a.msg`/`a.err`
(global slots). The old chat has, in addition:

- a transient `m.msg` (e.g. `draft captured`, `success!`) — maps onto
  `core.SetStatus` fine, though it is global rather than per-page;
- an `activity` line (env creation, context loading, exec progress) — the
  subscription's `Activity`, phase/status/done/error; the new `StatusItem`
  could render it, but exec progress is keyed by call ID and index and belongs
  to the transcript, not the bar;
- a **click-to-copy** error line rendered *inside* the chat view — `a.err` in
  the shell bar is not clickable and has no layer ID. Decide: drop click-to-copy
  (simplest), or keep a page-local error layer (needs a page-owned error
  message type, not `core.ErrMsg`);
- the two-line info band (title/src/git + agent/model/env + right-aligned state
  block) — see §2.2. `StatusItem` cannot do a second line or right alignment as
  written. Options: extend `StatusItem` with an align/row field; or let the chat
  page render the band itself as layer 0 of its layer list (what the old code
  does) and accept a redundant shell status bar; or move the session band to the
  header's right side. **Recommend the page-renders-it option** for phase 3 — it
  is a straight port of `renderChatStatus()` and does not touch `core`.
- `alerts` toast bottom-right, drawn over the *composed* frame
  (`m.alerts.Render(comp.Render())`). The shell's `View` has no post-compose
  hook. Options: (a) shell gains an optional overlay/notification layer
  contributed by modules (natural extension of `LayerContributor` at module
  level: `ModuleLayers()`); (b) the page draws the toast inside its own area —
  wrong position once chrome exists; (c) drop the toast and use the status
  message slot. Recommend (a) if copy feedback matters, else (c) for phase 3 and
  revisit.

### 3.5 CLI options, session creation, and “constructors do no I/O”

`pkg/agent/cmd/chat.go` today:

1. builds runtimes with `commonStart`,
2. `tui.InitialModel(R, AR, "chat", &ChatOptions{Agent, Model, Env, Src})`,
3. `m.SetProgram(p)`,
4. `m.RequestSessionLoad(cflags.Sid)` **or** `m.CreateSession()` — the latter
   performs `common.SessionCreate` before `Run`.

New rules: page factories do no I/O (`core.PageFactory`), the shell's `New` does
no I/O, and the composition root constructs modules from services. So the CLI
must translate into **route params and a command**:

- existing session: `veg agent ... sid` → initial route
  `agent/sessions/<sid>/chat`; the chat page's `Init` issues `GetSession` (and
  the store subscribes).
- new session from options (`--agent --model --env --src`): needs a create step.
  Two shapes:
  - a route that means “create then chat”, e.g. `agent/new/chat` with the option
    set carried as module config (`State.createDefaults`) set by the composition
    root before `Run`, whose `Init` calls `CreateSession` and then emits
    `core.GoTo(RouteChat, {sid})`;
  - or keep today's UX: the composition root exposes a *pre-`Run` command* that
    the CLI sends through `p.Send` — i.e. the CLI does `p.Send(createSessionMsg{...})`
    instead of calling a method on the model. That is a message rather than a
    SetProgram-shaped reach-back, so it fits the rules, but it means the `tea.Program`
    exists in `pkg/agent/cmd` rather than in `pkg/tui/app.go`.

Either way, `ChatOptions` needs a home. Recommend: the agent module takes an
options struct at construction (`agent.Module(svc, agent.Options{...})`) and
routes carry only what identifies a session. `$chat`, `$agent` etc. then read
and write through the store, not through the root's fields.

Also note: `veg chat` currently creates a session when `--sid` is absent and
errors out if creation fails *before* the TUI starts. Under the new flow the
same error becomes a status-bar error inside the TUI. That is a behaviour change
worth being deliberate about.

### 3.6 Virtual cursor contract

Old chat: `ta.SetVirtualCursor(false)` and `root.View` adds
`c.Y += headerH + l.GetY() + 1 // +1 for the input's top border`. New chat pins
the opposite: `chat_cursor_test.go` asserts a focused page reports the input
layer with a **nil hardware cursor** and that the caret is drawn into the
content, and its comment warns the offsets would be wrong with
`SetVirtualCursor(false)` because `renderInput` adds a border and padding.

Decision needed. The new positions are correct as long as the caret is virtual.
If the port wants a real hardware cursor (old behaviour, needed for IME and for
select-all/copy visual fidelity), the `Cursor()` implementation must subtract
`renderInput`'s border+padding, the shell's `Offsets` path already adds the
layer position, and `chat_cursor_test.go` must be flipped. Recommendation: keep
virtual for phase 3 (less code, contract already tested), file a follow-up.

### 3.7 Theme: the old colors are package globals and 256-color literals

`views/styles.go` holds ~40 `var ... lipgloss.Style` built from ansi-256 numbers
and a CUE tree (`pkg/config.ChatTheme`, `tui.theme.agent.chat`), mutated by
`applyTheme(isDark)`. `components/messages/styles.go` has its own fixed
`colorStyle(n)` globals. None of that may survive: `core.Theme` is immutable,
`deps_test.go` forbids CUE in `core`/`components`, and light/dark must go through
`lipgloss.LightDark`.

Plan: add the semantic set the chat needs to `core.Theme` only where it is
actually common (e.g. `Rail`, `Tool`, `Thought` are arguably chat-only). Better:
keep `core.Theme` as-is and give the agent module its own `agent.Palette`
struct built from `isDark` in one function, threaded through its pages the same
way `core.Theme` is (`SetTheme` on `PaletteReceiver`, or derive
`agent.PaletteFrom(t core.Theme)` — the first avoids stuttering names, the
second avoids a second theme push). Recommendation: `agent.Palette` derived in
one `NewPalette(isDark bool)` and rebuilt whenever `SetTheme` is called on an
agent page, whose implementation calls `SetTheme` on its sub-components. The
CUE-driven `config.ChatTheme` should either be dropped in favour of the palette
or decoded once at construction and mapped into it. Note the existing `core/theme_test.go`
pattern: assert that rendered output differs between light and dark.

---

## 4. The transcript: the biggest single piece

`components/messages` (1634 lines) is generic in spirit — a pure formatter over
events — but typed on ADK: `*session.Event`, `genai.Part`, `Actions.StateDelta`.
`Session` already retains `Message` children by event identity and caches a
signature; that is 80% of report C §4.1's “event-keyed cached rendering”.

Three choices for where it lands:

1. **As-is inside the module**: move to
   `pkg/tui/modules/agent/transcript/` unchanged (imports ADK, `pkg/agent/cmd/tui/utils`,
   `charm.land/glamour/v2`). Fastest; the module importing `pkg/agent/...` is
   allowed by `deps_test.go` (only cross-module imports are banned).
2. **Generic transcript component over an itemized read model**: define
   `core`-level-free but ADK-free `transcript.Item{Key, Kind, Source}` and
   `RenderedItem{Key, Lines, SourceSpans}` in `components/transcript`, with
   per-item renderers contributed as a registry by the module. Aligns with report
   C §4.1 and with a future VS Code/web frontend; costs the conversion layer now
   and forces `glamour` onto the `deps_test.go` allow list.
3. **Middle**: move it to `components/transcript` but keep it event-typed behind
   a local `Event` interface the module adapts ADK into.

Recommendation: **1 now, 2 later**. Do not block the port on the read-model
design; do leave the boundary in one file (`transcript.Adapter` or
`module/adapter.go` converting `session.Event` → renderer input) so step 2 is a
move rather than a rewrite.

Concrete things to fix while moving it, per the report C §2.4 findings:

- Rendering is currently whole-history: `updateMessagesFromEvents()` resets the
  selection, joins all messages, `SetContent`. Per-message info lines recompute
  turns by scanning from 0 to the message index (quadratic). At minimum, move
  the turn count to the store (computed once per batch) and pass it in
  `SessionContext`; `messageSummaries` already does this outside the message
  loop.
- `Session.UserPromptTextAt` and the selection both assume “one rendered row =
  one content line” and the double-click path uses `relY` against
  `viewport.YOffset()`. Keep the pre-wrapped content and `SoftWrap` off; the
  existing comment explains why re-wrapping with a Width style duplicates inline
  glyphs.
- `glamour` renderer caching (in `text.go` there is a `markdownRendererEntry`
  cache keyed by width — check it is invalidated on width change and is not
  built per call). `glamour` is not on `deps_test.go`'s allow list today.
- Selection (`utils/selection.go`) is generic → move to `components/selection`.
  It is already clipboard-indirected (`WriteClipboard` var) — that pattern is
  what keeps clipboard tests hermetic; keep it, and do not convert it to a
  direct `clipboard.WriteAll` call.
- `Cost func(eventID string) string` / `Processing` / `Spinner` closures in
  `Deps` are the right shape: they keep the store out of the renderer. Keep
  them, but build them from the store in one place instead of `msgDeps()`.

---

## 5. Target layout

```text
pkg/tui/
  core/                          (changes)
    module.go                    + optional module Update/Handler contract (§3.1)
    keymap.go                    ctrl+c gated on focused editor (§3.3)
    theme.go                     only if the chat band joins the status bar (§3.4)
  shell/
    app.go                       forward non-user msgs to module handlers (§3.1)
    app_test.go / shell_contract_test.go   + the new contract tests
  components/
    alerts/                      move from pkg/agent/cmd/tui/components/alerts
    selection/                   move from .../utils/selection.go
    dialogs/
      list.go, list_spec.go      agents/envs pickers (already there)
      models.go                  table dialog with metadata + current highlight
      help.go
  modules/
    agent/
      types.go                   DTOs; add ctx/error (phase 2) and a real Service
      store.go                   keyed session store: snapshots, streams, queue,
                                 stats, costs, git/env caches, revisions (§6)
      local.go                   adapter over pkg/agent/... + common
      adapters.go                session.Event -> transcript input (§4)
      sessions.go                port of views/list.go (sort, filter, delete)
      chat.go                    port of views/chat.go
      info.go                    port of views/info.go tabs
      transcript/                moved components/messages
      costs.go, gitinfo.go, stream.go
      palette.go                 agent.Palette + NewPalette(isDark)
      keymap.go, selection glue
      help.go                    structured sections replacing HelpText prose
  app.go                         composition: agent.Module(service, Options{...})
```

Import direction is preserved: `modules/agent` may import `pkg/agent/...`,
`core`/`components` still cannot (`deps_test.go`). Two additions to the
`allowedPrefixes` list will be needed if `transcript`/`selection` land in
`components`: `charm.land/glamour/v2` (and `atotto/clipboard` is already there).
Make those deliberate, not incidental.

---

## 6. The keyed store (what replaces the root's session fields)

Old root fields → store, keyed by `SessionID`:

| Old root field | Store field |
|---|---|
| `session`, `asession`, `currSid` | `Snapshot session.Session`, `Session *common.Session` |
| `streamingEvents`, `streamingOrder` | `Stream{partials map[string]*session.Event, order []string}` |
| `sessionLatestUsage`, `sessionTotalUsage`, `sessionWorkDuration`, `sessionLastEvent`, `sessionTurns`, `sessionEvents` | `Stats` |
| `costRates`, `totalCost`, `eventCosts`, `turnCosts`, `contextWindow`, `modelFetchSeen` | `Costs` (or derived inside `Stats` recompute) |
| `queueCount`, `activePromptID` | `Queue` |
| `promptSub`, `promptSubSid` | `Subscription` (store-owned, disposed on evict/close) |
| `sessionRevision`, `sessionLoadPending`, `sessionLoadAgain`, `queueRevision` | `Revision`, plus the coalescing flags next to the subscription |
| `envStatsCache/Pending/Queried`, `gitStats*`, `gitInfoTextCache`, `turnTextCache` | `EnvStats` (env-keyed, shared across sessions — its own map) |
| `currAgent/Model/EnvName/Dir/Preset/Title` | session state, read from `session.State()` + a small `pending` set for unsaved option overrides |
| `transcript *messages.Session` | per-session transcript cache, created on first chat render |

Global (module-level, not per-session): the service handle, model metadata cache
(`AR.GetModelInfos()` wrapper), the options from `ChatOptions`, `alerts`.

The store must be readable from `View`/`Layers` (so `StatusItem` closures and
page renderers can read it) and writable only from `Update` (via the module
handler from §3.1 and from page `Update`). Nothing in the store calls the
service directly — those are commands. That is what makes the port testable:
the mock `Service` already in `modules/agent/mock.go` plus a fake subscription
channel covers the whole async path.

---

## 7. Phased plan

Each phase leaves `pkg/tui` green, and phase 6 is the only one that deletes the
old tree.

### Phase A — shell contract work (no agent code moves)

1. Module message handler contract (§3.1) + contract test: a message reaches the
   handler on a non-owning route; the active page does not see it.
2. `ctrl+c` gated on focused editor + tests (§3.3).
3. A tick-owned-by-a-page test: page `Init` returns `tea.Every`; `-race` clean
   with a `WithoutRenderer` run over ~50 ticks.
4. Decide §3.4 (chat info band + alerts) and §3.6 (virtual cursor) in writing.

### Phase B — service + store (phase 2 of report C)

1. `Service` gets `context`, errors, and the operations the pages need:
   `ListSessions`, `GetSession`, `CreateSession`, `DeleteSession`,
   `PutState`, `SubmitPrompt`, `InterruptPrompt`, `QueueState`,
   `Subscribe(sid) (Subscription, error)`, plus `Agents()`, `Models()`,
   `Environs()`, `ModelInfo(name)`.
2. `store.go` with the per-session projection table above, revision guards,
   subscription lifecycle, and a dispose path.
3. `local.go` adapter over `common.*` and `AR.*`; keep the mock for tests.
4. Tests: store unit tests with a fake channel (stale revision dropped, stream
   partial merge, interrupt clears, dispose closes the channel); `-race`.

### Phase C — move the leaf packages

1. `components/alerts`, `components/selection` (rename `utils` bits as needed).
2. `modules/agent/transcript` (moved `components/messages`) + `adapters.go`.
3. `modules/agent/{costs,gitinfo,stream,history}` converted from `*Model`
   methods to store functions; add `palette.go`.
4. Add the two `deps_test.go` allow-list entries, deliberately.
5. Tests: `renderMessages`-equivalents over fixtures (markdown, user/agent
   text, function call/response, unicode, thinking, each tool renderer at
   compact/preview/full); cost math; partial-event merge; user-prompt row
   mapping (double-click copy regression).

### Phase D — pages, one route at a time

Order: sessions → info → chat. Each page: `Route/Title/Init`, `Layers`,
`KeyBindings`, `HelpSections`, `HandleMouse`, `SuspendFocus`, `SetTheme`,
`EditorFocused` where relevant; replace every `m.root.*` call with a `core.GoTo`
or a module message. Golden add/refresh per page at 60/80/120.

- **sessions**: sort + filter input, `D` delete through the store, refresh, click
  mapping kept from the new `sessions_click_test.go` (the table header/border
  math there is already fixed and tested — do not regress it to the old
  `table.Model`).
- **info**: tab set merged (`summary/info`, `messages/msgs`, `state`, `usage`,
  `files` placeholder), selection, `c` → chat via `GoTo`.
- **chat**: transcript layer, input layer, info band layer, optional local
  status/error layers; `$` command parsing moved into a module function taking
  the store (not a page method) so `sessions`/`info` can reuse it; send = submit
  command + optimistic state; `esc` blur then `GoTo(sessions)`; keys per §3.3;
  `ctrl+o`/`ctrl+T` verbosity re-render; follow-bottom slack preserved.

### Phase E — dialogs, help, CLI wiring

1. Agents/envs → `dialogs.ListSpec`; models → table dialog component; both
   report `ChooseDialogMsg` and apply in the spec's `Select` (which runs in
   shell `Update` — do **not** persist via `SessionStatePut` inside a command
   from the closure; return the store write command from `Select` instead).
2. Help: convert each page's `HelpText()` prose to `core.BindingsSection`s and
   keep a `ProseSection` only for the `$` command list. Folded at open time via
   `HelpContributor`.
3. CLI: `veg agent`/`veg chat` translate flags to a route (+ module options)
   per §3.5; `pkg/agent/cmd/tui` becomes a thin thunk or is removed; `veg tui`
   and `veg agent` share one `Program` setup in the composition root.

### Phase F — delete the old tree

Only after: navigation, streaming, queue, dialogs, forced-colour goldens, and
multi-session tests pass against the new tree. Keep the old `zzz_*_test.go`
files as a checklist of behaviours until each has a new-tree equivalent; they
encode real regressions (agent bar, batched status, box tail, copy click,
create session, history, render helpers, review regressions, settled call,
status placement, stream, stream history, toolcall width).

---

## 8. Test plan (what the port must not lose)

The new tree's four layers already exist; the port adds fixtures:

| Layer | Port coverage |
|---|---|
| L0 pure model | `$` command table (each verb, missing args, unknown verb, multi-line block); preset lookup; cost math; partial merge; `UserPromptTextAt`; key conflict table per page (`ctrl+c` copy vs quit, `ctrl+a` select-all vs agents, `esc` blur vs leave); `Session.UserPromptTextAt` row mapping |
| L1 goldens | every route × 60/80/120 with fixture-content assertions (the existing `goldenContains` guard); chat with markdown, tools at 3 verbosities, a streaming partial, an error; empty session; session list sorted two ways |
| L2 headless | create → chat → send → events arrive → status updates → interrupt; navigate away mid-stream and return (store retained the events); resize during a stream; dialog open/close restores draft |
| L3 async | fake subscription channel: ordering, revision-drop, dispose closes channel, `-race`; no `SetProgram` anywhere (a grep test is cheap) |
| imports | `deps_test.go` still green; the only new allowances are the deliberate ones |

Determinism notes carried over from `tui-test-validation.md` §8: fix timestamps in
fixtures (the old tree formats `LastUpdateTime().Local()` — the new mock uses
string timestamps for exactly this reason, keep that), no `t.Parallel` for tests
that touch package-level anything (which the port is removing), and control the
300 ms tick the way `headless_test.go` disables `Init`.

---

## 9. Decisions to make before starting

1. **Module message handler** — accept the new `core` contract (§3.1)? Which
   shape: `Handle(tea.Msg) (bool, tea.Cmd)` vs a plain `Update`?
2. **Subscription delivery** — self-re-issuing `tea.Cmd` reading a channel, with
   coalescing where? (§3.2) This also settles finding 10.
3. **Chat status band and header** — three bands, page-rendered band, or status
   items? (§2.2, §3.4)
4. **Alerts** — module overlay layers in the shell, shell notification API, or
   drop to the status slot? (§3.4)
5. **Hardware cursor** — keep virtual, or flip `chat_cursor_test.go` and fix the
   offset math? (§3.6)
6. **`ChatOptions` and session creation from flags** — module options + a
   create route, or the CLI sending a create message through `p.Send`? (§3.5)
7. **Transcript boundary** — ADK-typed inside the module now, generic read model
   later; or generic now? (§4)
8. **`config.ChatTheme` (CUE)** — keep as the source of the palette, or drop in
   favour of `agent.Palette`? (§3.7)
9. **Behaviour changes to accept explicitly**: creating a session no longer fails
   before the TUI starts; leaving chat no longer clears session state (the store
   retains it); dialogs from chat require blurring the draft first (same as
   today, but now enforced by the shell).

---

## 10. Rough shape of the change

| Area | New/changed lines (order of magnitude) |
|---|---:|
| `core` + `shell` contract work | ~150 + tests |
| store + service adapter + local adapter | ~700 |
| transcript move + adapter + cache fixes | ~1700 moved, ~200 changed |
| pages (chat/list/info) | ~1200 new, ~900 deleted from old |
| dialogs, help, palette | ~400 |
| CLI wiring + composition root | ~150 |
| tests | ~800 |

The port is mostly deletion of `views/root.go`'s shell/plumbing half plus a
mechanical move of the renderers. The parts that are genuinely new work are the
store, the subscription pattern, and the one `core` contract that lets a module
hear messages while it is not on screen.
