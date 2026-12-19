# Servers

Source: `server/`. Paths are relative to the ADK repo root.

Three HTTP surfaces: `adkrest` (primary REST API), `adka2a` (Agent-to-Agent),
`agentengine` (Agent Engine on Google Cloud). This doc also covers the inbound
`authn`/`authz` middleware and the `cmd/` CLI/launcher tree.

## adkrest — the REST API

```go
func NewServer(cfg ServerConfig) (*Server, error)

type ServerConfig struct {
    SessionService  session.Service
    MemoryService   memory.Service
    AgentLoader     agent.Loader
    ArtifactService artifact.Service

    SSEWriteTimeout time.Duration   // 0 → 120s, negative → no deadline
    PluginConfig    runner.PluginConfig
    DebugConfig     DebugTelemetryConfig
    DebugAPIConfig  DebugAPIConfig

    Authenticator authn.Authenticator   // nil → authn.Noop (open)
    Authorizer    authz.Authorizer      // nil → authz.Noop (allow all)
    ...
}
```

Auth is fail-closed on routes but off-by-default at the server: leaving
`Authenticator` nil makes every endpoint reachable unauthenticated; setting an
`Authenticator` without an `Authorizer` authenticates callers but lets any
caller act as any user (pair them).

### Routes

Routers live in `server/adkrest/internal/routers/` behind a `Router` interface
(`Routes() Routes`) and `SetupSubRouters(router, authenticator, subrouters...)`.
`Route{Name, Methods, Pattern, HandlerFunc, Public}` — `Public` exempts from
auth (health, version). `withHead` adds HEAD wherever GET is served.

Path layout (gorilla/mux patterns):
- Runtime: `POST /run`, `POST /run_sse`, `GET /run_live` (websocket).
- Sessions: `/apps/{app_name}/users/{user_id}/sessions[/{session_id}]` —
  GET/POST/PATCH/DELETE, list on the collection.
- Artifacts: `/apps/{app_name}/users/{user_id}/sessions/{session_id}/artifacts[...]`
  with `/versions` and `/versions/{version}`; DELETE on the artifact.
- Apps/version: `GET /list-apps`, `GET /version`, `GET /health`.
- **Dev endpoints** moved under `DevPrefix = "/dev/apps/{app_name}"` at v2:
  `/build_graph`, `/build_graph_image`, `/builder`, `/builder/save`,
  `/builder/cancel`, `/tests/run`, `/metrics-info`, `/eval_sets/...`, debug
  trace/graph routes. Pre-v2 non-dev paths kept for legacy eval routes.
- `PATCH .../sessions/{session_id}` — rename a session / edit state (used by the
  ADK Web UI).

Controllers live in `server/adkrest/controllers/` (`sessions.go`, `runtime.go`,
`artifacts.go`, `agentgraph.go`, `debug.go`, `devfeatures.go`, `errors.go`,
`triggers/`). `middleware.go` has `MaxBytesMiddleware(maxPayloadSize)`.
`handler.go` wires the router, `/health`, mux-strict-slash fallbacks per method,
and the default auth defaults.

Server-side handling of the local `Clone`/`Splice` session extensions: the
`FakeSessionService` test double
(`server/adkrest/internal/fakes/testsessionservice.go`) returns "not
implemented" (see [local-extensions.md](local-extensions.md)).

### authn (inbound authentication)

```go
type Caller struct { ... }
type Authenticator interface { Authenticate(r *http.Request) (*Caller, error) }
```
Providers: `authn.NewNoop()`, `NewHeader(name)` (trust a header),
`NewIdentityAwareProxy()`, `NewCustom(authFunc)`, `NewGoogleOIDC(GoogleOIDCConfig)`
(audience + allow-list; validates tokens). `WithCaller(ctx, *Caller)` /
`CallerFromContext(ctx)` and `Middleware(a)` (401 on missing credentials,
403 on forbidden, 500 on internal). Every non-`Public` route is wrapped by
this middleware when an authenticator is set.

### authz (authorization)

```go
type Authorizer interface { CanActAsUser(ctx context.Context, userID string) error }
```
Providers: `authz.NewNoop()`, `authz.NewStrict()`. `WriteHTTPStatusForAuthError`
writes 403 (not 401 — the caller is authenticated, just not permitted).
Returns 403 when the authenticated caller's identity may not act as the
`{user_id}` in the path.

## adka2a — A2A server

Exposes an ADK agent over the A2A protocol (`server/adka2a/executor.go`,
`conversions.go`). Converts `session.Event` ↔ `a2a` messages/parts
(`EventToMessage`, `ToSessionEvent`, `ToA2AParts`, `ToGenAIParts`,
`BuildAgentSkills`, `GetA2ATaskInfo`), with hooks: `BeforeExecuteCallback`,
`AfterEventCallback`, `AfterExecuteCallback`, `A2APartConverter`,
`GenAIPartConverter`. The `v2` subpackage is the A2A v2 surface.

## agentengine — Agent Engine deployment

`agentengine.NewHandler(config *launcher.Config, sseWriteTimeout,
maxPayloadSize, agentEngineID)` serves the endpoints an Agent Engine deployment
expects.

## cmd

`cmd/adkgo` is the CLI; `cmd/launcher` builds a launcher from a config; the
rest of `cmd/internal` holds the CLI plumbing. `cmd/internal/adkcli/main.go`
is the entrypoint. Examples under `examples/` (quickstart, tools, a2a, skills,
workflow, rest, mcp, telemetry, toolconfirmation, contextcache, compaction, …)
are runnable programs.
