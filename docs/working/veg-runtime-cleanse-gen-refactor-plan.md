# Veg gen / adhoc / diff-flag / watch removal plan

Rewrite of the earlier plan after review against `b030e37` and defect report `8be246b`. The two execution modes are separate commands, and generator watch support is removed completely.

---

## 1. Target contract

### `veg gen`

- Loads the supplied CUE entrypoints and runs only generators decoded from CUE.
- Runs `runtime.New` > `Load` > `Enrich`, then filters decoded generators by `-G/--generator` on `Veg.Metadata.Name`; empty `-G` selects all.
- Takes `Diff3` from CUE (`schemas/gen/generator.cue` defaults to `*true`) and formatting behavior from CUE `Formatting` and per-file settings.
- Keeps only `-G`, `-O/--outdir`, `--keep-deleted`, and `--exec` as command flags.
- Runs exactly once. It has no ad-hoc mode, watch mode, CLI diff override, or CLI formatting override.

### `veg gen adhoc`

- Loads only the supplied entrypoint CUE/data files, builds one synthetic generator from `-T` and `-P`, and writes its output. It never decodes or runs project generators.
- Supports `-T/--template`, `-P/--partial`, `-O/--outdir`, and `--as-module`; each is declared on adhoc's own flagpole.
- Never reads, writes, or cleans `.veg/shadow`; force `UseDiff3=false` and bypass shadow load/cleanup.
- Always attempts template formatting: force `FormattingDisabled=false` on every ad-hoc file and retain `FormatRendered`'s existing `NoFormatterError` tolerance. Data-file encoding remains unchanged.
- Requires at least one `-T` mapping, including with `--as-module`; return a clear error otherwise.
- Does not run PreFlow/PostFlow, select project generators, or support watch mode.

### Removed surface

- Remove `--diff3`/`-3`, `--no-format`, `-w/--watch`, `-W/--watch-globs`, and `-X/--watch-fast`.
- Remove generator `WatchFull` and `WatchFast` CUE schema fields and all associated Go decode/runtime state. These settings no longer silently do nothing.
- Preserve unrelated watch mechanisms in other subsystems; this change covers generator watch only.

### Preserved boundaries

- Keep `R.Enrich()` eager and non-variadic. Do not reintroduce enrichment toggles, reload methods, pre-decode filtering, or other runtime-cleanse APIs.
- Keep `pkg/enrich` independent of `pkg/runtime`, `pkg/gen/cmd`, and `cmd/veg`.
- Preserve `create`'s two-phase collection/decode and empty-`-G`-means-all semantics. Force `UseDiff3=false` after its final decode so project scaffolding retains its prior direct-write behavior.
- Do not alter unrelated diff commands, formatting commands, TUI work, or dependency layout.

---

## 2. CLI design and generated code

Edit `design/cmds/gen.cue`; do not hand-edit generated `cmd/veg/cmd` or `cmd/veg/flags` output.

1. Trim `GenCommand.Flags` to `generator`, `Outdir`, `KeepDeleted`, and `exec`.
2. Remove `template`, `partial`, `AsModule`, `diff3`, `NoFormat`, `watch`, `WatchFull`, and `WatchFast` from `GenCommand`.
3. Add `adhoc` beside `init`, `info`, and `list`, with only `template`, `partial`, `Outdir`, and `AsModule`. The generator derives `Gen__AdhocFlagpole` and `Gen__AdhocFlags`.
4. Split help into `GenLongHelp` and `AdhocLongHelp`. Move all `-T`, `-P`, mapping, repeated-output, data-file, and `--as-module` examples to adhoc. Remove watch examples and mixed `-G`/`-T` examples.
5. Make generated run bodies explicit in CUE rather than relying on diff3-preserved edits:
   - gen: import `pkg/gen/cmd` and use `Body: "err = cmd.Run(args, flags.RootPflags, flags.GenFlags)"`.
   - adhoc: import `pkg/gen/cmd` and use `Body: "err = cmd.RunAdhoc(args, flags.RootPflags, flags.Gen__AdhocFlags)"`.
6. Give `init`, `list`, and `info` explicit `Body` values too, matching their current generated hand edits. Simplify `InitModule` to `InitModule(name string, rootflags flags.RootPflagpole)` since its `GenFlagpole` argument is unused; update its design body accordingly. `List` and `Info` continue receiving `GenFlagpole`.
7. Regeneration must produce `cmd/veg/cmd/gen/adhoc.go` and `cmd/veg/flags/gen__adhoc.go`, remove obsolete flag fields, remove generated mode/watch inspection, and register `adhoc` exactly once.

Final command surface:

| Command | Flags |
| --- | --- |
| `veg gen` | `-G`, `-O`, `--keep-deleted`, `--exec` |
| `veg gen adhoc` | `-T`, `-P`, `-O`, `--as-module` |
| `veg gen init` | unchanged arguments, no gen flags |
| `veg gen list` | `-G`, `-O`, `--keep-deleted`, `--exec` are local to the parent, not inherited; preserve current invocation behavior |
| `veg gen info` | `-e/--expr` plus existing parent-flag passing behavior |

