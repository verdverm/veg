# Prompt construction and tool-call rework

References: `docs/working/veg-agent-*.md`

## Status

- Prompt construction is partial and does not compile.
- Tool-call changes have not started.
- `go install ./cmd/veg` fails in `pkg/agent/agents`.

The plan below stays within prompt construction and tool calls.

# 1. Prompt construction

## Configuration and bookkeeping

Use separate types for agent prompt sources, agent-owned context documents, and project-originated context documents:

```go
type Agent struct {
    Name        string   `json:"name"`
    Model       string   `json:"model"`
    Description string   `json:"description"`
    PromptFiles []string `json:"promptFiles"`

    Tools     []string `json:"tools"`
    Toolsets  []string `json:"toolsets"`
    Mcp       []string `json:"mcp"`
    SubAgents []string `json:"subagents"`

    AutoLoadWorkdir bool              `json:"autoLoadWorkdir"`
    Environ         string            `json:"environ,omitempty"`
    AgentsMD        map[string]string `json:"-"`

    Project ProjectConfig `json:"-"`
}

type ProjectConfig struct {
    ContextFiles map[string]ContextFile
}

type ContextFile struct {
    Path     string
    Content  string
    Metadata map[string]any
}
```

Their roles are different:

- `PromptFiles` is the ordered list of agent prompt templates to concatenate.
- `AgentsMD` remains available for agent-owned contextual Markdown. It is not a second initial-prompt list.
- `Project.ContextFiles` contains project documents discovered in the session environment. Root entries are selected for initial prompt construction; nested entries remain available for later context injection.

Replace the incorrect `Config.ProjectMD` addition with `Agent.Project`. Remove `Agent.Instruction` directly. Update `.veg/agents.cue` and `schemas/agentic/agent.cue` to declare `promptFiles` and update each agent definition, for example:

```cue
agents: coding_assist: {
    description: "Veggie Code, a sophisticated assistant for senior developers."
    promptFiles: [
        "agents/coding_assistant.md",
    ]
    environ: "veg-agent"
    tools: [/* existing tools */]
}
```

Do not add the new `system_prompt.md` or `session_capabilities.md` composition files.

## Raw-source assembly and rendering

Use the two-argument renderer:

```go
func RenderSystemPrompt(cfg *config.Config, agt config.Agent) (string, error)
```

Its implementation should:

1. Iterate `agt.PromptFiles` in order.
2. Obtain each prompt file from `cfg.Templates[name].Source`.
3. Select root project documents from `agt.Project.ContextFiles`. Always select root `AGENTS.md`; do not select nested documents.
4. Concatenate the raw prompt sources followed by the raw root project sources.
5. Create one template with `templates.CreateFromString`.
6. Cross-register supporting templates using the existing renderer's pattern.
7. Render the combined source once.
8. Return the rendered string.

Template data contains configuration and metadata, not prompt sections or project document contents:

```go
data := map[string]any{
    "config": cfg,
    "agent":  agt,
    "env": map[string]any{
        "name": agt.Environ,
    },
}
```

In particular, remove the current `promptSections` and `rootInstructions` data fields and the extra `system_prompt.md` rendering pass. Project documents participate through source concatenation, not template interpolation.

## Static agent instruction

In `buildAgentWithPrompt`, capture the rendered string through a provider closure:

```go
prompt := systemPrompt
c := llmagent.Config{
    Name:        agt.Name,
    Model:       mdl,
    Description: agt.Description,
    InstructionProvider: func(agent.ReadonlyContext) (string, error) {
        return prompt, nil
    },
}
```

This avoids ADK's per-request session-state placeholder substitution on `Instruction` while returning the same precomputed string every time.

Keep the existing legacy rendering helpers, prompt-data helpers, and callback bookkeeping. Adjust only the old `Agent.Instruction` references needed for compilation. Do not delete `PrepareDataWithNameAndState`, `RenderInstructionsWithNameAndState`, or the before-model callback as part of this work.

## Configured session defaults

Users must be able to configure the values used when session creation fields are omitted:

```go
type SessionDefaults struct {
    Agent   string `json:"agent"`
    Model   string `json:"model"`
    Environ string `json:"environ"`
}

type Config struct {
    // Existing fields.
    Defaults SessionDefaults `json:"defaults"`
}
```

Add the corresponding CUE shape without choosing new hard-coded values:

```cue
defaults: {
    agent:   string
    model:   string
    environ: string
}
```

At the start of `SessionCreate`, resolve explicit payload values over these configured defaults. Resolve an omitted model from `Agent.Model` and an omitted environment from `Agent.Environ` when no session default supplies one. Store the resolved values in session state.

## Session initialization

`SessionCreate` should perform this sequence:

