# ADK for Go v2 — Spark Notes & Table of Contents

Reference set for agents working with the Agent Development Kit for Go, module
`google.golang.org/adk/v2`. Everything here is verified against the local
checkout at `.extern/adk` (the 2.x line, after v2.8.0). When an API is in
doubt, read the source there rather than from memory — several details differ
from adk-python, and the differences are called out in the docs.

## The framework in one paragraph

ADK is a code-first toolkit for building AI agents. An **Agent** (`agent.Agent`)
is anything with a name, a description, optional sub-agents, and a `Run` method
returning a stream of `session.Event`s. The workhorse is **llmagent** — a
config-driven LLM agent with instructions (state-templated), tools, toolsets,
callbacks and delegation. **Runner** owns the run loop: it loads the session,
appends the user message, invokes the root agent, persists events, applies
plugins, and (optionally) compacts history and manages context caches. Every
model request goes through a **Flow** of processors that assemble contents,
instructions, tools, auth, output schema and cache config. **Tools** are either
`tool.Tool` implementations, wrapped Go functions (`functiontool`), agent
calls (`agenttool`), MCP servers (`mcptoolset`), or skills. State lives in a
**Session** (`session.Service`: in-memory, database, Vertex AI) as an append-only
**Event** list plus a key-value State; **Memory** and **Artifacts** are the
long-term and file stores. **Plugins** intercept run/agent/model/tool lifecycle.
For orchestration beyond delegation there is the **workflow** engine — a typed,
resumable node/graph runtime with branching, joins, fan-out, retry and
human-in-the-loop. **Servers** (`adkrest`, `adka2a`, `agentengine`) expose all of
this over HTTP/A2A.

## Documents

| Doc | Contents |
|---|---|
| [llmagent.md](llmagent.md) | `agent.Agent`, `agent.New`, `llmagent.Config` in full (instructions, templates, modes, output schema/artifact, delegation), workflow agents (sequential/loop/parallel), `workflowagent` adapter, `remoteagent` (A2A) |
| [contexts-and-callbacks.md](contexts-and-callbacks.md) | The context hierarchy: `InvocationContext`, `ReadonlyContext`, the unified `Context` (callback + tool), `Identity`/`IdentityFromContext`, promote/delta wrappers, `StrictContextMock`, and the exact shortcut semantics of every callback type |
| [runner.md](runner.md) | `runner.Config`, `Run`/`RunLive`, `RunOption`s, session creation, event persistence, compaction and context-cache wiring, `MaxLLMCalls` |
| [models.md](models.md) | `model.LLM`, `Capabilities`, `LLMRequest`/`LLMResponse`, the model registry, `gemini`, `openaimodel`, `anthropicmodel`, `apigee`, context caching |
| [sessions.md](sessions.md) | `Session`/`State`/`Events`/`Event`/`EventActions`, `session.Service` and its in-memory, database and Vertex AI backends, the conformance suite, context compaction, pause/resume (`RequestInput`) |
| [tools.md](tools.md) | `tool.Tool`/`Toolset`, `functiontool`, `agenttool`, `mcptoolset`, `skilltoolset`, `toolsearch`, built-in tools (`geminitool`, `exitlooptool`, `loadmemorytool`, …), confirmation (HITL), `toolauth` |
| [workflows.md](workflows.md) | The graph engine: `Node`/`Edge`/routes, node kinds (agent, function, dynamic, tool, join, workflow), `NodeConfig`/retry, scheduler, state, fan-out, pause/resume, `RunNode` |
| [plugins.md](plugins.md) | `plugin.Config` lifecycle callbacks and their ordering, the plugin manager, built-in plugins (`loggingplugin`, `retryandreflect`, `functioncallmodifier`, `agentanalytics`) |
| [servers.md](servers.md) | `server/adkrest` (routes, `DevPrefix`, middleware, router registry), `authn`/`authz`, `adka2a`, `agentengine` |
| [services.md](services.md) | `artifact`, `memory`, `auth`, `telemetry`, and the `platform` seam (time, UUID, task runner) |
| [experimental.md](experimental.md) | `exp/` packages (appinfo, authflow, classifier, toolcallintegrity, vertexairagtool), `agentregistry`, configurable agents |
| [testing.md](testing.md) | httprr recordings, replay tests, `sessiontestsuite`, `platform` determinism seams, mocks; and the repo's coding/logging conventions |
| [local-extensions.md](local-extensions.md) | API surface added to this checkout beyond upstream v2: `session.Service.Clone` and `Splice` and their per-backend status |

## The ten rules (if you read nothing else)

1. **Everything is a stream.** `Agent.Run` and `Runner.Run` return
   `iter.Seq2[*session.Event, error]`. Range over it; never collect it into a
   slice, never block a producer goroutine on a slow consumer.
2. **Construct, don't implement.** Build agents with `llmagent.New`,
   `agent.New`, `sequentialagent.New`, etc. `agent.Agent` has an unexported
   `internal()` method precisely so outside packages cannot satisfy it.
3. **One context type now.** Tool and callback contexts were merged into
   `agent.Context` (embedding both `ReadonlyContext` and `InvocationContext`).
   Old code that typed params as `tool.Context` or `agent.CallbackContext` is
   gone; signatures take `agent.Context`.
4. **Callbacks short-circuit by rule.** `BeforeModel`/`BeforeTool` (and the
   `After*` counterparts) stop the chain and skip the call on non-nil result
   **or** error. `BeforeAgent` is different: only non-nil *content*
   short-circuits; an error is surfaced but the agent can still run.
5. **Read context read-only unless you mean to act.** `ReadonlyContext` is for
   instructions/tools that only inspect; mutations go through the wrapped
   `Actions()` / `State()` / `Artifacts()` on `Context`. Use
   `ReadonlyState()` when you must not write.
6. **State keys are scoped by prefix** — `app:`, `user:`, `temp:` — with bare
   keys defaulting to session state. `temp:` keys are stripped by
   `AppendEvent`. Instructions are `{key}` templates resolved at call time.
7. **Events carry actions, not side effects.** A tool or callback mutates the
   world by writing into `EventActions` (`StateDelta`, `ArtifactDelta`,
   `TransferToAgent`, `Escalate`, `RequestedToolConfirmations`, …); the runner
   applies them when the event is appended.
8. **Errors wrap sentinels.** `fmt.Errorf("%w: …", ErrX)`; detect with
   `errors.Is`. Key sentinels: `session.ErrNotFound`, `agent.ErrLLMCallsLimitExceeded`,
   `compaction.ErrCompaction`, `tool.ErrConfirmationRequired`.
9. **Never log model or user data.** Prompts, tool args/results, event content,
   bodies, headers, tokens are off-limits at every level; log shapes (counts,
   IDs, types). Library code writes no diagnostics to stdout/stderr; ADK has no
   logger yet, so return errors instead of printing (forbidigo-enforced).
10. **Read the source.** `.extern/adk` is the truth, and its `examples/` folder
    is the pattern library. `AGENTS.md` at the ADK repo root documents the
    conventions and the replayed-test workflow.

## Module facts

```text
module google.golang.org/adk/v2      (root module)
module google.golang.org/adk/plugin/agentanalytics   (submodule)
go 1.26.10

genai:  google.golang.org/genai      (all content/part/schema types come from here)
```

`internal/` is private and not public API; `exp/` is public but explicitly
unstable. `platform/` exists so tests and workflow engines can install
deterministic time and UUID providers on a context.
