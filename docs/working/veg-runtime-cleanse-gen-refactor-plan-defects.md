# Gen / Adhoc Refactor — Plan Defect Report

Review of `docs/working/veg-runtime-cleanse-gen-refactor-plan.md` against the branch state (`veg-runtime-cleanse`, checkout `eb86968`). Every claim below was verified against the source on disk.

---

## 1. Fundamental mistakes

### 1.1 adhoc was designed as a project-generator runner

The plan repeatedly gives `veg gen adhoc` the ability to select and run CUE-defined project generators:

- §3.1 adhoc flag spec: `{Name: "generator", ... Help: "also run matching project generators by Metadata.Name"}`
- §3.2 step 4: "If `len(aflags.Generator) > 0`, post-filter `R.Generators` by `-G`; else `R.Generators = nil`"
- §4 flag table: `veg gen adhoc | ... | -T, -P, -O, -G (optional extra project gens), --as-module`

This contradicts the refactor's own contract ("a) no diff, b) always format") and the actual code. Verified in `pkg/gen/cmd/load.go:18-21` and `pkg/gen/cmd/adhoc.go:42-56`:

- `-T` and project generators never intentionally co-run. The only `-T`/`-G` interaction today is suppression (`-T` set with empty `-G` → project gens dropped).
- `CreateAdhocGenerator` has never consulted `-G` or `R.Generators`.

The plan invented a capability and then built half the flag architecture around it.

Correct model — disjoint ownership:

| Command | Runs | Flags owned |
| --- | --- | --- |
| `veg gen` | CUE-decoded generators only | `-G`, `-O`, `--keep-deleted`, `--exec`, watch flags |
| `veg gen adhoc` | one synthetic generator from flags only | `-T`, `-P`, `-O`, `--as-module` |

No `-G` on adhoc. `R.Generators` is never populated in adhoc; the ad-hoc generator is built and run directly.

### 1.2 adhoc still ran the full project Enrich/decode

§3.2 step 3: "Full eager `R.Enrich()` still runs once — do not special-case skipping decode." Step 4 then discards the decoded project generators (`R.Generators = nil`).

That is the exact coupling being removed. `Enrich` (`pkg/runtime/services.go:122`) decodes every `@gen` node via `enrich.All` → `DecodeGenerators` (template/partial/static discovery, `Initialize()`, dep mapping, module warnings). Under the plan, `veg gen adhoc input.cue -T t.txt` pays the full project generator decode cost and can fail on unrelated project generator errors.

Rule 3 of the contract — "`veg gen` will only consider the values in CUE" — implies symmetric separation: adhoc considers only its entrypoint files and its own flags. Project generator configs are not its concern. Adhoc needs `Load` (for the CUE value) but not generator enrichment.

### 1.3 Flag delineation remained shared, not clean

The contract demands a clear deliniation of flags, matching the command split. The plan instead:

1. Keeps `Outdir` (`-O`) on both `gen` and `adhoc` (§3.1: "keep `Outdir` on both").
2. Adds `generator` (`-G`) to adhoc (§1.1 above).
3. Inside `RunAdhoc`, builds a synthetic `GenFlagpole` from the adhoc flagpole (§3.2 step 3) and calls the same `NewGenRuntime(r, genflags)` path — re-mixing the two flag sets back into one struct instead of giving adhoc its own runtime/options type.
4. `prepRuntime` stays shared between `Run`/`List`/`Info` and `RunAdhoc` (§3.2: "Split into shared loader vs command prep" — a parameterized single runtime rather than two command paths).
5. `InitModule`/`List`/`Info` keep reading the global `flags.GenFlags` while `Run`/`RunAdhoc` take explicit flagpoles (§3.5) — half-migrated, inconsistent signatures.

