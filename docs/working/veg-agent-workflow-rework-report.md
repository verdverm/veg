# Agent workflow rework - current-state report

Status: SECOND ITERATION, based on static inspection of veg and the explicitly referenced examples in `~/verdverm/agentic`. No dependency source was inspected for this iteration.

Companion documents: `docs/working/veg-agent-workflow-rework-plan.md` and `docs/working/veg-agent-workflow-rework-notes.md`.

## Scope

This report covers the request in `TASKS.md` under "Change tools and system prompt construction":

- system prompt construction and rendering;
- discovery and injection of `AGENTS.md` and related files;
- filesystem, execution, cache, MCP, and agent-as-tool registration;
- session state used to carry prompt content;
- current mismatches between tool implementations and their prompt text;
- constraints relevant to moving context into session event history;
- client-independent execution, event streaming, background sessions, and run status;
- the expanded tool roadmap, configured commands, subagents, session history, and MCP;
- configuration layering, frontmatter, permissions, and lifecycle hooks;
- the boundary between near-term workflow changes and later persistence work.

This is not a runtime trace or a model-quality evaluation. No agent session or live gateway was exercised. The referenced `better-*` plugins and overlay files are design inputs, not evidence of behavior in veg.

## Executive summary

The current implementation uses the system instruction as a mutable context store. File contents, selected instruction files, cache values, planning text, and environment information are rendered into that instruction from ADK session state. The instruction provider is evaluated for each agent invocation, including successive model calls needed to process tool calls. Agents are also rebuilt for every user chat turn.

`fs_read` does not return file content as its tool result. It returns only path and status, stores the content under a `files:<agent>:<path>` state key, and relies on the next instruction rendering to expose the content. Consequently, reading a file changes the system message at the front of the next model request. The same mechanism updates the prompt after file writes and edits.

Before each user turn, the runtime recursively discovers and reads every `AGENTS.md`, `CLAUDE.md`, and `GEMINI.md` in the current environment. The prompt builder then selects root files and files whose directory prefix matches an already loaded file. This is prompt-time injection, not a sequence of `fs_read` calls and responses in session history.

The target direction in `TASKS.md` reverses that arrangement: construct stable session instructions once, put file contents in ordinary tool-result history, remove cache/memory/subconscious behavior, batch tool operations, and progressively disclose capabilities and references. The largest context-design issue remains how system-initiated context loads should be represented as valid ADK function-call/function-response event pairs without pretending that the model requested them.

The second iteration adds a more fundamental runtime finding: the current event stream belongs to the handler that initiated a chat, not to the durable session. Model streaming is disabled, active-run state is held in a process-local map, and there is no replayable veg event envelope or lightweight session-status projection. Consequently, stable prompts and better tools alone would not deliver the requested background-agent workflow. A transport-neutral application service, run supervisor, and session event stream need to precede or accompany the prompt/tool changes.

The notes also broaden the target from a prompt fix into a configuration and capability system. Built-in catalog defaults, user/project overrides, configured commands, skills, generic MCP configuration, a unified subagent tool, session-history search, and an initial permission system all need places in the normalized agent document. These should extend one architecture rather than become independent registries. The relational model can remain unchanged for the first milestones; rich subagent graphs, forks, and time travel stay late.

## Terminology

The implementation and task text use "turn" and "iteration" loosely. This report distinguishes:

- **Session**: the durable ADK session, including events and state.
- **Run**: one supervised execution attempt within a session, with its own lifecycle and event stream. The current code has no first-class run abstraction.
- **Effective revision**: the proposed immutable agent/prompt/capability configuration used to initialize a session or child run.
- **User turn**: one call to `SessionChat` with one user message.
- **Agent invocation**: execution of an ADK agent within a user turn.
- **Model iteration**: one LLM request. A user turn can contain several iterations as tool calls are executed and their results are sent back to the model.
- **System instruction**: the ADK `SystemInstruction`, converted by the OpenAI Chat Completions adapter into a leading system message.
- **Tool history**: persisted function-call and function-response content in session events.
- **Prompt cache**: provider/gateway reuse of an identical request prefix. This is distinct from veg's `cache_*` tools and ADK session state.
- **Operational state**: values such as `currEnv` that select the current environment version. Removing prompt caches does not imply removing this state.

