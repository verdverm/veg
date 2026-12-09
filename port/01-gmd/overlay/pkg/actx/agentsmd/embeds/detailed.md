# veg — Wiki and Search (Detailed Reference)

veg's wiki subsystem indexes local markdown and provides full-text and vector search. Go, Typesense,
and an OpenAI-compatible embedding endpoint.

For setup requirements and quick start, see [setup](setup.md).

Port status: this surface lands in phases. `veg context` / `veg actx` is live; `veg wiki`, `veg web`,
and root `veg doctor` arrive with their phases.

## Complete Command Reference

### Indexing and Status

| Command | Description |
|---|---|
| `veg wiki init` | Create `.veg/gmd.cue` and optionally the requested source directories/files |
| `veg wiki update` | Scan → hash → chunk → optional embed → index, for selected or all sources; reconciles the source set |
| `veg wiki embed` | Re-embed/reindex embedding-related content |
| `veg wiki status` | Per-source files/documents/chunks and index health |
| `veg wiki cleanup` | Remove index documents/chunks for deleted files |

### Search

| Command | Description |
|---|---|
| `veg wiki search <terms>` | Local full-text search, scoped to the selected source/wiki |
| `veg wiki query <question>` | Local search plus synthesis with citations |

Local search modes share one implementation with root `veg search`. Vector and hybrid modes require
the embedding endpoint. Web search is separate — no combined web+local mode.

### Document Retrieval

| Command | Description |
|---|---|
| `veg wiki get <path>` | Retrieve indexed content by exact path or glob, optionally scoped to a source |

### Sources (collections and wikis unified)

| Command | Description |
|---|---|
| `veg wiki list` | List all sources, with paths, patterns, and references |
| `veg wiki show <name>` | Show resolved source configuration |
| `veg wiki create <name>` | Create a source; explicit option for wiki layout/OKF scaffolding |
| `veg wiki remove <name>` | Remove config; distinguishes config removal from deleting user content/index data |
| `veg wiki rename <old> <new>` | Rename a source |
| `veg wiki include <name> <patterns...>` | Add file-matching patterns |
| `veg wiki exclude <name> <patterns...>` | Add ignore patterns |
| `veg wiki ref add\|list\|rm <name> [source]` | Wiki aggregation references, with cycle validation |

### Wiki Operations

| Command | Description |
|---|---|
| `veg wiki export <name>` | OKF bundle export with wikilink conversion |
| `veg wiki graph <name>` | Link graph as dot, mermaid, or JSON |
| `veg wiki lint <name>` | Structural/content checks and OKF validation, no agent required |
| `veg wiki doctor <name>` | Wiki diagnostics; root `veg doctor` reuses the same checks |

### Agent Context

`veg context`, alias `veg actx` — one command tree, two names.

| Command | Description |
|---|---|
| `veg context status` | Installed skills and available context items |
| `veg context install` | Write skill templates to agent discovery paths |
| `veg context uninstall` | Remove skill templates from agent discovery paths |
| `veg context list` | Flat list of all context items across categories |
| `veg context show <name>` | Content of a named context item |
| `veg context agentsmd [list\|show]` | AGENTS.md reference documents |
| `veg context skills [list\|show]` | Agent skill templates |
| `veg context agents [list\|show]` | Agent role definitions |

`--global` targets home-directory scope instead of project-local. Read-only commands never write.

### Diagnostics

| Command | Description |
|---|---|
| `veg doctor` | Config/project discovery, configured wiki/source paths, Typesense connectivity/schema/chunk counts, per-source counts |
| `veg wiki doctor <name>` | The same wiki checks, scoped |

### Web

| Command | Description |
|---|---|
| `veg web search <query>` | Multi-provider search, parallel fan-out, deterministic merge/dedup |
| `veg web fetch <url>` | Provider-backed page fetch/browser behavior |
| `veg web crawl <url>` | Mechanical crawl and persistence |

Provider credentials are environment-only, never in config files: `EXA_API_KEY`, `TAVILY_API_KEY`,
`CLOUDFLARE_API_KEY` + `CLOUDFLARE_ACCOUNT_ID`, `SEARXNG_BASE_URL`. Secrets are never printed.

## Architecture

```
pkg/actx/       agents, agentsmd, skills + embedded assets
pkg/chunking/   markdown chunker (heading-aware breakpoints)
pkg/ts/         Typesense client wrapper: chunks + documents collections, search, CRUD, schema diff
pkg/wiki/       unified source model, indexing orchestration, frontmatter, graph, OKF, lint, diagnostics
pkg/search/     local text/vector/hybrid mechanics over pkg/ts
pkg/web/        provider abstraction, registry, providers/{exa,tavily,searxng,cloudflare}, fusion
pkg/testutil/   tape record/replay transport
```

`pkg/search` and `pkg/web` are ordinary Go libraries: they do not import `pkg/veg` and do not
require a #veg node. The CLI/runtime adapter resolves #veg-backed wiki configuration into their
request types. Wiki configuration itself participates in #veg.

## Key Design Decisions

- **No operational DB for search.** Typesense is the index; the filesystem owns content. Searchable
  document contents never go into veg's Gorm database.
- **Content-addressable skip.** Hash per file; unchanged files skip re-processing.
- **One source model.** Collections and wikis are configurations, not two public types.
- **Two Typesense collections.** `chunks` for text/vector/hybrid search, `documents` for full-content
  retrieval. `group_by=collection,path` collapses chunks to document level.
- **Service lifecycle is veg's.** Typesense is wired through veg's existing service/runtime
  initialization and container mechanisms, managed or external. Commands do not secretly start
  services.
- **CUE config only**, loaded by veg's existing runtime. No separate sentinel directory, no parallel
  config loader, no independent root finder.

## Important Rules for AI Agents

- **Never run `veg wiki update`, `veg wiki embed`, or `veg wiki create` automatically.** Write the
  command for the user to run.
- **Never modify CUE config or the Typesense index directly** without being asked.
- Use `veg wiki get <path>` for full content after a search identifies files.
- If a search returns nothing, check `veg wiki status` to confirm the index is populated.
