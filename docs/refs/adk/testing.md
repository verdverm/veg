# Testing & Repository Conventions

Source: `AGENTS.md`, `internal/httprr/`, `internal/testutil/`,
`session/sessiontestsuite/`, and the per-package `testdata/*.httprr`
recordings. Paths are relative to the ADK repo root.

How the ADK repo tests itself: replayed HTTP recordings instead of live model
calls, a shared session-service conformance suite, determinism seams, and the
build/lint/module rules and coding conventions a contribution must satisfy.

## The test layers

1. **Replayed HTTP tests (the norm).** Model/network traffic is recorded once
   against a real model into `<pkg>/testdata/*.httprr` and replayed
   deterministically with no credentials. `internal/httprr` is a vendored record/replay
   `http.RoundTripper` controlled by the `-httprecord` flag:
   ```go
   rr, err := httprr.Open(file, rt)   // rr.Client(), rr.Recording()
   ```
   Never add a live model or network call to a test. Each `.httprr` is one
   request/response exchange.
2. **RPC replayer.** `session/vertexai` uses a separate `rpcreplay` system with
   `session/vertexai/testdata/*.replay` files, refreshed by
   `UPDATE_REPLAYS=true`.
3. **In-process unit tests.** Pure Go, no network. `internal/testutil` gives
   helpers: `NewTestAgentRunner(t, agent)` (and `WithPluginManager`,
   `WithCompaction`), `CollectEvents`, `CollectParts`, `CollectTextParts`,
   `AwaitN`, `AwaitValue`, `NewGeminiTransport(rrfile)`,
   `NewGeminiTestClientConfig(t, rrfile)`.

## Session service conformance

`session/sessiontestsuite` holds a reusable backend-agnostic suite:
`RunServiceTests(t, SuiteOptions, setup func(t) session.Service)`. Every
backend (in-memory, database, Vertex AI) runs it. It enforces the
`AppendEvent` obligations (ID assignment, compaction round-trip, temp-key
stripping) and `ErrNotFound` semantics. Extend the suite when you add a
`Service` requirement, not a single backend's test.

## Re-recording a recording

`-httprecord` is a **regexp against the recording's file path**, not `-run`.
Narrow it to the exact `.httprr` file you intend to replace; a broad pattern
rewrites unrelated recordings. Most recordings are subtest-derived, so list
`<pkg>/testdata/*.httprr` and name the file exactly:

```bash
ls <pkg>/testdata/*.httprr
go test ./<pkg>/ -run TestToolCallback \
    -httprecord='TestToolCallback_before_callback_response_used\.httprr$'
```

Commit only that file. `go generate ./<pkg>/...` re-records a whole package.

## Determinism seams in tests

- `platform.WithTimeProvider` / `WithUUIDProvider` on a context produce
  deterministic event IDs and timestamps (workflow/replay tests rely on it).
- `agent.StrictContextMock` — embed and override only what a test uses; unset
  methods panic (see [contexts-and-callbacks.md](contexts-and-callbacks.md)).
- Server tests use the fake session service in `server/adkrest/internal/fakes`
  (`FakeSessionService`, `server/adkrest/internal/fakes/testsessionservice.go`).

## Build / lint / module rules

- Multi-module: root `google.golang.org/adk/v2` plus
  `plugin/agentanalytics`. Set up a workspace (`go work init`, `go work use -r .`)
  before trusting `go build work` / `go test work`; without it, `work` silently
  falls back to the root module.
- CI pins `golangci-lint` v2.15.0; newer versions report findings CI does not.
  `golangci-lint run` (per module), `golangci-lint fmt` (gofumpt + goimports),
  `go mod tidy -diff` (must print nothing).
- Definition of done: build + test green, lint clean in every module, tidy
  diff empty, new behavior has a test seen to fail with the change reverted,
  every new Go file starts with the Apache 2.0 header, root `go.mod` does not
  require an in-repo submodule.

## Coding conventions worth remembering

- **Streaming first:** agents return `iter.Seq2[*session.Event, error]`; range,
  don't collect into a slice.
- **Interfaces + constructors:** core abstractions are interfaces; concrete
  impls live in sub-packages or `internal/`, except in-memory ones beside
  their interface.
- **Callbacks over subclassing.**
- **Errors:** wrap with `fmt.Errorf("…: %w", err)`; wrap sentinels first
  (`fmt.Errorf("%w: …: %w", ErrX, err)`); detect with `errors.Is`. Use `%v`
  only when deliberately not exposing the wrapped type.
- **No logging of user/model data** at any level (prompts, tool args/results,
  event content, bodies, headers, tokens); log shapes (counts, IDs, types).
- **Library code prints nothing:** no `log`, default `slog`, `os.Stdout/Stderr`,
  `fmt.Print*`, `print`/`println` (forbidigo-enforced; `cmd/`, `examples/`,
  tests and `loggingplugin` are exempt). ADK has no library logger yet — return
  errors instead; if unavoidable, mark the line
  `//nolint:forbidigo // <why>`.
- **Log levels** (when a caller does use `log/slog`): TRACE (per-invocation
  traffic), DEBUG (per-invocation detail), INFO (process lifecycle only), WARN
  (survived unexpected), ERROR (operation did not happen, caller has no other
  signal). Never log an error you also return.
- **API shape:** prefer a config struct (`New(cfg Config)`) for new constructors;
  export as little as possible (`apidiff` holds it); unsettled APIs go in `exp/`.
- **Sentinel errors** are package-level vars, wrapped as `fmt.Errorf("%w: …", ErrX)`.
- **Context:** keep `context.Background()` out of anything but `main`/tests/
  examples; plumb the caller's context, or `context.WithoutCancel(ctx)` when a
  resource must outlive the request.
- **Comments:** doc comments are the API docs (explain invariants, ownership,
  error conditions, examples — not the signature or algorithm); inline comments
  say why; every `TODO` carries a marker (`TODO(user)` / `TODO(#123)`).
