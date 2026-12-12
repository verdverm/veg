# veg

`veg` is a Go toolkit centered on CUE. It combines code generation, workflows, datamodels, containers, repository scaffolding, agents, and a terminal UI behind the `veg` CLI.

- Go module: `github.com/verdverm/veg`
- Main binary: `./cmd/veg`
- Feature metadata: `#veg`
- Configuration directory: `.veg`

## Core stack

- Go and Cobra for the CLI
- CUE for configuration, schemas, generation inputs, and workflows
- Go `text/template` for code generation
- CUE `flow` for workflow execution
- Dagger for containerized environments
- Google ADK with OpenAI-compatible models for agents
- Charm libraries for the terminal UI
- TypeScript, pnpm, Vite, React, TanStack, shadcn, and Tailwind for the VS Code extension

## Repository map

| Path | Purpose |
| --- | --- |
| `cmd/veg/` | Cobra commands, flags, and binary entrypoint |
| `pkg/veg/` | `#veg` metadata parsing, nodes, and upgrades |
| `pkg/runtime/` | Shared CUE loading, feature discovery, and runtime infrastructure |
| `pkg/gen/` | Generator execution, output writing, shadows, and diff3 merges |
| `pkg/templates/` | Template loading and helper functions |
| `pkg/flow/` | Workflow engine, tasks, middleware, and execution context |
| `pkg/datamodel/` | Datamodel management and checkpoints |
| `pkg/agent/` | Agent commands, ADK integration, persistence, and TUI |
| `pkg/env/` | Dagger environments and engine integration |
| `pkg/container/` | Docker, nerdctl, and podman operations |
| `pkg/fmt/` | Formatters and formatter containers |
| `pkg/cuecmd/`, `pkg/cuetils/` | CUE command wrappers and utilities |
| `pkg/create/`, `pkg/repos/` | Project creation and repository fetching |
| `extensions/vscode/extension/` | VS Code extension core |
| `extensions/vscode/webviews/chat/` | Coding-agent chat interface |
| `schemas/` | Canonical CUE schemas |
| `design/` | CUE definitions for the CLI |
| `catalogs/` | Generator and environment catalogs |
| `examples/` | Runnable examples |
| `docs/working/` | Working technical reports and subsystem references |

### Extern repos

`.extern/` - Ignored local source trees for core dependencies and related projects

```text
.extern/
├── adk/                 # google.golang.org/adk/v2 — Go agent SDK (go.mod replace target)
├── charm/               # grouping dir (not a repo); each child is its own git repo
│   ├── bubble-ssh/
│   ├── bubble-table/
│   ├── bubbles/
│   ├── bubbletea/
│   ├── glamour/
│   ├── lipgloss/
│   └── x/
├── cue/                 # cue language, cuecmd, and cuego sources
├── dagger/              # dagger engine/core reference tree (engine, core, dagql, sdk)
├── gmd/                 # Go module docs generator
├── opencode/            # TypeScript coding-agent reference (bun workspace, packages/*)
└── pi/                  # TypeScript agent reference (npm workspace, apps/*, packages/*)
```

All repos have a git directory and are mounted into the container.

### Documentation

Documentation is in markdown files

- *.md at the repo root
- AGENTS.md that are loaded automatically, part of progressive reveal
- docs/ directory for most things

```text
docs/
├── refs/
│   ├── charm/
│   └── <more to come...>
└── working/       
```

## Development

### Environment

You are running inside a containerized environment.
Your environment runs within Dagger via `veg`.
Details are in your system prompt.
Everything you need should be at hand.

### Build and validate

Format Go changes with `gofmt` and CUE changes with `cue fmt`. Run `go fix` when updating Go APIs and `cue fix` when performing mechanical CUE migrations.

ALWAYS use `veg` *to validate* `veg` - this will be much faster and friendly than any go commands

```sh
veg env sync veg-cli-local
```

These use the same dagger engine, so building is shared inside and outside between us.

This is your primary validation command. Right now we mainly test manually with a human - while we work on the TUI.