## Current execution path

### Configuration loading

1. `Runtime.BackfillAgentic` in `pkg/agent/runtime/runtime.go` decodes `#veg`-tagged CUE values into `pkg/agent/config.Config`.
2. Embedded Markdown files become Go templates in `Config.Templates`.
3. `prepareTemplates` also imports files below `Config.EmbedDir`, whose default is `.veg/embed`, and cross-registers templates.
4. Agent, model, tool, toolset, environment, and embed configuration is combined from CUE. The current project definitions are mainly in `.veg/agents.cue`, `.veg/tools.cue`, `.veg/models.cue`, and `.veg/envs.cue`.
5. `schemas/agentic/agent.cue` describes the canonical agent subset. The local `.veg/agents.cue` has a parallel local shape, so these files and the Go structs form one contract that must be changed together.

There is no current Markdown-frontmatter agent loader, no foreign dot-directory adapter, and no skill registry in `pkg/agent/config`. `Agent.AgentsMD` exists as a Go field but is excluded from JSON decoding with `json:"-"`; the local project configuration does not populate it.

### Session creation

`SessionCreate` in `pkg/agent/runtime/handlers/common/create.go` stores initial agent, model, environment-name, and environment URI values in session state. It does not render or store a system prompt and does not seed context-read events.

`SessionChat` in `pkg/agent/runtime/handlers/common/chat.go` then performs the following for each user turn:

1. Load the durable session.
2. Read `currEnv` from session state.
3. If an environment exists, call `FindAgentFiles` to discover and read context Markdown files.
4. Call `agents.BuildAgent`, constructing a new ADK agent, tools, subagents, callbacks, and instruction provider.
5. Construct a new ADK runner.
6. Run the agent with the new user message.

The `common.Session` object also notes open questions about per-turn versus reusable runtime objects. No long-lived per-session agent or immutable compiled prompt currently exists.

Creation stores the selected agent/model/environment strings, but `SessionChat` accepts agent and model again from each payload instead of deriving them exclusively from the durable effective session configuration. The TUI also changes these values through generic session-state writes. There is no validated configuration revision or explicit initialization boundary connecting a dialog change to prompt recompilation.

### Execution ownership, streaming, and client abstraction

The runtime has shared `common` functions and separate WebSocket/REST handlers, but this is not yet the requested abstract client to all veg subsystems:

- The Charm TUI calls `common.SessionCreate`, `SessionChat`, and session operations directly in process.
- WebSocket handlers call the same functions and then own the event-forwarding loop.
- REST handlers expose session and environment operations, but there is no common versioned application API for starting runs, subscribing to their events, inspecting run status, or attaching another client.
- `common.Runtime` exposes ADK session/model/config concerns directly. It is an agent runtime interface, not a general veg subsystem facade.

The active execution model has several concrete limitations:

| Area | Current behavior | Workflow consequence |
| --- | --- | --- |
| Run ownership | `SessionChat` creates channels and a cancellation function, then stores one `common.Session` in a process-local map keyed by session ID | A second run for the same session replaces the handle; there is no per-session admission policy or durable run record |
| Concurrent requests | WebSocket messages are each handled in a new goroutine | Separate sessions can start concurrently, but ordering and same-session concurrency are uncontrolled |
| Event delivery | The initiating WebSocket handler ranges over that run's channel and sends raw ADK events only to that client | Disconnecting or switching clients loses the live attachment; other interested clients receive no run events |
| TUI delivery | A goroutine consumes events only to request redraws, after which the UI reloads session state | Durable history is the rendering source, but there is no shared stream protocol with the server clients |
| Partial model output | `agent.StreamingModeNone` is hard-coded | Token-level/partial assistant streaming is not enabled on this path |
| Completion | The runner goroutine does not close `EventChan` or `ErrorChan` | WebSocket/TUI consumers have no reliable channel-completion signal |
| Errors | The WebSocket loop checks `ErrorChan` only while processing an event | A terminal error without another event can be missed |
| Status | Durable sessions contain state/events/last-update only | There is no running, waiting, blocked, needs-attention, completed, or canceled run projection |
| Session lists | WebSocket list responses include state and every event for each returned session | List cost and payload grow with full histories; status-only refresh has no lightweight representation |
| Setup | Environment creation occurs synchronously before session creation returns | Provisioning, prompt compilation, and bootstrap are not independently observable setup stages |

