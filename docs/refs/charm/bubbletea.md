# Bubble Tea v2 — The Runtime

Source of truth: `.extern/charm/bubbletea/` (v2.2.0). Import as
`tea "charm.land/bubbletea/v2"`.

## The Model contract

```go
type Model interface {
    Init() Cmd
    Update(Msg) (Model, Cmd)
    View() View          // v2: returns a struct, NOT a string
}
type Cmd func() tea.Msg
type Msg = uv.Event // ultraviolet event; any type is a message
```

- `Init` runs once when the program starts; return the first command(s) or nil.
- `Update` is the only place state changes. Type-switch on the message.
- `View` is called after every `Update` to render the frame.

The framework deliberately provides nothing above this contract: routing,
pages, dialogs, and app structure are application concerns (see
[tui-architecture.md](tui-architecture.md)).

## `tea.View` — the declarative frame

`View()` returns a `tea.View`. The struct declares the entire terminal-feature
surface for the frame; the renderer reconciles it. There are no imperative
alt-screen/mouse/cursor commands or program options for these — they were
removed in v2.

| Field | Purpose |
|---|---|
| `Content` | rendered styled string (`tea.NewView(s)` or `v.SetContent(s)`) |
| `AltScreen` | alternate screen buffer |
| `MouseMode` | `MouseModeNone` / `MouseModeCellMotion` / `MouseModeAllMotion` |
| `OnMouse` | `func(MouseMsg) Cmd` hit-test hook, invoked against the **last rendered frame** |
| `Cursor` | `*tea.Cursor` (position/shape/blink) or nil to hide the hardware cursor |
| `WindowTitle` | terminal window title |
| `ForegroundColor` / `BackgroundColor` | terminal chrome colors |
| `ReportFocus` | deliver `FocusMsg`/`BlurMsg` |
| `DisableBracketedPasteMode` | bracketed paste is ON by default |
| `KeyboardEnhancements` | request key repeat/release/alternate keys (Kitty protocol etc.) |
| `ProgressBar` | native terminal progress bar |
| `ProgramStatus` | OSC 7501 working/waiting/done/error status |
| `ProgramResume` | OSC 7577 resume hint after terminal restart |

Minimal full-window program:

```go
func (m model) View() tea.View {
    v := tea.NewView(m.content())
    v.AltScreen = true
    v.MouseMode = tea.MouseModeCellMotion
    return v
}
```

## Program lifecycle

```go
p := tea.NewProgram(model{}, opts...)
finalModel, err := p.Run()
```

- `Run` blocks until quit and returns the **final model** — assert on that in
  tests rather than poking the model concurrently.
- `p.Send(msg)` injects a message into the loop. Safe from any goroutine;
  before `Run` it blocks until the program starts (send from a goroutine),
  after termination it is a no-op.
- `p.Quit()` is safe before start and after exit.
- Quit paths: `tea.Quit` command, `ctrl+c` (delivered as a key unless filtered),
  `InterruptMsg` (SIGINT), kill. Errors surfaced by `Run`:
  `ErrProgramPanic`, `ErrProgramKilled`, `ErrInterrupted`.
- Every `Cmd` returned from `Init`/`Update` executes in its own goroutine.
  Blocking I/O in a normal command is fine; blocking in `Update` is not.

Useful program options (non-view ones):

- `WithContext(ctx)` — bind the run to a context (timeouts, cancellation).
- `WithInput(r io.Reader)` / `WithInput(nil)` — feed input or disable it
  entirely (nil also skips startup terminal probes — see [testing.md](testing.md)).
- `WithOutput(w)` — capture output.
- `WithWindowSize(w, h)`, `WithColorProfile(p)`, `WithEnvironment(env)` —
  deterministic size/color/env (testing, embedded).
- `WithFPS(n)`, `WithoutRenderer()`, `WithoutSignalHandler()`, `WithFilter(fn)`.
- `WithFilter` lets you observe, rewrite, or suppress messages before `Update`
  — useful for logging and for swallowing `tea.Quit` in tests.

## Commands

```go
type checkServerCmd struct{}
func checkServer() tea.Msg {
    res, err := http.Get(url)
    if err != nil { return errMsg{err} }
    return statusMsg(res.StatusCode)
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
    switch msg := msg.(type) {
    case statusMsg: ...
    case errMsg: ...
    }
}
```

Composition helpers:

- `tea.Batch(cmds...)` — run concurrently; **no ordering guarantee** for the
  resulting messages. Never write tests that assume batched results arrive in
  order.
- `tea.Sequence(cmds...)` — run in order, each starting after the previous
  completes.
- `tea.Tick(d, fn)` — periodic tick messages.
- `tea.Every(d, fn)` — aligned ticks (misses skipped, one per interval).
- `tea.RequestWindowSize`, `tea.RequestBackgroundColor` — ask the terminal,
  receive `WindowSizeMsg` / `BackgroundColorMsg`.
- `tea.Suspend` / `ResumeMsg` — hand the terminal back (ctrl+z handling).

`tea.ExecProcess(cmd, fn)` is the exception: it releases the terminal to an
interactive child process (editors, pagers), blocking the event loop by design,
then restores it.

## External goroutines

Background work (subscriptions, websockets, file watchers) must not touch the
model. The pattern:

1. Start the goroutine from a `Cmd` (or before `Run`, holding `*tea.Program`).
2. The goroutine forwards events with `p.Send(appMsg{...})`.
3. Batch/throttle in the goroutine (e.g. buffered channel + ticker flush)
   rather than flooding the event loop.
4. Tag async results with a revision or ID so `Update` can drop stale ones.

## Debugging

- `tea.LogToFile("debug.log", "debug")` before `Run`; log there, `tail -f` it.
  Never log to stdout — the TUI owns it.
- Delve headless: `dlv debug --headless --api-version=2 --listen=127.0.0.1:43000 .`
  then connect from another terminal.
- `examples/print-key` prints raw key events; invaluable for keymap work.

## Examples worth reading

In `.extern/charm/bubbletea/examples/`:

| Example | Teaches |
|---|---|
| `clickable` | layers + `OnMouse` hit routing, drag, hover, click/release pairing — **the** reference for pointer apps |
| `composable-views` | parent model forwarding to child models, focus switching |
| `tabs` / `views` | view-state switching |
| `split-editors`, `textinputs` | multiple inputs, focus management |
| `send-msg` | external goroutine → `p.Send` |
| `http` | commands doing I/O with status/error messages |
| `exec` | `ExecProcess` for child programs |
| `suspend` | suspend/resume lifecycle |
| `tui-daemon-combo` | TUI + daemon mode via `WithoutRenderer` |
| `glamour`, `pager`, `table`, `textarea` | component integration |

No example implements multi-page routing or a command palette — that layer is
yours (see [tui-architecture.md](tui-architecture.md)).

## WebAssembly notes

Programs build for `GOOS=js` and `GOOS=wasip1`. No TTY/raw mode; size comes
from `COLUMNS`/`LINES` (80x24 default), the host must send `WindowSizeMsg`.
Under wasmtime in a real terminal, wrap in `stty raw -echo; ...; stty sane`.
