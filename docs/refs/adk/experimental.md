# Experimental packages & agentregistry

Source: `exp/`, `internal/configurable/`, `agentregistry/`. Paths are relative
to the ADK repo root.

What lives outside the stable surface: the `exp/` tree (public but explicitly
unstable, one package per concern), the config-driven agent factories under
`internal/configurable`, and the `agentregistry` client for Google Cloud's Agent
Registry.

## exp/ — public but unstable

`exp/doc.go` marks the whole tree as not-stable API. Each package is independent.

### exp/appinfo
Info about the loaded agent app: `AppInfo`, `AgentInfo` types; `Handler(loader
agent.Loader) http.HandlerFunc` serves app info; `NewLauncher()` returns a web
sublauncher. Used by the dev UI/launcher to describe the agent graph.

### exp/authflow
Interactive credential flow on top of `toolauth`:
`RequestCredential(ctx agent.Context, cfg *toolauth.Config) error` and
`GetAuthResponse(ctx, cfg) (*toolauth.Credential, error)`. Lets a tool pause to
ask the user to authorize and read the returned credential.

### exp/classifier
Structured classification primitives: `Classifier` interface, `Question` /
`Choice` / `Binary` / `Score` question types, `Answer` types
(`ChoiceAnswer`, `BinaryAnswer`, `ScoreAnswer`), `Response`, plus
`UnmarshalQuestion`, `ValidateQuestion`, `ValidateAnswer`, `ValidateInput`. A
`typesafe` subpackage provides typed helpers.

### exp/toolcallintegrity
A plugin that detects tampering with tool-call history:
`Config`, `New(cfg) (*plugin.Plugin, error)`, `Error`, and
`PrepareRestoredEvent(event *session.Event) (*session.Event, error)`.

### exp/vertexairagtool
A Vertex AI RAG retrieval tool: `Config`, `New(cfg) (tool.Tool, error)`.

## internal/configurable — config-driven agents

Not public API (under `internal/`), but the mechanism behind declarative
agent configs (used by examples/skillregistry etc.):
`FromConfig(ctx, configPath) (agent.Agent, error)` plus a registry —
`Register(name, AgentFactory)`, `RegisterToolFactory`, `RegisterToolsetFactory`,
`RegisterCallback`, `RegisterNodeFunction` (workflows),
`ResolveToolReference`, `ResolveCallbackReference`, `ResolveAgentReference`.
Requires opt-in for stdio MCP configs.

## agentregistry — Google Cloud Agent Registry client

```go
func New(ctx context.Context, cfg Config) (*Client, error)
type Config struct { ProjectID, Location string; HTTPClient *http.Client; ... }
```
A client for Google Cloud's Agent Registry: list/resolve A2A agents, MCP
servers, and models (`types.go`: `Agent`, `MCPServer`, `Endpoint`, `Card`,
`Skill`, `Interface`, `Protocol`, `Tool`, `Annotations`, list responses, and
list options `WithFilter`, `WithPageSize`, `WithPageToken`). Factories build runnable
clients from a registry entry:
- `RemoteAgentOption`, `MCPToolsetOption` with `WithA2AHTTPClient`,
  `WithA2AHeaders`, `WithMCPHTTPClient`, `WithMCPHeaders`.
- `resolve.go`, `requester.go` (`APIError`), `factory.go`,
  `registry.go`, `client.go`.

Auth uses ADC by default; mTLS client-certificate handling follows
`auth/gcp.NewClient` (as with MCP/registry/BigQuery).
