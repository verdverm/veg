# Agents

Source: `agent/`, `agent/llmagent/`, `agent/workflowagents/`,
`agent/workflowagent/`, `agent/remoteagent/`. Import paths
`google.golang.org/adk/v2/agent` and friends. Paths are relative to the ADK repo
root.

This doc covers the `agent.Agent` interface and its constructors: `llmagent`
(the config-driven LLM agent, field by field), the workflow agents that
orchestrate by delegation, the `workflowagent` adapter, A2A remote agents, the
loader, and live streaming.

## The Agent interface

```go
type Agent interface {
    Name() string
    Description() string
    Run(InvocationContext) iter.Seq2[*session.Event, error]
    SubAgents() []Agent
    FindAgent(name string) Agent
    FindSubAgent(name string) Agent
    internal() *agent   // unexported: only constructors can make Agents
}
```

- You cannot implement `Agent` outside the module (that `internal()`). Build
  custom agents with `agent.New(agent.Config{Name, Description, SubAgents,
  BeforeAgentCallbacks, Run, AfterAgentCallbacks})`.
- `agent.New` rejects an empty `Name` and duplicate sub-agents. The name
  `"user"` is reserved for end-user input (not enforced by `agent.New`, but
  avoided by convention and required by some providers).
- `agent.Config.Run` is optional at construction; running an agent with no
  `Run` yields an error. Useful for placeholder nodes in a tree.
- `FindAgent` searches the tree including the receiver; `FindSubAgent`
  searches descendants only.

## llmagent — the LLM agent

```go
agt, err := llmagent.New(llmagent.Config{...})
```

`Config` fields, grouped:

**Identity / tree**
- `Name` (required, unique in tree), `Description`, `SubAgents`.
- `DisallowTransferToParent`, `DisallowTransferToPeers` — block implicit
  transfer tools the model would otherwise get.
- `Mode` — `ModeChat` (default for sub-agents; reachable via
  `transfer_to_agent`), `ModeTask` (finishes through a `finish_task` tool),
  `ModeSingleTurn` (no chat; default when used as a workflow node).
  Constants: `ModeUnset`, `ModeChat`, `ModeTask`, `ModeSingleTurn`.

**Model / generation**
- `Model model.LLM` (required).
- `GenerateContentConfig *genai.GenerateContentConfig` — temperature, safety,
  etc. Tools are NOT configured here; use `Tools`/`Toolsets`.
- `IncludeContents IncludeContents` — whether conversation history is sent.
  Unset, a single-turn workflow node sees only the current turn.

