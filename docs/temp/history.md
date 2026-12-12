# History since `df60d7a`

## Scope

This report covers the 14 commits reachable from `b04e8b1` (`HEAD`, branch
`port/gmd-inventory`) but not from `df60d7a78614281e717fcefe360dd4baae030801`.
Commits are discussed in the order shown by `git log --reverse`; that order is
not chronological by author date because the history was assembled/rebased.

The range contains one independent agent-chat fix and a substantial, still
incomplete GMD-to-veg port. The net diff is **214 files changed, 26,472
insertions, and 6 deletions**: 208 added files and six modified files, with no
net file removals. Much of that volume is generated CLI code, tests, replay
fixtures, embedded documentation, and reproducible port tooling rather than
new hand-written runtime behavior.

## Executive summary

1. `veg agent chat --src` gained an explicit `@host/org/repo[@ref]` shorthand
   for HTTPS repository sources. Other non-local source strings now pass
   through unchanged.
2. A GMD inventory and revised port plan established a deliberately reduced
   scope: retain mechanical context, web, wiki/indexing, Typesense, and test
   utilities; do not port GMD's agent/LLM/server/MCP/environment architecture.
3. Reusable foundations were added: HTTP record/replay tapes, Markdown
   chunking and metadata extraction, and a Typesense client with schema and
   search operations plus extensive tests.
4. `veg actx` is implemented for embedded AGENTS.md references and the
   `veg-wiki` skill, including scoped skill installation/removal and status.
   The initially copied agent-role-definition package was subsequently removed
   as out of scope.
5. `veg web search`, `fetch`, and `crawl` are wired through provider clients,
   deterministic fusion, and filesystem persistence. Exa, Tavily, SearXNG, and
   Cloudflare support was ported; LLM synthesis and agent/research behavior was
   deliberately excluded.
6. The CUE CLI design and generated Cobra/flagpole/shadow files now expose
   `actx`, `web`, `wiki`, and root `doctor`. Only `actx` and `web` have real
   behavior. Every `wiki` leaf and root `doctor` still prints `not implemented`.
7. `port/01-gmd` records a reproducible four-script copy/rewrite/validate/test
   pipeline, exact upstream baselines, overlays, patches, and validation gates.
   Port phases 1–3 are marked complete; phases 4–10 remain pending.

## Commit-by-commit account

### 1. `d0df8e6` — fix agent-chat HTTPS source construction (#39)

**Subject:** `fix(agent chat): build https repo src only for @ prefixed --src (#39)`

This small, independent change modifies `pkg/agent/cmd/chat.go`. Local paths,
absolute paths, and `file://` sources retain their existing absolute-file-URI
resolution. A source beginning with `@` is now interpreted as a repository
shorthand:

- `@host/org/repo` becomes `https://host/org/repo`.
- `@host/org/repo@ref` becomes `https://host/org/repo#ref`.
- All other values pass through unchanged, preserving SSH remotes and already
  formed URLs.

The helper comments now state this contract explicitly. This commit is not
part of the GMD port and is the first child of the requested baseline.

### 2. `b06ca74` — initial GMD port plan and inventory

Adds `docs/working/gmd-port-plan.md`, a source inventory and proposed mapping
from GMD into veg. It establishes the direction of selective porting rather
than importing the GMD CLI/runtime wholesale. Later documents supersede parts
of this plan, so it is primarily historical context for the implementation.

### 3. `823efb5` — owner feedback on the plan

Adds `docs/working/gmd-port-plan-comments.md`. The key product decisions are:

- Remove GMD agent, LLM, workflow, server, MCP, and environment surfaces.
- Add root `actx`, `doctor`, `web`, and `wiki` capabilities to veg.
- Unify collections and wikis under `veg wiki`.
- Integrate configuration/runtime concepts into veg instead of maintaining a
  second GMD runtime.
- Rename `pkg/context` to `pkg/actx`; retain `pkg/testutil`, `pkg/ts`, and
  chunking as useful foundations.
- Keep web/search independent of `#veg`; use veg's service/container model for
  Typesense.
- Place retained GMD documentation under `docs/gmd` rather than mixing it into
  veg's root contributor documentation.

### 4. `4b8eb72` — revised GMD port plan

Adds `docs/working/gmd-port-plan-2.md`, applying the owner feedback and
correcting the first plan's assumptions. Important findings include:

- GMD's local `search`, `vsearch`, and `query` operate on Typesense; they are
  not a web-plus-wiki federation mechanism. Web provider fusion is separate.
- Collections and wikis already share much of their source/index model, making
  consolidation appropriate.
- Typesense is the index/store and the filesystem owns content; there is no
  operational GMD SQL database to merge into veg's Gorm database.
- Some upstream docs describe stubs or proposals and cannot be treated as
  implementation evidence.

