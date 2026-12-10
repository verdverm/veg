# Lingering `hof` References — Port Residue Report

**Scale:** 197 tracked files, ~801 case-insensitive occurrences (excluding `.extern/`). Root `Makefile`, `.github/`, and `cmd/veg/flags/` are clean.

## 1. Filenames / directories

| Path | Notes |
|---|---|
| `schemas/hof.cue` | defines `schemas.Hof`; rename to `veg.cue` |
| `catalogs/gen/cli/hof.cue` | import-completion file |
| `pkg/flow/testdata/tasks/hof/` | `helpers.txt`, `template.txt` fixtures |
| `pkg/flow/.workdir/tasks/hof/` | generated test workdir (follows the above) |

## 2. CUE identifiers (all sole definitions — no veg twin exists)

- `schemas.Hof` — referenced by 14 files: `schemas/env/{sbom,volume,command,space,service,git,container,export,diff,error,envshh,filesys,host}.cue` + `schemas/gen/generator.cue`
- `#HofGenerator` — `schemas/gen/generator.cue:119`, re-exported at `catalogs/gen/cli/gen/cli.cue:260`
- `#HofGeneratorFile` — `schemas/gen/file.cue:75`
- `#hof:` metadata keys — 34 occurrences, all in `schemas/env/schema.md` (doc with stale header `` # `hof def ./schemas/env` ``)
- Doc strings in `design/cmds/`: `tui.cue:10`, `run.cue:11` ("Hof Line Script (HLS)"), `datamodel.cue:139`, `flow.cue:59` — these flow into generated help text

## 3. Go identifiers

| Location | Symbol |
|---|---|
| `pkg/flow/tasks/veg/template.go:11,20,21,24` | `HofTemplate` type/ctor/method (registered only as `"veg.Template"` — `pkg/flow/tasks/reg.go:44`) |
| `cmd/veg/verinfo/verinfo.go:24,25,57` | `HofVersion`, `HofSchemaVersion` |
| `pkg/repos/oci/oci.go:27-29,188` | `HofstadterSchema1Beta`, `HofstadterModuleDeps`, `HofstadterModuleCode` — ⚠️ wire-format media types (`application/vnd.hofstadter.module.*`); renaming changes external OCI format |
| `pkg/gen/cmd/init.go:42,43,214,550` | template vars `HofSchemaVer`, `HofVer` injected into generated CLIs |

## 4. `HOF_*` env vars still read (no `VEG_` twin anywhere — plain dead names)

- `pkg/fmt/fmtrs.go:45,55,65,76` + `call.go:32` — `HOF_FMT_DEBUG/VERSION/DISABLED/REGISTRY/HOST`
- `pkg/yagu/ssh.go:22,27` — `HOF_SSHUSR`, `HOF_SSHKEY`
- `pkg/repos/cache/load.go:17,20` — `HOF_NOCACHE`, `HOF_CACHE`
- `pkg/repos/remote/mirrors.go:47` — `HOF_MOD_MIRRORFILE`
- `pkg/container/client.go:12,56` + `runtime.go:41` — `HOF_CONTAINER_RUNTIME/DEBUG`
- `pkg/gen/cmd/load.go:55` — `HOF_ADHOC_OMIT_GENERATORS`
- `cmd/veg/cmd/root.go:153` — `HOF_CPU_PROFILE` (stale render: template is `{{.CLI.CLI_NAME}}_CPU_PROFILE`, shadow copy already says `VEG_`)
- `cmd/veg/cmd/update.go:117,202` — `HOF_UPDATES_DISABLED` (same situation; shadow already says `VEG_`)

## 5. CLI strings / help text

- `cmd/veg/cmd/tui.go:10,24` — "a terminal interface to Hof and CUE"
- `cmd/veg/cmd/gen.go:73` — example URL `github.com/hofstadter-io/demos`
- Help text inherited via `design/cmds/*` (see §2), mirrored in `.veg/shadow/cli/cmd/veg/cmd/{root,tui,datamodel}.go`

## 6. Release/build config

- `cmd/veg/goreleaser.yml` — `project_name: hof`, binary `hof`, `ghcr.io/hofstadter-io/hof:*`, `../../ci/hof/docker/*` (whole file)
- `cmd/veg/.goreleaser.yml` — same, plus `owner: hofstadter-io`
- `cmd/veg/orig-gorel.yml` — historical copy
- `cmd/veg/goreleaser.cue:8,87,95,98` — `hofstadter-io`, `HOF_HOMEBREW_PAT`
- `pkg/fmt/Makefile:27,32,39,44` — `ghcr.io/hofstadter-io/fmt-*`, container names `hof-fmt-*`

## 7. Testscript fixtures — 100 files run `exec hof …`

- `pkg/cuecmd/testdata/` (~57 files), `pkg/fmt/test/` (17), `pkg/flow/testdata/` (~20, incl. `tasks/hof/` using `@task(hof.Template)` + `package hof`), `pkg/datamodel/test/{testdata,bugcases}/` (`hof.cue` fixture names, `module: "hof.io/test"`)
- `pkg/flow/testdata/docker-compose.yaml` — `hof` db users/passwords
- `pkg/env/tests/common.sh:11-15` — runs `hof def/eval/vet/env` (plus a `hov` typo on line 15)

## 8. Vendored / upstream-ish — triage rather than sed

- `catalogs/gen/cli/` — in-tree hofmod-cli copy: `README.md` (16 refs), `templates/Makefile` (`cd cmd/hof`, `.hof/`, `hof mod vendor cue`), `creators/templates/Makefile`, `LICENSE`
- `catalogs/gen/cuelm/` — `go.mod` module still `github.com/hofstadter-io/cuelm`; `schema/k8s/v0.27/go.mod` is `hof.io/hack`
- `pkg/fmt/tools/csharpier/obj/*.json` — committed Nuget artifacts with `/home/tony/hof/...` paths (should be gitignored, not rewritten)
- `pkg/gotils/README.md:14-18` — badge URLs
- `extensions/vscode/extension/LICENSE:179` — "Copyright 2023 Hofstadter, Inc"
- `examples/env/README.md` — 47 refs (commands, release URLs, `hof.File.linux`, typo `hofstadte-io/hof`)
- `go.mod:38` — `github.com/hofstadter-io/cinful` (real external dep, leave)
- `pnpm-lock.yaml` ×5 — false positives (base64 hashes)
- `port/00-initial/*` — the port scripts themselves; historical record, keep

## 9. Port residue markers

- `pkg/veg/veg.go:7` — `// [[ hof2veg ]]` comment (only reader is `port/00-initial/validate.sh:29` allowlist)
- `pkg/datautils/io/inference.go:83` — trailing `// HOFSTADTER_BELOW` section marker

## 10. Broken reference

- `AGENTS.md:181` links `docs/working/hof-port-report.md` — file doesn't exist

## Find-all commands

```sh
cd /work
# everything
git grep -in hof -- . ':(exclude).extern' | less
# identifier-shaped only
git grep -nE '\bHof[A-Za-z_]*|HOF_[A-Z_]+|#hof\b|schemas\.Hof' -- . ':(exclude).extern'
# filenames
git ls-files | grep -i hof
# per-file counts, worst first
git grep -ci hof -- . ':(exclude).extern' | sort -t: -k2 -rn | head -30
# dead env names
git grep -hoE '"HOF_[A-Z_]+"' -- '*.go' | sort -u
# stale renders: shadow vs live drift
diff <(grep -o 'VEG_[A-Z_]*' .veg/shadow/cli/cmd/veg/cmd/root.go | sort -u) \
     <(grep -o 'HOF_[A-Z_]*' cmd/veg/cmd/root.go | sort -u)
# testscript fixtures using old binary
git grep -l 'exec hof ' | wc -l
```
