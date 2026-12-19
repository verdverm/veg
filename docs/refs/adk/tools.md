# Tools

Source: `tool/`. Import `google.golang.org/adk/v2/tool` and its subpackages.
Paths are relative to the ADK repo root. Every tool call receives the unified
`agent.Context`.

Tools are what an agent can do beyond talking. This doc covers the interfaces
and optional capability assertions a tool must satisfy, the constructors that
cover most needs (`functiontool`, `agenttool`, `mcptoolset`, `skilltoolset`,
`toolsearch`), the built-in tools, human-in-the-loop confirmation, and the
outbound auth model in `toolauth`.

## The interfaces

```go
type Tool interface {
    Name() string
    Description() string
    IsLongRunning() bool
}

type Toolset interface {
    Name() string
    Tools(ctx agent.ReadonlyContext) ([]Tool, error)
}
```

Beyond `Tool`, the framework detects optional capabilities by type assertion
(internal interfaces, implemented by the tool packages): a `Declaration()`
method returning a `*genai.FunctionDeclaration`, `Run(ctx agent.Context, args
any) (map[string]any, error)`, `RunStream(ctx, args) iter.Seq2[string, error]`,
and `ProcessRequest(ctx, *model.LLMRequest) error` (used to inject dynamic
content, e.g. gated tool listings or skill instructions). In practice you
implement tools via the constructors below rather than satisfying these
yourself.

Helpers in `tool`:
- `Predicate func(ctx agent.ReadonlyContext, Tool) bool`, `AllowedToolsPredicate(names)`
  (and the deprecated `StringPredicate`), `FilterToolset(toolset, predicate)`.
- `ConfirmationProvider func(toolName string, toolInput any) bool`,
  `WithConfirmation(toolset, requireConfirmation, provider)` — wraps a toolset
  so calls require human confirmation.
- Sentinels: `ErrConfirmationRequired`, `ErrConfirmationRejected`.

## functiontool — wrap a Go function

```go
func New[TArgs, TResults any](cfg Config, handler Func[TArgs, TResults]) (tool.Tool, error)
type Func[TArgs, TResults any] func(agent.Context, TArgs) (TResults, error)
```

`Config`: `Name`, `Description`, `InputSchema *jsonschema.Schema`,
`OutputSchema *jsonschema.Schema`, `IsLongRunning`, `RequireConfirmation`,
`RequireConfirmationProvider any` (a `func(TArgs) bool`). When a schema is nil,
functiontool infers it from the `TArgs`/`TResults` struct types. `Args` and
`Results` should be structs (or pointer-to-struct for optional args).

`streaming_function.go` adds a streaming variant (`RunStream` yielding
`iter.Seq2[string, error]`).

## agenttool — a tool that calls an agent

```go
func New(agent agent.Agent, cfg *Config) tool.Tool   // cfg *Config may be nil
type Config struct { SkipSummarization bool }
```

The sub-agent runs in its own invocation; `SkipSummarization` avoids the parent
model summarizing the result. `ProcessRequest` advertises the sub-agent's
`InputSchema`.

## mcptoolset — MCP servers

```go
func New(cfg Config) (tool.Toolset, error)
```

`Config` carries a custom `*mcp.Client` (optional), a `Transport`
(`*mcp.StreamableClientTransport`, `*mcp.SSEClientTransport`, or
`*mcp.CommandTransport` for stdio), an `Auth *auth.CredentialProvider`, a
`MetadataProvider func(ctx agent.Context) (map[string]any, error)`, and the
session/tracking options (see `set.go`). The transport is **copied** at `New`
so later mutation does not take effect. ADK labels the User-Agent and
`X-Goog-Api-Client` headers; on `*.googleapis.com` hosts an HTTPS client
without its own Transport presents the environment's client certificate (mTLS)
unless `GOOGLE_API_USE_MTLS_ENDPOINT=never`. Redirects that would leak
credentials are refused. `Toolset.Tools(ctx)` is dynamic — a `sessionClient`
tracks tool discovery and reconnect. `conversion.go` maps MCP tool schemas to
`genai.FunctionDeclaration`s.

## skilltoolset — agent skills

```go
func New(ctx context.Context, cfg Config) (*SkillToolset, error)
type Config struct { Source skill.Source; Name string; SystemInstruction string }
```

Skills are markdown files with YAML frontmatter; a source is
`skill.NewInMemorySource(skills...)`, a directory source, or
`skill.WithFrontmatterPreloadSource(ctx, src)` to preload frontmatter. The
toolset exposes skill discovery/loading tools and can inject a system
instruction describing available skills.

## toolsearch — gated tool discovery

```go
func New(base tool.Toolset, cfg Config) (tool.Toolset, error)
func RevealTools(ctx agent.Context, names ...string) error
```

Hides all but `CoreToolNames` behind a `search_tools` tool; `GatedToolNames`
are listed by name in the search description so the model can find (and select
by exact name) what it needs. Revealed tools are recorded in session state via
`RevealTools`. Search results are capped (`MaxResults`); the tool advertises
gated tools and annotates results with skill annotations.

## Built-in tools

| Package | What |
|---|---|
| `geminitool` | Gemini native tools — `GoogleSearch`, `EnterpriseWebSearch`, `GoogleMaps`, `URLContext` |
| `exitlooptool` | `New()` yields a tool to exit a `loopagent` (sets Escalate) |
| `loadmemorytool` | `New()` loads memory for the current user |
| `preloadmemorytool` | automatically preloads memory into requests |
| `loadartifactstool` | loads artifacts by name/version; supports `OutputArtifact` flow |
| `exampletool` | injects few-shot examples into the LLM request |
| `bigquerytoolset` | `tool.Toolset` for BigQuery queries |
| `agenttool` | call another agent as a tool |

## Human-in-the-loop confirmation

- Static: `functiontool.Config.RequireConfirmation` or a
  `RequireConfirmationProvider`. Dynamic: `tool.WithConfirmation(toolset, ...)`.
- When a call needs confirmation, the framework emits a special FunctionCall
  with name `toolconfirmation.FunctionCallName == "adk_request_confirmation"`
  whose args carry the `ToolConfirmation` (hint) and the
  `originalFunctionCall`. The client answers with a FunctionResponse of the
  same id/name carrying `{"confirmed": bool}`.
- In a tool, check `ctx.ToolConfirmation()`; if pending, call
  `ctx.RequestConfirmation(hint, payload)` and return. Rejection yields
  `tool.ErrConfirmationRejected`; an unanswered requirement surfaces
  `tool.ErrConfirmationRequired`.
- `toolconfirmation.OriginalCallFrom(fnCall)` recovers the original call from
  the confirmation event.

## toolauth — outbound auth for tools

`toolauth` is adk-python's auth data model in its wire format:
- `Config` — the credential request a tool makes (`auth_tool.go`).
- `CredentialType`, `HTTPCredentials`, `HTTPAuth`, `OAuth2Auth`,
  `ServiceAccountCredential`, `ServiceAccount`, `Credential`.
- `SchemeType`, `OAuthGrantType`, `OAuthFlow`, `OAuthFlows`, `Scheme` — the
  auth scheme description carried to the client.
- `Config.WithoutSecrets()` strips secrets before the request is persisted
  (session services refuse a config with a zero `AuthScheme`).
- `redact.go` redacts secrets from tool output, `model_json.go` handles schema
  JSON.

The `exp/authflow` package builds `RequestCredential` / `GetAuthResponse` on
this model (see [experimental.md](experimental.md)).

## Tool copy/packing helpers

`tool/toolutils` packs tool declarations and handles the "copy/pack" step that
merges declarations into a request. Most code should not need it directly.