1. Resolve agent, model, and environment from payload and configured defaults.
2. Load the selected agent.
3. Create or select the environment.
4. Call the existing recursive `FindAgentFiles` once for that environment.
5. Convert the returned path/content map into `agt.Project.ContextFiles`, retaining every discovered document for later selection.
6. Call `RenderSystemPrompt(cfg, agt)`.
7. Store the final rendered string as `sessionState["systemPrompt"]`.
8. Create the session with its resolved operational state.

The renderer itself selects only root documents. Recursive discovery does not mean recursive inclusion in the initial prompt.

The new `FindRootAgentFiles` helper is unnecessary duplication and should be removed. Keep `FindAgentFiles` as the single discovery operation.

## Chat use

`SessionChat` should:

1. Load the session.
2. Read the resolved agent/model values from session state.
3. Read the rendered `systemPrompt` string.
4. Pass that string to `BuildAgentWithSystemPrompt`.
5. Build and run the agent without rediscovering project documents or rendering prompt content again.

`PromptFiles` is the configuration-time list. `systemPrompt` is the resulting string stored by the session; these are not competing representations.

`SessionPromptRender` should return the session's stored `systemPrompt` rather than invoking the old mutable renderer.

## Prompt-source cleanup

Remove dynamic template sections for loaded files, cached values, planning, subconscious values, selected nested project documents, state keys, and context size from the prompt sources used by `promptFiles`.

Remove statements claiming that tool output will appear in a later system prompt. Keep unrelated legacy helpers and files alone.

## Current prompt diff corrections

- `pkg/agent/config/types.go`: replace `ProjectMD` with the project types on `Agent`; retain `AgentsMD`; remove `Instruction`.
- `pkg/agent/agents/prompt.go`: replace independent file rendering and prompt-section template data with raw concatenation and one render.
- `pkg/agent/agents/cue.go`: fix the renderer call, restore imports still used by retained code, remove direct `Instruction` dependencies, and use the captured-string provider.
- `create.go`: resolve configured defaults, populate `agt.Project` from `FindAgentFiles`, and call the two-argument renderer.
- `chat.go`: consume the stored string without discovery or rendering.
- `session_ops.go`: inspect the stored prompt.
- `dagger_fs_query.go`: remove the duplicate root-only discovery addition.
- `.veg/embed/shared/system_prompt.md` and `session_capabilities.md`: exclude these additions.

# 2. Tool calls

## Direct results and read ranges

Change `fs_read` so its function response contains file content directly. Its request supports line selection and its result describes the returned range:

```go
type ReadRequest struct {
    Path      string `json:"path"`
    StartLine int    `json:"startLine,omitempty"`
    EndLine   int    `json:"endLine,omitempty"`
}

type ReadResult struct {
    Index     int    `json:"index"`
    Path      string `json:"path"`
    Content   string `json:"content,omitempty"`
    StartLine int    `json:"startLine,omitempty"`
    EndLine   int    `json:"endLine,omitempty"`
    Truncated bool   `json:"truncated,omitempty"`
    Status    string `json:"status"`
    Error     string `json:"error,omitempty"`
}
```

Add a range-read operation to the Dagger environment service. Lines are one-based at the tool boundary and converted to Dagger's offset/limit options in the service. Keep the existing read cap explicit and return whether more lines remain.

Remove session-state storage of file contents from filesystem reads, writes, edits, and deletes. Tool history now carries read content. `currEnv` remains operational state.

Remove cache tool registration and their use from agent configuration and active prompt sources. Remove prompt statements that depend on cache or file-content projections.

## Typed request lists

Each veg tool accepts a list of its own request type and returns corresponding results:

```go
type ReadArgs struct {
    Requests []ReadRequest `json:"requests"`
}

type ReadResults struct {
    Results []ReadResult `json:"results"`
}
```

Apply this pattern to the filesystem tools and `exec` using their actual request fields. Do not introduce a generic request union shared by different tools.

Read batches execute in order and return results at the same indexes. Each item reports its own path and error where applicable.

## Changes to each configured tool

Only tools currently configured in `.veg/tools.cue` are part of this update. Unregistered mkdir/rename/copy implementations and other unused experimental tools remain unchanged.

Every result below also has `index`, `status`, and optional `error` fields. Existing `output`, `stdout`, and `stderr` fields remain direct result content rather than being moved into session state.

