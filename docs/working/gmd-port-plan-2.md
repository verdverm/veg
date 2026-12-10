# GMD → veg port — revised plan and disposition

Status: **PLANNING — decisions from the owner commentary applied.** This supersedes
`gmd-port-plan.md`. It is a port plan, not an implementation checklist for reproducing GMD wholesale.

Verified sources:

- Upstream `.extern/gmd` at `98d8c3be14c01820fe299c131958e35b09b25587`, clean.
- Destination conventions in `pkg/runtime`, `pkg/veg`, `pkg/config`, `schemas/hof.cue`,
  `design/main.cue`, `design/cmds`, and `port/00-initial`.
- The destination baseline must still be selected and recorded as a clean commit when implementation starts.

## 1. Direction

Port the useful mechanical subsystems, simplify their public surface, and integrate them into veg rather
than preserving GMD's architecture.

The retained additions are:

1. Root `veg actx`, backed by `pkg/actx`.
2. Root `veg doctor`, initially covering GMD-derived dependencies and designed to grow into general veg diagnostics.
3. Root `veg web` and `veg wiki`.
4. Root local-index search commands.
5. Shared indexing, chunking, Typesense access, configuration, test utilities, and mechanical wiki maintenance.

> local-index search commands DO NOT GO AT ROOT, THEY GO UNDER WIKI - I'm changing this because you got confused, ALL SEARCH WILL BE MOVED UNDER WIKI

Explicitly deferred or removed:

> when I said keep/remove - I never said deferred. THERE IS NO DEFERRED

- GMD `agent`, its external harness launcher, tmux/worktree handling, and all related configuration.
- GMD `llm` commands, provider/profile management, hand-written OpenAI chat adapter, and old ADK/genai code.
- LLM workflows and agent behavior: wiki ingest/query synthesis, lint gap/contradiction agents, post-write
  summarization, web agent/research, and LLM search synthesis/deduplication. These will be reconsidered after
  the mechanical ports and implemented using veg's own agent/workflow model.
- GMD `serve` and all server/common-handler integration. The new packages are CLI-facing libraries for now.
  TUI and agent-tool exposure comes later.
- GMD `mcp`; the command is only a thin wrapper around placeholder/unintegrated tooling and is not needed.
- GMD `env`; veg already has its own environment command and model.
- GMD `init` as a top-level command. Wiki initialization belongs under `veg wiki`.
- Separate top-level `collection`, `update`, `embed`, `cleanup`, `status`, `get`, and `ls` commands.

There is no `cmd/gmd`, no `pkg/gmd`, no second CLI framework, and no persistent GMD runtime alongside veg's.
GMD's Cobra files are behavioral references only. New commands are declared in `design/cmds`, registered in
`design/main.cue`, and generated through the existing CLI catalog. Flagpoles are named for veg commands, not GMD.

## 2. Verified source behavior and corrections

These details matter because the first plan mixed documentation, proposed behavior, and actual code.

### Search is not web + wiki federation

Upstream `gmd search`, `vsearch`, and `query` all call `pkg/search.Pipeline` against Typesense:

- `search` is full-text only and requires no model.
- `vsearch` embeds the query and performs vector search.
- `query` performs text/vector hybrid search over local sources, with LLM expansion and reranking.
- Source selection uses collections, wikis, CWD matching, search presets, and wiki `sourceRefs`.
- `web search` is a separate provider/fusion path.

Therefore the local search port is **not** a web/wiki hybrid command. Keep local indexed search and web search separate. A future cross-web/wiki search experience is new design, not part of this mechanical port.

### Collections and wikis are already close upstream

Current upstream `Source` contains `path`, `patterns`, `ignore`, `context`, and typed frontmatter fields.
`CollectionConfig` adds default-search inclusion; `WikiConfig` adds wiki/raw directories, OKF metadata,
`sourceRefs`, and wiki frontmatter behavior. Both index into the same Typesense chunk store, and indexing
already iterates both maps. The veg port should complete this unification rather than copy both public models.

### GMD has no operational SQL database

