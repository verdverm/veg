# Testing Bubble Tea Applications

Sources: `.extern/charm/x/exp/teatest/v2/`, `.extern/charm/x/exp/golden/`, and
the upstream test files (`bubbletea/tea_test.go`, `screen_test.go`,
`bubbles/*/*_test.go`). Bubble Tea v2 has first-class headless support; an
external harness is optional.

## The four layers (in order of preference)

1. **Pure model tests.** Construct the model, call `Update` with synthetic
   messages, assert on state. No program. Best for routing, focus, dialogs,
   keymaps, resize math. `tea.KeyPressMsg{Code: 'q'}` constructs semantic keys
   directly — preferred over encoding escape sequences.
2. **View-content goldens.** Assert on `m.View().Content` (usually after
   `ansi.Strip`, with CRLF normalization), after sending a fixed
   `WindowSizeMsg`. Catches layout/composition regressions cheaply.
3. **Headless program tests.** Run the real event loop with input/output
   redirected; inject ordered messages with `p.Send`, quit explicitly, assert
   on the model returned by `p.Run()`.
4. **Terminal-byte goldens.** Same headless program, compare captured output
   bytes with `golden.RequireEqual`. Use sparingly — brittle across renderer
   changes.

## Headless program options

| Option | Test purpose |
|---|---|
| `WithContext(ctx)` | bound a stuck run (timeout) |
| `WithInput(nil)` | disable input **and** startup probes (e.g. background-color requests) — best default for message-driven tests |
| `WithInput(bytes.Buffer)` | test input *decoding* too (few cases) |
| `WithOutput(&buf)` / `io.Discard` | capture or discard output |
| `WithWindowSize(w, h)` | deterministic initial `WindowSizeMsg`, even for non-TTY output |
| `WithColorProfile(p)` | pin colors independently of CI terminal |
| `WithEnvironment(env)` | fix `TERM` etc. |
| `WithFPS(n)` | reduce renderer-ticker interference in byte goldens |
| `WithoutRenderer()` | exercise Init/Update/commands without frames |
| `WithoutSignalHandler()` / `WithoutSignals()` | keep tests off process signals |
| `WithFilter(fn)` | observe/rewrite/suppress messages (e.g. swallow `tea.Quit`) |

Runtime facts: `p.Send` before `Run` blocks until the program starts (send from
a goroutine); `Run` returns the final model — assert on it, not on the model
while the loop runs. `p.Quit()` is safe pre-start/post-exit;
`p.Send(tea.Quit())` when quitting must follow ordered injected messages.
`WithoutRenderer` does not make `View().Content` appear in output — call
`View` on the returned model.

## teatest/v2

```go
m := teatest.NewTestModel(t, appModel{}, teatest.WithInitialTermSize(80, 24))
m.Send(tea.KeyPressMsg{Code: 'j'})
teatest.WaitFor(t, m.Output(), func(b []byte) bool {
    return bytes.Contains(b, []byte("expected"))
})
m.Send(tea.Quit())
fm := m.FinalModel(t)          // or FinalOutput / RequireEqualOutput
```

Helpers: `NewTestModel`, `TestModel.Send/Type/Quit/Output/FinalModel/FinalOutput`,
`WaitFor` (channel/rx-based waits, `WithDuration`, `WithCheckInterval`),
`RequireEqualOutput`. Prefer channel synchronization over sleeps; upstream
`quit_lifecycle_test.go` is the pattern reference.

## Golden files

`github.com/charmbracelet/x/exp/golden`: `golden.RequireEqual(tb, got)` with
fixtures under `testdata/`; update with `go test -update`. Upstream golden
discipline: fixed width variations (help tests), named subtests per scroll
state (viewport), stripped content for component tests.

## What makes a TUI testable (design requirements)

- **Constructors must not perform I/O.** If `NewModel` calls a service, no
  view-only test fixture is possible. Inject dependencies or defer loads to
  `Init`/commands.
- **Services behind interfaces.** Direct package-level calls (DB, network,
  container runtime) block headless tests of whole flows; a narrow interface
  seam makes list/create/chat flows testable and stubable.
- **No global mutable style/theme state.** Parallel tests mutate shared styles;
  build themes per-instance from `isDark` instead.
- **Revisions on async results.** Tag messages from goroutines so tests can
  assert staleness rejection deterministically.
- **Ordered expectations only on `tea.Sequence`** — never on `tea.Batch`.