---

## 3. Separate runtime preparation

Refactor `pkg/gen/cmd/runtime.go` and `run.go` around two command paths.

### Shared project path

- Keep `Runtime.GenFlags flags.GenFlagpole` for project generation, list/info, and create.
- `prepRuntime(args, rflags, gflags)` performs `runtime.New`, `NewGenRuntime`, `Load`, `Enrich`, and project `-G` filtering. It returns `"no generators found"` when filtering leaves none.
- Delete `ResolveGenDiff3Defaults`, `ApplyGeneratorFlags`, `applyGeneratorFlagsTo`, `Runtime.Diff3FlagSet`, the `os.Args` scan, ad-hoc creation, and the redundant AdhocGen flag loop.
- Move `SelectGenerators` to a small project-only selection helper using one shared matcher. It must no longer inspect `Template`.
- `Run` retains formatter initialization, project PreFlow handling, `runGen`, generation, writing, shadow cleanup, conflict reporting, and PostFlow behavior. Remove its `AsModule` branch.
- `runGen` becomes one `genOnce()` call. Delete the disabled-watch warning.

### Dedicated ad-hoc path

Implement `RunAdhoc(args, rflags, aflags)` independently:

1. Initialize formatter status.
2. Construct `runtime.New(args, rflags)` and call `Load`; do **not** call `Enrich`.
3. Require non-empty `aflags.Template`.
4. Build the synthetic generator with an explicit options value such as:

   ```go
   type AdhocOptions struct {
       Templates []string
       Partials  []string
       Outdir    string
   }
   ```

   Refactor `CreateAdhocGenerator` into a builder accepting those options and returning `(*gen.Generator, error)`; it must not read `Runtime.GenFlags` or append to `Runtime.Generators`.
5. Explicitly set `G.UseDiff3=false` and every output file's `FormattingDisabled=false`. Preserve `veg-stdout-%d` naming, ideally via a shared prefix constant with `WriteOutput`.
6. For `--as-module`, pass the module path and `AdhocOptions` explicitly to `adhocAsModule`; do not enrich first and do not source generator names from `R.Generators`.
7. Otherwise run and write the one ad-hoc generator through dedicated helpers that take explicit output base/flag options and do not call `LoadShadow`, `WriteShadow`, `CleanupRemainingShadow`, conflict handling, or flows. Aggregate render/write errors and retain useful stats/verbosity behavior.

Adhoc may reuse low-level `Generator.GenerateFiles`/`Write` once `RunGenerator` and runtime write helpers no longer load shadows for `UseDiff3=false`, but it must not reuse the project `prepRuntime` or `genOnce` command paths.

---

## 4. Remove generator watch completely

1. Delete `pkg/gen/cmd/watch.go`, including `shouldWatch` and `buildWatchLists`; do not merely remove their AdhocGen branches.
2. Delete `Watch`, `WatchFull`, and `WatchFast` from the gen CLI design/flagpole and all help output.
3. Delete `WatchFull` and `WatchFast` from `schemas/gen/generator.cue`.
4. Delete the fields from `gen.Generator`, their decode calls and `decodeWatchFull`/`decodeWatchFast` methods, and their `PrintInfo` lines.
5. Remove watch fields from `adhocAsModule` template data and both `asModuleTopTemplate` and `newModuleTopTemplate` watch blocks.
6. Delete `TestRunGenWatchDisabledRunsOnceAndReturns`; replace it with a direct one-shot `runGen` test only if it still adds useful coverage without watch setup.
7. Do not leave schema compatibility fields, ignored CLI shims, or dormant watch helpers.

---

## 5. CUE-owned diff/format behavior

### Enrichment and decoding

- In `pkg/enrich/generator.go`, remove `Diff3`, `Diff3FlagSet`, and `NoFormat` from `GenOptions`; stop assigning them to generators.
- Remove the `Diff3FlagSet` literal entry in `pkg/runtime/services.go`.
- Keep `Options.RootModuleName` as the canonical root module value. Remove `GenOptions.RootModuleName` and its backfill in `enrich.All`; `enrich.Generators` already records the root module, and `DecodeGenerators` can compare against each generator's `RootModuleName` for its warning.
- In `pkg/gen/generator.go` and `decode.go`, delete `Generator.Diff3FlagSet`, remove its `copyGenMeta` assignment, and call `decodeDiff3()` unconditionally. Preserve subgenerator propagation behavior during run/write.

### Rendering and writing

- Delete `Generator.NoFormat`.
- Change `File.Render(outdir, UseDiff3)` and `File.RenderTemplate()` to remove the `NoFmt` argument. `RenderTemplate` always calls `FormatRendered`; CUE `File.FormattingDisabled` still controls project formatting there.
- Update `GenerateFiles` and any tests/callers for the new signatures.
- In `RunGenerator`, call `G.LoadShadow` only when `G.UseDiff3` is true. Project CUE `Diff3:false` then avoids shadow reads as well as writes/cleanup.
- Preserve `WriteOutput`'s stdout detection and direct writes for `UseDiff3=false`.