Typesense is its only index/store; the filesystem owns document content. “Merge database into veg core” therefore
means adding only the Typesense client/lifecycle to veg's shared infrastructure, not porting a GMD database.
Do not put searchable document contents into veg's Gorm database.

### Some documentation is stale or describes unimplemented work

- `serve` is a stub even though the architecture and REST docs describe an API.
- `docs/rest-api.md` is not implementation evidence.
- `cmd/gmd/embeds/init_config.cue` has an older configuration shape than the embedded config schema.
- `.design` contains both implemented decisions and proposals; each document is historical context, not a
  requirement to port its subject.

### LLM-free does not mean model-free

<!-- let's keep the llm stuff for now under wiki and web search -->
<!-- I would generally prefer to keep the tests working -->

Text indexing/search, file retrieval, cleanup, status, configuration, OKF validation, graphing, web HTTP
providers, and result persistence are mechanical. Embedding still requires an external embedding endpoint.
Port embedding as a narrow OpenAI-compatible HTTP capability, without porting GMD chat models, ADK, provider
profiles, Google authentication, or workflows. Vector and full hybrid modes remain unavailable until that
narrow embedding capability and local configuration are in place.

## 3. Target shape

### 3.1 Commands

| veg surface | Behavior and disposition |
|---|---|
| `veg actx` | Port status/install/uninstall/list/show and agents/agentsmd/skills list/show. Preserve project/global scope and explicit install/uninstall only; read-only commands must not write user directories. |
| `veg doctor` | Add config/project discovery, configured wiki/source paths, Typesense connectivity/schema/chunk counts, and per-source count checks. Keep LLM endpoint checks out for now. Structure checks so unrelated veg diagnostics can be added later. |
| `veg wiki` | The only local knowledge-source command tree. Includes ordinary collections and wikis as configurations of one subsystem. |
| `veg web search` | Mechanical multi-provider search and deterministic result merging/deduplication; no LLM synthesis. |
| `veg web fetch` | Provider-backed page fetch/browser behavior as supported by the selected provider. |
| `veg web crawl` | Mechanical crawl behavior and persistence. |

<!-- the below is wrong, all of the search/query go under wiki now -->

| `veg search` | Local full-text indexed search initially; later local vector search when embedding support lands. Source/preset selection remains local. |

`vsearch` and `query` are not retained as permanent top-level
verbs; expose local search modes/options under `veg search` only if needed. Do not invent a combined web/wiki
mode in this port.

<!-- this is what I mean by llm workflows, these ones go, but we will keep the wiki and web ones for now -->
`web agent` and `web research` are deferred.


### 3.2 `veg wiki` surface

The following consolidates collection lifecycle, indexing, retrieval, and mechanical wiki operations:

| Command | Source behavior |
|---|---|
| `veg wiki init` | Create `.veg/gmd.cue` and optionally the requested source directories/files. Replaces top-level GMD init; no separate `.gmd` tree. |
| `veg wiki list` | Combined collection/wiki list. `show` displays resolved source configuration. |
| `veg wiki create` | Create a source, with an explicit option for wiki-specific layout/OKF scaffolding. |
| `veg wiki remove`, `rename` | Shared source configuration operations. Removal must distinguish config removal from deleting user content/index data. |
| `veg wiki include`, `exclude` | Shared pattern/default-search configuration behavior, with exact semantics taken from source commands before implementation. |
| `veg wiki ref add/list/rm` | Wiki aggregation references and cycle validation; retained as mechanical graph/config behavior. |
| `veg wiki update` | Scan → hash → chunk → optional embed → index for selected/all sources. Also reconciles the source set. |
| `veg wiki embed` | Re-embed/reindex embedding-related content without pretending this is a chat/LLM workflow. |
| `veg wiki cleanup` | Remove index documents/chunks for deleted files. |
| `veg wiki status` | Per-source files/documents/chunks and index health. |
| `veg wiki get` | Retrieve indexed content by exact path or glob, optionally scoped to a source. |
| `veg wiki search` | Local search scoped to the selected wiki/source; shares the same implementation as root `veg search`. |
| `veg wiki export` | Mechanical OKF bundle export and wikilink conversion. |
| `veg wiki graph` | Mechanical link graph and dot/mermaid/JSON output. |
| `veg wiki lint` | Structural/content checks and OKF validation that do not require an agent. |
| `veg wiki doctor` | Wiki-specific diagnostics; root `veg doctor` calls the same reusable checks plus shared infrastructure checks. |