The revised plan defines ten implementation phases, from manifest/foundations
through web, wiki configuration and service integration, text indexing/search,
mechanical wiki operations, doctor, narrow embeddings, and documentation
cleanup. It also specifies `#veg` participation for wiki configuration,
ordinary Go configuration for web/search libraries, and `.veg/gmd.cue` as the
interim project configuration file.

### 5. `6e6e51c` — further owner corrections

Updates the revised plan with stronger scope corrections. Removals are not to
be reinterpreted as indefinite deferrals, and all local search/query commands
belong under `veg wiki`, not at the root. Some contradictory older passages
remain elsewhere in the document, but the final implementation registers
`veg wiki search` and does not add a root search command.

### 6. `c1efddc` — leaf foundations and initial actx packages

This is the first large implementation commit. It ports code from `.extern/gmd`
at `98d8c3be14c01820fe299c131958e35b09b25587` into veg and starts
`port/01-gmd` with a recorded destination baseline of `84dbd93`.

#### `pkg/testutil`

Adds a record/replay `http.RoundTripper` tape implementation and tests. Tapes
capture request/response method, URL, headers, body, and status, support replay
without live services, and strip credentials by default, including
`authorization`, `x-typesense-api-key`, `x-api-key`, `x-auth-key`, and cookies.

#### `pkg/chunking`

Adds Goldmark-based Markdown heading parsing and token-budgeted chunking with
configurable target size/overlap. Metadata support extracts YAML frontmatter,
`[[wikilinks]]`, and Markdown links; chunks carry title, sequence, total,
links, and frontmatter. A 486-line test file covers the behavior.

#### `pkg/ts`

Adds a Typesense wrapper for `chunks` and `documents` collections, schema
creation/update, dynamic frontmatter fields, chunk/document upserts, retrieval,
deletion, text/vector/hybrid queries, and related filtering operations. The
local `FrontmatterField` type decouples schema diffing from GMD's config
package. A Docker-based test server, unit tests, integration tests, replay
tests, and 16 JSON tapes cover the client.

This is library support only: no shared Typesense service lifecycle or wiki
indexing pipeline was connected in this commit.

#### Initial `pkg/actx`

Ports embedded AGENTS.md references and skills, and initially also ports an
agent-role-definition package. Project/global path conventions were adjusted
toward `.veg` and `UserConfigDir/veg` for that temporary agent surface. The
last commit in this range removes it entirely.

#### Dependencies and port mechanics

Adds Typesense as a direct dependency, initially `v4.0.0-alpha2`, and promotes
Goldmark to direct. Typesense's transitive requirements move Echo from 4.12.0
to 4.15.1 through normal minimal-version selection. The phase manifest,
copy/validate scripts, patches, and original-file baselines make the initial
copy reproducible.

### 7. `22be38f` — rewrite actx assets for veg

The embedded AGENTS.md variants and skill are no longer verbatim upstream
reference copies. They become port-owned overlays and are rewritten to remove
GMD branding and claims about dropped agent harnesses, tmux/worktrees, serve,
MCP, and LLM provider/profile behavior. The skill directory changes from
`gmd-wiki` to `veg-wiki`.

These documents describe the intended `veg actx`, `wiki`, `web`, and `doctor`
surface. That means some content was aspirational when written and should not
be read as proof that every referenced command is implemented.

The validation gate is strengthened to reject `gmd` strings in ported
packages, with `.veg/gmd.cue` as the sole deliberate configuration-path
exception.

### 8. `2bf9e2c` — progress and handoff documentation

Adds §9 to the revised plan: branch/baselines, completed slices, pending
phases, the reproduction pipeline, ownership boundaries, patch/overlay rules,
settled decisions, environment lessons, and the verified `veg gen` invocation
for CLI regeneration. Some abbreviated historical hashes and the then-current
actx status predate later commits in this range; `port/01-gmd/phase.md` is
identified as the authoritative status record.

### 9. `adcad8c` — dependency RC and asset cleanup

Updates `github.com/typesense/typesense-go/v4` from `v4.0.0-alpha2` to
**`v4.0.0-rc.1`** and updates the gate accordingly. Port-status narration is
removed from embedded user-facing assets: those assets are meant to document
the target behavior, not the implementation's progress. Dependency version
comparisons are reduced so `go.mod` remains the version source of truth.

### 10. `37e07d6` — restore a four-script reproducible port pipeline

Refactors `port/01-gmd` to match `port/00-initial` conventions:

1. `copy.sh` resets only phase-owned directories, copies the exact manifest,
   performs directory renames, and applies overlays.
2. `rewrite.sh` performs deterministic content rewrites, applies ordered
   patches, ensures the Typesense pin, and runs the single final `go mod tidy`.