Cancellation is process-local and appends a synthetic ADK event. It does not provide a general run lifecycle or recovery mechanism. The unknown-session guard in `sessionCancel` also uses `if !ok && s == nil`, which does not safely handle the ordinary missing-key case. These are runtime-spine issues, not reasons to redesign the database immediately.

### Required execution and event distinction

Three concepts are currently conflated and need separate contracts:

1. **Durable model history**: ADK events that must reconstruct valid model requests, including user messages and paired tool calls/results.
2. **Runtime observations**: setup, run-status, permission, tool-progress, error, and completion notifications for clients. Some may be persisted; token deltas and high-frequency progress need not become model history.
3. **Derived session/run summaries**: small status projections for lists, badges, attention indicators, and subscriptions. These should not require sending full event logs.

A process restart currently loses active run handles. The first background-execution milestone can define recovery as explicit inspection/retry rather than automatic continuation. A server is required for execution independent of a connected client; an in-process TUI can use the same application service without becoming a second workflow implementation.

### Instruction rendering

`BuildAgent` in `pkg/agent/agents/cue.go` sets `llmagent.Config.InstructionProvider` to `RenderInstructions`. ADK v2 documents that an instruction provider is called on each agent invocation. Its instruction processor invokes the provider while preprocessing each LLM request.

`RenderInstructionsWithNameAndState` performs these steps:

1. Select a named instruction template from `Config.Templates`, or treat `Agent.Instruction` as inline template source.
2. Cross-register all other templates for inline instructions.
3. Build template data from the entire current session state.
4. Render the template.
5. If the output contains `CONTEXT SIZE:`, set `contextSize` to the byte length of the first rendering and render a second time.

The instruction is therefore dynamic by construction. Even if its text happens to remain unchanged, the provider still recomputes discovery-derived data and renders it for model iterations.

The separate `SessionPromptRender` API calls the same renderer on demand for inspection. Any replacement must decide whether this API returns only the stable system instruction or a full request preview including bootstrap history.

## Data currently rendered into instructions

`PrepareDataWithNameAndState` in `pkg/agent/agents/cue.go` builds:

| Template key | Source | Current use |
| --- | --- | --- |
| `env` | `basedir` from session state | Environment details; only `basedir` is populated here |
| `config` | Whole agentic config | Available to templates |
| `agent` | Current agent config | Available to templates |
| `files` | All `files:<agent>:<path>` state entries | Full loaded-file contents, sorted by path |
| `cache` | Other `cache:<agent>:<key>` entries | Dynamic cache section, sorted by key |
| `planning` | `cache:<agent>:planning` | Planning prompt section |
| `subconscious` | `cache:<agent>:subconscious` | Subconscious prompt section |
| `agentsMd` | Selected agent/environment instruction files | Full contextual instructions |
| `allAgentsMd` | Every configured/discovered instruction file | Full path/content list available to templates |
| `stateKeys` | Every session-state key | Debugging/introspection |
| `contextSize` | Byte length of first rendering | Second rendering when requested by a template |

### File selection and contextual instructions

`FindAgentFiles` in `pkg/agent/services/environ/dagger_fs_query.go`:

- recursively globs `**/AGENTS.md`, `**/CLAUDE.md`, and `**/GEMINI.md`;
- reads the complete contents of every match;
- returns a path-to-content map;
- has no configured include/exclude list, frontmatter parsing, relevance metadata, or glob references;
- runs again on every user chat turn and on explicit prompt rendering.

`PrepareDataWithNameAndState` selects `agentsMd` as follows:

- Root-level configured and discovered files are always included.
- A nested file is included when its directory is a string prefix of any path in the `files` state collection.
- The prefix test is string-based rather than path-boundary-aware.
- Selection depends on files loaded through `files:<agent>:` state, not on tool-history reads.
- File maps are sorted before rendering, but discovery itself reads all candidates regardless of selection.

The default coding prompt includes `shared/dynamic/project-agent-instructions.md`, which emits every selected file as an `<extra-instructions><file ...>` block. It also includes `shared/files/dynamic.md`, which emits all state-backed file contents.