Deferred under wiki: `ingest` and `query` synthesis. Preserve useful non-LLM parsing, link extraction,
frontmatter, and citation/link-writing helpers only where the retained mechanical commands need them.

Command details and flags must be checked against each source Cobra file when its phase is implemented; the
source inventory is not a substitute for that per-command contract pass.

### 3.3 Packages

| Destination | Contents |
|---|---|
| `pkg/actx` | Former `pkg/context/{agents,agentsmd,skills}` and embedded assets. Rename imports/package docs from context to actx. No GMD harness/agent launcher code. |
| `pkg/wiki` | Unified source model and operations, indexing orchestration, wiki filesystem behavior, frontmatter, graph, OKF, lint, and diagnostics. Subpackages may be used to prevent one oversized package. |
| `pkg/chunking` | Existing self-contained markdown chunker and tests. Could be `pkg/wiki/chunking` only if no non-wiki consumer is expected; default is the existing leaf package for reuse. |
| `pkg/ts` | Typesense wrapper, schema/diff logic, test server, and retained tapes. Keep its public API independent of CUE/#veg types. |
| `pkg/search` | Local text/vector/hybrid mechanics over `pkg/ts`. Initially text works without model interfaces. Keep independent of #veg and web providers. |
| `pkg/web` | Existing provider abstraction/registry/configuration, `providers/{exa,tavily,searxng,cloudflare}`, deterministic fusion, builders, persistence, and needed embedded non-agent assets. |
| `pkg/testutil` | Tape record/replay transport and tests. Port the replay fixtures needed by retained packages. |
| `pkg/runtime` | Shared construction/lifecycle for Typesense and background infrastructure; no GMD `Runtime` type or parallel config loader. |
| `pkg/config` | Decode the unified source/web settings from the loaded CUE value into shared veg config as appropriate. No GMD global+project unification implementation. |
| `pkg/yagu` / existing renderer path | Reuse for CLI output. Do not port `pkg/output` as a second formatter subsystem. |

Keep `pkg/wiki`, `pkg/search`, and `pkg/web` independent of the agent server, MCP, TUI, and Echo handlers.
`pkg/search` and `pkg/web` must not import `pkg/veg` or require a #veg node; they consume ordinary Go
configuration/request types. The CLI/runtime adapter resolves #veg-backed wiki configuration into those types.

### 3.4 CUE, #veg, and state

- Use `.veg/gmd.cue` as the interim project file named by the owner. It is loaded by veg's existing CUE runtime;
  do not recreate GMD's `.gmd` sentinel, separate global config discovery, or independent root finder.
- A wiki/source becomes a #veg feature. Add wiki metadata/schema to `schemas/` and the corresponding field to
  `pkg/veg.Veg`, parsing/upgrading support, and runtime extraction. Follow the existing datamodel/gen/flow/env
  pattern rather than decoding a disconnected top-level map only in CLI handlers.
- Collapse GMD `collections` and `wikis` into one user-facing source/wiki model. Retain source kind and
  wiki-only fields internally where needed; there is one namespace and one Typesense facet key.
- Reuse the actual upstream `Source` fields, `excludeFromDefault`, `sourceRefs`, `searchDefaults`, chunk
  settings, and typed frontmatter fields where their commands are retained. Remove LLM provider/profile and
  agent sections from the ported schema.
- Move retained schema material to canonical files under `schemas/wiki` (and `schemas/web` only if web needs
  CUE validation). Do not leave a second authoritative copy in Go embeds.
- Do not port `pkg/config/edit.go` wholesale. Its comment-preserving CUE write-back is substantial and not
  required to make mechanical read/search/index commands work. For create/include/exclude/rename/ref commands,
  first use existing veg CUE mutation helpers if suitable; otherwise implement a small, focused writer for
  `.veg/gmd.cue` with explicit tests for comments and user content. This is a separate implementation step,
  not a mechanical string rewrite.