3. `validate.sh` is a non-mutating build/format/branding/dependency gate.
4. `tests.sh` runs focused non-integration tests without resetting the tree.

Adds `port/01-gmd/AGENTS.md` to record these conventions. The reset boundary
is restricted to `pkg/{testutil,chunking,ts,actx,web}`. The commit message
reports byte-identical reproduction from the baseline and passing validation.

### 11. `974c0be` — generate the new CLI surface

Adds CUE designs for `actx`, `web`, `wiki`, and root `doctor`; registers them
in `design/main.cue`; and generates Cobra handlers, flagpoles, and matching
`.veg/shadow/cli` files.

At this stage the new commands are scaffolds. Notably, the wiki design
introduces source management (`init`, `list`, `show`, `create`, `remove`,
`rename`, `include`, `exclude`, and `ref add/list/rm`), indexing (`update`,
`embed`, `cleanup`, and `status`), retrieval/search (`get` and `search`), and
mechanical wiki operations (`export`, `graph`, `lint`, and `doctor`). Their
presence in help output does not mean their implementations exist.

### 12. `907ec30` — wire actx commands

Adds `pkg/actx/actx.go` and connects generated handlers to it. The resulting
behavior includes:

- `actx list` and `show` across AGENTS.md documents and skills, with ambiguity
  and unknown-name errors.
- `actx agentsmd list/show` for `oneline`, `summary`, `detailed`, `full`, and
  `setup` references.
- `actx skills list/show` for embedded skills.
- `actx status` for scope, available/installed skills, installation paths, and
  detected harness directories.
- `actx install` and `uninstall` for Claude, Codex, and OpenCode, selected by
  `--target`, with `--global` choosing home/global scope.

Scope resolution uses veg's CUE module-root discovery; no project or an
explicit global flag resolves to the home directory. Skill paths are
`.claude/skills`, `.agents/skills`, and `.opencode/skills` for project scope,
with OpenCode using `.config/opencode/skills` globally. Install replaces the
embedded skill's destination directory; uninstall removes installed skill
directories. Read operations do not install assets.

### 13. `5c445a8` — implement the mechanical web vertical

This is the other major implementation commit and completes port phase 3.

#### Provider model and registry

Adds common search/browser request and result types, capabilities, costs,
provider configuration/registry, typed errors, and slug helpers. Registered
search providers are Exa, Tavily, and SearXNG. Browser providers are Exa and
Cloudflare; `local` is a registry placeholder returning provider-not-found,
not a local browser implementation. Cloudflare supplies crawling support.

#### Providers

Ports the four provider clients and their unit/replay/integration tests:

- Exa search and content retrieval.
- Tavily search.
- SearXNG search.
- Cloudflare browser/fetch/crawl behavior.

Provider-standard credentials remain `EXA_API_KEY`, `TAVILY_API_KEY`,
`SEARXNG_BASE_URL`, `CLOUDFLARE_API_KEY`, and `CLOUDFLARE_ACCOUNT_ID`.
Veg-owned recording controls use `VEG_NORECORD`.

#### Deterministic fusion

Runs providers concurrently, preserves raw per-provider results and failures,
tolerates partial failures, reports an error if all fail, sorts by score, and
supports `heuristic` or `none` deduplication. Heuristic dedup normalizes URLs
by case and trailing slash, falls back to title, and keeps the higher-scoring
entry while retaining content when appropriate.

LLM `Summarizer`, synthesis, and LLM deduplication were removed. Web agent and
research commands, prompts, agent code, embedded agent assets, and the
duplicate legacy Exa client were not ported.

#### CLI adapter and persistence

`pkg/web/cli` resolves flags/provider groups, invokes providers and fusion,
renders human-readable or JSON output, reports costs, and persists by default
to `.veg/web`. Provider groups are structurally supported but their CUE
configuration integration is still pending; without an override, search and
browser selection default to Exa.

Search exposes result limits, Exa search type/autoprompt/category options,
text/highlights, domain and date filters, additional queries, JSON, and dedup.
Fetch supports multiple URLs, format/length/cache controls, stdout/files/JSON.
Crawl supports depth/page/domain/pattern limits and JSON and checks browser
capabilities. Shared flags control provider selection, persistence, and caller
attribution.

Persistence writes timestamped search/fetch/crawl directories containing
metadata and JSON results, plus query text, per-result/page Markdown, or raw
provider results as appropriate. `--no-persist` and `--persist-dir` override
the default. Persistence failures are warnings rather than command failures.

The pipeline overlay now owns `actx.go`, web `cli.go`, and deterministic
`fusion.go`; patch 0005 captures LLM removals. The phase validation also bans
LLM/agent imports in `pkg/web`.

### 14. `b04e8b1` — remove the accidental agent-role surface