### Cache and subconscious behavior

The cache tools write ADK session state under `cache:<agent>:<key>`. There is no separate cache-read tool because the next system instruction exposes values automatically. Special keys named `planning` and `subconscious` receive dedicated template data.

The old prompt tree contains cache, planning, and subconscious instructions, including directions to update subconscious values every turn. There are no separately registered tools named `memory` or `subconscious`; those behaviors are implemented through cache state and prompt templates.

This mechanism is different from model-provider prompt caching. Removing `cache_*` tools will remove the agent-managed key/value prompt store, but it will not by itself control provider caching.

## Current tool construction and behavior

### Registration

`buildTools` in `pkg/agent/agents/cue.go` supports:

- cache write/edit/remove;
- `fs_read`, `fs_list`, `fs_glob`, `fs_grep`;
- `fs_edit`, `fs_write`, `fs_del`;
- `exec`;
- agents referenced as `@agent-name` through `agenttool`.

`buildMcp` separately constructs GitHub, Tavily, and QuickBooks MCP toolsets from hard-coded names.

Important registration gaps:

- `FilesysMkdir`, `FilesysRename`, and `FilesysCopy` exist but cannot be selected by `buildTools`.
- `NewSummer` and `NewSubber` exist in `pkg/agent/tools/mathy.go` but are not registered.
- `Agent.Toolsets` and `Config.Toolsets` exist, and `.veg/tools.cue` defines toolsets, but `buildTools` iterates only `Agent.Tools`. These declarative toolsets are not expanded into ADK tools.
- Several configured agents reference unimplemented `search` and `fetch` tools.
- No progressive-disclosure tool or dynamic capability registry is present.

### Tool inventory

| Tool | Actual input/result | State/history behavior |
| --- | --- | --- |
| `fs_read` | One `path`; returns `path`, `status`, optional `error` | Reads environment file, writes full content to `files:<agent>:<path>`; content is not in the function result |
| `fs_list` | One `path`; returns newline-separated names in `output` | Result is in history; no file/list state is written |
| `fs_glob` | One `glob`; returns newline-separated matches in `output` | Result is in history; no state is written |
| `fs_grep` | `path`, `glob`, `regexp`; returns formatted matches in `output` | Result is in history; implementation ignores `path` and `glob` when calling the environment service |
| `fs_write` | One `path`, one `content`; returns status | Replaces environment file, updates `currEnv`, and writes content to `files:<agent>:<path>` |
| `fs_edit` | One `path`, list of environment `EditOp` values | Applies edits, updates `currEnv`, and writes resulting full content to `files:<agent>:<path>` |
| `fs_del` | One `path`; returns status | Deletes environment path, updates `currEnv`, and deletes the corresponding file-state key |
| `exec` | One `script`; returns exit code/stdout/stderr/status | Executes in the current environment and updates `currEnv` |
| `cache_write` | One `key`, one `value` | Writes `cache:<agent>:<key>` |
| `cache_edit` | One key/old/new/expected count | Reads and replaces cached text; contains inconsistent state-key lookup behavior |
| `cache_del` | One `key` | Deletes both `cache:<agent>:<key>` and `files:<agent>:<key>` |
| Agent as tool | ADK `agenttool` behavior | Recursively builds the referenced agent and its instruction provider |
| MCP | External toolset schemas | Constructed by ADK MCP toolsets; no veg batching wrapper |

`fs_edit` already supports multiple edits within one file, but that is not the requested general ability to submit multiple independent tool requests in one call. `exec` accepts a multi-command shell script, which is also different from a typed list of independent execution requests with per-request results.

### Read ranges and output limits

`FilesysRead` accepts no start or end line. `localEnviron.ReadFile` has a TODO for offset/limit and currently calls Dagger with:

- `OffsetLines: 0`;
- `LimitLines: 2000`.

Thus the underlying service always requests at most 2000 lines, but the tool exposes no range control, no returned range metadata, and no indication in its result that truncation occurred.

### Environment state

Filesystem mutations and `exec` advance `currEnv` to the next immutable environment URI. Reads use the current URI. This is operational state required by the tools and should not be confused with the `files:` and `cache:` prompt-content state targeted for removal.