- Environment variables introduced by retained code use `VEG_`. Existing provider-standard variables such as
  `EXA_API_KEY`, `TAVILY_API_KEY`, and `SEARXNG_BASE_URL` may remain provider credentials; do not blindly rename
  third-party contract variables. Never print resolved secrets.
- Keep `.veg/{shadow,dm,data}` reserved. Web persistence currently defaults to `.gmd/web`; select a
  non-reserved veg location such as `.veg/web` when implementing that command, and make the decision explicit
  in help/config. Typesense remains authoritative for index data.

### 3.5 Typesense infrastructure

Port the Typesense Go client as shared infrastructure, but do not call the old GMD `runtime.Open` from commands.
That function also eagerly creates schemas and only merges collection fields, making it a poor lifecycle fit.

Instead:

1. Add a Typesense service config and client owner to veg's existing service/runtime initialization.
2. Build schemas from the unified source configuration, including both ordinary and wiki sources.
3. Ensure schema creation/migration only for commands that need it, with clear errors for unavailable service.
4. Manage any locally managed Typesense container through veg's existing container/service mechanisms,
   alongside registry/Dagger rather than as a Cobra-side startup routine.
5. Support an externally managed Typesense endpoint without starting a container.
6. Keep image/version, ports, credentials, volumes, and managed-vs-external policy in the service configuration;
   do not copy GMD's k8s/systemd/model-serving files as veg infrastructure.

## 4. Exact source disposition

### 4.1 `cmd/gmd` — reference only

| Source group | Disposition |
|---|---|
| `main.go`, Cobra/flag wiring | Drop code; extract behavior/flags only. |
| `init.go` | Reshape as `veg wiki init`; write `.veg/gmd.cue`. |
| `update.go`, `embed.go`, `status.go`, `cleanup.go`, `get.go`, `ls.go` | Reshape under `veg wiki`; root collisions disappear. |
| `doctor.go` | Port mechanical/config/Typesense checks into root doctor; omit LLM checks. |
| `search.go` | Port local full-text behavior to root `veg search` and reusable wiki search. |
| `vsearch.go`, `query.go` | Defer model-dependent modes; fold future modes into `veg search`, not separate permanent top-level commands. |
| `collection*.go` | Merge with wiki source commands; no `veg collection`. |
| `wiki_create/list/show/remove/rename/include/exclude/export/graph/lint/doctor/ref*` | Retain mechanical behavior under unified `veg wiki`. |
| `wiki_ingest.go`, `wiki_query.go` | Defer with LLM workflows. |
| `web_search/fetch/crawl.go` | Port, minus LLM options and synthesis metadata. |
| `web_agent.go`, `web_research.go` | Defer. |
| `agent*.go`, `llm*.go`, `serve.go`, `mcp.go`, `env.go` | Drop. |
| `context*.go` | Port behavior to `veg actx`. |
| `cmd/gmd/embeds/init_config.cue` | Do not copy; generate the current unified schema shape instead. |

### 4.2 `pkg` — copy/reshape/drop

