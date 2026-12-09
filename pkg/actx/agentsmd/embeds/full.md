# veg — Wiki and Search (Full Reference)

veg is the CUE-centric developer experience. Its wiki subsystem is a local search engine for
markdown: it indexes documents and provides full-text and vector search. Go, backed by
[Typesense](https://typesense.org), with embeddings from an OpenAI-compatible endpoint.

```
veg wiki update                    # index your markdown files
veg wiki search "error X"          # fast full-text search
veg wiki get docs/deploy.md        # pull full content by path
veg wiki status                    # see what's indexed
```

For setup and quick start, see [setup](setup.md).

Port status: this surface lands in phases. `veg context` / `veg actx` is live; `veg wiki`, `veg web`,
and root `veg doctor` arrive with their phases. Commands listed below are the target surface, not all
of them are wired yet.

## Configuration Reference

Config is CUE, loaded by veg's existing runtime — no separate sentinel directory, no parallel config
loader, no independent root finder.

1. **Canonical schemas** in the repo-root `schemas/` tree are the only source of truth
2. **Project config** at `.veg/gmd.cue`, resolved through the #veg node like other veg features

A wiki/source is a #veg feature, following the existing datamodel/gen/flow/env pattern rather than a
top-level map decoded only in CLI handlers. `.veg/{shadow,dm,data}` stay reserved.

### Source structure

One user-facing model. Source kind and wiki-only fields are internal detail where needed; one
namespace, one Typesense facet key.

```cue
Wiki: {
  sources: [Name=string]: {
    path:      string          // root of the source tree
    patterns:  [...string]     // file-matching globs
    ignore:    [...string]     // patterns to skip
    context:   string          // context string carried into chunks
    frontmatter: fields: [FieldName=string]: {
      type:  "string" | "string[]" | "int32" | "float" | "bool"
      facet: bool
      sort:  bool
    }

    // wiki-only
    wikiDir?: string
    rawDir?:  string
    sourceRefs?: [...string]
    excludeFromDefault?: bool
  }
  searchDefaults: {
    limit?:  int
    format?: "cli" | "json"
  }
}
```

Provider/profile and agent sections are not part of this model — they were not ported.

### Chunking and pipeline settings

```cue
chunk: {
  targetTokens:   900      // target tokens per chunk
  overlap:        0.15     // chunk overlap ratio
  headingWeights: { h1: 100, h2: 90, h3: 80, h4: 70, h5: 60, h6: 50 }
  codeFenceWeight: 10
  newlineWeight:   1
}
```

Vector and hybrid retrieval additionally require the embedding endpoint. Text-only search needs none.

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

Flags: `-s, --source` selects a source explicitly; `-n, --limit` caps results; `-f, --format` is
`cli` or `json`. Root `veg search` shares this implementation and stays local — web search is a
separate path, and there is no combined web+local mode.

### Document Retrieval

| Command | Description |
|---|---|
| `veg wiki get <path>` | Retrieve indexed content by exact path or glob, optionally scoped to a source |

### Sources and Wikis

| Command | Description |
|---|---|
| `veg wiki list` | List all sources |
| `veg wiki show <name>` | Show resolved source configuration |
| `veg wiki create <name>` | Create a source; explicit option for wiki layout/OKF scaffolding |
| `veg wiki remove <name>` | Remove config, distinct from deleting user content or index data |
| `veg wiki rename <old> <new>` | Rename a source |
| `veg wiki include <name> <patterns...>` | Add file-matching patterns |
| `veg wiki exclude <name> <patterns...>` | Add ignore patterns |
| `veg wiki ref add <name> <source>` | Add an aggregation reference (cycle-validated) |
| `veg wiki ref list <name>` | List references |
| `veg wiki ref rm <name> <source>` | Remove a reference |

There is no `veg collection` command; collections are sources.

### Wiki Operations

| Command | Description |
|---|---|
| `veg wiki export <name>` | OKF bundle export with wikilink conversion |
| `veg wiki graph <name>` | Link graph as dot, mermaid, or JSON |
| `veg wiki lint <name>` | Structural/content checks and OKF validation, no agent required |
| `veg wiki doctor <name>` | Wiki diagnostics |

Wiki layout after `veg wiki create`:

```
raw/                  immutable source files (not indexed)
wiki/                 wiki pages (free-form layout)
  index.md            content catalog
  log.md              chronological record
WIKI_SCHEMA.md        conventions + page templates
```

### Agent Context

`veg context`, alias `veg actx`.

| Command | Description |
|---|---|
| `veg context status` | Installed skills and available context items |
| `veg context install [--target claude\|codex\|opencode\|all]` | Write skill templates to harness discovery paths |
| `veg context uninstall [--target ...]` | Remove skill templates; idempotent |
| `veg context list` | Flat list across all categories |
| `veg context show <name>` | Content of a named item; ambiguity across categories is an error |
| `veg context agentsmd [list\|show]` | AGENTS.md reference documents |
| `veg context skills [list\|show]` | Agent skill templates |
| `veg context agents [list\|show]` | Agent role definitions |

`--global` targets home-directory scope. Project agent roles read from `.veg/agents/`; global roles
from `<UserConfigDir>/veg/agents/`. Read-only commands never write user directories.

### Diagnostics

| Command | Description |
|---|---|
| `veg doctor` | Config/project discovery, configured wiki/source paths, Typesense connectivity/schema/chunk counts, per-source counts; OK/WARN/FAIL with actionable exit behavior |

### Web

| Command | Description |
|---|---|
| `veg web search <query>` | Multi-provider fan-out, deterministic merge and dedup |
| `veg web fetch <url>` | Provider-backed page fetch/browser behavior |
| `veg web crawl <url>` | Mechanical crawl and persistence |

Providers: EXA, Tavily, SearXNG, Cloudflare. Credentials are environment-only, never in config
files: `EXA_API_KEY`, `TAVILY_API_KEY`, `CLOUDFLARE_API_KEY` + `CLOUDFLARE_ACCOUNT_ID`,
`SEARXNG_BASE_URL` (self-hosted, no key). Web persistence lives at `.veg/web`, a non-reserved path.
Resolved config and connectivity are reported by `veg doctor`. Secrets are never printed.

## Indexing Detail

```
veg wiki update
       │
       ▼
Scan ────────────────── glob sources with doublestar, apply ignore patterns, skip meta files
       │
       ▼
Hash ────────────────── per-file SHA-256; matches stored hash ⇒ skip entirely
       │
       ▼
Chunk ───────────────── heading-aware markdown chunker (pkg/chunking)
       │
       ▼
Embed ───────────────── optional; OpenAI-compatible /v1/embeddings
       │
       ▼
Upsert ──────────────── chunks + full document into Typesense; stale entries reconciled away
```

1. **Scan.** Files matching source patterns, minus ignore patterns.
2. **Hash.** Compare against the stored hash in Typesense. Unchanged files are skipped.
3. **Chunk.** Heading-aware breakpoints, target tokens, overlap.
4. **Embed.** Only when an embedding endpoint is configured.
5. **Upsert.** Delete stale chunks/docs for changed files, write the new set. After the pass,
   entries for deleted files are removed from both collections.
6. **Retrieve.** `veg wiki get` reads the `documents` collection directly — no chunk reassembly.

## Architecture

```
pkg/actx/         agents, agentsmd, skills + embedded assets
pkg/chunking/     markdown chunker (heading-aware breakpoints)
pkg/ts/           Typesense client wrapper, schema/diff, test server
pkg/wiki/         unified source model, indexing orchestration, filesystem behavior,
                  frontmatter, graph, OKF, lint, diagnostics
pkg/search/       local text/vector/hybrid mechanics over pkg/ts
pkg/web/          provider abstraction, registry, errors, builders, persistence
pkg/web/providers/ exa, tavily, searxng, cloudflare
pkg/web/fusion/   parallel provider fan-out, deterministic merge/dedup
pkg/testutil/     tape record/replay transport
```

Boundaries that matter:

- `pkg/search` and `pkg/web` are independent of #veg. They consume ordinary Go config/request types;
  the CLI/runtime adapter resolves #veg-backed wiki configuration into them.
- `pkg/wiki` is the #veg participant.
- None of these touch the agent server, MCP, TUI, or HTTP handlers. This surface is CLI-facing.
- Typesense lifecycle belongs to veg's service/runtime initialization. Commands do not start services.

## Key Design Decisions

- **No operational DB for search.** Typesense is the index; the filesystem owns content. Searchable
  content never enters veg's Gorm database.
- **One source model.** Collections and wikis are configurations of one subsystem.
- **Content-addressable skip.** SHA-256 per file, stored on chunks and documents.
- **Two Typesense collections.** `chunks` for search (with embeddings), `documents` for full-content
  retrieval. `group_by=collection,path` collapses to document level.
- **Managed or external Typesense.** Image, version, ports, credentials, volumes, and managed-vs-
  external policy are service configuration. No k8s/systemd/model-serving deployment files are ported.
- **CUE config only.** No YAML. Canonical schemas in `schemas/`, not a second authoritative copy in Go
  embeds.
- **Model-free, not LLM-free.** Text indexing, retrieval, cleanup, status, config, OKF validation,
  graphing, web HTTP providers, and result persistence are mechanical. Embedding needs an external
  endpoint. No chat adapter, provider profiles, or agent workflows.
- **Env vars.** veg-owned variables use the `VEG_` prefix. Provider-standard credential names keep
  their upstream names. Secrets are never printed.

## Markdown Chunking

The chunker splits markdown at heading boundaries weighted by level — h1/h2 are stronger breakpoints
than h5/h6. It accumulates text toward the target token count, then splits at the strongest
breakpoint within range. Overlap (default 15%) is prepended to the next chunk for continuity.
Weights: h1=100, h2=90, h3=80, h4=70, h5=60, h6=50, code fences=10, newlines=1.

## Dependencies (this port)

| Module | Purpose |
|---|---|
| `github.com/typesense/typesense-go/v4` | Typesense client |
| `github.com/bmatcuk/doublestar/v4` | glob matching for file scanning |
| `gopkg.in/yaml.v3` | frontmatter |
| `github.com/yuin/goldmark` | markdown AST for chunking |
| `cuelang.org/go` | config loading and validation |

Upstream's old `google.golang.org/adk`, `google.golang.org/genai`, OAuth/Google auth, chat models,
and upstream config/runtime/output packages are not dependencies here.

## Important Rules for AI Agents

- **Never run `veg wiki update`, `veg wiki embed`, or `veg wiki create` automatically.** Write the
  command for the user to run.
- **Never modify CUE config files or the Typesense index directly** without being asked.
- Use `veg wiki get <path>` for full content after a search identifies files.
- If a search returns nothing, check `veg wiki status` to confirm the index is populated.
- `-f json` is the flag for parsing results programmatically.