Any batched mutation design must specify how each request receives and advances `currEnv`, particularly after partial failure. Parallel mutation is not safe as an implicit default under the current URI-chaining model.

## Prompt and documentation drift

The current prompt corpus reflects the state-injection architecture and contains stale or contradictory instructions:

- `fs_read.md` says content is placed in cache and context rather than returned.
- `fs_write.md` and `fs_edit.md` instruct the model not to reread because the next system prompt will contain updated contents.
- `fs_list.md` and `fs_grep.md` claim results are cached, but their implementations do not write those state entries.
- `fs_del.md` refers to `cache_del` for removing a file from context.
- `shared/tools/gemini-v0.md` divides tools into transient history results and state updates visible only in the next system prompt.
- The coding prompt includes old cache-tool examples despite the coding agent not registering those tools.
- Some tool prompts require absolute paths, while environment APIs and surrounding code generally treat paths as relative to the environment/workdir.
- Template names retain provider-specific `gemini-v0` labels even though the configured runtime now uses upstream OpenAI-compatible Chat Completions.
- `shared/dynamic/cache.md`, planning, and subconscious templates preserve the old working-memory design.

The cleanup therefore requires semantic rewrites, not only deleting unused templates.

## Configuration and capability findings from the second iteration

### Current configuration shape is too narrow

`config.Agent` currently combines identity/model, one instruction string, tool names, toolset names, MCP names, subagent names, and two environment defaults. `Config` separately holds models, agents, tools, toolsets, environments, embeds, templates, and `AgentsMD`. This does not express:

- ordered static prompt sections and their template slots;
- eager versus path-triggered context and file-type priority;
- skills, configured commands, permission policy, or lifecycle hooks;
- source provenance across built-in, user, project, foreign, and session layers;
- a stable effective-configuration revision;
- subagent execution policy or parent/child relationships;
- generic MCP server definitions.

The local CUE schema, canonical `schemas/agentic/agent.cue`, and Go structs are already different shapes. In addition, `.veg/tools.cue` declares `mcp.github` and `mcp.tavily` endpoint/environment configuration, but `config.Config` has no MCP map and `buildMcp` switches on hard-coded names. The declared MCP endpoints are therefore not the construction source used by the current Go path. Generic configuration should replace this split rather than add another special case.

The existing Go template mechanism remains useful for agent-authored prompt composition, but its data contract must change. Templates should receive immutable initialization data and named slots, not session state. A default template can implement the requested order: agent/configured extras, progressive-reveal policy, minimal tool/skill/MCP/subagent guidance, then project-context policy. Agent templates may reorder those slots. Full project instruction contents still belong in history under the `TASKS.md` requirement; only stable project policy or a compact index belongs in the system instruction.

### Referenced examples: useful ideas, uneven maturity

Inspection was limited to the referenced files in `~/verdverm/agentic`:

| Reference | What it contributes | Maturity/constraint |
| --- | --- | --- |
| `plugins/better-commands` | Named project commands with descriptions, typed arguments, validation, cwd/env/timeout defaults, and streaming output metadata | Implemented OpenCode plugin; its string-template/shell execution should not be copied unchanged into veg's permission model |
| `plugins/better-context` | Intended `AGENTS.md` handling and regexp-to-path mappings | Tracer-bullet stub; no context algorithm to port |
| `plugins/better-skills` | Intended search-first progressive skill reveal | Tracer-bullet stub; no registry implementation to port |
| `plugins/better-prompts` | User-message lifecycle interception and prompt-composition ideas | Implemented, but its model-based message rewrite is not part of the core workflow request |
| `plugins/better-toolcalls` | Before/after tool lifecycle seam for guardrails | Tracer-bullet stub; no permission or parser implementation to port |
| `overlay/home/opencode` and `overlay/home/pi` agents | Concrete Markdown-frontmatter examples covering description, model, mode, and per-tool/per-agent permissions | Compatibility fixtures, not a normalized veg schema |
| Pi permission config | Path and shell patterns with allow/ask/deny and an external-directory policy | Useful initial permission vocabulary; matching and precedence still need a veg contract |
| Scion template example | Separate agent instruction and system-prompt files selected by a small template manifest | Supports composable live-agent definitions; does not imply adopting Scion's harness flexibility |

