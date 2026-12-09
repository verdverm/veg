# GMD → veg port — plan + inventory

Status: **PLANNING — inventory only.** Annotation pass by the owner is pending. Do not implement until
the keep/drop column below is filled in.

Sources:
- Upstream: `.extern/gmd` @ `98d8c3be14c01820fe299c131958e35b09b25587` ("Align README, AGENTS.md, and embedded docs with actual CLI commands") — clean tree.
- Destination: this repo, module `github.com/verdverm/veg`. Baseline for the phase must be a **newly chosen commit** on the mainline at the time the phase is cut (current HEAD at time of writing: `3f99d64`, branch `fix/exec-interrupt-timeout`, dirty — not a valid baseline).

---

## 1. What gmd is

`gmd` is a markdown knowledge-base + search engine: it indexes local markdown into
[Typesense](https://typesense.org) and exposes full-text / vector / hybrid search, an LLM "wiki" that
ingests sources into interlinked pages, multi-provider web search/fetch/crawl/research, an MCP server,
and a launcher for external agent harnesses (tmux + git worktrees).

Stack: cobra CLI (hand-written), CUE config (embedded schemas + unification of global/project files),
Typesense Go SDK v4, OpenAI-compatible LLMs, ADK **v0.3-era** `model.LLM` + `genai` types for chat.

Scale: `cmd/gmd` 78 Go files / 5,215 LoC; `pkg` 111 Go files (49 tests) / 25,368 LoC (189 files total incl. embeds + testdata).

## 2. Hard constraints from the owner

1. Scope is `./cmd`, `./docs`, `./pkg`, `./.design` — **and not all of it**. The inventory below is the annotation surface.
2. **CLI is not ported.** veg does CLI through `design/` (CUE) + `veg gen` (`veg.cue` → `catalogs/gen/cli`). There is no `cmd/gmd`, no generated cobra files, and no separate per-tool flagpole namespace. Everything under `cmd/gmd/` is treated as a **specification of behavior**, not as code to copy.
3. **`./port` is the process**, used as much as possible (probably not for `cmd`, since `cmd` isn't copied).
4. **A new phase is required**, and the mechanics of it have never been done before — this repo has only ever done a single-source whole-tree rename port (`port/00-initial`). This phase is a *partial, second-source, into-a-live-tree* port. See §5.

## 3. Structural reshape: gmd → veg

gmd and veg are siblings with the same author but independent designs. The reshape is not a rename; it
is a re-homing. Every collision below is a decision the annotation pass must settle.

| gmd | veg collision | Notes |
|---|---|---|
| `cmd/gmd/main.go` root + 78 cobra files | `design/main.cue` + `design/cmds/*.cue` → generated `cmd/veg/{cmd,flags}` | Port **behavior**, expressed as `schema.Command` entries with `Body:` strings calling into `pkg/…`. No `cmd/gmd`. |
| per-command `cmdX.Flags()` (91 flag registrations) | `design/pflags.cue` + `cmd/veg/flags/*.go` pflagpoles | Flags are declared in CUE (`schema.Flag`) and reach pkg code through a pflagpole struct. |
| `pkg/agent` — external harness launcher (tmux, git worktree, opencode/generic) | **`pkg/agent` is veg's ADK coding agent.** Hard collision, cannot coexist | Needs a new name (`pkg/harness`? `pkg/launcher`?) or to be dropped. Highest-risk rename in the port. |
| `pkg/config` — gmd config load/unify/edit | **`pkg/config` is veg's CUE config decode/init** | Collision. Either fold into veg config, or rename. |
| `pkg/runtime` — gmd runtime (owns Typesense client) | **`pkg/runtime` is veg's CUE runtime** (`New`, `Load`, `EnsureInfra`) | Collision. |
| `pkg/llm` — ADK v0-era `model.LLM` + `genai`, hand-written OpenAI adapter, embed/rerank/registry/auth | veg rule: **ADK v2 + upstream `model/openaimodel` + user-run gateway; no hand-written OpenAI adapter** (see `docs/working/adk-port-plan.md`) | Rewrite target, not a port. `.extern/adk-go` referenced by gmd's replace does not exist here. |
| `pkg/mcp` — wiki MCP tools | veg already has `modelcontextprotocol/go-sdk v1.8.0` and `pkg/agent/tools/mcp/*` | Re-home under the agent toolset rather than as a parallel MCP server package. |
| `pkg/output` — result formatter | veg has `pkg/yagu` (`PrintAsTable`, renderers) and `-R/--renderer` root flag | Prefer veg's output/renderer conventions. |
| `pkg/context` (`agentsmd`, `skills`) — embedded AGENTS.md/skill docs + install-to-harness-paths | veg has no "context" subsystem; skills/install paths target claude/codex/opencode dirs | Likely drop or heavily cut. |
| `.gmd/` project dir, `GMD_GLOBAL_CONFIG_DIR`, `UserConfigDir()/gmd` | veg rule: **`.veg` is the single config dir**; env prefix `VEG_`; data under `.veg/{shadow,dm,data}` | `.gmd` → `.veg`, `GMD_*` → `VEG_*`. Reserved-path conflict with `.veg/shadow`, `.veg/dm`, `.veg/data` must be avoided. |
| CUE `package gmd` (embedded config + `.gmd/config.cue`) | veg `.veg/*.cue` are `package config`; CUE imports use `github.com/verdverm/veg` | Package naming + import rewrite. |
| gmd config schemas embedded in Go (`pkg/config/embeds/*.cue`) | veg has repo-root `schemas/` as the **only** source of truth | Candidate: move to `schemas/<area>/` and import, per veg convention. |
| `pkg/testutil` tape/replay + `-tags=integration` | veg uses go-internal **testscript** for CLI, plain Go tests for pkg behavior | Decide: carry the tape harness or convert. |
| `Makefile`, `.golangci.yml`, `k8s/`, `models/` (gomodel/vllm/systemd) | veg has no Makefile; tasks run through `.veg` flow / `veg flow` | Likely drop; local-model serving scripts are user-infra. |
| `docs/typesense/**` (106 files, vendored upstream Typesense docs) | — | Not ours; drop unless there is a specific use. |

### Naming questions that must be answered first

- "no flag sub-gmd" — two readings, needs your call:
  1. No new `cmd/veg/flags/gmd*.go` pflagpole file / no `GmdPflags` namespace: put search/wiki/web flags
     into per-command pflagpoles, named for the **command**, not for gmd.
  2. Don't create a "sub-gmd" command tree at all: the commands become first-class `veg` commands.
- The **command names** gmd's tree collapses into. Several gmd names collide with veg verbs
  (`update`, `status`, `serve`, `get`, `ls`, `doctor`, `init`, `env`, `mcp`, `agent`, `context`).
  These are top-level CLI surface — your call, not a mechanical decision.
- Where the search/wiki/web subsystem root lives under `pkg/` (`pkg/searchmd`? `pkg/kb`? `pkg/wiki`?) —
  the pkg-level rename map drives the whole rewrite script.

---

## 4. Inventory (annotation surface)

Legend for the `call` column — fill in with: **keep** / **reshape** / **rewrite** / **drop** / **?**.

### 4.1 `cmd/gmd/` — 78 files, 5,215 LoC — reference only, **not copied**

Whole tree is a behavioral spec. The 91 `Flags()`/`PersistentFlags()` registrations become
`schema.Flag` lists in `design/`. Per-command breakdown:

| Group | Files | LoC | Commands (Use / Short) | call |
|---|---|---|---|---|
| root/wiring | `main.go` | 107 | `gmd` root; persistent `-v/--verbose`, `--env`, `--secret`; lazy `getConfig()`/`getRuntime()` singletons | ? |
| index lifecycle | `init.go`, `update.go`, `embed.go`, `status.go`, `cleanup.go`, `doctor.go` | 364 | `init` (scaffold `.gmd/config.cue`), `update` (scan→chunk→embed→index), `embed` (re-embed only), `status` (per-collection counts), `doctor` (config/TS/LLM diagnostics), `cleanup` (drop chunks for deleted files) | ? |
| search | `search.go`, `vsearch.go`, `query.go`, `get.go`, `ls.go` | 349 | `search` (text only), `vsearch` (vector), `query` (expand→hybrid→RRF→rerank→blend), `get <path\|glob>`, `ls [collection]` | ? |
| collection | `collection*.go` (7) | 439 | `collection create/list/remove/rename/show/include/exclude` | ? |
| wiki | `wiki*.go` (16) | 1,169 | `wiki create/list/show/remove/rename/include/exclude/export/graph/ingest/query/lint/doctor`, `wiki ref add/list/rm` | ? |
| web | `web*.go` (6) | 905 | `web search/fetch/crawl/agent/research` | ? |
| llm | `llm*.go` (6) | 256 | `llm profiles/providers/show/status/test` | ? |
| agent harness | `agent*.go` (9) | 463 | `agent [task] [msg]`, `agent list`, `agent profile list/show`, `agent session list/kill/merge` | ? |
| context | `context*.go` (15) | 828 | `context status/install/uninstall/list/show`, `context agents list/show`, `context agentsmd list/show`, `context skills list/show` | ? |
| serve / mcp | `serve.go`, `mcp.go` | 81 | `serve` (**stub — "not yet implemented, Phase 5"**), `mcp` | ? |
| env | `env.go` | 226 | `env` (print resolved config, secrets masked) | ? |
| embeds | `embeds/init_config.cue` | 25 | `gmd init` template; note: uses an **older flat config shape** (`llm.embedding_base_url`) than `pkg/config/embeds/*` (providers/profiles) — already drifted upstream | ? |

### 4.2 `pkg/` — 111 Go files, 25,368 LoC (49 test files)

| Path | Files | LoC | What it is | Port notes | call |
|---|---|---|---|---|---|
| `pkg/config` | 6 + 3 embeds | 2,736 | Hand-rolled Go config: global+project CUE unify (`config.go` 978), CUE-driven **edit/write-back** of `.gmd/config.cue` (`edit.go` 956), envfile loader, project-root sentinel `.gmd` | Collides with `pkg/config`. `edit.go` (write CUE back while preserving comments) is the interesting, hard part. 3 embedded CUE: `types.cue` (291), `pipeline.cue` (48), `config.cue` (8) → candidate to move to `schemas/` | ? |
| `pkg/runtime` | 1 | 106 | Thin owner of the Typesense client; maps config field types → Typesense field types | Collides with `pkg/runtime` (veg's core). Very small — likely folded away | ? |
| `pkg/ts` | 6 + testserver + 17 testdata | 3,256 | Typesense client (`client.go` 982): chunks/documents collections, CRUD, text/vector/hybrid search, links, distinct-by-path; `schema.go` | **New dependency** `typesense/typesense-go/v4 v4.0.0-alpha2` (not in veg go.mod). Testdata = recorded HTTP tapes | ? |
| `pkg/chunking` | 2 | 829 | Heading-aware markdown chunker (goldmark), weights, overlap, token targets | Self-contained, clean port. `goldmark` already in veg go.mod (indirect v1.7.13; gmd pins v1.8.2) | ? |
| `pkg/indexer` | 2 | 1,087 | Scan (doublestar globs) → hash → chunk → embed → upsert; wiki-aware | `doublestar/v4` **already a direct veg dep at the same version**. Depends on config/llm/ts/wiki | ? |
| `pkg/search` | 2 + embed | 911 | Hybrid pipeline: expansion → text+vector → RRF fusion → LLM rerank → position blend; `embeds/expansion.md` | Pure logic + prompts. Pipeline knobs are gmd CUE defaults | ? |
| `pkg/llm` | 9 + auth + 3 testdata | 1,680 | `openai_model.go` (238) + `openai_convert.go` (455) hand-written adapter on **ADK v0-era `model.LLM` + `genai`**; `embed.go` (84), `rerank.go` (71), `registry.go` (311 role→provider resolver), `auth/` (77, apikey/service-account), `chat.go` | **Directly contradicts veg's ADK decision** (v2.8.0 + upstream `openaimodel`, no hand-written adapter, no Google auth). Needs a rewrite onto veg's model path, keeping only registry/embed/rerank concepts | ? |
| `pkg/wiki` | 22 (14 non-test) + 5 embeds + 21 testdata | 5,787 | LLM wiki: `agent.go` 574 (ingest agent), `lint.go` 263, `okf.go` 224 (OKF v0.1 conformance), `graph.go` 247 (link graph, dot/mermaid/json), `frontmatter.go` 121, `doctor.go` 246, `watch.go` 94, `wiki.go`, `postprocess.go`, prompts (`ingest_system`, `query_system`, `lint_gap`, `lint_contradiction`, `wiki_schema`) | Largest, most coupled subsystem. veg has `pkg/watch` — compare before carrying gmd's watcher | ? |
| `pkg/web` | 4 root | 724 | Provider abstraction: `provider.go`, `registry.go`, `config.go`, `agent.go`, `prompts.go`, `slug.go`, `errors.go` | New subsystem for veg | ? |
| `pkg/web/providers` | 12 + 4 testdata | 2,933 | `exa/` (search + browser), `tavily/`, `searxng/`, `cloudflare/` | Per-provider HTTP clients. veg references Tavily only as an MCP tool (`pkg/agent/tools/mcp/tavily.go`). Overlap decision | ? |
| `pkg/web/fusion` | 4 + embed + 2 testdata | 1,027 | Cross-provider result fusion + LLM synthesis (`search_synthesis.md`) | | ? |
| `pkg/web/persist` + `builders` + `exa` | 4 | 1,203 | Result persistence to disk, query builders, a second/legacy `exa` client (`web/exa` vs `web/providers/exa` — **duplicated upstream**) | Candidate to drop the duplicate | ? |
| `pkg/mcp` | 1 | 262 | Wiki-aware MCP tools for agents | veg already has MCP (`modelcontextprotocol/go-sdk v1.8.0`, `pkg/agent/tools/mcp/`) | ? |
| `pkg/output` | 2 | 418 | Search-result formatters | veg `pkg/yagu` + `-R/--renderer` root pflag | ? |
| `pkg/context/agentsmd` | 2 + 5 embeds | 233 | Embedded AGENTS.md docs at 5 detail levels (oneline/summary/detailed/full/setup) | "Docs as a shipped artifact" pattern | ? |
| `pkg/context/skills` | 3 + 1 embed | 417 | Skill templates (`gmd-wiki/SKILL.md`) + install/uninstall into harness discovery paths | Writes into user tool dirs — side-effect heavy | ? |
| `pkg/context/agents` | 2 | 53 | Agent role-definition lookup | Thin | ? |
| `pkg/agent` | 7 | 915 | External harness launcher: `Launch`, `Harness` iface, `opencode.go`/`generic.go`, tmux sessions, git-worktree workspaces, profile resolution | **Name collision with veg `pkg/agent`.** Must be renamed or dropped | ? |
| `pkg/testutil` | 2 | 791 | HTTP **tape** recorder/replayer (`tape.go` 258) — the mock strategy for all of `ts`, `web`, `wiki` | Underpins 7 `_replay_test.go` + 17 `-tags=integration` files. Adopting any gmd test suite means adopting this | ? |

Embedded assets: 18 files (`config/embeds/*.cue` ×3, `search/embeds`, `wiki/embeds` ×5, `web/embeds` ×2,
`web/fusion/embeds`, `context/agentsmd/embeds` ×5, `context/skills/embeds`, `cmd/gmd/embeds`).

### 4.3 `docs/` — 925 LoC ours + 124 vendored files

| Path | LoC | What it is | call |
|---|---|---|---|
| `docs/configuration.md` | 528 | Full config reference (collections, wikis, LLM profiles, pipeline knobs, web providers) | ? |
| `docs/web-providers.md` | 316 | Provider architecture + per-provider setup | ? |
| `docs/search-pipeline.md` | 50 | Pipeline diagram | ? |
| `docs/rest-api.md` | 14 | REST endpoint list — **describes the unimplemented `serve`** | ? |
| `docs/development.md` | 17 | Dev notes | ? |
| `docs/typesense/**` | 106 files | Vendored upstream Typesense api+guide docs | ? |
| `docs/web/**` | 18 files | Vendored provider docs (exa llms.txt/guides, cloudflare) | ? |

### 4.4 `.design/` — 16 files, 10,628 LoC (design history, not user docs)

| File | LoC | Subject | call |
|---|---|---|---|
| `web-providers.md` | 1,257 | Multi-provider web architecture (phases 1–4) | ? |
| `agent-harness.md` | 1,260 | tmux/worktree harness launcher design | ? |
| `llm-rewrite.md` | 1,183 | "Rewrite pkg/llm on ADK" — the design that produced today's `pkg/llm` | ? |
| `websearch.md` | 905 | EXA integration / research agent | ? |
| `typesense-enhancements.md` | 896 | Brainstorming phase 0 — unimplemented | ? |
| `web-result-persistence.md` | 768 | Result persistence design | ? |
| `llm-wiki.md` | 708 | Karpathy-pattern LLM wiki | ? |
| `test-data-capture.md` | 656 | Tape/mock strategy — **the design behind `pkg/testutil`; read before touching tests** | ? |
| `wiki-collection-unification.md` | 642 | Unifying wikis and collections as `Source` | ? |
| `gmd-wiki-okf-alignment.md` | 586 | OKF v0.1 conformance (implemented) | ? |
| `llm-providers.md` | 456 | Multi-LLM providers + profiles | ? |
| `architecture.md` | 445 | Foundational architecture decisions — **best single orientation doc** | ? |
| `web-browser-advanced.md` | 362 | Browser sessions/AI control — proposal | ? |
| `context-command.md` | 287 | `context` command design | ? |
| `port-qmd-to-go.md` | 125 | Original TS→Go port plan (history) | ? |
| `lint-audit.md` | 92 | Lint/security audit log | ? |

### 4.5 Root + misc — out of the stated scope, listed so nothing is silently lost

| Path | Notes | call |
|---|---|---|
| `README.md` 524 / `AGENTS.md` 355 | Product docs, CLI-heavy, gmd-specific | ? |
| `IDEAS.md` 318 / `SCRATCH.md` 95 / `TASK.md` 7 | Working notes | ? |
| `lint-coverage-report.md` 235 | Coverage/lint report | ? |
| `Makefile` 78 | Build/test/lint targets — veg uses `.veg` flow, not Make | ? |
| `.golangci.yml` 87 | gmd lint config (veg uses golangci-lint, no in-tree config found) | ? |
| `.gmd/config.cue` | gmd's own dogfood config | ? |
| `.opencode/commands/docs-doctor.md` | opencode slash command | ? |
| `models/**` | Local model serving: gomodel config, vllm serve script, 4 systemd units | ? |
| `k8s/typesense.yaml` + README | Typesense on k8s | ? |
| `go.mod`/`go.sum` | gmd pins go 1.25.6, CUE v0.16.1, cobra 1.10.2, `openai-go/v3 v3.37.0`, `goldmark v1.8.2`, `typesense-go/v4 v4.0.0-alpha2`, `replace google.golang.org/adk => ./.extern/adk-go` (**dir not present**) | ? |

### 4.6 Dependency delta (veg go.mod, as of this baseline)

| gmd dep | veg status |
|---|---|
| `github.com/bmatcuk/doublestar/v4 v4.10.0` | ✅ already direct, same version |
| `github.com/spf13/cobra v1.10.2`, `pflag` | ✅ already (generated CLI) |
| `gopkg.in/yaml.v3 v3.0.1` | ✅ already direct |
| `github.com/yuin/goldmark` | ⚠️ indirect v1.7.13 vs gmd v1.8.2 — promote/decide |
| `github.com/openai/openai-go/v3` | ⚠️ indirect v3.99.0 vs gmd v3.37.0 — but veg's rule is to stop hand-rolling OpenAI calls |
| `github.com/typesense/typesense-go/v4 v4.0.0-alpha2` | ❌ new. Alpha dependency — needs an explicit accept |
| `google.golang.org/adk` (old) + `google.golang.org/genai` | ❌ **must not enter veg.** veg is ADK v2 only, no Google auth |
| `golang.org/x/oauth2` | ⚠️ check whether still indirect |

---

## 5. Port process — new phase (`port/01-gmd/`)

### 5.1 What the existing process guarantees (from `port/00-initial/AGENTS.md`)

- Every artifact of the port lives under `port/…`; `port/` is deleted when the port completes.
- Pipeline per phase: `copy.sh` (reset + copy) → `rewrite.sh` (mechanical rewrites) → **ordered patches** in
  `port/patches/` applied at the END of `rewrite.sh` → single `go mod tidy`.
- Every hand edit is a patch. Patches are generated against the **post-rewrite** tree, never fresh sources.
- Patch application may skip already-applied hunks on re-runs; genuine hunk failures / exit >1 are **fatal**.
- Phases are checkpointed: each new phase records a specific commit hash as its clean-slate baseline; reset
  = restore from the commit, **not** deleting files.
- Validation gate: `go install ./cmd/veg` + `veg version`, nothing more unless instructed.

### 5.2 Why 00-initial's scripts cannot be reused as-is (the new mechanics)

`00-initial/copy.sh` is a **whole-tree reset**: it `rm -rf pkg cmd/veg schemas design catalogs examples ci`,
copies one source (`~/hof/hof`), and rewrites everything. This phase must:

1. **Never wipe a veg directory.** Output is a set of *new* packages; reset must delete exactly the paths the
   manifest names, and nothing else.
2. Copy a **selected subset** from a **second source** (`.extern/gmd`) — an explicit path manifest, not `rsync` + exclude lists.
3. Produce **package renames**, not just a module-path rename (the `pkg/agent` / `pkg/config` / `pkg/runtime`
   collisions in §3). Rename order matters and must be longest-path-first.
4. **Not touch `cmd/` at all.** CLI is authored as `design/cmds/*.cue`, which is hand-written input, not port output.
5. Not be idempotent-safe by wiping — it must be idempotent-safe by being **additive-only** plus git-checkpoint reset.

### 5.3 What the implementing agent must add to `./port`

Deliverables for the new phase, in this order. Each is new mechanics — there is no precedent in this repo.

1. **`port/01-gmd/phase.md`** — the phase contract: baseline commit hash (both repos), the keep-list from §4,
   the rename map, the dependency delta, and the validation commands. Read-only to later steps.
2. **`port/01-gmd/manifest.tsv`** — the single source of truth for *what gets copied*:
   `<gmd-relative-path>\t<veg-destination>\t<keep|rewrite|drop>`. `copy.sh` and `validate.sh` both read it.
   Nothing may be copied that is not named here. This replaces the exclude-list pattern.
3. **`port/01-gmd/copy.sh`** — additive copy from `.extern/gmd` to the manifest's destinations.
   - Guard rail (must be explicit and assert, not commented): refuse to run if the target path already exists
     and is not listed as a phase-owned output from a prior run of the same phase.
   - No `rm -rf` of any veg-owned directory. Reset for this phase = `git checkout <baseline> -- <manifest outputs>`.
   - `cmd/` is never a destination.
4. **`port/01-gmd/rewrite.sh`** — mechanical-only:
   - `github.com/verdverm/gmd/pkg/…` → `github.com/verdverm/veg/<new pkg path>` driven by the manifest rename
     map (longest-prefix first).
   - Go `package` clause renames for any renamed directory; import qualifiers follow.
   - `.gmd` → `.veg`, `GMD_` → `VEG_`, `gmd` → command/veg names in user-facing strings (word-boundary
     anchored — 00-initial's `[[:<:]]hof[[:>:]]` pattern and its `Hofstadter` fallout is the cautionary tale:
     verify no over-matching against `gmd` substrings).
   - CUE: `package gmd` → target package; CUE imports → `github.com/verdverm/veg/…`.
   - go.mod: add new requires (`typesense-go/v4`, promoted `goldmark`) via sed on go.mod + **one** `go mod tidy`
     at the end. Do not add `google.golang.org/adk` (old) or `genai`.
   - No hand fixes in here. Anything non-deterministic is a patch.
5. **`port/01-gmd/patches/NNNN-*.patch`** — one per hand-edit area, applied in order, post-rewrite. Suggested
   initial split: `llm→veg models/openaimodel`, `pkg/config→veg runtime/config`, `output→yagu renderer`,
   `mcp→agent tools`, `design cmds` (the CUE command specs authored to replace `cmd/gmd`).
6. **`port/01-gmd/overlay/`** — only for hand-written files the phase fully owns (new `design/cmds/*.cue`,
   moved `schemas/<area>/*.cue`). Follows 00-initial's overlay semantics.
7. **`port/01-gmd/validate.sh`** — the 00-initial gate (`go build ./...`, `go install ./cmd/veg`, `veg version`,
   `go vet` report-only, `cue vet -c ./...`, branding sweep) **plus**:
   - an "old gmd" sweep: no `gmd`, `.gmd`, `GMD_`, `verdverm/gmd`, `google.golang.org/genai`, old `adk` (non-v2)
     left outside `port/` and this doc;
   - a **collision sweep**: assert the manifest's destinations did not pre-exist at the baseline;
   - a dependency sweep: `typesense-go` present, `genai`/old-adk absent.
8. **`port/01-gmd/tests.sh`** — the 00-initial pattern (explicit list of runnable packages, opt-in args).
   Decide and record: does gmd's tape/replay + `-tags=integration` suite come along? If yes, it needs its own
   label because 00-initial's convention is testscript for CLI + plain Go tests for pkg behavior.

### 5.4 Suggested phase decomposition (each independently checkpointed)

| Phase | Deliverable | Gate |
|---|---|---|
| 0 | This doc annotated + `phase.md` + `manifest.tsv` + naming decisions resolved | owner sign-off |
| 1 | Process mechanics (`copy.sh`/`rewrite.sh`/`validate.sh` with the new manifest + additive-reset model) proven on a single leaf package | `copy.sh` twice → identical tree; `go build ./...` still clean |
| 2 | Leaf, collision-free packages: `chunking`, `output`, `ts` (+ `testutil` if kept) | build + package tests |
| 3 | Config home + `schemas/` move + `.gmd`→`.veg` + env prefix | build, `cue vet` |
| 4 | Model layer onto veg's ADK v2 / upstream `openaimodel` (drop genai + hand adapter + auth) | build, agent still works |
| 5 | Index + search vertical: `indexer`, `search`, runtime glue | build + `status`/`update`/`query` by hand |
| 6 | Wiki vertical | build |
| 7 | Web vertical (provider de-dup decision) | build |
| 8 | CLI surface in `design/` + pflags, generated via `veg gen` | `veg --help`, one command per group |
| 9 | Docs (`docs/` keep-list), then delete `port/01-gmd` per process | validate.sh clean |

---

## 6. Open questions blocking phase 0

1. "No flag sub-gmd" — which of the two readings in §3?
2. Command names: how do gmd's ~15 top-level verbs fold into `veg`? Which collide-and-merge, which get new
   names, which drop? (`update`, `status`, `serve`, `get`, `ls`, `doctor`, `init`, `env`, `mcp`, `agent`,
   `context`, `llm`, `web`, `wiki`, `collection`, `query`, `search`, `vsearch`, `embed`, `cleanup`)
3. New `pkg/` root name(s) for this subsystem — required before any rename map can be written.
4. Accept `typesense-go/v4 v4.0.0-alpha2` as a direct veg dependency?
5. Is gmd's `.gmd/config.cue` project config a **second** config system next to veg's, or does it unify into
   `.veg`/`pkg/runtime` load? (The two have incompatible semantics today: gmd unifies global+project files and
   writes config back with `edit.go`; veg loads CUE at a repo root with `#veg` nodes and pflagpoles.)
6. Keep the tape/replay + integration-tagged test harness, or convert to testscript?
7. Does `gmd agent` (external harness launcher) have a future here at all, given veg has its own ADK agent +
   TUI? If it survives, what is it called?
8. Does the unimplemented `serve` REST API get implemented, dropped, or replaced by the extension/webview path?
