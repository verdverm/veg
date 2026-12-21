# TUI test and validation without running the TUI

> Moved out of `docs/refs/charm/` (veg research is not a dependency reference).
> Written before the `pkg/tui` port: references below to `pkg/agent/cmd/tui`
> (`common.SessionList`, `applyTheme`, `renderMessages`, `InitialModel`) are
> historical. The same techniques now live in `pkg/tui`: same-package headless
> runs in `headless_test.go`, `cmdtest` for resolving command chains, and
> `goldentest` for normalized view-content goldens.

Research into testing and validating the veg TUI without launching an
interactive terminal. Findings are based on the Charm source trees under
`.extern/charm/`: Bubble Tea v2.2.0, Bubbles v2.2.2, Lip Gloss v2.1.1,
and Glamour v2.0.1. These match the `charm.land/...` versions used by veg.

## TL;DR

Bubble Tea v2 has first-class headless testing support. An external `teatest`
package is not required. Use four complementary layers:

1. **Pure model tests** - call `Update` with synthetic messages and assert on
   state. Do not start a program for routing, focus, dialog, and resize tests.
2. **View-content golden tests** - compare `m.View().Content`, usually after
   `ansi.Strip`, for layout and composition regressions.
3. **Headless program tests** - run the real event loop with `WithInput(nil)`,
   `WithOutput`, `WithWindowSize`, and a fixed color profile. Inject ordered
   messages with `p.Send`, quit explicitly, and assert on the returned model.
4. **Terminal-byte golden tests** - use the same headless program but compare
   the captured output bytes with `golden.RequireEqual`. Keep a small number of
   these for renderer integration; they are more brittle than view-content
   goldens.

The main prerequisite is a narrow session-service seam in the veg TUI. The
session list currently reads through `common.SessionList` during construction,
so `InitialModel(nil, nil, "list")` is not a valid view-only test fixture.
Stubbing `aruntime.Runtime` alone is also insufficient because session
operations are direct package-level calls.

## 1. What the Charm repositories demonstrate

| Upstream source | Pattern worth copying |
| --- | --- |
| `bubbletea/tea_test.go` | `WithInput` + `WithOutput`, timeout contexts, final-model assertions, and `WithoutRenderer` logic runs |
| `bubbletea/screen_test.go` | Fixed size/environment/profile, ordered command sequences, and golden terminal output |
| `bubbletea/quit_lifecycle_test.go` | Channel-based synchronization instead of sleeps; pre-run `Send` behavior and bounded waits |
| `bubbletea/tty_test.go` | Non-TTY output gets size 0x0 unless `WithWindowSize` is set explicitly |
| `bubbletea/cursed_renderer_test.go` | Renderer-only tests against a `bytes.Buffer` for low-level repaint behavior |
| `bubbles/textarea/textarea_test.go` | Large direct-`Update` suites and synthetic `tea.KeyPressMsg` values |
| `bubbles/table/table_test.go` | Direct component rendering, `ansi.Strip`, CRLF normalization, and content goldens |
| `bubbles/help/help_test.go` | Golden coverage at several fixed widths |
| `bubbles/viewport/viewport_test.go` | Named subtest goldens for multiple scroll states |
| `lipgloss/tree/tree_test.go` | Golden rendering without a Bubble Tea program |
| `glamour/glamour_test.go` | Markdown rendering with explicit styles and wrap widths |

The dominant pattern is direct model testing plus content assertions. Full
terminal-byte goldens are concentrated in Bubble Tea's renderer tests; they
are not the default way components test behavior.

## 2. Bubble Tea v2 headless controls

`charm.land/bubbletea/v2` exposes these testing-relevant options in
`.extern/charm/bubbletea/options.go`:

| Option | Test purpose |
| --- | --- |
| `WithContext(ctx)` | Bound a stuck run with a timeout or cancellation |
| `WithInput(io.Reader)` | Feed encoded terminal input; use `nil` to disable input entirely |
| `WithOutput(io.Writer)` | Capture output in a `bytes.Buffer`, or use `io.Discard` |
| `WithWindowSize(w, h)` | Deliver a deterministic initial `WindowSizeMsg` even with non-TTY output |
| `WithColorProfile(p)` | Fix color output independently of CI and the host terminal |
| `WithEnvironment(env)` | Fix `TERM` and other renderer environment inputs |
| `WithFPS(n)` | Limit renderer ticker interference in terminal-byte goldens |
| `WithoutRenderer()` | Exercise `Init`, `Update`, and commands without frame rendering |
| `WithoutSignalHandler()` / `WithoutSignals()` | Keep test programs away from process signal handling |
| `WithFilter(fn)` | Observe, rewrite, or suppress messages before model updates |

Relevant runtime behavior:

- `p.Send(msg)` injects a message into the update loop. Before `Run`, it blocks
  until the program starts; after termination, it is a no-op. Call it from a
  goroutine when sending before `Run`.
- `Run` returns the final model. Assert on that value after `Run` returns,
  rather than reading mutable model fields concurrently with the event loop.
- `p.Quit()` is safe before start and after exit. `p.Send(tea.Quit())` is useful
  when it must follow an ordered series of injected messages.
- `p.Wait()` waits for shutdown completion when `Run` itself is in a goroutine.
- `tea.Sequence` executes commands in order. `tea.Batch` executes commands
  concurrently and provides no result ordering guarantee. Do not write tests
  that assume batched results arrive deterministically.
- A disabled renderer does not make `View().Content` available as terminal
  output. Use the returned model and call `View` explicitly when content must
  be checked after a `WithoutRenderer` run.

### Input choice matters

There are two distinct ways to drive keys:

- `p.Send(tea.KeyPressMsg{...})` constructs semantic key events directly. This
  is preferred for veg workflow tests because it exercises key routing without
  depending on terminal escape-sequence encoding.
- `WithInput(bytes.NewBufferString(...))` tests input decoding as well as model
  behavior. Reserve this for a small number of input-integration cases.

`WithInput(nil)` is the best default for message-driven tests. Bubble Tea skips
startup probes and commands expecting terminal replies when input is disabled,
including `RequestBackgroundColor`. This matters for veg because root `Init`
returns `tea.Batch(m.runTick(), tea.RequestBackgroundColor)`: a headless test
must deliberately handle both the recurring tick and the background-color
request.

## 3. Two different golden tests

### 3.1 View-content goldens: preferred for veg

Bubble Tea v2 models return `tea.View`, not a string. The rendered text is in
`View().Content`; `tea.View` does not provide the old `View.String()` API.
Other fields such as `AltScreen`, cursor state, and mouse modes are renderer
metadata.

```go
func TestChatEmptyView(t *testing.T) {
    m, err := InitialModel(nil, nil, "chat")
    if err != nil {
        t.Fatal(err)
    }

    next, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
    m = next.(*Model)

    content := ansi.Strip(m.View().Content)
    content = strings.ReplaceAll(content, "\r\n", "\n")
    golden.RequireEqual(t, []byte(content))
}
```

This chat fixture does not touch the runtimes during construction. The list
fixture currently does and requires the service seam described below.

Use `ansi.Strip` for content-focused goldens, following the Bubbles table,
help, tree, and textarea tests. Keep a few styled-content goldens only when
color itself is the behavior under test. Use `ansi.StringWidth` for width
assertions so ANSI sequences do not distort measured cell widths.

### 3.2 Terminal-output goldens: use selectively

Bubble Tea's `TestViewModel` is the canonical full-program output test:

```go
var out bytes.Buffer
p := tea.NewProgram(m,
    tea.WithFPS(1),
    tea.WithWindowSize(80, 24),
    tea.WithColorProfile(colorprofile.ANSI256),
    tea.WithEnvironment([]string{"TERM=xterm-256color"}),
    tea.WithInput(nil),
    tea.WithOutput(&out),
)
// Send an ordered message sequence, then tea.Quit().
_, err := p.Run()
golden.RequireEqual(t, out.Bytes())
```

These bytes contain terminal control sequences and depend on renderer timing,
alternate-screen behavior, queries, and cleanup. They are valuable for checking
that `AltScreen`, cursor, and repaint metadata reach the renderer, but poor as
the primary assertion for every workflow. Prefer model state plus view-content
goldens unless terminal protocol output is the specific subject.