No current veg implementation of glob-referenced context was found in the inspected paths. The report's first-pass conclusion remains: this behavior needs a documented native contract, not merely rewiring an existing glob engine. The path-prefix selection in `PrepareDataWithNameAndState` is not that contract.

### Built-in catalog and layering

The notes call for good built-in defaults that users can alter or replace. This requires a configuration-source model, not just more files under `.veg/embed`. A normalized effective document should retain provenance and be assembled in a deterministic order such as:

```text
built-in catalog -> user config -> project config -> selected foreign imports -> session overrides
```

Foreign-format priority should be configurable where formats overlap. Prompt files are ordered lists, while named tools/agents/permissions need explicit merge or replacement rules. Provenance is needed for diagnostics, permission explanations, and progressive resource details.

### Environment versions should reflect actual mutations

`fs_read`, list, glob, and grep do not advance `currEnv`; successful write/edit/delete operations do. `exec` always persists a resulting environment and advances `currEnv`, even when the script only reads. The environment service currently returns only `NextUri`, not a changed/unchanged classification.

The target should be semantic: read-only operations retain the current version, and successful real mutations advance it. This should be determined by the environment operation/result, not by prompt state or guesses based on a shell command string. Exec requires an explicit service-level change-detection policy before read-only exec can safely avoid version advancement.

## Expanded tool and policy surface

### Tool refresh should be an audit before a rewrite

The first-pass inventory identifies direct-result, batching, registration, and documentation problems. The notes add several capability families. They should share envelopes, errors, permission checks, progress events, environment semantics, and discovery metadata:

| Capability | Required direction | Important boundary |
| --- | --- | --- |
| Filesystem | Familiar read/list/search/write/edit/delete plus deliberately registered mkdir/rename/copy; direct ranged results | Workdir/path policy, truncation, symlinks, and mutation results must be consistent |
| Exec and configured commands | Typed requests and per-item output; named commands with typed arguments | Prefer structured argv for configured commands; arbitrary shell remains an explicit, permission-sensitive operation |
| Session history | Create/read/update, list/get/range/search without delete in the initial tool | Event mutation must be constrained; history search is not permission to rewrite model history arbitrarily |
| Subagents | One action-oriented tool for start/list/status/message/steer/events/cancel | Background child runs need parent/run correlation; synchronous `agenttool` is not sufficient |
| Progressive discovery | One list/search/show/read interface across tools, skills, agents, contexts, commands, environments, and MCP | Metadata disclosure is separable from dynamically changing callable tool declarations |
| MCP | Configured servers and a compact discovery/call surface | Existing hard-coded constructors and ignored CUE endpoint config need replacement; secrets stay in environment/credential references |
| GMD-backed tools | Later import of core GMD functionality for history/search | Defer until basic session/event query contracts stabilize |
| Lifecycle hooks | Before/after tool, context, message, and run seams | Deterministic policy/permissions must not depend on a helper LLM |

The existing `agenttool` path recursively constructs a child agent for synchronous invocation. It does not expose a background run handle, child session listing, steering, cancellation, or independent event subscription. The initial subagent implementation can use separate durable sessions plus parent/run metadata in existing JSON/state fields. That avoids making the full relational graph migration a prerequisite, while accepting limited query and lineage functionality until the later schema phase.

### Permissions are a runtime concern, not prompt text

No normalized permission model or shell parser was found in the veg agent path. The initial system should evaluate a structured action containing capability, operation, resource/path, command, session/run/agent identity, and working directory. It should return allow/ask/deny with matched-rule provenance.

Two enforcement points are required:

1. **Availability**: statically denied capabilities can be omitted from the initial callable set and discovery index.
2. **Execution**: every call is checked again, including configured commands, batches, MCP dispatch, subagent actions, and synthetic context loads.

An `ask` result belongs in the run lifecycle. It should emit a permission-request event, mark the run waiting for permission, and resume or cancel through an application command rather than block a WebSocket handler. Batches require per-item authorization before side effects.

Shell checking must cover command chains, pipelines, redirections, substitutions, and inline interpreter scripts. Unknown or unparsable forms need a fail-closed or ask policy. Configured commands reduce arbitrary shell use but do not eliminate checks on resolved arguments, paths, and environment access. OpenCode v1/v2 and the referenced Pi configuration should be adapters into the same decision model, with explicit precedence and diagnostics.

