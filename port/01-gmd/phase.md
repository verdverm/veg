# gmd → veg port — phase 01-gmd

Status: **IN PROGRESS** — Phases 1–2 complete (gate green). Phase 3 (web mechanical vertical):
package layer + CLI surface done, gate green. Phases 4–10 not started.

Plan: `docs/working/gmd-port-plan-2.md` (owner-commentary-applied revision; its decisions supersede
`gmd-port-plan.md`). This directory holds the phase scripts, manifest, and notes. It is temporary and is
deleted when the port completes.

## Baselines

- Destination (veg): `84dbd93` — clean working tree. Reproduction starts from this commit plus this phase's
  outputs, never from deleting existing hand-written trees.
- Source (gmd): `.extern/gmd` @ `98d8c3be14c01820fe299c131958e35b09b25587` — clean.

## Current slices: Phase 1 (leaf foundations) + Phase 2 (actx) + Phase 3 (web mechanical vertical)

Copy manifest (source → destination), exact paths only:

| Source (.extern/gmd) | Destination |
|---|---|
| `pkg/testutil/tape.go`, `tape_test.go` | `pkg/testutil/` |
| `pkg/chunking/markdown.go`, `markdown_test.go` | `pkg/chunking/` |
| `pkg/ts/client.go`, `schema.go`, `client_test.go`, `client_replay_test.go`, `client_integration_test.go` | `pkg/database/ts/` |
| `pkg/ts/testserver/testserver.go` | `pkg/database/ts/testserver/` |
| `pkg/ts/testdata/*.json` (16 tapes) | `pkg/database/ts/testdata/` |
| `pkg/context/{agentsmd,skills}` + embeds | `pkg/actx/` (package dir rename; `pkg/context/agents` is not ported — the agent role-definition surface is a clear removal per the owner comments) |
| `pkg/web/{config,provider,registry,errors,slug}.go` + `errors_test.go`, `registry_test.go` | `pkg/web/` |
| `pkg/web/builders/builders.go` | `pkg/web/builders/` |
| `pkg/web/persist/{persist.go,persist_test.go}` | `pkg/web/persist/` (Agent function dropped by patch 0005) |
| `pkg/web/fusion/{fusion_test.go,fusion_replay_test.go,fusion_integration_test.go}` | `pkg/web/fusion/` (fusion.go is port-owned overlay; LLM surface removed by patch 0005) |
| `pkg/web/fusion/testdata/{fusion_exa,fusion_tavily}.json` | `pkg/web/fusion/testdata/Fusion_{Exa,Tavily}.json` (recorder-name path mapping in copy.sh) |
| `pkg/web/providers/{exa,tavily,searxng,cloudflare}` + testdata tapes | `pkg/web/providers/` |

Deliberate rewrites (not global string replacement):

- Imports `github.com/verdverm/gmd/pkg/{testutil,ts/testserver,config}` → `github.com/verdverm/veg/...`;
  `gmd/pkg/context/` → `veg/pkg/actx/`. These content rewrites live in `rewrite.sh`.
- Skill asset dir rename `gmd-wiki` → `veg-wiki`: the `mv` is path mapping and sits in `copy.sh`; the test
  expectations follow it in `rewrite.sh`.
