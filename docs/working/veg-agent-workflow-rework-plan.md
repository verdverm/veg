# Agent workflow rework - design and work checklist

Status: WORKING DRAFT incorporating the notes and inline review comments.

References:

- `docs/working/veg-agent-workflow-rework-notes.md`
- `docs/working/veg-agent-workflow-rework-report.md`
- `TASKS.md`, section "Change tools and system prompt construction"

This document describes the target behavior and the work to get there. It does not prescribe implementation phases, dependencies, protocols, storage schemas, or concurrency policies.

## Session and client workflow

- A user creates a session from stored defaults.
- Session defaults include the selected agent, model, environment, and related settings.
- The `ctrl+*` dialogs can inspect and change those defaults.
- Session initialization creates the live agent and generates its system prompt once, at the start of the session.
- Responses, partial results, tool activity, setup activity, and errors are available to clients as streams where appropriate.
- Multiple agents can run in the background through the server.
- Agent progress continues independently of which chat view initiated it.
- Session lists expose whether an agent is running, done, waiting, or needs attention.
- SDK, API, CLI, TUI, and other clients remain able to access veg subsystems through an abstracted client boundary.
- Agent/chat work must not obstruct the eventual TUI that wraps the full veg subsystem set.

## Initial system prompt

The initial system prompt is composed once at session start. It is not regenerated from session state on each model iteration.

The agent configuration explicitly lists the prompt files to concatenate. Tools and environment configuration can contribute their relevant information. Existing prompt templating remains useful where agent authors need control over placement and composition.

Default composition order:

1. Agent prompt and configured extras.
2. Progressive-reveal guidance.
3. Minimal information about selected tools, skills, MCP, and subagents.
4. Project `AGENTS.md` / `CLAUDE.md` content.

Project `AGENTS.md` is always included in the initial system prompt. Other recognized project instruction files follow the configured defaults and user preferences for ordering, heuristics, and symlink handling.

The initial prompt contains stable agent, environment, and configuration information plus minimal capability guidance. Detailed skills, tool documentation, MCP information, subagent information, and optional references remain available through progressive reveal.

Scion is a reference for composing the live agent from flexible prompt/configuration pieces, not for making the veg harness equally flexible.

## Context after the first message

Project instruction discovery has two distinct destinations:

- Root/project `AGENTS.md` belongs in the initial system prompt.
- Nested `AGENTS.md` files and glob-matched references are injected into session history as normal tool request/response parts.

Automatic context injection should look like ordinary `fs_read` calls and results. It does not need a separate user-facing event fiction or special provenance presentation.

Context injection can use tool-call interception and request/response modification. Existing file-discovery and path-matching code can inform the implementation, but the glob-reference behavior needs clear documentation for both users and agents.

File contents loaded by ordinary tools also belong directly in tool results and session history. They must not be copied back into the system prompt through session state.

Permission behavior and automatic context injection need to work together and be documented together.

## Prompt-state removal

Remove the experimental prompt-content mechanisms:

- `cache_*` tools and aliases;
- `files:<agent>:` content state;
- `cache:<agent>:` content state;
- planning and subconscious prompt projections;
- dynamic file, cache, planning, and subconscious template sections;
- instructions that tell the model tool output will appear in the next system prompt;
- dynamic state-key and context-size prompt data.

Keep operational session state such as the selected agent/model and environment information. Provider prompt caching is unrelated to the removed agent-managed cache tools.

Old experimental sessions and prompt-state payloads do not constrain this rework. Backward compatibility with the old design is not required.

## Tools

### Audit and correction

Audit the existing tools, their configuration, registration, descriptions, and implementations. Cover missing registrations, unimplemented configured tools, stale prompt text, ignored arguments, output limits, and toolset expansion.

Correct the drift between what tools claim and what they actually do. Remove obsolete cache-oriented documentation and provider-specific leftovers.

### Direct results and request lists

- `fs_read` returns file content directly in its result.
- Other tools return their own output directly rather than relying on prompt rendering.
- Veg tools accept a list of requests in one call and return corresponding results.
- Request and result schemas are typed and documented per tool.
- Batching is defined for veg's actual tool contracts, not forced onto MCP toolsets or agent infrastructure merely because ADK represents several things through a common SDK interface.

The current hidden filesystem read limit and truncation behavior need correction as part of the filesystem-tool refresh.

### Filesystem and execution

- Filesystem tools should work more like their counterparts in other harnesses.
- Existing read/list/glob/grep/write/edit/delete behavior needs a consistent path, result, error, and documentation contract.
- Existing mkdir/rename/copy implementations need deliberate registration or removal.
- `currEnv` remains operational state.
- Read-only filesystem operations do not advance `currEnv`.
- Review exec/environment advancement so commands that do not change the filesystem do not create unnecessary environment versions.

### Progressive reveal

Add a dedicated discovery tool with list, search, and selectable detail levels.

Progressive reveal covers tools, toolsets, skills, MCP, subagents, context references, environments, and their documentation or supporting files. The initial prompt stays minimal; details are returned through tool history on demand.

