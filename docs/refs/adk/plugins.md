# Plugins

Source: `plugin/`, `internal/plugininternal/`. Import
`google.golang.org/adk/v2/plugin`. Paths are relative to the ADK repo root.

Plugins are cross-cutting lifecycle hooks registered once on the runner rather
than on each agent. They observe and intercept a run at
every level — run, agent, model, tool — with the same callback contracts as the
agent config, registered via `runner.PluginConfig{Plugins: [...]}`.
This doc covers `plugin.Config` and its callbacks, the manager's ordering and
short-circuit semantics, and the built-in plugins.

## plugin.Config

```go
func New(cfg Config) (*Plugin, error)

type Config struct {
    Name string

    OnUserMessageCallback OnUserMessageCallback
    OnEventCallback       OnEventCallback

    BeforeRunCallback BeforeRunCallback
    AfterRunCallback  AfterRunCallback

    BeforeAgentCallback  agent.BeforeAgentCallback
    AfterAgentCallback   agent.AfterAgentCallback
    OnAgentErrorCallback OnAgentErrorCallback

    BeforeModelCallback  llmagent.BeforeModelCallback
    AfterModelCallback   llmagent.AfterModelCallback
    OnModelErrorCallback llmagent.OnModelErrorCallback

    BeforeToolCallback  llmagent.BeforeToolCallback
    AfterToolCallback   llmagent.AfterToolCallback
    OnToolErrorCallback llmagent.OnToolErrorCallback

    CloseFunc func() error
}
```

All optional; only what you set runs. `CloseFunc` defaults to a no-op. The
`*Plugin` exposes accessors for each callback and `Name()`, `Close()`.

Run-level callback types (in `plugin/plugin.go`):
```go
type OnUserMessageCallback func(agent.InvocationContext, *genai.Content) (*genai.Content, error)
type BeforeRunCallback    func(agent.InvocationContext) (*genai.Content, error)
type AfterRunCallback     func(agent.InvocationContext)
type OnEventCallback      func(agent.InvocationContext, *session.Event) (*session.Event, error)
type OnAgentErrorCallback func(ctx agent.Context, a agent.Agent, err error)
```

## Semantics

- Registration name must be unique; the plugin manager rejects a duplicate.
- Callbacks fold across plugins in registration order.
- `OnUserMessageCallback` may replace the user message before the run.
- `BeforeRunCallback` may short-circuit the run with returned content.
- `OnEventCallback` sees every event about to be appended and may replace it.
- `OnAgentErrorCallback` is notification-only (a run-level error hook, unlike
  the model/tool error callbacks that can recover).
- The plugin manager exposes the same `RunBefore*`/`RunAfter*`/`RunOn*` methods
  for each stage; `RunOnModelError`/`RunOnToolError` can recover by returning a
  response.
- `plugininternal.ToContext`/`FromContext` thread the manager through the run;
  `WithInheritedPlugins`/`TakeInheritedPlugins` let a nested run inherit the
  parent's plugins (used by `agenttool`).
- Compaction interaction: sliding-window summaries pass through plugins (so
  redaction plugins see them); tail-retention summaries append directly and
  bypass plugins.

## Built-in plugins

| Package | What |
|---|---|
| `plugin/loggingplugin` | logs key invocation events (exempt from the no-log rule — it owns the terminal) |
| `plugin/retryandreflect` | self-healing: detects failed tool calls and feeds a reflection prompt to the model to retry (see its `reflection.md`, `exceeded.md`) |
| `plugin/functioncallmodifier` | rewrites or blocks function calls before execution |
| `plugin/agentanalytics` | BigQuery agent analytics (a **separate module**, `google.golang.org/adk/plugin/agentanalytics`): batches, offloads to GCS, redacts, writes views/schema; config in `config.go` |

Note: `agentanalytics` is its own go.mod/go.sum and is not required by the root
module (the guardrail CI job enforces that).
