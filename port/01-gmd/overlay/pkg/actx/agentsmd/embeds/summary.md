# veg — Wiki and Search

veg is the CUE-centric developer experience. Its wiki subsystem indexes local markdown files and
provides full-text and vector search. Typesense backs the index; an OpenAI-compatible endpoint
supplies embeddings.

Port status: the wiki/web surface is landing in phases. Read-only actx commands are live; the wiki
and web command groups arrive with their port phases.

## Essential Commands

```sh
veg wiki init                      # create .veg/gmd.cue and the requested source directories
veg wiki list                      # list sources (ordinary collections and wikis are one model)
veg wiki create <name>             # add a source; --wiki scaffolds the wiki layout
veg wiki update                    # scan → hash → chunk → embed → index, for selected or all sources
veg wiki status                    # per-source files/documents/chunks, index health
veg wiki search "<terms>"          # local full-text search, scoped to the selected source
veg wiki query "<question>"        # local search + synthesis with citations
veg wiki get <path>                # retrieve indexed content by exact path or glob
veg wiki cleanup                   # drop index data for deleted files
veg doctor                         # config, Typesense connectivity, and per-source checks
veg context status                 # installed skills and available context items
veg context agentsmd show [name]   # this content (oneline, summary, detailed, full)
```

For setup requirements and quick start instructions, see [setup](setup.md).

## Key Behavior

- **One source model.** Ordinary collections and wikis are configurations of the same subsystem;
  one namespace, one Typesense chunk store.
- **Content-addressable skip.** Unchanged files skip re-chunking and re-embedding on later
  `veg wiki update` runs. Only modified files are re-processed.
- **Config is veg config.** Project settings live in `.veg/gmd.cue` and load through veg's CUE
  runtime. Env vars use the `VEG_` prefix; third-party provider credential names keep their
  upstream names.
- **Typesense only.** The index lives in Typesense; the filesystem owns document content.

## Important Rules for AI Agents

- **Never run `veg wiki update`, `veg wiki embed`, or `veg wiki create` automatically.** Write the
  command for the user to run.
- **Never edit CUE config or the Typesense index directly** without being asked.
- Use `veg wiki get <path>` to pull full content after a search identifies the file.
- If a search returns nothing, check `veg wiki status` to confirm the index is populated.

## Web

`veg web` searches the live web through multiple providers (EXA, Tavily, SearXNG, Cloudflare)
with parallel fan-out and deterministic merge/deduplication.

```sh
veg web search "<query>"   # multi-provider search, merged and deduplicated
veg web fetch <url>        # clean content extraction, provider-dependent
veg web crawl <url>        # crawl from a seed URL
```

Credentials come from the environment (`EXA_API_KEY`, `TAVILY_API_KEY`, `CLOUDFLARE_API_KEY` +
`CLOUDFLARE_ACCOUNT_ID`, `SEARXNG_BASE_URL`). Resolved service config is reported by `veg doctor`.

## Agent Context

`veg context` (alias `veg actx`) manages agent-facing context in one place:

- `agentsmd` — AGENTS.md reference content at four detail levels
- `skills` — skill templates, installed explicitly to harness discovery paths
- `agents` — agent role definitions, read from `.veg/agents/` (project) or
  `<UserConfigDir>/veg/agents/` (global)

Read-only commands never write. Only `install` and `uninstall` touch user directories, and both are
explicit.