### Session history

Add session-history capabilities for:

- create, read, and update, without delete in the initial tool;
- list/get and history ranges;
- search.

GMD-based search comes with the later import of core GMD functionality into veg. The intent is to archive the standalone GMD project after that move.

### Subagents

Provide one subagent tool with different parameters for different actions. It should support the background-agent workflow, including inspection and control of subagents, rather than only synchronous agent-as-tool invocation.

Subagent events and status belong in the same client-observable workflow as other agent activity.

### MCP

Remove the current hard-coded MCP integration style. MCP servers come from configuration, with a single-tool interface as the intended direction to validate against the actual MCP integration path.

### Configured commands

Use `better-commands` as a reference for project-defined commands similar to `package.json` scripts:

- named commands with descriptions;
- typed arguments and validation;
- cwd, environment, and timeout configuration;
- direct and streaming output.

Configured commands should provide a cleaner alternative to unrestricted bash for repetitive project operations.

### Lifecycle hooks and GMD tools

- Add lifecycle interception for tool guardrails and related behavior, using `better-toolcalls` as a reference.
- Add GMD-based tools when its core functionality moves into veg.
- Document new tools and their progressive-reveal metadata alongside their implementations.

## Configuration and compatibility

Agent configuration needs a new shape that can express the live-agent workflow without overloading the current instruction and `AgentsMD` fields.

It needs to cover:

- ordered prompt-file composition and optional templating;
- agent/model/environment defaults;
- tools and toolsets;
- skills and supporting files;
- MCP configuration;
- subagents;
- context and glob-reference rules;
- permissions;
- lifecycle hooks.

Built-in catalog definitions provide good defaults. Users can alter those defaults or define their configuration completely. Veg configuration remains CUE-based, with imported compatibility formats mapped into the same effective agent configuration.

Support:

- Markdown agent frontmatter;
- relevant agent metadata and permission fields;
- other harness dot directories and formats, including the selected `.opencode`, `.agents`, `.github`, and `.claude` conventions;
- optional user-defined source priority where conventions overlap.

Keep prompt composition and configuration-source compatibility as separate concerns. Retain the useful templating ideas from the existing prompt system and the referenced Scion configuration without copying either wholesale.

## Permissions

Build an initial permission system compatible with the selected OpenCode v1/v2 behavior and the Pi permission extension in use.

The work includes:

- tool and path permission rules;
- user-defined priority;
- bash parsing for chained and piped commands;
- inspection of inline scripts, including bash, Python, and JavaScript;
- permission checks for configured commands and other execution paths;
- integration with tool-call interception and automatic context injection;
- clear documentation of decisions and approval behavior.

Permissions belong in the execution path, not only in prompt instructions.

## Documentation

Document the actual workflow for both users and agents:

- session defaults and initialization;
- initial system-prompt composition and ordering;
- the unconditional initial project `AGENTS.md` behavior;
- nested `AGENTS.md` and glob-reference injection as normal tool history;
- progressive reveal and detail levels;
- tool request-list schemas and direct results;
- background execution and session status;
- permission behavior;
- configuration sources, frontmatter, and foreign-format mappings;
- lifecycle hooks and interception points.

Tool descriptions, agent prompts, CUE schemas, Go configuration types, and user documentation must describe the same behavior.

## Persistence work left for later

A database table rework is likely for rich subagent relationships, forking, and time travel. Keep that work out of the core prompt, tool, configuration, streaming, and background-agent changes.

Revisit persistence when those features are implemented and their actual query and lineage requirements are clear. This is not a requirement to preserve or migrate the discarded prompt-state architecture.

## Acceptance checks

- The system prompt is generated once at session start.
- Initial project `AGENTS.md` content is present in that system prompt.
- The system prompt does not change after ordinary file reads, writes, edits, or cache removal.
- Nested `AGENTS.md` and glob references appear as normal tool calls/results in history.
- `fs_read` and other tools return their output directly.
- Veg tools accept lists of requests under their documented schemas.
- No file or cache content is transported through `files:` or `cache:` prompt state.
- Responses, partial results, setup activity, and tool activity are observable by clients.
- Multiple agents run in the background, and session lists show running, waiting, done, and attention states.
- Progressive reveal returns detailed capability and reference information on demand.
- Native configuration, Markdown frontmatter, and supported foreign formats produce the intended live-agent configuration.
- Permission checks cover shell chains, pipes, inline scripts, and other execution paths.
- Prompt and user documentation match the implementation.

## Subplan: initial system-prompt construction

This section is a subplan for one piece of the full rework required above. It covers only prompt-related configuration and bookkeeping, initial prompt-source assembly, one-pass template rendering, static instructions, and mandatory root project `AGENTS.md` inclusion. It does not replace the remaining context-injection, tool, configuration-compatibility, permission, runtime, or documentation work in the full plan.

### Scope

This subplan includes:

- Prompt-related configuration and bookkeeping types.
- Raw prompt-source concatenation.
- One-pass template rendering.
- Static system instructions.
- Mandatory root project `AGENTS.md` inclusion.
- Removal of mutable session content from initial system-prompt construction.