### Persistence rework remains late

The current relational model stores a session row with JSON state and event rows keyed by app/user/session. It has branch and custom-metadata fields but no first-class run table, parent/child session relationship, or lightweight status projection. These limitations do not block the first workflow milestones:

- active runs can be supervised in memory with durable session/run markers in existing state/events;
- streamed observations can use the existing event log plus a versioned client envelope;
- initial parent/child correlation can use metadata;
- summary responses can be computed at the application boundary.

This is deliberately a functional subset. Indexed run queries, efficient lineage traversal, robust recovery, graph forks, and time travel are candidates for the final persistence phase. The plan should not pretend JSON metadata is the desired long-term database design.

## Prefix-cache implications

The OpenAI Chat Completions adapter prepends `SystemInstruction` as the first system message. Tool declarations and conversation messages follow. No explicit provider cache configuration is present in `pkg/agent/models/openai.go`.

Under prefix-based caching, changing loaded files, cache values, selected `AGENTS.md` content, or calculated context size can change the leading system message and prevent reuse of the previous prefix. Moving variable content into append-only tool history preserves a stable system message and makes previously established history reusable when the provider/gateway supports it.

Static instruction construction alone is insufficient:

- Rebuilding the same dynamic string on every request would still waste work, although an identical string would not itself invalidate a prefix.
- Tool schemas and their ordering also need to remain stable across agent reconstruction.
- Appending new history is compatible with prefix caching; rewriting earlier synthetic reads or injecting updated file contents into old positions is not.
- Cache hits are provider/gateway behavior and cannot be guaranteed by veg. Request snapshots and gateway metrics are needed for verification.
- Long-lived accumulated file reads still contribute to conversation size. Stable prompts improve reuse but do not replace compaction or context-management policy.

## ADK and session constraints

The current ADK path provides useful building blocks but does not implement veg's desired bootstrap policy:

- `InstructionProvider` is dynamic by API design. A once-built string can instead use `llmagent.Config.Instruction` or a provider closure returning an immutable precomputed string. A plain string avoids ADK state-placeholder interpolation; literal braces need consideration if the static field is used.
- Normal tool execution persists function-call and function-response events, which is the desired location for file content.
- OpenAI function responses use user-role content with function-response parts at the ADK/genai layer. Valid call IDs, names, pairing, and ordering must be preserved for synthetic bootstrap events.
- A system-initiated read has no model-generated function call. The implementation must either create a clearly defined synthetic call/response pair or choose another history representation. This needs an explicit contract and compatibility tests with the OpenAI adapter.
- Veg owns its GORM session service and Clone/Splice operations. Bootstrap events must behave correctly across resume, clone, splice, retry, and TUI/API rendering.
- The current runner and agent are rebuilt each user turn. Session-scoped prompt caching can be keyed by stable session/agent configuration without requiring a long-lived agent object, but ownership and invalidation must be defined.
- Subagents have their own names and instruction providers. The rework must define whether "once" means once per session root agent, once per agent instance/name, or once per subagent invocation.

## Consolidated problem statements

1. **Mutable system context**: file and memory content is stored in the leading system message rather than in history.
2. **Indirect tool results**: `fs_read` does not answer its caller with content, forcing a second rendering mechanism.
3. **Repeated discovery**: all recognized instruction files are recursively read every user turn, even when unused.
4. **Unclear lifecycle**: prompt, agent, toolset, and environment configuration have no explicit session initialization or invalidation boundary.
5. **Tool API inconsistency**: single-request inputs, partial batching, mismatched descriptions, and unregistered implementations coexist.
6. **No progressive capability model**: tool declarations and prompt text are statically selected; skills/resources have no common discovery interface.
7. **Configuration fragmentation**: CUE, local schema shapes, Go structs, embedded templates, and Markdown prompts must be kept synchronized manually.
8. **Persistence ambiguity**: synthetic context events need well-defined authorship, IDs, UI treatment, Clone/Splice behavior, and retry semantics.
9. **Handler-owned execution**: live events and cancellation are attached to the initiating client rather than a durable run abstraction.
10. **No status/event protocol**: clients cannot subscribe with replay, inspect lightweight run summaries, or distinguish running/waiting/blocked/attention states.
11. **Capability fragmentation**: configured commands, skills, MCP, subagents, session history, and discovery lack a common normalized model.
12. **Unbounded execution semantics**: exec always advances the environment version, and same-session message handling has no admission or ordering policy.
13. **Missing policy plane**: permissions, shell inspection, asynchronous approval, and lifecycle hooks have no shared execution contract.
14. **Deferred graph model**: rich subagent lineage, fork, and time-travel queries will eventually outgrow JSON metadata, but should not block the core rework.