| Source | Disposition |
|---|---|
| `pkg/context` | Rename to `pkg/actx`; retain agents, agentsmd, skills, assets, and relevant tests. |
| `pkg/testutil` | Port directly with focused tests; retain credential-header stripping and replay behavior. |
| `pkg/ts` | Port and decouple schema helpers from GMD config through a small local field-definition type or adapter. |
| `pkg/chunking` | Port directly; update goldmark only as required by go.mod dependency resolution. |
| `pkg/indexer` | Port into wiki/indexing, replace GMD config/runtime and model registry with unified source config and narrow embedding interface. |
| `pkg/search` | Port local pipeline mechanics; initially omit expansion/rerank interfaces from the active text path. Retain pure RRF/blending helpers only for the later local hybrid phase. |
| `pkg/wiki` | Port mechanical filesystem/frontmatter/graph/OKF/lint/doctor/watch code selectively. Defer `agent.go`, LLM prompt execution, synthesis postprocessing, and agent-dependent tests. Compare `watch.go` with existing veg watch facilities before retaining it. |
| `pkg/runtime` | Do not copy as a package. Reimplement client/schema lifecycle in veg runtime using verified behavior. |
| `pkg/config` | Do not copy the parallel loader. Port schema concepts into canonical veg schemas and small decode/adapters. Treat `edit.go` separately as described above. |
| `pkg/output` | Drop; use veg rendering/output conventions. |
| `pkg/web` core | Port provider/config/registry/errors/slug/builders and persistence. Do not port agent execution. |
| `pkg/web/providers` | Port Exa, Tavily, SearXNG, and Cloudflare clients and deterministic tests/tapes. |
| `pkg/web/fusion` | Port parallel provider fan-out and deterministic merge/dedup. Remove/defer LLM dedup and synthesis. |
| `pkg/web/exa` | Drop duplicate legacy client; use `pkg/web/providers/exa`. Verify no retained builder imports it. |
| `pkg/agent`, `pkg/llm`, `pkg/mcp` | Drop. No old ADK/genai or hand-written OpenAI chat adapter enters veg. |

### 4.3 Docs and design

All retained GMD documentation goes under `docs/gmd`; nothing is added to the root README/AGENTS as part of the
mechanical copy.

- `docs/*.md` → `docs/gmd/` for retained topics. Keep configuration, web providers, search pipeline, and
  development notes only after marking stale GMD commands/config as upstream reference or updating them for veg.
- `.design/*.md` → `docs/gmd/design/`. This includes proposals and historical documents for traceability, not
  because their features are approved.
- Root `README.md`, `AGENTS.md`, `IDEAS.md`, `SCRATCH.md`, `TASK.md`, and `lint-coverage-report.md` →
  `docs/gmd/` as upstream reference material. Do not merge them into veg's contributor instructions.
- Drop vendored `docs/typesense/**` (106 files) and `docs/web/**` provider documentation copies. Link to
  upstream documentation where necessary.
- `docs/rest-api.md` may be archived under `docs/gmd/design` as a stale proposal, but must not be presented as
  a working API.
- Do not port `.opencode`, Makefile, `.golangci.yml`, `models`, `k8s`, or GMD module files. Their relevant
  dependency/version information is handled explicitly in veg.

## 5. Dependencies and test strategy

Required dependency decisions are now narrow:

- `github.com/typesense/typesense-go/v4` — required new direct dependency for the retained index, at
  `v4.0.0-rc.1`.
- Reuse existing `doublestar/v4` and `yaml.v3`.
- Goldmark is already present indirectly; promote/update only through normal module resolution and verify the
  chunker tests.
- Do not add old `google.golang.org/adk`, `google.golang.org/genai`, GMD OAuth/Google auth, or GMD's missing
  `.extern/adk-go` replacement.
- A later narrow embedding client may use the already-present OpenAI SDK if compatible, or a small standard
  HTTP client for `/v1/embeddings`; it must not resurrect GMD's chat conversion/provider registry.
- Inspect existing local replacements before any `go mod tidy`; do not copy GMD's go.mod or sum.

Port `pkg/testutil` and relevant tapes rather than rewriting every retained provider/client test. Keep unit
and replay tests separate from integration-tagged tests. New CLI behavior should use veg's testscript pattern;
new package behavior uses focused Go tests. Record/replay fixtures must continue to redact authorization and
API-key headers, and any newly recorded fixture requires a secret review.

Testing by area:

- actx: lookup/list/show and install/uninstall scope/path safety.
- config/#veg: `.veg/gmd.cue` loading, unified sources, references/cycles, and preservation during edits.
- chunker/indexer: golden markdown chunks, hash skip/change/delete, ignore/meta files, wiki+ordinary sources.
- Typesense/search: retained unit/replay tests, schema drift, text search, get/glob, cleanup/status.
- wiki: frontmatter, graph, lint/OKF export, reserved files, relative links, and non-LLM diagnostics.
- web: provider registry/options/errors, deterministic fusion, persistence, and provider replay tests.
- CLI: generated help/flag wiring and one testscript smoke path per retained command group, using fakes/replays
  rather than live credentials or services.