Tool schemas, tool implementations, tool registration, and tool Markdown are excluded. Nested context injection into tool history remains required by the full plan but is deferred to subsequent context/tool work because it depends on that work.

### 1. Configuration types

Use explicit, separate types for agent prompts and project configuration:

```go
type Agent struct {
    // Existing agent fields.

    PromptFiles []string      `json:"promptFiles"`
    Project     ProjectConfig `json:"-"`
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

- `PromptFiles` defines the ordered agent prompt sources.
- `AgentsMD` is not reused as a second prompt-file mechanism.
- `ProjectConfig` holds project-originated configuration and context separately from agent configuration.
- `ContextFiles` holds project instruction documents; it does not imply that Markdown documents constitute all project configuration.
- `ContextFile.Content` is consumed during source concatenation, not exposed as template data.
- Do not add `Root`, `Loaded`, or similar redundant fields.
- Update only the corresponding Go and CUE prompt-configuration shapes.

### 2. Raw-source assembly

Construct one combined template source in this order:

1. Raw contents of files listed in `PromptFiles`.
2. Configured prompt-guidance sources.
3. Minimal capability-information sources.
4. Root project instruction documents.

Rules:

- Obtain agent prompt sources through the existing template map's raw `Source`.
- Concatenate raw sources before rendering.
- Always append root project `AGENTS.md`.
- Include other recognized root instruction documents only according to project configuration.
- Exclude nested project documents from the initial source.
- Do not render files independently.
- Do not create `promptSections`, `rootInstructions`, or equivalent template-data fields containing file contents.

### 3. Template rendering

Use the existing rendering utilities:

1. Create one template from the combined source with `templates.CreateFromString`.
2. Cross-register supporting templates using the existing renderer's pattern.
3. Render the combined template once.

Render data contains only configuration and metadata, such as:

- `config`;
- `agent`;
- environment metadata;
- minimal capability values.

It does not contain agent prompt contents, project document contents, loaded file contents, cache values, planning, subconscious state, or context-size projections.

### 4. Static instruction

- Generate the system prompt once during session initialization.
- Assign the rendered string to ADK's static `Instruction`.
- Do not use the per-iteration `InstructionProvider` for the new construction path.
- Ordinary file operations and mutable session state must not regenerate or alter the instruction.

### 5. Mutable prompt-state separation

Stop projecting the following into the initial system prompt:

- `files:<agent>:` content;
- `cache:<agent>:` content;
- planning and subconscious values;
- dynamically selected nested project documents;
- state-key listings;
- context-size values.

Operational state remains unchanged. Cache tools and their implementations remain untouched in this subplan. Provider prompt caching is unrelated to these prompt projections.

### 6. Deferred context injection

Nested `AGENTS.md` and glob-reference injection into ordinary tool history is still required by the full plan. It is deferred to subsequent context/tool work.

This subplan only ensures those documents are no longer included dynamically in the initial system prompt. It does not modify `fs_read`, tool schemas, tool behavior, or tool Markdown.

### 7. Existing partial work and reconciliation

The implementation attempt preceding this subplan left unvalidated, internally inconsistent partial work that must be reconciled before this subplan can be considered complete:

- `pkg/agent/config/types.go` replaced `Instruction` with `PromptFiles` and added an unapproved `Config.ProjectMD` field.
- `pkg/agent/agents/cue.go` added static-instruction construction and `BuildAgentWithSystemPrompt`, removed agent-Markdown merging, and left older renderer references inconsistent with those changes.
- `pkg/agent/agents/prompt.go` added an unapproved renderer that renders files independently and places rendered prompt sections in template data.
- `pkg/agent/runtime/handlers/common/create.go` added session-creation prompt rendering.
- `pkg/agent/runtime/handlers/common/chat.go` added stored-prompt usage and root-only project discovery.
- `pkg/agent/services/environ/dagger_fs_query.go` added `FindRootAgentFiles`.
- `.veg/embed/shared/system_prompt.md` and `.veg/embed/shared/session_capabilities.md` added unapproved composition templates.
- `pkg/templates` was not modified.
- No tool implementation or tool Markdown files were modified.

Reconciliation requirements:

- Account for every file listed above; either reshape it to this subplan or back out the premature change with a precise edit.
- Do not use checkout, deletion, or broad reset commands for reconciliation.
- Preserve the pre-existing `TASKS.md` and working-document changes.
- Do not treat the current partial implementation as validated or buildable.
- Reconcile these files as part of the prompt-construction diffs, not as unrelated cleanup.

Review boundaries:

- Reconcile existing premature edits with precise changes.
- Keep implementation diffs limited to prompt configuration, raw-source assembly, rendering, and directly required prompt templates.
- Do not modify tool implementations, tool registration, tool schemas, or any files under `.veg/embed/tools/`.
- Do not implement foreign-format loaders, new tools, cache-tool removal, session persistence changes, or runtime redesign.
- Format changed Go/CUE files and validate with `go install ./cmd/veg` and `veg version` after the prompt implementation is reviewed.
