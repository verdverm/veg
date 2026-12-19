# Models

Source: `model/`. Import `google.golang.org/adk/v2/model`. Paths are relative
to the ADK repo root.

The model layer is a small `LLM` interface plus per-provider implementations.
This doc covers `LLM`/`Capabilities`, `LLMRequest`/`LLMResponse`, the model
registry, each shipped implementation (`gemini`, `openaimodel`,
`anthropicmodel`, `apigee`), context caching, and how an LLM agent's request is
assembled by the flow of request processors.

## The LLM interface

```go
type LLM interface {
    Name() string
    Capabilities() Capabilities
    GenerateContent(ctx context.Context, req *LLMRequest, stream bool) iter.Seq2[*LLMResponse, error]
}

type Capabilities struct {
    // AcceptsOutputSchemaAndTools: whether the model accepts a native output
    // schema (GenerateContentConfig.ResponseSchema) together with tools in one
    // request. When false and an agent sets both, ADK omits ResponseSchema and
    // instead routes structured output through a synthetic function tool.
    AcceptsOutputSchemaAndTools bool
}
```

`Capabilities()` must be concurrency-safe and side-effect free. The zero value
means no optional capabilities. `Capabilities()` was added in a recent upstream
change (output schema with tools); a custom `LLM` must implement it.

## LLMRequest / LLMResponse

`LLMRequest`: `Model string`, `Contents []*genai.Content`, `Config
*genai.GenerateContentConfig`, `Tools map[string]any`, `CacheConfig
*ContextCacheConfig`, `CacheMetadata *CacheMetadata`,
`PreviousPromptTokenCount int32`.

`LLMResponse`: `Content *genai.Content`, `CitationMetadata`,
`GroundingMetadata`, `UsageMetadata`, `CustomMetadata map[string]any`,
`LogprobsResult`, `InputTranscription`, `OutputTranscription`, `ModelVersion`,
`Partial bool` (streaming chunk), `TurnComplete bool`, `Interrupted bool`,
`SessionResumptionHandle`, `ErrorCode`, `ErrorMessage`, `FinishReason`,
`AvgLogprobs`, `CacheMetadata`.

`Partial` events are forwarded downstream for display; only the final
non-partial event is fully processed.

## Model registry

```go
func Register(namePattern string, f Factory)   // panics on duplicate pattern
type Factory func(ctx context.Context, name string) (LLM, error)
func NewLLM(ctx context.Context, name string) (LLM, error)  // exactly one match required
```

## Model implementations

### gemini (`model/gemini`)
```go
gemini.NewModel(ctx context.Context, modelName string, cfg *genai.ClientConfig) (model.LLM, error)
```
The reference implementation; uses the Vertex AI / Gemini GenAI SDK. Supports
context caching (with telemetry spans for cache create/hit/delete), thought
signatures, tracking headers, live streaming. Does not retry context cache
creation on models that refuse caching.

### openaimodel (`model/openaimodel`)
```go
openaimodel.NewModel(ctx context.Context, modelName string, cfg *ClientConfig) (model.LLM, error)
type API string   // zero value = APIResponses
type ClientConfig struct {
    APIKey, BaseURL string
    HTTPClient *http.Client
    Options []option.RequestOption   // escape hatch for openai-go options
    API API
}
```

- `API` selects the OpenAI HTTP API: `APIResponses` (zero value, POST
  `/v1/responses`) or `APIChatCompletions` (POST `/v1/chat/completions`, the
  surface most OpenAI-compatible providers implement). Zero value keeps the
  endpoint a pre-existing config already used.
- `BaseURL` targets OpenAI-compatible gateways (Ollama, vLLM, etc.).
- `FinishMessageKey` (`"openai_finish_message"`) is the `CustomMetadata` key
  under which a turn cut short by a content filter / server error reports the
  provider's wording. Not carried over REST (adkrest maps events field by field
  and omits `CustomMetadata`).
- Validates usage counts; rejects streamed function-call events without an
  `item_id`. `NewModel` rejects an unknown `API` and requires a model name.

### anthropicmodel (`model/anthropicmodel`)
```go
anthropicmodel.NewModel(ctx context.Context, modelName string, cfg ClientConfig) (model.LLM, error)
type Backend string        // BackendAnthropic (default), BackendVertex
```
`ClientConfig` supports both Anthropic direct (API key / auth token / base URL)
and Vertex AI (project/location/credentials/token source). Features in
separate files: `thinking.go` (extended thinking + effort), `cache.go` (prompt
caching, `PromptCacheConfig`, `PromptCacheTTL`), `request.go`/`response.go`,
`stream.go`, `tools.go`, `errors.go` (`APIError`). An explicit custom `BaseURL`
requires an explicit credential; ambient env/ADC credentials are never sent to a
custom base URL.

### apigee (`model/apigee`)
LLM implementation that calls an Apigee proxy frontend.

## Context caching (`model/cache.go`)

`ContextCacheConfig` (enabled via `runner.Config.ContextCache`):
- `CacheIntervals int` — largest number of invocations one cache may serve
  (1–100; 0 → 10).
- `TTL time.Duration` — provider cache lifetime (≥1s; 0 → 30min).
- `MinTokens int32` — smallest previous-request prompt token count before a
  cache is created (0 → model minimum).
- `CreateHTTPOptions *genai.HTTPOptions` — e.g. a timeout on cache creation.

`CacheMetadata` records the cache state on the latest model response (with
`Active()`, custom JSON), which the model checks before reusing or replacing
the cache. Both `LLMRequest.CacheConfig` and `CacheMetadata` flow through the
model call; a model that does not support caching ignores them.

## What models see (request assembly)

An LLM agent's request is assembled by a **Flow** of request processors (see
`internal/llminternal`): contents (history filtered by branch/isolation scope),
instructions (template substitution, global instruction from the root),
tools (declarations + packing), output schema binding, identity, auth
preprocessing, file uploads, context cache, compaction, and the
request-confirmation processor. The flow also runs the step loop: call model →
run callbacks → handle function calls / transfers → repeat until a final
response or an end condition.

Safety nets in the flow: `maxConsecutiveThoughtOnlyTurns` caps how many
thought-only turns it accepts before giving up, so a degenerate model cannot
spin forever; live reconnection is handled with backoff and shared error
classification.