**Instruction**
- `Instruction string` — a template resolved at request time. `{key}` looks up
  session state (prefixes `app:`, `user:`, `temp:` supported); `{artifact.name}`
  inserts artifact text; `{var?}` makes a missing var non-fatal; `$`, `\` before
  `{` escapes it. A missing variable/artifact without `?` is an error.
- `InstructionProvider InstructionProvider` —
  `func(ctx agent.ReadonlyContext) (string, error)`. Takes over
  `Instruction`; `{}` are literal, so use
  `util/instructionutil.InjectSessionState` if you still want substitution.
- `GlobalInstruction` / `GlobalInstructionProvider` — same template rules;
  **only the root agent's takes effect** for the whole tree.

**Tools**
- `Tools []tool.Tool`, `Toolsets []tool.Toolset`.

**Callbacks** (all take the unified `agent.Context`; see
[contexts-and-callbacks.md](contexts-and-callbacks.md) for shortcut rules)
- `BeforeAgentCallbacks []agent.BeforeAgentCallback`,
  `AfterAgentCallbacks []agent.AfterAgentCallback`
- `BeforeModelCallbacks []BeforeModelCallback`,
  `AfterModelCallbacks []AfterModelCallback`,
  `OnModelErrorCallbacks []OnModelErrorCallback`
- `BeforeToolCallbacks []BeforeToolCallback`,
  `AfterToolCallbacks []AfterToolCallback`,
  `OnToolErrorCallbacks []OnToolErrorCallback`

```go
type BeforeModelCallback func(ctx agent.Context, llmRequest *model.LLMRequest) (*model.LLMResponse, error)
type AfterModelCallback  func(ctx agent.Context, llmResponse *model.LLMResponse, llmResponseError error) (*model.LLMResponse, error)
type OnModelErrorCallback func(ctx agent.Context, llmRequest *model.LLMRequest, llmResponseError error) (*model.LLMResponse, error)
type BeforeToolCallback  func(ctx agent.Context, tool tool.Tool, args map[string]any) (map[string]any, error)
type AfterToolCallback   func(ctx agent.Context, tool tool.Tool, args, result map[string]any, err error) (map[string]any, error)
type OnToolErrorCallback func(ctx agent.Context, tool tool.Tool, args map[string]any, err error) (map[string]any, error)
```

**Structured input/output**
- `InputSchema *genai.Schema` — schema when the agent is used as a tool.
- `OutputSchema *genai.Schema` — structured reply. When set, ADK injects a
  `set_model_response` tool so the model can still call other tools and then
  emit a typed answer. Whether the schema is sent *natively* alongside tools
  depends on `model.LLM.Capabilities().AcceptsOutputSchemaAndTools`.
- `OutputKey string` — write the final reply (or parsed output-schema value)
  into session state under this key (so later turns/instructions can read it).
- `OutputArtifact string` — instead save the final text reply as a versioned
  artifact; the event carries `Saved artifact "<name>" (version <N>).` instead
  of the body. Requires an artifact service on the runner; incompatible with
  `RunLive` and with the `set_model_response` workaround path. Nothing is saved
  in `ModeTask`.

## Workflow agents (orchestration by delegation)

- `sequentialagent.New(Config{Name, Description, SubAgents})` — runs
  sub-agents in order; it also injects a `task_completed` completion tool into
  the last sub-agent so the model can end the sequence early.
- `loopagent.New(Config{Name, Description, SubAgents, MaxIterations})` —
  repeats sub-agents `MaxIterations` times (0 = until a sub-agent escalates or
  the context is done). A sub-agent error ends the loop; no sub-agents = no-op.
- `parallelagent.New(Config{Name, Description, SubAgents})` — runs sub-agents
  concurrently in isolated branches.
- `workflowagent` wraps a `workflow.Workflow` (a node/graph, see
  [workflows.md](workflows.md)) as an `agent.Agent`.

All three workflow agents also support `RunLive` where applicable (see tests in
`agent/workflowagents/*`).

## Remote agents (A2A)

`agent/remoteagent.NewA2A(A2AConfig)` talks to a remote agent over the A2A
protocol. `A2AConfig` covers the endpoint/card, client, and hooks:
`BeforeA2ARequestCallback`, `AfterA2ARequestCallback`, `A2AEventConverter`,
`A2ARemoteTaskCleanupCallback`. There is also an `a2a_agent` under
`agent/remoteagent/v2` for the v2 protocol surface.

## Loader

`agent.Loader` enumerates multiple agents by name:
`NewSingleLoader(a)`, `NewMultiLoader(root, agents...)` (rejects duplicate
names), with `ListAgents() []string` (sorted), `LoadAgent(name)`, `RootAgent()`.

## Live agents

Live (bidirectional streaming) support is optional per agent: types live in
`agent/live.go` (`LiveSession`, `LiveRequest`, `LiveRunConfig`), implemented by
`llmagent` (with `RunLive`) and driven by `runner.RunLive`.

## Runner-side modes worth remembering

The runner wraps a standalone agent in a synthetic single-node workflow
(`workflow.WithRootWrapper`) so every execution goes through the graph engine;
the wrapper exists mainly to keep node paths identical to the adk-python
reference recordings.