- Hand edits are captured as ordered patches in `port/01-gmd/patches/` (applied at the end of `rewrite.sh`
  with `patch -s -p1 --forward`, 00-initial's applier). Pre-patch baselines for regenerating them:
  `patches/orig/*.orig`.
  - `0001` local `FrontmatterField` in `pkg/database/ts` (decouples `ts.DiffSchemaFields` from GMD `pkg/config`).
  - `0002` skip `TestTape_FileWriteFailure` as root (mode-0555 not enforced for euid 0).
  - `0003` actx paths: project `.gmd/agents` → `.veg/agents`; global hardcoded `~/.config/gmd/agents` →
    `os.UserConfigDir()/veg/agents` (veg convention). REMOVED: `pkg/actx/agents` is not ported at all — the
    agent role-definition surface is a clear removal in the owner comments ("agent, llm cmd and anything to
    do with that").
  - `0004` actx test expectations + root skip for the mode-0000 unreadable-file case. REMOVED with 0003.
  - `0005` web LLM removal: drops the fusion `Summarizer`/`Synthesize`/`dedupLLM`/`parseKeepIndices` surface
    and their tests, the persist `answer.md`/`Agent` function and its tests, and the LLM-dependent fusion
    integration tests. `fusion.Config` is `Dedup: heuristic|none` only (plan §3.1: deterministic merge, no
    LLM synthesis).
- Web slice rewrites (deterministic, in `rewrite.sh`): error identity `gmd/web:` → `veg/web:`; searxng user
  agent `gmd/1.0` → `veg/1.0`; `GMD_NORECORD` → `VEG_NORECORD` in the four web integration tests;
  persist test caller `gmd-agent` → `veg-agent`.
- **Port-owned web files (overlay)**: `pkg/web/fusion/fusion.go` (narrowed to the deterministic surface —
  upstream carries the LLM synthesizer the plan drops) and `pkg/web/cli/cli.go` (new: CLI-facing adapter —
  settings from provider env vars, group resolution, `veg web` output rendering, persistence to `.veg/web`,
  the plan's §3.4 non-reserved location). Not copied from upstream: `pkg/web/agent.go`, `pkg/web/prompts.go`,
  `pkg/web/embeds/`, `pkg/web/exa/` (duplicate legacy client), `pkg/web/fusion/prompts.go` + `fusion/embeds/`.
- `GMD_NORECORD` env var → `VEG_NORECORD` (veg-owned test switch).
- testserver container name `gmd-ts-integration` → `veg-ts-integration`.
- Comment "for GMD operations" → "for veg wiki/index operations".
- **Embedded assets are port-owned, not upstream copies.** `agentsmd/embeds/{oneline,summary,detailed,full,setup}.md`
  and `skills/embeds/veg-wiki/SKILL.md` are rewritten for the veg surface and live in
  `port/01-gmd/overlay/` (applied over the upstream files at the end of copy.sh, the 00-initial overlay
  convention).
  They were rewritten, not sed-swept, because they carry claims: the upstream versions document dropped
  surfaces (agent harness/tmux/worktrees, `serve`, `mcp`, `llm` providers/profiles) and GMD's config shape.
  Rewritten versions describe the target `veg wiki`/`veg web`/`veg doctor` surface. Skill asset dir renamed
  `gmd-wiki` → `veg-wiki` (test expectations updated with it). These assets document the target surface, not
  implementation progress — no phase/port status prose belongs in them.
- Branding gate: `validate.sh` fails on any `gmd` string in the ported packages, with one deliberate
  exception — `.veg/gmd.cue`, the interim project config path the owner named in the plan.

Dependency addition (required, direct): `github.com/typesense/typesense-go/v4 v4.0.0-rc.1`.
`doublestar/v4 v4.10.0` and `yaml.v3` are already direct at the needed versions. `goldmark v1.7.13` is
present as an indirect and was promoted to a direct requirement by `go mod tidy` — chunking tests pass on it.

## Reset boundary

`copy.sh` wipes and re-copies **only**: `pkg/testutil`, `pkg/chunking`, `pkg/database/ts`, `pkg/actx`, `pkg/web`. Nothing else is
owned or wiped by this phase. Unlike 00-initial, this phase does NOT reset `go.mod`/`go.sum` from the sources;
`rewrite.sh` inserts the one intentional pin (only when absent) and derives everything else with the single
`go mod tidy` at its end — 00-initial's dependency-patch-then-one-tidy pattern.

## Script order

1. `port/01-gmd/copy.sh` — reset slice-owned dirs → copy the manifest → dir renames → overlay (idempotent, self-resetting).
2. `port/01-gmd/rewrite.sh` — mechanical content rewrites → ordered patches → the go.mod pin → the single `go mod tidy`.
3. `port/01-gmd/validate.sh` — gate: gofmt, slice build, whole-repo build, `go install ./cmd/veg` +
   `veg version`, slice vet (report only), branding + forbidden-import sweeps, module check. Never edits the tree.
4. `port/01-gmd/tests.sh` — focused tests without resetting the tree (integration tags excluded).

`port/01-gmd/AGENTS.md` records the phase conventions: script responsibilities, reset boundary, patch/overlay rules.

## Slice results

- **Slice 1 (testutil/chunking/ts)**: full gate passed.
- **Slice 2 (actx)**: full validate gate passed (whole-repo build, focused tests green, `veg version`,
  gofmt, branding + forbidden-import sweep).
- **Slice 3 (web)**: full validate gate + focused tests green. `pkg/web` mechanical vertical ported
  (providers, registry, deterministic fusion, persistence, tapes); `veg web {search,fetch,crawl}` wired
  through `design/cmds/web.cue` → `veg gen` → `cmd/veg/cmd/web` handlers calling `pkg/web/cli`. LLM surface
  absent (validate.sh enforces). Exit condition met: replay-backed provider behavior, no LLM imports/options.
- **Branding sweep**: no `gmd` strings remain in `pkg/{testutil,chunking,ts,actx,web}` except the `.veg/gmd.cue`
  config path (owner-named).

Two upstream test defects found and fixed in patches (failing at upstream 98d8c3be / under root):

- `client_replay_test.go` referenced `testdata/Replay_Demo.json`; the fixture is `replay_demo.json`
  (fixed mechanically — pure filename).
- `TestTape_FileWriteFailure` assumes non-root; skipped at euid 0.

Dependency notes:

- New direct: `github.com/typesense/typesense-go/v4 v4.0.0-rc.1`; `goldmark v1.7.13` promoted from indirect
  (chunking tests pass at that version).
- `go mod tidy` also promoted `labstack/echo/v4 v4.12.0 → v4.15.1`: MVS response to
  `oapi-codegen/runtime v1.7.0` (new indirect pulled by typesense). `echo-contrib` still requests 4.12.0;
  standard max-version selection, no replace touched.

## Phase status

| Phase | State |
|---|---|
| 0. Manifest and baseline | This file |
| 1. Leaf foundations (testutil, chunking, ts) | Done — validates green |
| 2. Agent context (`pkg/actx`) | Done — CLI generated, wired, gate green |
| 3. Web mechanical vertical | Done — providers/fusion/persist + `veg web` CLI, gate green |
| 4. Config and #veg wiki model | Not started |
| 5. Typesense service | Not started |
| 6. Text index/search vertical | Not started |
| 7. Mechanical wiki vertical | Not started |
| 8. Root doctor | Not started |
| 9. Narrow embeddings | Not started |
| 10. Docs and cleanup | Not started |

## Notes

- `pkg/database/ts/client_integration_test.go` keeps the `//go:build integration` tag; it starts a docker Typesense
  container and is not run by `validate.sh`.
- Replay tapes under `pkg/database/ts/testdata` are pre-redacted (authorization and `x-typesense-api-key` stripped by
  testutil). No new recordings were made.