| Tool | Each item in `requests` | Each corresponding result | Implementation change |
| --- | --- | --- | --- |
| `fs_read` | `path`, optional `startLine`, optional `endLine` | `path`, `content`, returned line range, `truncated` | Use the new Dagger range-read operation. Do not store file content in session state. |
| `fs_list` | `path` | `path`, `output` | Call `ReadDirectory` for each path against the same current environment URI. Keep the ordered directory listing in `output`. |
| `fs_glob` | `glob` | `glob`, `output` | Call `GlobDirectory` for each pattern. Keep matches in `output` and retain the existing result-limit behavior. |
| `fs_grep` | `path`, `glob`, `regexp` | `path`, `output` | Extend the Dagger grep operation so all three arguments are honored. The current implementation ignores `path` and `glob`; carrying those arguments into a batch without fixing them would preserve false schema claims. |
| `fs_write` | `path`, `content` | `path` | Apply each `WithFile` change sequentially to one working Dagger container. Publish one final environment version for the whole call. Do not copy content into session state. |
| `fs_edit` | `path`, `edits` | `path`, `content` | Read each file from the working container, apply that request's edits in order, and write it back to the same working container. Return the resulting content directly. Multiple requests for one path therefore see earlier edits from the same call. |
| `fs_del` | `path` | `path` | Stat and remove each path from the same working container, then publish one final version. Remove only the environment mutation bookkeeping, not unrelated operational state. |
| `exec` | `script` | `exitCode`, `stdout`, `stderr` | Execute scripts sequentially, with each script running in the container produced by the previous script. Capture each script's output and exit code separately. Publish only the final container once. |

`fs_list`, `fs_glob`, `fs_grep`, and `fs_read` never change or publish the environment. A nonzero `exec` exit code is returned in that request's result and does not by itself reorder the batch. Infrastructure failures that prevent producing a trustworthy final container abort publication and identify the failing request.

The configured cache tools are removed rather than batched:

- Remove `cache_put` and `cache_del` from `.veg/tools.cue`, agent tool lists, the cache-only toolset, and the active registration switch.
- Remove their active prompt documentation and all instructions that depend on cached content appearing in prompts.
- Leave unrelated cache implementation files and inactive experimental definitions alone unless required for compilation.

Update each corresponding file under `.veg/embed/tools/` with its exact request-item and result-item schema. Update `fs_query` and `fs_mutate` toolsets only to reflect the configured tools; do not add new tools to the hot path.

## One environment snapshot per mutating tool call

A mutating batch is one environment operation from the perspective of version advancement:

1. Look up the current Dagger container once.
2. Validate the request list before publishing changes.
3. Apply requests sequentially to that container, so later requests see earlier changes in the same call.
4. Synchronize intermediate containers when needed to obtain per-request results, but publish only the final container.
5. Increment the environment tag once and persist that final container once.
6. Update `currEnv` once with the resulting URI.

Do not implement a batch by repeatedly calling the existing single-request mutators. Those methods synchronize, persist, and increment the tag for every item.

Add batch-oriented environment methods in `dagger_fs_mutate.go` that operate on one looked-up Dagger container. The tool handlers translate their typed request lists into those operations. A failed batch does not publish a new environment version; its error identifies the failing request index.

Apply the same rule to an `exec` request list: execute sequentially in one environment operation and persist one resulting environment version for the tool call.

## Project context as batched tool history

Project discovery already populated `Agent.Project.ContextFiles` during session initialization. Use that map for selection rather than rediscovering every document on each turn.

When an ordinary filesystem read accesses path `p`:

1. Select applicable nested `AGENTS.md` entries using their directory relationship to `p`.
2. Exclude root `AGENTS.md`, already present in the initial prompt.
3. Exclude documents already injected for the session.
4. Construct one `fs_read` request list containing all newly selected paths.
5. Return one corresponding result per path, with file content direct in each result.
6. Append the batched function call and its batched function response to session history as a normal tool interaction.

Use the existing session event path to create the call/response pair with matching tool name and call ID. The interaction is one batched read, not one synthetic interaction per document.

For glob-matched references, use Dagger as the filesystem and matching contract:

- Patterns are evaluated with Dagger directory globs in the session environment.
- Paths are environment/workdir paths, not host paths.
- Selected reference paths are added to the same batched `fs_read` request list as nested instruction files.
- Deduplication occurs before constructing the batch.

Update the filesystem tool Markdown to describe direct results, request lists, ranges, and errors. Remove claims that content is cached into a subsequent system prompt.

## Current tool diff status

No tool implementation or tool Markdown has been changed yet. The work consists of:

- Direct ranged `fs_read` results.
- Typed request-list inputs and corresponding outputs.
- Removal of prompt-content state writes and cache registration.
- One Dagger environment snapshot/version per mutating tool call.
- Batched nested-instruction and glob-reference reads in session tool history.
- Matching tool descriptions.

# Validation

Format changed Go files, then run the repository's routine validation:

```sh
gofmt -w <changed-go-files>
go install ./cmd/veg
veg version
```