Correct model: two disjoint flagpoles (`GenFlagpole` trimmed to gen-only fields; new `Gen__AdhocFlagpole` with adhoc-only fields), one shared flag (`-O`, if desired, owned separately by each command's flagpole), and two distinct runtime-prep paths sharing only the core `runtime.New`/`Load` steps.

### 1.4 The mode-switch removal was described inconsistently

§1.4: "Ad-hoc selection simply post-filters `R.Generators` by `-G`" — a statement that only makes sense if adhoc remains a mode of `gen` sharing the generator list, i.e. the model being abolished. Immediately after, the plan says "Delete `SelectGenerators`'s ad-hoc `-T` branch." Both cannot hold.

Post-refactor reality: `veg gen` post-filters decoded generators by `-G` (empty → all). `veg gen adhoc` never touches the generator list. The plan's `prepRuntime`-based shared runtime (§3.2) carries the old single-runtime mental model throughout (`R.Generators` appended-to by adhoc, `AdhocGen` interleaved in the list, watch list code still branching on `G.Name == "AdhocGen"` in `watch.go:73`).

### 1.5 Smaller misreads

1. **Watch list still branches on adhoc.** `pkg/gen/cmd/watch.go:73` (`if G.Name == "AdhocGen" { basedir = "" }`) and `watch.go:119` (`fastWG = append(fastWG, R.GenFlags.Partial...)`) are adhoc-mode leftovers inside gen's watch path. The plan omits these; with adhoc extracted, `buildWatchLists` should lose both branches (watch is also currently disabled, but the dead adhoc coupling should not be left in).
2. **`--as-module` depends on generator names.** `pkg/gen/cmd/init.go:165-179` (`adhocAsModule`) collects `gens` from `R.Generators` to scaffold `Generators: {...}` into the module template. Since adhoc no longer decodes project generators, this data comes from `-G` args directly, not from a decoded generator list. The plan does not address this; it only fixes the `Diff3` template line (`init.go:211` → `Diff3: true` / remove).
3. **Shadow interaction stated ambiguously.** §3.2 step 9 correctly skips `LoadShadow` when `!G.UseDiff3`, but frames it as a generator-state check, not a command-level guarantee. The contract is stronger: adhoc must never touch `.veg/shadow` categorically. With `UseDiff3=false` forced on the adhoc generator, `LoadShadow`/`WriteShadow`/`CleanupRemainingShadow` are all naturally skipped (`shadow.go:34`, `write.go:47`), so the invariant holds — but the plan should state it as an adhoc invariant, verified in the test list, not as incidental plumbing.
4. **`Stdout` file naming.** adhoc stdout files are named `veg-stdout-%d` (`adhoc.go:156`) and detected by prefix in `write.go` (`strings.HasPrefix(F.Filepath, "veg-stdout-")`). The plan doesn't mention this coupling; any adhoc rework touching output paths must preserve it or the naming convention must be made explicit (a named constant).
5. **`SelectGenerators` empty-`-G` semantics differ per command.** For `veg gen`, empty `-G` → all decoded generators. For `create` (`create.go:362-370`), `SelectGenerators` is called twice (once pre-prompt at `create.go:207`, once post-`Enrich` at `create.go:366`) and empty `-G` also means all — but `create` must keep this behavior unchanged; the plan's §3.3 matcher export touches this shared path and must not change semantics.

---

## 2. What the plan got right

Verified correct, and should be preserved in the rewrite:

1. Delete `--diff3` (`-3`) and `--no-format` flags, `GenFlags.Diff3`, `GenFlags.NoFormat`, and all plumbing: `ResolveGenDiff3Defaults` (with its `os.Args` scan, `runtime.go:78-91`), `ApplyGeneratorFlags`/`applyGeneratorFlagsTo` (`runtime.go:88-105`), `Runtime.Diff3FlagSet`.
2. `Diff3` comes only from CUE: remove `Diff3`/`Diff3FlagSet` seeding in `enrich.DecodeGenerators` (`generator.go:29-31`), delete `Generator.Diff3FlagSet` (`generator.go:108`), drop the `if !G.Diff3FlagSet` guard in `decode.go:95-97` so `decodeDiff3()` always runs (schema default `*true` in `schemas/gen/generator.cue:41`).
3. Drop the `nofmt` parameter: `F.Render(outdir, UseDiff3, NoFmt)` (`file.go:96`) → `F.Render(outdir, UseDiff3)`; `RenderTemplate` always calls `FormatRendered()`, which already respects `F.FormattingDisabled` from CUE `Formatting.Disabled`. Delete `Generator.NoFormat` (consumed only at `write.go:30`).
4. Adhoc invariants: force `G.UseDiff3 = false` and `f.FormattingDisabled = false` on the adhoc generator (built via `Initialize()`, not `DecodeFromCUE`, so fields must be set explicitly).
5. `--as-module` moves to adhoc; scaffold emits `Diff3: true` (or omits the line so the schema default applies); delete `"Diff3": R.GenFlags.Diff3` from the template data map (`init.go:211`) and the `Diff3: {{ .Diff3 }}` line in `asModuleTopTemplate` (`init.go` ~line 286).
6. `-T`/`-P`/`--as-module` flags move off `GenCommand` onto the new `adhoc` subcommand; `GenLongHelp` is split (`GenLongHelp` / `AdhocLongHelp`); today's `cmd/veg/cmd/gen.go` `Run` body is a hand-edit carried by diff3 shadow (the generated shadow still contains `not implemented`), so the run bodies should be made explicit via `Body` in `design/cmds/gen.cue`.
7. Cobra inheritance detail: flags on `GenCommand` are local (`Cmd.Flags()`), so `adhoc` declares its own flag set; subcommand flagpole prefix will be `Gen__Adhoc` (verified against `catalogs/gen/cli/templates/flags.go` prefix logic and existing `gen__info.go`).
8. Bootstrap/regen order (§5): edit design first, regenerate with a pre-change binary (`/usr/local/bin/veg gen -G Cli`), never hand-edit generated files, verify zero drift on re-run.
9. Keep `pkg/enrich` free of `pkg/runtime`/`cmd/veg` imports (DAG test gates); delete duplicated `keepPattern`/`filterNames` in `load.go` in favor of exported versions of `pkg/runtime/filter.go`'s private copies (semantics unchanged: `/re/`, glob, prefix).

---

## 3. Required shape of the corrected plan

1. **Two commands, two paths, two flagpoles.** `veg gen` (`Run`) and `veg gen adhoc` (`RunAdhoc`) share only `runtime.New` + `Load`. `veg gen` continues with `Enrich` → `-G` post-filter → run. `veg gen adhoc` skips generator enrichment entirely and builds its own generator from `Gen__AdhocFlagpole` fields.
2. **Flag ownership table (disjoint):**

| Flag | `veg gen` | `veg gen adhoc` | Notes |
| --- | --- | --- | --- |
| `-G/--generator` | yes | **no** | gen-only selection |
| `-T/--template` | no | yes | adhoc-only mappings |
| `-P/--partial` | no | yes | adhoc-only |
| `-O/--outdir` | yes | yes | shared purpose, separate field in each flagpole |
| `--keep-deleted` | yes | no | shadow cleanup is gen-only |
| `--exec` | yes | no | PreFlow/PostFlow is gen-only |
| `-w/-W/-X` | yes | no | adhoc is one-shot |
| `--as-module` | no | yes | adhoc-only scaffolding |
| `--diff3`, `--no-format` | **removed** | **removed** | CUE-decided (gen), hardcoded (adhoc) |

3. **Adhoc invariants stated as contract:** no `.veg/shadow` reads/writes/cleanup ever; always format (respecting `NoFormatterError` tolerance); stdout via `veg-stdout-%d` convention; entrypoint files are the only CUE input.
4. **`--as-module` rework:** parameters taken from adhoc flagpole; scaffold `Generators` list sourced from `-G`-style args or entrypoint labels, not from a decoded `R.Generators`; `Diff3` line removed from `asModuleTopTemplate`.
5. **`buildWatchLists` cleanup:** remove the `AdhocGen` name branch and the `R.GenFlags.Partial` append.
6. **`create` untouched semantics:** keep its two-phase decode (`SelectGenerators` before and after prompt-fill `Enrich`), delete only `ResolveGenDiff3Defaults` (`create.go:200`) and `ApplyGeneratorFlags` (`create.go:367`); post-`Enrich`, explicitly set `G.UseDiff3 = false` on create generators so scaffolding never merges stale shadows (matches pre-refactor behavior where create ran with diff3 off).
7. **Tests:** rewrite `pkg/gen/cmd/enrich_test.go` (drop `ApplyGeneratorFlags`/`Diff3FlagSet` assertions; assert CUE-driven `UseDiff3`, `-G` post-filter semantics, adhoc invariants `UseDiff3=false` + `FormattingDisabled=false`); keep `TestRunGenWatchDisabledRunsOnceAndReturns` (adjust flagpole literal); add a test that bare `veg gen adhoc` without `-T` errors clearly, and that adhoc writes no shadow files.