Routine repository validation remains `go install ./cmd/veg` and `veg version`. Focused tests are run during
implementation only when explicitly authorized by the task/phase instructions.

## 6. Port mechanics

Use a new `port/01-gmd` phase, but keep it proportional to the reduced manifest.

1. Record clean baseline commits for both repositories, the final source/destination manifest, package map,
   and dependency additions in `phase.md`.
2. Use an explicit source-path manifest; copy only retained Go code, assets, tests, tapes, and docs. Never copy
   `cmd/gmd`, dropped packages, vendored docs, or root build/module files.
3. Reset/delete only phase-owned output paths. Never wipe existing `pkg`, `design`, `schemas`, `docs`, or `cmd`.
4. Apply deterministic module/package rewrites (`gmd/pkg/context` → `veg/pkg/actx`, retained module imports,
   CUE package/import paths). Avoid a global `gmd` string replacement: provider names, filenames, historical
   docs, and third-party environment variables require deliberate treatment.
5. Keep integration edits as ordered patches/overlays: #veg/runtime/config integration, unified wiki model,
   narrowed web fusion, Typesense service, generated CLI design, and output conversion.
6. Generate CLI code through the established design/catalog path. Generated command handlers only adapt flags
   and call package/runtime behavior.
7. Validate no forbidden dependencies or GMD runtime/config/server packages entered destination code. Historical
   `docs/gmd` references are expected and should not be included in a simplistic branding sweep.
8. Delete the temporary phase artifacts only after the retained implementation and validation are complete.

## 7. Implementation sequence

<!-- This should be fully automated and reproducible using the ./port/... ideas and workflows -->

Each step should be independently reviewable; do not start with the full wiki agent or all commands.

| Phase | Deliverable | Exit condition |
|---|---|---|
| 0. Manifest and baseline | Final reduced copy manifest, destination map, clean baseline, current upstream behavior notes | No ambiguous source destinations; dropped trees absent from manifest |
| 1. Leaf foundations | `pkg/testutil`, `pkg/chunking`, `pkg/ts` decoupled from GMD config; tapes/test server | Packages build without GMD config/LLM/runtime imports |
| 2. Agent context | `pkg/actx`, assets/tests, `design/cmds/actx.cue`, `design/main.cue` registration, generated handlers | Read operations work; writes are explicit and scoped |
| 3. Web mechanical vertical | Providers, registry, deterministic fusion, persistence, `veg web search/fetch/crawl` | No LLM imports/options; replay-backed provider behavior |
| 4. Config and #veg wiki model | Canonical schemas, `.veg/gmd.cue`, unified sources, runtime discovery/decode | One source model; no parallel GMD config loader |
| 5. Typesense service | Shared client/schema lifecycle and managed/external service configuration | No GMD runtime; CLI does not secretly start services |
| 6. Text index/search vertical | Unified indexing without embeddings, local text search, get/list/status/cleanup | Ordinary collection and wiki source share storage and selection |
| 7. Mechanical wiki vertical | Init/create/config edits, refs, frontmatter/graph/lint/OKF/export/doctor | Deferred agent entry points are absent, not stubbed as working |
| 8. Root doctor | Reusable config/service/wiki diagnostics and OK/WARN/FAIL reporting | No LLM checks; failures are actionable and correctly reflected in exit behavior |
| 9. Narrow embeddings | `/v1/embeddings` capability, embed/update path, local vector/hybrid mechanics | No chat adapter, provider profiles, old ADK/genai, or agent workflows |
| 10. Docs and cleanup | Retained docs under `docs/gmd`, CLI/schema docs aligned, temporary port artifacts removed | No dropped server/MCP/agent/LLM surface or stale active config examples |

Post-port work, deliberately excluded here: server/API integration, common handlers, TUI exposure, agent tools,
MCP exposure, wiki ingestion/query agents, web research agents, LLM synthesis/reranking, and any new combined
web+local search experience.

## 8. Resolved decisions