If you ever need to install veg, run `veg env export veg-cli-local`


### CLI

- Command implementations live in `cmd/veg/cmd/`; flagpole definitions live in `cmd/veg/flags/`. These are code generated with `veg gen`. Do not manually edit them. Always work through the CUE based designs.
- CLI schemas and command definitions live in `design/`. This is what you normally modify.
- CLI generator lives in `catalogs/gen/cli/`. This is the `veg gen` templates and CUE, it is stable. Trust that it works.
- Keep command behavior in the appropriate `pkg/` subsystem rather than adding business logic to Cobra handlers.
- `veg` embeds several `cue` commands as well, with minor modifications.

### CUE and schemas

- `schemas/` is the canonical schema tree.
- CUE imports use the Go module path, `github.com/verdverm/veg`.
- Keep schema, design, catalog, example, and `.veg` imports consistent with that module path.
- Preserve CUE language-version compatibility when changing aliases, patterns, or other versioned syntax.

### Code generation

- Generators consume CUE values and render Go `text/template` templates.
- Templates, partials, static files, and data files have distinct handling paths in `pkg/gen/`.
- Generated-file bookkeeping uses `.veg/shadow` and diff3 merging.
- Check both on-disk and embedded template paths when changing generator behavior.
- Update `design/` and `catalogs/gen/cli/` together when changing generated CLI structure.

### Workflows

- Workflow execution is built on CUE `flow`.
- Tasks are registered through `pkg/flow/tasks/`.
- Middleware is applied through the workflow execution context.
- Watermill messaging and the remaining database, OS, API, CUE, generation, prompt, and structural tasks are supported.
- IRC task support is not included.

### Agents and models

- `pkg/agent/` is the coding-agent backend server and uses Google ADK v2.
- `pkg/agent/config/` contains CUE-based configuration for agents, tools, and environments.
- `extensions/vscode/extension/` is the VS Code extension core.
- `extensions/vscode/webviews/chat/` is the webview-based chat interface.
- Use the upstream OpenAI-compatible model path with a user-run gateway that holds provider credentials.
- Do not add Google or Gemini credential management to `veg`.
- Agent state and artifacts use the configured data directory.
- The supported terminal UI is the Charm-based implementation under `pkg/agent/`.

## Configuration and data

`.veg` is the project configuration root. Its layout is otherwise flat so CUE and users can choose their own nesting.

Reserved paths:

| Path | Purpose |
| --- | --- |
| `.veg/shadow/` | Code generation shadow files |
| `.veg/dm/` | Datamodel state |
| `.veg/data/` | Agent databases and artifacts |

The global database defaults to `UserConfigDir/veg/data/veg.db`. `VEG_DATABASE_CONN` and `VEG_USER_DATA_DIR` override database and user-data locations. Environment variables use the `VEG_` prefix.

Local dependency replacements in `go.mod` are intentional. Inspect them before changing dependency versions or running commands that rewrite module requirements.

Core dependency source trees live under `.extern/`: ADK is at `.extern/adk` and Dagger is at `.extern/dagger`. These checkouts are ignored by Git; clone or update them locally as needed. `go.mod` replaces `google.golang.org/adk/v2` with `./.extern/adk`, and the build workflow defaults in `.veg/flags.cue` use both `.extern` paths.

## Change guidelines

- Keep changes focused on the requested subsystem.
- Reuse existing runtime, CUE-loading, template, and configuration helpers instead of adding parallel implementations.
- Preserve user changes when working with generated output.
- Do not add analytics or tracking.
- Keep website and unrelated infrastructure work outside core CLI changes unless explicitly requested.
- Prefer testscript coverage for CLI behavior and focused Go tests for package behavior.

## Table of contents

| Document | Contents |
| --- | --- |
| [README](README.md) | Project introduction and usage |
| [Tasks](TASKS.md) | Current task list |
| [Subsystem reference](docs/working/hof-port-report.md) | Detailed source map, internals, decisions, and open questions |
| [Charm v2 report](docs/working/charm-v2-report.md) | Terminal UI technical notes |