### Shared generator selection

- Export the existing generic matcher from `pkg/runtime/filter.go` (for example `FilterNames`) and use it for project `-G` selection. Remove duplicate `keepPattern`/`filterNames` from `pkg/gen/cmd/load.go`; delete that file if empty.
- Preserve exact `/re/`, glob, and prefix behavior, including empty patterns selecting all. Add focused matcher tests; do not change flow/datamodel filtering semantics.

---

## 6. Module scaffolding and create

### `adhocAsModule`

- Accept the requested module name and `AdhocOptions` explicitly; remove all `R.GenFlags` reads.
- Use only ad-hoc template, partial, outdir, entrypoint, and top-level input information.
- Emit an empty `Generators` set/list: adhoc has no `-G` and no decoded project generator names. Remove the old `R.Generators` collection and now-unused sorting logic rather than inventing a replacement source.
- Remove `"Diff3": R.GenFlags.Diff3`, the `Diff3:` template line, and all watch data/template blocks. The generated module therefore inherits CUE `Diff3:*true`.
- Keep existing rendering, formatting, module initialization, and output messages otherwise unchanged.

### `pkg/create/create.go`

- Keep pre-prompt `enrich.Generators` + `SelectGenerators`, input filling, final `R.Enrich()`, and second `SelectGenerators` unchanged apart from the project-only helper.
- Delete `ResolveGenDiff3Defaults` and `ApplyGeneratorFlags` calls.
- After final filtering, recursively set selected create generators' `UseDiff3=false` before run/write to preserve scaffolding's direct-write behavior and prevent stale shadow merges.
- Do not add create flags or change selection/prompt behavior.

---

## 7. Tests

1. Rewrite `pkg/gen/cmd/enrich_test.go`:
   - CUE default `Diff3:true` and explicit `Diff3:false` decode correctly with trimmed `GenOptions`.
   - `-G` selection filters by metadata name/glob and no longer has a template branch.
   - Ad-hoc construction returns one generator with `UseDiff3=false` and all files formatting-enabled.
   - Bare adhoc options return a clear missing-`-T` error.
2. Add/adjust an ad-hoc test with a deliberately invalid project `@gen` node to prove adhoc loads its input but does not enrich/decode unrelated generators.
3. Add an ad-hoc filesystem test proving direct overwrite and no `.veg/shadow` creation or mutation; include stdout and a formatted Go template case.
4. Add rendering coverage for `RenderTemplate()` always formatting unless CUE/file `FormattingDisabled` is true.
5. Preserve `TestCreateInputFillsDecodedGeneratorIn`; add coverage that create forces direct writes after CUE decode.
6. Remove the obsolete watch-disabled test and add regression checks that generator watch schema fields and CLI flags are gone.
7. Keep runtime DAG tests green.

---

## 8. Implementation and regeneration order

1. Confirm a clean tree and baseline validation.
2. Update `design/cmds/gen.cue` first; format it with CUE tooling.
3. Regenerate CLI using the pre-change `/usr/local/bin/veg gen -G Cli` so generated flags match the design before compiling code that depends on removed/moved fields. Never hand-edit generated files.
4. Implement the Go/schema changes: command separation, watch removal, decode/render cleanup, matcher consolidation, adhoc scaffolding, and create adjustments.
5. Run `gofmt` only on edited Go files and `cue fmt` on edited CUE files.
6. Regenerate again with the fresh binary and confirm zero drift.

---

## 9. Verification

1. Primary repository validation:

   ```sh
   veg env sync veg-cli-local
   ```

2. Focused tests as needed:

   ```sh
   go test ./pkg/enrich ./pkg/runtime ./pkg/gen/... ./pkg/create
   go test ./pkg/runtime -run 'TestAgentRuntimeAndEnrichDAG|TestRuntimesDoNotDependOnTheCLI'
   ```

3. Source sweeps should find no remaining generator references to:

   ```sh
   rg 'ResolveGenDiff3Defaults|ApplyGeneratorFlags|Diff3FlagSet|NoFormat' pkg cmd design schemas
   rg 'WatchFull|WatchFast|shouldWatch|buildWatchLists|watch-globs|watch-fast' pkg/gen pkg/create cmd/veg design/cmds/gen.cue schemas/gen
   rg 'GenFlags\.(Template|Partial|AsModule)' pkg
   ```

4. Export/build a fresh binary and verify without output pipes:
   - `veg gen --diff3=false`, `--no-format`, `-w`, `-W`, `-X`, and `-T` fail as unknown flags.
   - `veg gen adhoc --help` exposes only `-T`, `-P`, `-O`, `--as-module`, and global flags.
   - Bare `veg gen adhoc` errors clearly.
   - Project gen honors CUE `Diff3` and formatting settings.
   - Adhoc stdout, direct file output, data output, formatting, and `--as-module` work without shadow changes or project generator decode.
   - `gen list`, `gen info`, `gen init`, and a non-interactive create smoke retain expected behavior.
   - Two consecutive `gen -G Cli` runs leave no generated-file drift.