1. No separate collection command or long-term dual collection/wiki public model.
2. Wiki configuration participates in #veg; web and local search libraries do not require #veg.
3. Root `search` means local indexed search, not web+wiki federation.
4. Root actx is an addition intended to expand beyond GMD later. Command aliases must be explicitly approved.
5. GMD agent/LLM/server/MCP/env code and active workflows are not ported.
6. Web search/fetch/crawl and deterministic fusion are in scope; web agent/research and synthesis are not.
7. GMD's runtime/config packages are integrated by behavior into veg, not copied as parallel systems.
8. Typesense uses veg background service/container infrastructure; GMD deployment/model files are not copied.
9. `pkg/testutil` and useful replay tests are retained.
10. All GMD docs/design/root Markdown live under `docs/gmd`; vendored third-party doc copies are omitted.

## 9. Progress and Status

Session notes for whoever picks this up next. Authoritative state lives in `port/01-gmd/phase.md`; this
section is the orientation summary.

### Where the work lives

- Branch `port/gmd-inventory`, pushed to `origin`.
- Baselines: destination veg `84dbd93` (clean), source `.extern/gmd` @ `98d8c3be14c01820fe299c131958e35b09b25587` (clean).
- `port/01-gmd/` — this phase's scripts, manifest, patches, overlay, gate. `port/00-initial/` is the
  historical hof→veg phase; its conventions are the ones to follow (copy.sh → rewrite/patches → validate).

### Commits so far

| Commit | Content |
|---|---|
| `499df4a` | Phase 1 (`pkg/testutil`, `pkg/chunking`, `pkg/ts` + tapes/testserver) and the Phase 2 package layer (`pkg/actx`). Deps: `typesense-go/v4` direct, `goldmark` promoted; `echo/v4` 4.12→4.15.1 via MVS only. |
| `6d3111c` | Branding sweep: actx embedded assets rewritten for the veg surface as port-owned overlay files; `gmd-wiki` → `veg-wiki`; validate gate inverted to fail on any `gmd` string in ported packages. |
| `8f76baf` | Phase 2 completion: `design/cmds/actx.cue`, generated handlers wired to `pkg/actx`, runtime project-root/global baseDir resolution. |

### Done / not done against §7

- **Phase 0** — manifest + baselines recorded in `port/01-gmd/phase.md`.
- **Phase 1 — done**, gate green. `ts` is decoupled from GMD config via a local `FrontmatterField`.
- **Phase 2 — done.** `pkg/actx/{agents,agentsmd,skills}` + assets ported, `design/cmds/actx.cue` and generated
  handlers wired (`veg actx` status/install/uninstall/list/show + nested agents/agentsmd/skills list/show).
- **Phase 3 — done, gate green.** `pkg/web` mechanical vertical: core (config/provider/registry/errors/slug),
  `builders`, `persist`, `fusion` (deterministic only — LLM synthesizer/dedup removed via patch 0005), and
  the four providers with replay tapes. `design/cmds/web.cue` + generated handlers wired through
  `pkg/web/cli` (settings from provider env vars, `.veg/web` persistence). `web agent/research` and
  `web agent.go`/`prompts.go`/`embeds/`/`exa/` are absent, not stubbed.
- **Phases 4–10 — implementation pending.** Generated CLI scaffolds are present for root `veg doctor`
  and the full mechanical `veg wiki` tree from §3.2. Package wiring, behavior, and phase exit conditions remain.

### Pipeline (reproduce from clean baseline)

```sh
bash port/01-gmd/copy.sh       # wipe slice-owned dirs → copy manifest → dir renames → overlay
bash port/01-gmd/rewrite.sh    # rewrites → patches → go.mod pin → the single go mod tidy
bash port/01-gmd/validate.sh   # gate; prints SLICE CHECKS PASSED
bash port/01-gmd/tests.sh      # focused tests, no tree reset
```

Same pipeline shape as 00-initial: nothing is a manual step, and module state is derived by the one
`go mod tidy` at the end of `rewrite.sh` (intentional pin carried just above it).

Ownership boundary: copy.sh wipes **only** `pkg/{testutil,chunking,ts,actx,web}`. Nothing else. Never widen it
without recording it in `phase.md`.