Removes `pkg/actx/agents`, its tests, CLI `actx agents list/show`, related
patches, and agent-role sections in the adapter and embedded documents. This
corrects the initial port: the owner had explicitly excluded agent surfaces,
so context/skills support does not imply restoring GMD's role definitions or
launcher model.

The final `actx` tree therefore contains only the general adapter,
`agentsmd`, and `skills`. This cleanup accounts for most of the range's
intermediate deletions even though the baseline-to-HEAD diff contains only
additions and modifications.

## Final repository state by subsystem

| Area | State at `b04e8b1` |
|---|---|
| Agent chat sources | `@` HTTPS shorthand implemented; other sources preserved |
| HTTP test utilities | Implemented with redacted record/replay tapes |
| Markdown chunking | Implemented with metadata/link extraction and tests |
| Typesense library | Implemented and tested; service lifecycle not integrated |
| `veg actx` | Functional for AGENTS.md references and `veg-wiki` skills |
| `veg web` | Functional mechanical provider/fetch/crawl/fusion/persistence path |
| `veg wiki` | Full command scaffold only; all 22 runnable leaves are placeholders |
| `veg doctor` | Command scaffold only; prints `not implemented` |
| Wiki config / `#veg` | Not started |
| Local index/search pipeline | Not started despite low-level chunking/Typesense support |
| Embeddings | Not started; Typesense supports vector fields/queries but no endpoint integration |
| GMD docs migration | Planned, not completed; only working plans/comments were added |
| Reproducible port pipeline | Implemented for current package slices |

## Deliberate exclusions and architectural boundaries

The port is intentionally not a second GMD application inside veg. No `cmd/gmd`
or `pkg/gmd` was added. GMD's agent launcher, LLM provider registry/workflows,
server/common handlers, MCP, environment command, and parallel config/runtime
loaders are excluded. Web and local search are not combined. Wiki configuration
is intended to become a `#veg` feature, while web libraries remain ordinary Go
packages. Typesense is intended to use veg's existing service/container
patterns rather than Cobra-side startup.

The port scripts also avoid a blind global `gmd` replacement. They handle
imports, product-owned errors/user agents/test variables, provider credentials,
asset renames, and historical docs separately, and enforce the resulting
branding/dependency boundaries.

## Validation and test coverage

The commits add 28 Go test files under the five ported package roots. Coverage
includes chunking, tape behavior, Typesense unit/replay/integration behavior,
actx assets/skills, provider registry/errors, deterministic fusion,
persistence, and provider clients. Replay fixtures avoid requiring live
credentials; sensitive headers are redacted. Docker Typesense and other live
integration tests retain the `integration` build tag and are excluded from the
normal gate.

`validate.sh` checks gofmt, package and whole-repository builds, `go install
./cmd/veg`, `veg version`, branding, forbidden dependencies, and the Typesense
pin; `go vet` is report-only. `tests.sh` runs focused package tests. Commit
messages and `phase.md` report these gates green for slices 1–3, including the
final actx removal. This report does not treat those historical results as a
new end-to-end validation of unimplemented wiki/doctor commands.

## Important caveats and remaining work

- **CLI breadth exceeds implementation breadth.** The wiki and doctor help
  surfaces are generated, but their behavior is absent.
- **Typesense support is not a working wiki.** There is no unified source
  configuration, scan/hash/index orchestration, local search adapter, service
  owner, or diagnostics integration yet.
- **Web works standalone but configuration is incomplete.** Environment
  credentials and flags are available; configured provider groups await the
  config phase.
- **Some embedded actx documents describe target capabilities.** Use the
  actual handlers and `phase.md`, not those documents alone, to determine
  current functionality.
- **The revised plan contains editorial contradictions.** Inline owner
  corrections and final code establish that local search belongs under wiki;
  no root search was generated.
- **Port artifacts are intentionally temporary.** `port/01-gmd` is to be
  removed after the remaining implementation and final reproduction/cleanup.
- **Most net changes are isolated additions.** Only `go.mod`, `go.sum`,
  `design/main.cue`, `pkg/agent/cmd/chat.go`, and generated root command/shadow
  files were modified relative to the baseline; no pre-existing subsystem was
  broadly rewritten.

Phases 4–10 remain: unified wiki config and schemas, Typesense service
lifecycle, text index/search, mechanical wiki operations, root doctor, narrow
embeddings, and final docs/cleanup.

## Practical orientation for continued work

Start with `port/01-gmd/phase.md` for authoritative status and reproduction,
then `docs/working/gmd-port-plan-2.md` §§7–9 for sequencing and decisions, and
`port/01-gmd/AGENTS.md` for edit mechanics. Regenerate CLI changes with
`veg gen` from the repository root. Keep generated Cobra handlers thin, place
behavior in `pkg/`, and preserve the copy script's narrow reset boundary.