## Source map

| Area | Primary files |
| --- | --- |
| Task goals | `TASKS.md` |
| Agent/config types | `pkg/agent/config/types.go`, `schemas/agentic/agent.cue` |
| Agent and tool construction | `pkg/agent/agents/cue.go` |
| Instruction templates | `.veg/embed/agents/`, `.veg/embed/shared/`, `.veg/embed/tools/` |
| Project agent configuration | `.veg/agents.cue`, `.veg/tools.cue` |
| Runtime config/template loading | `pkg/agent/runtime/runtime.go` |
| Client/runtime contracts | `pkg/agent/runtime/client.go`, `pkg/agent/runtime/session.go`, `pkg/agent/runtime/handlers/common/runtime.go` |
| Per-turn agent construction | `pkg/agent/runtime/handlers/common/chat.go` |
| WebSocket event delivery | `pkg/agent/runtime/handlers/ws/chat.go`, `pkg/agent/runtime/handlers/ws/sessions.go` |
| TUI direct client path | `pkg/agent/cmd/tui/root.go`, `pkg/agent/cmd/tui/chat.go`, `pkg/agent/cmd/tui/list.go` |
| VS Code session/status consumers | `extensions/vscode/extension/src/comms/`, `extensions/vscode/extension/src/treeviews/sessions.ts` |
| Prompt inspection | `pkg/agent/runtime/handlers/common/session_ops.go` |
| Session initialization | `pkg/agent/runtime/handlers/common/create.go` |
| Filesystem tools | `pkg/agent/tools/filesys/filesys.go` |
| Cache tools | `pkg/agent/tools/cache/cache.go` |
| Execution tool | `pkg/agent/tools/exec/exec.go` |
| Environment reads/discovery | `pkg/agent/services/environ/dagger_fs_query.go` |
| Session persistence | `pkg/agent/services/session/` |
| OpenAI-compatible model | `pkg/agent/models/openai.go` |
| Referenced design examples | `~/verdverm/agentic/plugins/better-{commands,context,prompts,skills,toolcalls}`, `~/verdverm/agentic/overlay/home/{opencode,pi,scion}` |
| ADK v2 dependency | `go.mod`, local replacement `./.extern/adk` (not inspected in iteration two) |

## Questions carried into the plan

- What is the transport-neutral application API for session setup, run start/attach/cancel, event replay, and non-agent veg subsystems?
- What is the initial same-session concurrency rule, and which run/wait/attention states are persisted versus derived?
- Which observations are durable model history, durable runtime events, or ephemeral stream deltas?
- Does prompt construction happen once per durable session, once per selected agent, or again on explicit agent/environment changes?
- Are configured prompt files part of the stable system instruction, while full project `AGENTS.md` and glob references are history reads?
- How should bootstrap reads be authored and displayed without claiming the model emitted their function calls?
- Which context files load eagerly, which load after path access, and when are changed files reread?
- Should file-read bookkeeping remain as metadata, or is session event history the sole record?
- Does "all tools" include MCP tools, agent-as-tool calls, discovery, and future streaming tools?
- Are batches ordered and fail-fast, independent and best-effort, or configurable? Which operations may run concurrently?
- How can progressive disclosure work when ADK normally advertises full tool schemas at request construction?
- How should one subagent tool represent background children before the relational lineage model is reworked?
- Which permission dialects and shell forms are required in the first compatibility scope, and how are approvals resumed?
- Which frontmatter dialect and foreign configuration formats are in the first compatibility scope?
- What happens to existing sessions containing `files:`/`cache:` state and prompts rendered under the old architecture?
- Which persistence additions are genuinely required by the final subagent/fork/time-travel feature set?