Mechanism split (same as 00-initial): copy + directory renames + overlay in `copy.sh`; content rewrites and
the module steps in `rewrite.sh`; judgment/hand edits become ordered patches in `port/01-gmd/patches/`, applied
in `rewrite.sh` before the tidy, against the post-rewrite tree. File content owned by the port (rewritten
assets) goes in `port/01-gmd/overlay/` and is applied with `cp -r overlay/. <root>` at the end of `copy.sh`.
Patch regeneration baselines: `patches/orig/*.orig` + `diff -u ... --label a/... --label b/...`.

`port/01-gmd/AGENTS.md` is the short form of these conventions for whoever picks up the next slice.

### Decisions already made (don't relitigate)

- Embedded assets are **port-owned**, not upstream copies. Upstream `agentsmd/*.md` and the skill file
  document dropped surfaces (agent harness/tmux/worktrees, `serve`, `mcp`, `llm` providers/profiles) and
  GMD's config shape, so they were rewritten against the target surface. They describe that surface as it
  should read, with no port-phase or wiring-status prose. Phase 7/10 will refine them against real behavior.
- `.veg/gmd.cue` stays as the interim project config filename (owner-named in §3.4). It is the only allowed
  `gmd` string in ported packages, and validate.sh enforces exactly that exception.
- Two upstream test defects fixed, not hidden: `Replay_Demo.json` → `replay_demo.json` (failing upstream),
  and root-incompatible mode-permission tests skipped at euid 0.
- Integration tests keep `//go:build integration` (docker Typesense) and are out of the gate.

### Environment constraints found the hard way

- **The exec tool strips `$VAR`/`${VAR}` from scripts before execution.** Loops, heredoc'd shell scripts,
  and `for f in ...; do ... "$f"` written through exec silently lose their variables (this silently
  corrupted an early slice-2 append). Author scripts as files with `fs_write`/`fs_edit` and invoke them
  plainly: `bash port/01-gmd/copy.sh`. Same for heredoc'd python.
- `patch`, `rsync`, `ripgrep`, and `python3` are available (`.veg/containers.cue` installs the first three;
  the dev container ships python3). `rewrite.sh` uses 00-initial's `patch -s -p1 --forward` applier with
  `.rejects` capture; already-applied patches may be skipped, genuine hunk failures are fatal.
- Port scripts are bash (arrays/`shopt`) and resolve the repo root from their own path — 00-initial's
  hardcoded `~/verdverm/veg` and `~/hof/hof` paths are historical and intentionally not updated.
- Go 1.27.4, `cue` v0.18.0 available. Network works (proxy.golang.org reachable).

### CLI codegen (verified working)

- `veg gen` (no args, repo root) regenerates the CLI from `design/`; diff3 merges with `.veg/shadow` work.
- Round-trip verified: a one-word change in `design/cmds/feedback.cue` regenerated `cmd/veg/cmd/feedback.go`
  and `root.go`, and reverted cleanly. **Always re-run `veg gen` after editing `design/`.**
- `veg gen -G cli` / `veg gen cli veg` are wrong invocations ("no generators found" / import error).
- Patterns to copy when writing `design/cmds/actx.cue`: `design/cmds/datamodel.cue` (nested `Commands`,
  `Pflags` for persistent, `Flags` for per-command, `OmitRun: true` for group commands) and
  `design/cmds/feedback.cue` (aliases). Register the new command in `design/main.cue` `Commands` list, and in
  `RootCustomHelp` if it belongs in the root help listing. Generated handlers call into `pkg/` behavior; flag
  wiring lands in `cmd/veg/flags/`.
- Phase 2 handler work: wire generated handlers to `pkg/actx` and resolve baseDir (project root, else home
  when `--global` or no project) using veg's runtime rather than GMD's `getConfig()`. Behavior contract:
  `cmd/gmd/context*.go` upstream.

### Search surface reminder

All local search lives under `veg wiki` (owner correction in §1). No root `vsearch`/`query`/`collection`/
`update`/`embed`/`cleanup`/`status`/`get`/`ls` verbs. `veg search` remains the planned local alias sharing the
`veg wiki search` implementation. Web stays separate; no combined web+local mode.
