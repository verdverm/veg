# gmd → veg port — phase 01-gmd

Status: **IN PROGRESS** — Phase 1 complete; Phase 2 package layer (`pkg/actx`) complete, its CLI/design
half (`design/cmds/actx.cue`, root aliases) not started. Phases 3–10 not started.

Plan: `docs/working/gmd-port-plan-2.md` (owner-commentary-applied revision; its decisions supersede
`gmd-port-plan.md`). This directory holds the phase scripts, manifest, and notes. It is temporary and is
deleted when the port completes.

## Baselines

- Destination (veg): `84dbd93` — clean working tree. Reproduction starts from this commit plus this phase's
  outputs, never from deleting existing hand-written trees.
- Source (gmd): `.extern/gmd` @ `98d8c3be14c01820fe299c131958e35b09b25587` — clean.

## Current slice: Phase 1 (leaf foundations) + Phase 2 package layer (actx)

Copy manifest (source → destination), exact paths only:

| Source (.extern/gmd) | Destination |
|---|---|
| `pkg/testutil/tape.go`, `tape_test.go` | `pkg/testutil/` |
| `pkg/chunking/markdown.go`, `markdown_test.go` | `pkg/chunking/` |
| `pkg/ts/client.go`, `schema.go`, `client_test.go`, `client_replay_test.go`, `client_integration_test.go` | `pkg/ts/` |
| `pkg/ts/testserver/testserver.go` | `pkg/ts/testserver/` |
| `pkg/ts/testdata/*.json` (16 tapes) | `pkg/ts/testdata/` |
| `pkg/context/{agents,agentsmd,skills}` + embeds | `pkg/actx/` (package dir rename) |

Deliberate rewrites (not global string replacement):

- Imports `github.com/verdverm/gmd/pkg/{testutil,ts/testserver,config}` → `github.com/verdverm/veg/...`;
  `gmd/pkg/context/` → `veg/pkg/actx/`.
- Hand edits are captured as ordered patches in `port/01-gmd/patches/` (applied at the end of copy.sh via
  `git apply`; this container has no `patch`). Pre-patch baselines for regenerating them: `patches/orig/*.orig`.
  - `0001` local `FrontmatterField` in `pkg/ts` (decouples `ts.DiffSchemaFields` from GMD `pkg/config`).
  - `0002` skip `TestTape_FileWriteFailure` as root (mode-0555 not enforced for euid 0).
  - `0003` actx paths: project `.gmd/agents` → `.veg/agents`; global hardcoded `~/.config/gmd/agents` →
    `os.UserConfigDir()/veg/agents` (veg convention).
  - `0004` actx test expectations + root skip for the mode-0000 unreadable-file case.
- `GMD_NORECORD` env var → `VEG_NORECORD` (veg-owned test switch).
- testserver container name `gmd-ts-integration` → `veg-ts-integration`.
- Comment "for GMD operations" → "for veg wiki/index operations".
- **Embedded assets are port-owned, not upstream copies.** `agentsmd/embeds/{oneline,summary,detailed,full,setup}.md`
  and `skills/embeds/veg-wiki/SKILL.md` are rewritten for the veg surface and live in
  `port/01-gmd/overlay/` (copied over the upstream files by copy.sh, the 00-initial overlay convention).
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

`copy.sh` wipes and re-copies **only**: `pkg/testutil`, `pkg/chunking`, `pkg/ts`, `pkg/actx`. Nothing else is
owned or wiped by this phase. `go.mod`/`go.sum` are NOT reset or rewritten by copy.sh (unlike 00-initial); the
typesense requirement is added once via `go get` and reviewed as an explicit diff.

## Script order

1. `port/01-gmd/copy.sh` — copy + mechanical rewrites + ordered patch application (idempotent, self-resetting).
2. `go get github.com/typesense/typesense-go/v4@v4.0.0-rc.1 && go mod tidy` — once, reviewed diff (done).
3. `port/01-gmd/validate.sh` — slice build, whole-repo build, focused tests, `go install ./cmd/veg` +
   `veg version`, gofmt, forbidden-import sweep, module check.

## Slice results

- **Slice 1 (testutil/chunking/ts)**: full gate passed.
- **Slice 2 (actx)**: full validate gate passed (whole-repo build, focused tests green, `veg version`,
  gofmt, branding + forbidden-import sweep).
- **Branding sweep**: no `gmd` strings remain in `pkg/{testutil,chunking,ts,actx}` except the `.veg/gmd.cue`
  config path (owner-named).

Two upstream test defects found and fixed in patches (failing at upstream 98d8c3be / under root):

- `client_replay_test.go` referenced `testdata/Replay_Demo.json`; the fixture is `replay_demo.json`
  (fixed mechanically — pure filename).
- `TestTape_FileWriteFailure` and the agents `unreadable file` subtest assume non-root; skipped at euid 0.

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
| 2. Agent context (`pkg/actx`) | Package layer done + tests green; `design/cmds/actx.cue` + root aliases + runtime project-root wiring NOT started |
| 3. Web mechanical vertical | Not started |
| 4. Config and #veg wiki model | Not started |
| 5. Typesense service | Not started |
| 6. Text index/search vertical | Not started |
| 7. Mechanical wiki vertical | Not started |
| 8. Root doctor | Not started |
| 9. Narrow embeddings | Not started |
| 10. Docs and cleanup | Not started |

## Notes

- `pkg/ts/client_integration_test.go` keeps the `//go:build integration` tag; it starts a docker Typesense
  container and is not run by `validate.sh`.
- Replay tapes under `pkg/ts/testdata` are pre-redacted (authorization and `x-typesense-api-key` stripped by
  testutil). No new recordings were made.