The shared helper is `github.com/charmbracelet/x/exp/golden`:

- `golden.RequireEqual(t, bytes)` compares against files such as
  `testdata/TestTableAlignment/No_border.golden`.
- `go test -update` updates goldens. Scope updates to the intended package or
  test and review every changed snapshot.
- Bubbles v2.2.2 uses `golden` v0.1.0. Veg currently has it in `go.sum` through
  dependencies but not as a direct `go.mod` requirement; adding tests that
  import it requires adding that direct test dependency.

## 4. Direct model testing is the default

Bubbles' largest suites call `Update` and `View` directly. Veg can do the same
for most behavior, with no goroutines, timers, renderer, or terminal:

```go
func resize(t *testing.T, m *Model, width, height int) *Model {
    t.Helper()
    next, _ := m.Update(tea.WindowSizeMsg{Width: width, Height: height})
    return next.(*Model)
}

func keyPress(code rune, text string) tea.KeyPressMsg {
    return tea.KeyPressMsg{Code: code, Text: text}
}
```

Use explicit special keys such as `tea.KeyEnter`, `tea.KeyEsc`, and
`tea.KeyDown`, and modifiers such as `tea.ModCtrl`, rather than hand-encoded
input bytes.

A direct `Update` call returns a `tea.Cmd`; it does not execute that command.
This is desirable for state-transition tests. Do not blindly invoke arbitrary
returned commands in unit tests: commands may block on I/O, return internal
batch/sequence messages, or start recurring work. Test important command
results through a running headless program or behind an injected function.

High-value direct tests for the current code:

- **Dialog routing** - open each registered dialog, verify its ID, route keys
  to it rather than the underlying view, close with Esc, and restore focus.
- **Root routing** - `ctrl+c` quits, ordinary `q` reaches a focused text input,
  and global versus current-view bindings do not conflict.
- **Focus transitions** - chat textarea focus/blur, list sort-input focus, and
  dialog suspend/restore behavior.
- **Resize behavior** - narrow, normal, and wide `WindowSizeMsg` values; verify
  table, viewport, textarea, and dialog dimensions remain coherent.
- **Pure dialogs** - test `Dialog.Update`, `Dialog.SetSize`, and `Dialog.View`
  directly through a table of dialog fixtures.
- **Message rendering** - feed `renderMessages` fixed session events covering
  Markdown, user/agent text, function calls, function responses, and Unicode.
- **Layout invariants** - assert visible text, line count, and
  `ansi.StringWidth` bounds in addition to selected goldens.

## 5. A veg-shaped headless harness

Keep an unexported helper in `pkg/agent/cmd/tui`, for example in
`headless_test.go` with `package tui`. Same-package tests need access to
unexported messages and model fields. A child `tui/tuitest` package importing
`tui` would create an import cycle if same-package tests also imported it.

Disable recurring startup work in deterministic workflow tests with a small
wrapper rather than sleeping until a tick happens:

```go
type modelWithoutInit struct {
    *Model
}

func (m modelWithoutInit) Init() tea.Cmd { return nil }

func runHeadless(t *testing.T, m *Model, msgs ...tea.Msg) (tea.Model, []byte) {
    t.Helper()
    ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
    defer cancel()

    var out bytes.Buffer
    wrapped := modelWithoutInit{Model: m}
    p := tea.NewProgram(wrapped,
        tea.WithContext(ctx),
        tea.WithInput(nil),
        tea.WithOutput(&out),
        tea.WithWindowSize(80, 24),
        tea.WithColorProfile(colorprofile.Ascii),
        tea.WithEnvironment([]string{"TERM=xterm-256color"}),
        tea.WithFPS(1),
        tea.WithoutSignalHandler(),
    )
    m.SetProgram(p)

    go func() {
        for _, msg := range msgs {
            p.Send(msg)
        }
        p.Send(tea.Quit())
    }()

    final, err := p.Run()
    if err != nil {
        t.Fatal(err)
    }
    return final, out.Bytes()
}
```

