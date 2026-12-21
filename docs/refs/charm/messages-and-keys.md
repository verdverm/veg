# Messages, Keys, Mouse, and Input

Source of truth: `.extern/charm/bubbletea/{key.go,mouse.go,paste.go,focus.go,
options.go}` (v2.2.0).

## `Msg` is anything

`Msg = uv.Event`; any Go type can be a message. Keys, mouse, resize, timers,
and command results are all just messages that `Update` type-switches on.

## Keys

- `tea.KeyMsg` is an **interface** (presses *and* releases). Ordinary handling:
  `case tea.KeyPressMsg:`.
- Field mapping from v1: `Type` → `Code` (rune), `Runes` → `Text` (string),
  `Alt` → `Mod` (`msg.Mod.Contains(tea.ModAlt)`). `KeyRune` → check
  `len(msg.Text) > 0`.
- **Space**: `msg.String()` returns `"space"`, not `" "`. `Code` is `' '` and
  `Text` is `" "`. Any `case " ":` or `key.WithKeys(" ")` silently never fires.
- Ctrl+key: `msg.String() == "ctrl+c"` or `msg.Code == 'c' &&
  msg.Mod == tea.ModCtrl`.
- New fields: `ShiftedCode`, `BaseCode` (US PC-101 for international layouts),
  `IsRepeat` (auto-repeat), `Keystroke()` (modifier-explicit string).
- Releases: `tea.KeyReleaseMsg` (requires keyboard enhancement reporting).
- Debug raw keys with `examples/print-key`.

Keyboard enhancements: set `view.KeyboardEnhancements.ReportEventTypes` (key
repeat/release), `ReportAlternateKeys`, `ReportAllKeysAsEscapeCodes`; the
terminal replies with `KeyboardEnhancementsMsg`. Shift+enter and friends need
basic disambiguation, which Bubble Tea requests by default.

## Mouse

`tea.MouseMsg` is an interface; match the concrete types:

```go
case tea.MouseClickMsg:   // msg.Button == tea.MouseLeft
case tea.MouseReleaseMsg: // pair clicks with releases by button
case tea.MouseWheelMsg:   // scroll; viewport handles natively
case tea.MouseMotionMsg:  // hover / drag (with button held per docs)
```

- Data via `msg.Mouse()` → `tea.Mouse{X, Y, Button, Mod}` (screen coordinates).
- Buttons: `MouseLeft`, `MouseRight`, `MouseMiddle`, `MouseWheelUp/Down/Left/Right`
  (renamed from `MouseButton*`).
- Enable reporting with `view.MouseMode` (`CellMotion` for wheel + clicks,
  `AllMotion` adds hover/drag).
- Routing pointer events to the component under the pointer: `view.OnMouse` +
  `lipgloss.Compositor.Hit` (see [lipgloss.md](lipgloss.md)). `OnMouse` runs
  against the last rendered frame and converts raw events into an addressed
  message — the `clickable` example defines a local `LayerHitMsg{ID, Mouse}`
  for this; an app adds whatever coordinates its own routing needs.
- Bubbles coverage: viewport handles wheel natively; table/textarea do not —
  synthesize key presses for them.

## Paste

Bracketed paste is **on by default**. Paste is not a key event:

```go
case tea.PasteMsg:       m.text += msg.Content
case tea.PasteStartMsg:  // bracket opened
case tea.PasteEndMsg:    // bracket closed
```

`DisableBracketedPasteMode` on the view turns it off. Apps must route
`PasteMsg` to the focused input themselves (bubbles inputs handle it only if
the message reaches their `Update`); decide the behavior for blurred and
modal states explicitly, and test all of them.

## Focus

`view.ReportFocus = true` enables `FocusMsg` / `BlurMsg` when the terminal
window gains/loses focus (not component focus — that is your app's state).
Support varies; tmux needs focus reporting enabled.

## Window & environment messages

| Message | Meaning |
|---|---|
| `tea.WindowSizeMsg{Width, Height}` | terminal resized (also injected once at start). Never cache stale sizes; propagate to every sized component every time |
| `tea.BackgroundColorMsg` | terminal background query result; `.IsDark()` drives theming (see [lipgloss.md](lipgloss.md)) |
| `tea.FocusMsg` / `tea.BlurMsg` | terminal focus |
| `tea.KeyboardEnhancementsMsg` | which requested enhancements the terminal supports |
| `tea.SuspendMsg` / `tea.ResumeMsg` | ctrl+z suspend lifecycle |
| `tea.InterruptMsg` | SIGINT |
| `tea.QuitMsg` | program quitting |
| `tea.ExecMsg` | `ExecProcess` handoff |

Request with commands: `tea.RequestWindowSize` (note: v1 `tea.WindowSize()` is
renamed and now a message-returning command), `tea.RequestBackgroundColor`.

## Timers

- `tea.Tick(d, fn)` — tick every interval (drifts with processing).
- `tea.Every(d, fn)` — aligned to wall-clock intervals, skips missed ticks.
- Spinners run on their own `spinner.Tick` messages — forward them only to the
  spinner; do not let spinner ticks trigger expensive full-view recomputation.

## Ordering guarantees

- `tea.Sequence(cmds...)` — ordered execution.
- `tea.Batch(cmds...)` — concurrent; message arrival order is **not**
  deterministic. Tests must not assume batched results arrive in order.
- A single `p.Send` per message; the loop processes one message at a time.
