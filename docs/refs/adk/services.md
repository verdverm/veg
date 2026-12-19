# Services: artifact, memory, auth, telemetry, platform

Source: `artifact/`, `memory/`, `auth/`, `telemetry/`, `platform/`, `util/`.
Paths are relative to the ADK repo root.

The supporting services an ADK app wires into its runner: artifact storage
(files by version), memory (user-scoped search), credential providers and
stores, OpenTelemetry setup, and the `platform` determinism seams that make
event IDs and timestamps replay-safe.

## artifact (`artifact/`)

```go
type Service interface {
    Save(ctx, *SaveRequest) (*SaveResponse, error)
    Load(ctx, *LoadRequest) (*LoadResponse, error)
    Delete(ctx, *DeleteRequest) error
    List(ctx, *ListRequest) (*ListResponse, error)
    Versions(ctx, *VersionsRequest) (*VersionsResponse, error)
    GetArtifactVersion(ctx, *GetArtifactVersionRequest) (*GetArtifactVersionResponse, error)
}
```

Artifacts are files keyed by app/user/session/filename. First version is 0,
subsequent saves increment. `Load` with `Version == nil` loads the latest;
`Delete` with `Version == nil` deletes all versions (deleting a nonexistent one
is not an error). `session`-scoped. Backends: `artifact.InMemoryService()`,
`artifact/gcsartifact`. `SaveRequest.Validate()` enforces required fields and
filename rules. `clone.go`/`artifact_util.go` handle cloning and helpers.

## memory (`memory/`)

```go
type Service interface {
    AddSessionToMemory(ctx, session.Session) error
    SearchMemory(ctx, *SearchRequest) (*SearchResponse, error)
}
```

Memory is user-scoped (across sessions). `SearchRequest{Query, UserID, AppName}`,
`SearchResponse{Memories []Entry}`, `Entry{ID, Content *genai.Content, Author,...}`.
Backends: `memory.InMemoryService()`, `memory/vertexai`, `memory/vertexairag`.
`AddEventsToMemory(ctx, svc, *AddEventsRequest)` is a helper for adding specific
events. Unsupported operations wrap `errors.ErrUnsupported`.

## auth (`auth/`)

**Credential providers** (`providers.go`):
```go
type CredentialProvider interface { Credential(ctx context.Context) (Credential, error) }
type RefreshingProvider interface { ... }
type ProviderFunc func(ctx) (Credential, error)
```
Constructors: `auth.StaticToken(token)`, `auth.APIKey(name, value)`,
`auth.TokenSourceProvider(oauth2.TokenSource)`, `auth.ADC(scopes...)` (application
default credentials), `auth.ServiceAccount(ServiceAccountConfig)`.`
`ConsentRequiredError` signals interactive consent is needed.

**Credentials** (`credential.go`): `Credential` interface
(`Apply(http.Header) error`), `APIKeyCredential`, `BearerCredential`,
`BasicCredential`, `OAuth2Credential`, `WithHeaders(inner, headers)`.

**Store** (`store.go`): `CredentialKey`, `CredentialStore` interface,
`InMemoryCredentialStore` (`NewInMemoryCredentialStore()`).

**Transport** (`transport.go`): `auth.Transport` wraps an `http.Client` transport
so a request carries a credential.

**GCP** (`auth/gcp`): `ProviderScheme`, `ProviderConfig`, `NewProvider(ctx, cfg)`;
`NewClient(ctx, *Config)` for Google API access with client-certificate (mTLS)
handling and credential redaction (`redact.go`, `agentidentity.go`,
`connector.go`).

## telemetry (`telemetry/`)

OpenTelemetry setup for ADK. `telemetry.New(ctx, opts...) (*Providers, error)`
with options `WithOtelToCloud`, `WithGcpResourceProject`,
`WithGcpQuotaProject`, `WithResource`, `WithGoogleCredentials`,
`WithSpanProcessors`, `WithLogRecordProcessors`, `WithMetricReaders`,
`WithTracerProvider`, `WithLoggerProvider`, `WithMeterProvider`. `Providers`
has `Shutdown(ctx)` and `SetGlobalOtelProviders()`. Internal instrumentation
(`internal/telemetry`) emits `invoke_agent`, `invoke_node`, `call_llm`,
model-call and tool spans with GenAI semantic conventions; there is a
`metric_reader.go` and `config.go` in `telemetry/` itself.

## platform (`platform/`) — determinism seams

Overridable system operations installed on a `context.Context`:
```go
type TimeProvider func() time.Time
type UUIDProvider func() string
type TaskRunner func(ctx context.Context, tasks []func(context.Context))

func WithTimeProvider(ctx, TimeProvider) context.Context
func WithUUIDProvider(ctx, UUIDProvider) context.Context
func WithTaskRunner(ctx, TaskRunner) context.Context

func Now(ctx) time.Time
func NewUUID(ctx) string
func RunTasks(ctx, tasks)
```

`session.NewEvent` and other id/timestamp producers read from these, so a
time/UUID provider on the context gives deterministic, replay-safe events (the
workflow engine depends on this). Tests and replay harnesses install fixed
providers.

## util

- `util/instructionutil.InjectSessionState(ctx agent.ReadonlyContext, template)
  (string, error)` — substitute `{state}` placeholders in an instruction
  (used with `InstructionProvider`, which otherwise treats `{}` literally).
- `util/aiplatform`, `util/vertexai` — Vertex/Agent Engine helpers.