This helper is appropriate for ordered, finite workflows. Tests that require
actual `Init` behavior should use a separate helper and explicitly control
`TickMsg` and background-color responses. Do not disable `Init` in a test whose
purpose is to validate initialization.

For asynchronous tests:

- Signal readiness through channels or test messages, not `time.Sleep`.
- Bound every wait with a timeout and make cleanup cancel the context.
- Send the final quit only after the expected state has been observed through
  the event loop.
- Avoid reading `bytes.Buffer` while the renderer may still write to it.
- Run race-enabled tests when the async event wiring is implemented; agent
  callbacks and `Program.Send` are exactly where accidental shared-state access
  would appear.

For logic-only runs, add `WithoutRenderer()` and `WithOutput(io.Discard)`, then
assert on the final model. For terminal-byte goldens, retain the renderer and
compare `out.Bytes()` only after `Run` returns.

## 6. Required test seams in veg

### 6.1 Session operations

Current direct dependencies include:

- `list.go`: `common.SessionList` during `initialSessionsModel` and refresh.
- `root.go`: `common.SessionCreate`, `SessionGet`, `SessionDel`,
  `SessionStatePut`, and `SessionChat`.
- `chat.go`: concrete `*common.Session` channels for events, activity, and
  errors.

Introduce a small interface owned by the TUI package and adapt the existing
`common` functions in production. Test fixtures can then return in-memory ADK
sessions and controlled errors without starting the agent runtime, database,
Dagger, or a model gateway.

Also separate construction from initial loading. `initialSessionsModel` should
be able to construct an empty table without performing I/O; loading sessions
can be an explicit command or injected initial state. This makes empty,
loading, populated, and error views straightforward to test.

### 6.2 Streaming sessions

Prefer a narrow interface for the event/activity streams used by chat rather
than exposing all of `*common.Session` to the model. Controlled channels allow
tests to reproduce:

1. user message accepted;
2. activity started and completed;
3. one or more agent events;
4. `redrawMsg` and session reload;
5. stream completion and stream error.

Ensure event and activity channels are closed in fixtures so listener
goroutines terminate. The activity listener currently calls
`m.root.program.Send` directly, so a test exercising `sendResultMsg` must call
`SetProgram` or use the refactored send path; `sendRedraw`'s nil check alone
does not protect that listener.

### 6.3 Time, environment, and global styles

- Session rows format `LastUpdateTime()` with `.Local()`. Golden fixtures need
  an explicit zone or deterministic normalization, otherwise output can vary
  by host timezone.
- Construct Glamour renderers with explicit style and word-wrap width, as the
  current code already does. Strip ANSI for content goldens.
- `applyTheme` mutates package-level styles. Tests that change themes or global
  renderer state should not use `t.Parallel`; restore global state in cleanup.
- Use fixed session IDs, titles, timestamps, and event ordering in fixtures.
  Sort map-derived data before rendering it.

## 7. Suggested coverage by layer

| Layer | Target | Assertions |
| --- | --- | --- |
| L0 | Keymaps, dialog registry, styles, `renderMessages`, sizing helpers | Exact state, visible text, width/height invariants, selected content goldens |
| L1 | Root/list/chat/info models and dialog manager | Synthetic message sequences, focus, active view, returned quit command, content goldens |
| L2 | Full Bubble Tea event loop with startup work disabled deliberately | Ordered keys/messages, final model, selected view goldens |
| L3 | Async send/event/activity wiring with fake service and channels | Event ordering, error display, no data races or leaked fixture goroutines |
| L4 | Small renderer contract suite | Alternate screen, final flush, cursor metadata, and terminal-byte goldens |

Initial workflows to automate:

1. Empty chat at 80x24, then at narrow and wide sizes.
2. Type into chat, verify literal `q` does not quit, clear/blur/refocus input.
3. Open/close each chat dialog and verify textarea focus restoration.
4. Empty, populated, loading-error, and sorted session lists using fake data.
5. Switch list -> chat -> info -> list with a fake selected session.
6. Activity start/done/error followed by agent events and a redraw.
7. Send failure and session-load failure displayed without terminating the UI.
8. Repeated resize and dialog-open/close cycles under the race detector.

## 8. Determinism and CI checklist

- Set `WithWindowSize`; a `bytes.Buffer` is not a TTY and otherwise receives
  size 0x0.
- Prefer `WithInput(nil)` for message-driven tests to suppress terminal
  queries. Explicitly test query behavior separately if needed.
- Fix `TERM` and color profile. Use `Ascii` for stable plain output and
  `ANSI256` only when protocol/color coverage is intentional.
- Disable or control veg's 300 ms recurring `TickMsg`; `WithFPS(1)` only limits
  renderer frames and does not stop model timers.
- Use bounded channels and contexts, never fixed sleeps, for synchronization.
- Strip ANSI and normalize CRLF for content goldens, but do not strip bytes
  from terminal-protocol goldens.
- Do not run tests in parallel when they mutate package styles, `time.Local`,
  environment, or other process-global state.
- Keep golden updates explicit and review snapshots alongside code.
- Once tests exist, useful validation commands are
  `go test ./pkg/agent/cmd/tui`, repeated runs with `-count=20`, and
  `go test -race ./pkg/agent/cmd/tui`. These are recommendations for the test
  implementation, not commands run during this research.

## 9. What still needs a PTY

Headless buffers cover model behavior, layout, commands, async wiring, and most
renderer behavior. A real pseudo-terminal is only needed to validate terminal
negotiation itself: OS input decoding, query/reply exchanges, signal-driven
resize, bracketed paste from an actual terminal, or terminal restoration.
Those should be a small separately tagged integration suite, not a prerequisite
for routine veg workflow tests.

The disabled `bubbletea/examples/simple/main_test.go` shows the old v1
`teatest` API (`NewTestModel`, `Type`, `Output`, `FinalOutput`, `WaitFor`, and
`RequireEqualOutput`). Its comments cite buffered-output color handling and
terminal-size flakiness. Bubble Tea v2's own active tests instead use native
program options plus goldens. Do not add `teatest` for veg's v2 TUI; fix size,
input, color, and timing explicitly as described above.

## 10. Recommended implementation order

1. Add same-package test helpers for resizing, synthetic keys, ANSI-stripped
  view content, and bounded headless runs.
2. Start with runtime-free chat, dialogs, key routing, and `renderMessages`.
3. Add the session-service interface and remove constructor-time list I/O.
4. Add list/info and full workflow tests using in-memory sessions.
5. Add controlled event/activity streams and race-detector coverage.
6. Add only a few terminal-output goldens for renderer metadata and final
  flush behavior.

This order gets useful noninteractive validation before any production
refactor, then introduces only the seams needed for runtime-dependent flows.

## References

All paths are relative to this repository:

- Program options: `.extern/charm/bubbletea/options.go`
- Program run/send/quit/wait: `.extern/charm/bubbletea/tea.go`
- Batch versus sequence: `.extern/charm/bubbletea/commands.go`
- Full-run tests: `.extern/charm/bubbletea/tea_test.go`,
  `screen_test.go`, `quit_lifecycle_test.go`, and `tty_test.go`
- Renderer tests: `.extern/charm/bubbletea/cursed_renderer_test.go`
- Terminal-output goldens:
  `.extern/charm/bubbletea/testdata/TestViewModel/`
- Direct component/content tests:
  `.extern/charm/bubbles/textarea/textarea_test.go`,
  `.extern/charm/bubbles/table/table_test.go`,
  `.extern/charm/bubbles/help/help_test.go`, and
  `.extern/charm/bubbles/viewport/viewport_test.go`
- Lip Gloss goldens: `.extern/charm/lipgloss/tree/tree_test.go`
- Glamour renderer tests: `.extern/charm/glamour/glamour_test.go`
- Disabled v1 teatest example:
  `.extern/charm/bubbletea/examples/simple/main_test.go`
- v2 testing-relevant options:
  `.extern/charm/bubbletea/UPGRADE_GUIDE_V2.md`
- Application integration points: `pkg/tui` (headless and golden tests in
  `pkg/tui`, `pkg/tui/runtime`, and `pkg/tui/internal/cmdtest`)
