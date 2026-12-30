# Veg gen / adhoc / diff-flag refactor plan

Self-contained implementation plan for refactoring `veg gen`, ad-hoc template rendering, and diff/diff3 handling on branch `veg-runtime-cleanse` (checkout `eb86968`, containing `0d79faf` and review `65bc134`).

---

## 1. Goal and target contract

1. **Remove the diff and format CLI flags from `gen`:** delete `--diff3` / `-3` and `--no-format` (`GenFlags.Diff3`, `GenFlags.NoFormat`) and all flag-application plumbing around them. (There is no standalone `--diff` flag in the tree today; `datamodel diff` and `web --format` are unrelated and stay untouched.)
2. **Add `veg gen adhoc`:** ad-hoc template/data-file rendering (`-T`/`-P`, `-O`, entrypoint CUE/data files, `--as-module`) lives under the dedicated `veg gen adhoc` subcommand. Ad-hoc execution:
   - **(a) never uses diff3/shadow merging**: `UseDiff3 = false`, no `.veg/shadow` reads/writes/cleanup, overwrites/writes rendered output directly (stdout when no `-T=out` and no `-O`).
   - **(b) always formats**: `NoFormat` is removed and `FormattingDisabled` is forced `false` on ad-hoc files (or formatting runs unconditionally on rendered template output; data files keep their CUE/JSON/YAML/etc. encoding). Formatting still respects `NoFormatterError` tolerance in `FormatRendered()` — i.e. run `FormatRendered()` with formatting enabled, not merely "don't pass NoFmt" while leaving `FormattingDisabled=true` from ad-hoc zero values.
3. **`veg gen` (project/module generation) considers only values in CUE:**
   - Generator settings — `Diff3` (schema default `*true` in `schemas/gen/generator.cue:41`), `Formatting.Disabled`, `Formatting.FormatData`, `Formatting.Formatters`, `Outdir`, `In`, `Templates`, etc. — come exclusively from CUE via `R.Enrich()` → `DecodeFromCUE`.
   - No CLI overrides for diff3 or formatting are applied post-decode. Remove `ResolveGenDiff3Defaults`, `ApplyGeneratorFlags`/`applyGeneratorFlagsTo`, `R.Diff3FlagSet` on `pkg/gen/cmd.Runtime`, and the `os.Args` scan.
   - `gen` no longer inspects `GenFlags.Template` to infer ad-hoc mode: `-T`/`-P` are flags of `veg gen adhoc` (and `--as-module`), not of `veg gen` itself. `veg gen` accepts `-G` (post-decode selection on `Metadata.Name`), `--keep-deleted`, `--exec`, `-O/--outdir`, and the disabled-watch flags as today (keep watch disabled unless explicitly out of scope to touch).
4. **Simplify/remove surrounding logic:**
   - Delete `SelectGenerators`'s ad-hoc `-T` branch (`pkg/gen/cmd/load.go:18-21`) and the `Template`-emptiness check inside `CreateAdhocGenerator` that served as the mode switch. Ad-hoc selection simply post-filters `R.Generators` by `-G` (empty `-G` → all decoded project generators for `gen`; ad-hoc runs only the ad-hoc generator unless `-G` is explicitly supported there — see §3.2 decision below).
   - Delete `load.go`'s duplicated `keepPattern`/`filterNames` (see §3.3).
   - Remove `Diff3`, `Diff3FlagSet`, `NoFormat` from `pkg/enrich.GenOptions` and stop seeding them in `DecodeGenerators`. `DecodeFromCUE` then decodes `Diff3` from CUE unconditionally (`G.Diff3FlagSet` is never set from CLI, so the `if !G.Diff3FlagSet` branch in `pkg/gen/decode.go:95` always runs; simplify `decode.go` and `Generator` fields accordingly — see §3.4).
   - Pass `RootModuleName` once into `enrich.Options`/`GenOptions` instead of twice with silent backfill (`pkg/enrich/enrich.go:105`).

### Non-goals and preserved boundaries
- Do **not** reintroduce `EnrichWith`, variadic `Enrich(opts...)`, `Reload`, `Clear`, `EnrichLoad`, decode toggles, or pre-decode `-G`/`-D` filtering.
- Keep `R.Enrich()` non-variadic and decoding everything once; keep the five `EnrichX` thin wrappers and `pkg/extension` untouched (compile upkeep only).
- Keep `pkg/enrich` free of `pkg/runtime`, `pkg/gen/cmd`, and `cmd/veg` imports (`pkg/runtime/deps_test.go` DAG tests must stay green). `cmd/veg/flags` imports `pkg/runtime`? Check: `pkg/runtime` imports `cmd/veg/flags` today, so `pkg/gen/cmd` and `pkg/create` may use `flags.GenFlagpole` but `pkg/enrich` must not.
- No TUI PR-8/PR-9 work, no unrelated vet/formatter fixes.

---

## 2. Current state (verified on disk at `eb86968`)

- CLI design lives in `design/cmds/gen.cue` (`GenCommand`). Flags currently include `generator` (`-G`), `template` (`-T`), `partial` (`-P`), `diff3` (`-3`), `NoFormat` (`--no-format`), `KeepDeleted`, `exec`, `watch` (`-w`), `WatchFull` (`-W`), `WatchFast` (`-X`), `AsModule` (`--as-module`), `Outdir` (`-O`). Subcommands: `init`, `info`, `list`.
- Generated files (do **not** hand-edit as the source of truth): `cmd/veg/cmd/gen.go`, `cmd/veg/cmd/gen/{init,info,list}.go`, `cmd/veg/flags/gen.go`. They are produced from `design/` via the `cli` generator (`veg.cue` has `Cli: gen.Generator` with `@gen(cli,veg)`, template/generator code in `catalogs/gen/cli/`). Because `veg gen` is broken until this refactor lands and `--diff3` disappears mid-way, see §5 for the bootstrap order (edit design → run freshly built binary or bootstrap regen → verify zero drift).
- `cmd/veg/flags/gen.go` flag names come from `Flag.Name`/`Long`/`Short` in `design/cmds/gen.cue` (`NoFormat` has `Name: "NoFormat"` producing `GenFlagpole.NoFormat`). Subcommands can declare their own `Flags` (like `info` does with `Expression`); generated `cmd/veg/cmd/gen/adhoc.go` will get a `Gen__AdhocFlagpole` in `cmd/veg/flags/gen__adhoc.go` (mirroring `gen__info.go`).
  - Check `catalogs/gen/cli/partials/flag-init.go` and `templates/flags.go`: subcommand flagpole prefix for child `adhoc` of `gen` is `Gen__Adhoc` → `flags.Gen__AdhocFlagpole` and `flags.Gen__AdhocFlags`.
  - **Important Cobra inheritance detail:** flags declared on `GenCommand` are local flags (`Cmd.Flags()`, not persistent flags — see `flag-init.go` line 28), so child subcommands do **not** inherit `-T`, `-G`, `-O`, etc. Therefore `adhoc` must declare its own `Flags` (`template`, `partial`, `outdir`, `as-module`, plus `generator` if `-G` filtering alongside ad-hoc is wanted, plus watch flags only if kept for ad-hoc — recommended: omit watch flags from ad-hoc or ignore them since ad-hoc is one-shot; `gen` keeps existing non-adhoc flags). `init`/`list`/`info` also only have their own flags plus global persistent `RootPflags` — verify how `init`/`list`/`info` access `flags.GenFlags` today: they read global `flags.GenFlags` (defaults), which works because `prepRuntime` receives the `gflags` struct passed by each subcommand.
  - Cleanest signature shape: `pkg/gen/cmd` entry functions take explicit typed flagpoles rather than reading package globals `flags.GenFlags`:
    - `Run(args, rflags, gflags flags.GenFlagpole)` for `veg gen` (no `Template`/`Partial`/`Diff3`/`NoFormat`/`AsModule` fields left in `GenFlagpole`).
    - `RunAdhoc(args, rflags, aflags flags.Gen__AdhocFlagpole)` (or a small struct defined in `pkg/gen/cmd` constructed by generated/custom glue) for `veg gen adhoc`.
    - `List`/`Info`/`InitModule` should stop reading global `flags.GenFlags.Template`/`Outdir` where inappropriate; `InitModule` never used `GenFlags` meaningfully (verify `pkg/gen/cmd/init.go:20-118` — it only uses module name arg).
- `pkg/gen/cmd/run.go` `run()` currently: `hfmt.UpdateFormatterStatus()` → `prepRuntime` → if `GenFlags.AsModule != ""` call `adhocAsModule()` → PreFlow loop over `R.Generators` → `runGen()`.
- `prepRuntime` (`pkg/gen/cmd/runtime.go:33-69`) is shared by `Run`, `List`, `Info`. It calls `ResolveGenDiff3Defaults()`, `Load`, `Enrich`, `SelectGenerators`, `CreateAdhocGenerator`, `ApplyGeneratorFlags` + redundant Adhoc loop, and fails on `len(R.Generators) == 0`.
- `CreateAdhocGenerator` (`pkg/gen/cmd/adhoc.go:42`) constructs `AdhocGen` directly from `R.Value` and `GenFlags.Template`/`Partial`, sets `G.Out` `*gen.File` values (data file `f.DatafileFormat`/`f.Value` or template `f.TemplatePath`/`f.In`), and calls `G.Initialize()` (not `DecodeFromCUE`). `G.NoFormat`/`G.UseDiff3` default false on a fresh `gen.NewGenerator`, but `applyGeneratorFlagsTo` previously overwrote `G.NoFormat` and `applyGeneratorFlagsTo` set `UseDiff3` from flags. Also note `AdhocGen` files built by hand do not set `f.FormattingDisabled`, so default `false` already formats unless `NoFmt` is passed to `F.Render`. `F.Render(outdir, UseDiff3, NoFmt)` (`pkg/gen/file.go:96`) calls `RenderTemplate(NoFmt)` which skips `FormatRendered()` only when `nofmt` is true; data files go through `RenderData()` (already encodes via `FormatData`). With `NoFormat` removed and `UseDiff3=false` forced for ad-hoc, ad-hoc automatically always formats and never diffs/merges — pass `G.UseDiff3=false`, `G.NoFormat=false` (or drop `NoFormat` param from `Render`/`RenderTemplate` entirely; see §3.4).
- `--as-module` (`adhocAsModule` in `pkg/gen/cmd/init.go:120`) is an ad-hoc feature: move it under `veg gen adhoc --as-module <name>`. It currently writes `"Diff3": R.GenFlags.Diff3` into scaffolded generator CUE (`init.go:211`, template line 335 `Diff3: {{ .Diff3 }}`). With CLI diff3 gone, scaffold `Diff3: true` (or omit `Diff3` so schema default `*true` applies) and delete `"Diff3": R.GenFlags.Diff3` from the template data map. `init.go:335` template line belongs to `asModuleGenTemplate` in `pkg/gen/cmd/init.go` (non-generated package source).

---

## 3. Target changes by area

### 3.1 `design/cmds/gen.cue` (and help text)
1. On `GenCommand`:
   - Remove `diff3` and `NoFormat` flags.
   - Move `template`, `partial`, and `AsModule` (`--as-module`) flags off `GenCommand` onto the new `adhoc` subcommand (keep `Outdir` on both `gen` and `adhoc` — `gen -O` overrides output base dir for project generators via `R.GenFlags.Outdir` in `WriteOutput`/`RunGenerators`/`ShadowDir`).
   - Keep `generator`, `KeepDeleted`, `exec`, watch flags, `Outdir` on `GenCommand`.
   - Update `GenLongHelp`: remove `os.Args`-era and `-T` examples from `veg gen` help (move `-T`/`-P`/data-file/repeated/template-path examples and `--as-module` examples into `AdhocLongHelp`); update `Short`/description wording so `gen` describes running CUE-defined generators and `adhoc` describes one-off template/data rendering without diff3.
2. Add subcommand entry under `GenCommand.Commands`:
   ```cue
   {
       Name:  "adhoc"
       Usage: "adhoc [files...]"
       Short: "render templates or data files without diff3"
       Long:  AdhocLongHelp
       Flags: [...schema.Flag] & [
           {Name: "generator", Type: "[]string", Default: "nil", Help: "also run matching project generators by Metadata.Name", Long: "generator", Short: "G"},
           {Name: "template", Type: "[]string", Default: "nil", Help: "template mapping to render, see help for format", Long: "template", Short: "T"},
           {Name: "partial", Type: "[]string", Default: "nil", Help: "file globs to partial templates to register with the templates", Long: "partial", Short: "P"},
           {Name: "AsModule", Type: "string", Default: "", Help: "<github.com/username/<name>> module path for scaffolding the flags into a generator module", Long: "as-module"},
           {Name: "Outdir", Type: "string", Default: "", Help: "base directory to write all output", Long: "outdir", Short: "O"},
       ]
   }
   ```
   (Keep `exec`/watch off ad-hoc: ad-hoc `AdhocGen` has no CUE `PreFlow`/`PostFlow` of its own and watch mode is disabled project-wide. If `-G` is omitted on `adhoc`, run only the ad-hoc generator — this preserves the legacy `-T` default without inspecting `Template` inside `gen`.)
3. Generated `Run` body wiring (verified against `catalogs/gen/cli/templates/cmd.go`): when `Body` is unset the template emits `fmt.Println("not implemented")` inside `GenRun`/`AdhocRun`; today's `cmd/veg/cmd/gen.go:99` `err = cmd.Run(...)` is a hand edit carried by diff3 merge (`.veg/shadow/cli/cmd/veg/cmd/gen.go` still has `not implemented`). Make it explicit in CUE on `GenCommand` and `adhoc` via `Imports: [{As: "cmd", Path: "github.com/verdverm/veg/pkg/gen/cmd"}]` and `Body: "err = cmd.Run(args, flags.RootPflags, flags.GenFlags)"` (and `cmd.RunAdhoc(args, flags.RootPflags, flags.Gen__AdhocFlags)` for adhoc — verify exact generated var `flags.Gen__AdhocFlags` from `flags.go` prefix `Gen__Adhoc` after regen). After regen reconcile `GenCmd.AddCommand` lines in `cmd/veg/cmd/gen.go` against the template's auto-generated `AddCommand` block so `init`/`info`/`list`/`adhoc` are registered exactly once.

### 3.2 `pkg/gen/cmd` command separation
- **`runtime.go` (`prepRuntime`)**:
  - Split into shared loader vs command prep, or parameterize cleanly without boolean soup. Recommended minimal shape:
    - `loadRuntime(args, rflags, gflags) (*Runtime, error)`: `runtime.New` → `NewGenRuntime` → `Load` → `Enrich` (error handling with `cuetils.PrintCueError` + wrapped `while loading generators` preserved).
    - `prepRuntime` (for `gen`): `loadRuntime` → post-filter `R.Generators` by `R.GenFlags.Generator` (`filterNames` on `Veg.Metadata.Name`) → `len(R.Generators) == 0` → `"no generators found"`. **No ad-hoc creation, no diff3/format flag application.**
  - Delete `ResolveGenDiff3Defaults`, `ApplyGeneratorFlags`, `applyGeneratorFlagsTo`, `Runtime.Diff3FlagSet`, the `os.Args` import (if unused elsewhere), and the redundant AdhocGen loop.
  - `List` and `Info` continue calling `prepRuntime` (now pure project CUE generators, no ad-hoc). Note `List` currently post-filters by `-G` via `prepRuntime` — acceptable, unchanged from today.
- **`run.go`**:
  - `Run(args, rflags, gflags)` (for `veg gen`): `hfmt.UpdateFormatterStatus()` → `prepRuntime` → PreFlow loop → `runGen()`. Remove `if R.GenFlags.AsModule != ""` branch and the `GenFlags.Template` dependency.
  - Add `RunAdhoc(args []string, rflags flags.RootPflagpole, aflags flags.Gen__AdhocFlagpole) error`:
    1. `hfmt.UpdateFormatterStatus()` (keep parity with existing `run` startup so ad-hoc formatting has formatter status initialized).
    2. Build `genflags := flags.GenFlagpole{Generator: aflags.Generator, Outdir: aflags.Outdir}` so existing `gencmd.Runtime` helpers (`WriteOutput`, `RunGenerators`, `OutputDir`, `ShadowDir`) work without rewriting their signatures; set `gflags` accordingly. (`GenFlagpole` no longer has `Template`/`Partial`/`AsModule`/`Diff3`/`NoFormat`.)
    3. `r := runtime.New(args, rflags)` + `NewGenRuntime(r, genflags)` → `R.Load()` → `R.Enrich()`. (Full eager `Enrich` still runs once — do not special-case skipping decode.)
    4. If `len(aflags.Generator) > 0`, post-filter `R.Generators` by `-G`; else `R.Generators = nil` (project generators omitted by default in ad-hoc mode).
    5. Build ad-hoc generator: refactor `CreateAdhocGenerator` into a function taking explicit inputs (e.g. `buildAdhocGenerator(R *Runtime, templates, partials []string) (*gen.Generator, error)` or method using an `AdhocOptions{Template, Partial []string, Outdir string}` struct) rather than reading `R.GenFlags.Template`/`Partial`. It returns `G` instead of appending implicitly, or sets `R.Generators = append(R.Generators, G)` explicitly at this one call site. Require `len(aflags.Template) > 0` unless `--as-module`? For `veg gen adhoc` require `-T` non-empty (return clear error like `"adhoc requires at least one -T template mapping"`) so bare `veg gen adhoc` doesn't silently succeed with zero files.
    6. Force ad-hoc generator invariants on `G` (and any subgens — `AdhocGen` has none): `G.UseDiff3 = false`, `G.NoFormat = false` (if field retained), and for every `f` in `G.Out`: `f.FormattingDisabled = false`. This guarantees both "no diff" and "always format" independent of downstream defaults.
    7. If `aflags.AsModule != ""`: call `R.adhocAsModule(aflags.AsModule, aflags.Template, aflags.Partial, aflags.Outdir)` (pass explicit args or store adhoc fields on `Runtime` — prefer explicit args to avoid re-adding global flag state). Then return without running generators.
    8. Otherwise run `R.RunGenerators()` + `R.WriteOutput()` and print returned errors (reuse `genOnce()` minus shadow cleanup/merge-conflict noise? Note: with `UseDiff3=false`, `CleanupRemainingShadow` is a no-op (`pkg/gen/shadow.go:34` checks `!G.UseDiff3`) and `PrintMergeConflicts` prints nothing because `IsConflicted` is never set. Reusing `genOnce()` is safe and avoids duplicating PostFlow/stats code — but cleaner still is calling `RunGenerators`/`WriteOutput` and checking errors directly so ad-hoc has no shadow-cleanup or post-flow machinery). Prefer a small direct sequence in `RunAdhoc` with clear error aggregation; no PreFlow/PostFlow execution for ad-hoc unless already triggered — today ad-hoc `G.CueValue` is `R.Value` root which could theoretically have `PreFlow`; keeping ad-hoc free of project PreFlow/PostFlow matches clean separation.
    9. Remove shadow interference: `RunGenerator` calls `G.LoadShadow(shadowDir)` unconditionally (it loads into `G.Shadow` map, and `GenerateFiles` binds `F.ShadowFile`, but `F.Render` only reads `F.ShadowFile` when `UseDiff3` is true). Even so, skip `LoadShadow` when `!G.UseDiff3` in `RunGenerator` (`runtime.go:159`) and skip the `Write` shadow branch naturally via `G.UseDiff3`. Also `ShadowDir()` is harmless when unused.
- **`adhoc.go`**:
  - Keep `AdhocTemplateConfig` and `ParseTemplateFlag` unchanged (pure string parsing).
  - Change `CreateAdhocGenerator` to take explicit `(templates, partials []string)` or an options struct and return the built `*gen.Generator` (or append explicitly once); update error strings mentioning flag syntax minimally (`-T` is still the flag name on `adhoc`).
  - Note in `CreateAdhocGenerator` line 129: `f := new(gen.File)` sets `f.In = V` and `f.Filepath`, `f.FormattingDisabled` zero value `false` → formats by default. Explicitly set `f.FormattingDisabled = false` for template files for clarity/robustness.
- **`load.go`**:
  - Move project `-G` post-filtering next to `prepRuntime` in `runtime.go` (unexported `selectGenerators(R)` or inline helper). Delete `load.go`.
  - Remove its private `keepPattern`/`filterNames` copies by using one shared matcher (§3.3).

### 3.3 Single `-G` matcher (small, in-scope cleanup because `load.go` is being deleted)
- Export `FilterNames` (non-generic or generic, one implementation) / `KeepPattern` from `pkg/runtime/filter.go` (where `0d79faf` already put the private copy used by `EnrichFlows`/`EnrichGenerators`). `pkg/gen/cmd` already imports `pkg/runtime`, so no import cycle.
- Use `runtime.FilterNames` for `-G` on `Metadata.Name`. Keep existing pattern semantics unchanged (do not change `/re/` slash behavior or flow/datamodel matchers in this slice). Restore/add a focused `pkg/runtime/filter_test.go` for the matcher.

### 3.4 Generator model, decode, and `enrich` cleanup
- `pkg/enrich/generator.go`:
  - Shrink `GenOptions` to the 7 decode-time fields: `Verbosity`, `RootModuleName`, `CueModuleRoot`, `CueExtractDir`, `WorkingDir`, `CwdToRoot`, `DepMapping`.
  - Remove `G.Diff3FlagSet = opts.Diff3FlagSet`, `G.UseDiff3 = opts.Diff3`, `G.NoFormat = opts.NoFormat` from `DecodeGenerators`. Keep `G.Verbosity`, dir/module fields, `DecodeFromCUE` loop, `Disabled` skip, and warning.
- `pkg/enrich/enrich.go` + `pkg/runtime/services.go`:
  - Remove `Diff3FlagSet: false` in `services.go:139` (field gone) and eliminate double `RootModuleName` (`enrich.Options` has `RootModuleName`; either drop `GenOptions.RootModuleName` and have `DecodeGenerators` take it or set `opts.Gen.RootModuleName = opts.RootModuleName` once inside `R.Enrich()` — simplest: keep `GenOptions.RootModuleName` as the single place for generator module root and pass `rootModule` in `Gen` only, while `Generators(nodes, rootModule)` uses the same local `rootModule` variable in `All`, removing `Options.RootModuleName` duplication cleanly). Pick one canonical location (`Options.RootModuleName` stays, `GenOptions` drops `RootModuleName` and `DecodeGenerators` takes `rootModuleName` or copies from `G.RootModuleName` already set by `enrich.Generators(nodes, rootModule)` — note `enrich.Generators` **already sets** `v.RootModuleName = rootModuleName` at collection! So `DecodeGenerators` need not set `G.RootModuleName` at all; delete `RootModuleName` from `GenOptions` and from `DecodeGenerators` assignment).
- `pkg/gen` struct/decode simplification:
  - `Generator.Diff3FlagSet` (`pkg/gen/generator.go:108`) existed only for CLI `--diff3` override. Remove it from `Generator` and from `copyGenMeta` (`decode.go:548`). In `DecodeFromCUE` (`decode.go:95-97`) call `G.decodeDiff3()` unconditionally. `decodeDiff3` sets `G.UseDiff3` from CUE `Diff3` (`*true` default).
  - `Generator.NoFormat` (`generator.go:110`): consumed only at `pkg/gen/write.go:30` `F.Render(outdir, G.UseDiff3, G.NoFormat)`. With `--no-format` gone:
    - Option A (recommended minimal churn): keep `G.NoFormat` removed too; change `GenerateFiles` to call `F.Render(outdir, G.UseDiff3, false)` or simplify `F.Render(outdir string, UseDiff3 bool)` and `F.RenderTemplate()` (drop the `nofmt` param entirely, `RenderTemplate` always calls `FormatRendered()`, which itself respects `F.FormattingDisabled` from CUE `Formatting.Disabled`).
    - This is clean: CUE `Formatting.Disabled` continues to control project generator formatting via `F.FormattingDisabled`, while ad-hoc sets `F.FormattingDisabled = false` and passes `UseDiff3 = false`. Removing `NoFmt`/`NoFormat` completely eliminates a dead knob. Update `file.go` and `write.go` accordingly and grep for all `F.Render(` / `RenderTemplate(` callers to update tests.
  - Preserve `UseDiff3` semantics for project `gen`: default CUE `*true` → diff3 + `.veg/shadow` write/merge/cleanup active; CUE `Diff3: false` → direct write (`UnifyContent(false)` writes render output without reading user/shadow, and `Write` skips `WriteShadow` and `CleanupRemainingShadow` skips via `!G.UseDiff3`). Subgenerator propagation (`sg.UseDiff3 = G.UseDiff3` in `RunGenerator` and `Write`, `copyGenMeta`) stays as today — `DecodeFromCUE` decodes each subgen's own `Diff3` first, then parent value propagates at run/write (pre-existing behavior, leave unchanged).

### 3.5 `pkg/create` and `pkg/gen/cmd/init.go` fallout
- `pkg/create/create.go:200` calls `R.ResolveGenDiff3Defaults()` — delete that call. `create` does not have `--diff3` and `R.ApplyGeneratorFlags` no longer exists; check `runCreator` (around `create.go:362-370`) and remove any call to `R.ApplyGeneratorFlags()` or `R.SelectGenerators()` ad-hoc branch usage (keep post-`R.Enrich()` `-G` filtering for `create` via the shared selection helper on `R.GenFlags.Generator`, which `create` sets from `cmdflags.Generator` at `create.go:149`).
  - Verify `create` still gets one `Load` and one `Enrich` with input filling before `Enrich` (landed `0d79faf` behavior) and `G.UseDiff3` decoded from CUE. For `create` output writing, `G.UseDiff3` true + fresh temp/outdir works as before (`legacy create` seeded `UseDiff3` from `GenFlags.Diff3` which was false — note: legacy `create` actually ran with `UseDiff3=false` unless `ApplyGeneratorFlags` overrode; review `create.go:350-375` to see if `create` should set `G.UseDiff3 = false` post-Enrich so scaffolding never diff3-merges stale shadows into a new project. State this explicitly in implementation: for `create`, set `G.UseDiff3 = false` on selected generators post-Enrich to avoid shadow/diff3 behavior in project scaffolding — non-flag field assignment, no ceremony — and add a unit/e2e check).
- `pkg/gen/cmd/init.go` `adhocAsModule`: replace `R.GenFlags.AsModule`/`Template`/`Partial`/`Outdir` reads with explicit parameters (called from `RunAdhoc`), set scaffold `"Diff3"` data to `true` (or remove `Diff3:` line from `asModuleGenTemplate` so schema default applies — removing is cleaner), and drop `"Diff3": R.GenFlags.Diff3`.
- `InitModule` (`init.go:20`) signature takes `cmdflags flags.GenFlagpole` but does not use template/diff3 fields — leave signature or simplify call in generated `cmd/veg/cmd/gen/init.go` (via design `Body` or leave passing `flags.GenFlags` — keeping `flags.GenFlags` avoids touching `init` design).

### 3.6 Tests to update/add
- `pkg/gen/cmd/enrich_test.go`: currently tests `ApplyGeneratorFlags`, `R.Diff3FlagSet`, `GenOptions{Diff3FlagSet:...}`, `NoFormat` — rewrite to assert:
  1. `DecodeGenerators` with trimmed `GenOptions` decodes `UseDiff3=true` from CUE schema default `*true`, `UseDiff3=false` from CUE `Diff3: false`, and never seeds `Diff3FlagSet`/`NoFormat`.
  2. Project `-G` post-filter selects by `Metadata.Name` (e.g. `"test-gen"`, `"test-*"`), with no `Template`-based branch.
  3. Ad-hoc builder produces `G.UseDiff3 == false` and all `G.Out` files have `FormattingDisabled == false` (even when `G.FormattingDisabled` or prior state differed), and `AdhocGen` is not present unless explicitly built for `adhoc`.
- `pkg/create/create_test.go`: keep `TestCreateInputFillsDecodedGeneratorIn` (update `GenOptions` literal if needed); `Diff3` CUE fixture field can remain since CUE schema field still exists.
- Add/adjust formatting test: template file with `FormattingDisabled=false` formats via `RenderTemplate()`; with ad-hoc construction `FormattingDisabled` stays false.

---

## 4. CLI command/flag surface after refactor

| Command | Purpose | Key flags |
| --- | --- | --- |
| `veg gen` | Run CUE-defined generators; all diff/format settings from CUE | `-G`, `-O`, `--keep-deleted`, `--exec`, watch flags (still one-shot warning) |
| `veg gen adhoc` | One-off template/data rendering from CUE value + `-T` mappings; never diff3, always formats | `-T`, `-P`, `-O`, `-G` (optional extra project gens), `--as-module` |
| `veg gen init` | Scaffold new generator module | unchanged |
| `veg gen list` / `veg gen info` | Inspect CUE generators / values | unchanged (`-G` optional on list as before via `gflags`) |

Removed flags: `--diff3` (`-3`), `--no-format` anywhere on `gen`. Passing them now errors with Cobra "unknown flag" (expected, not a regression to shim). `veg gen -T foo` errors unknown flag — users run `veg gen adhoc -T foo`.

---

## 5. Implementation sequence and bootstrap regen

1. Verify starting tree clean (`git status`), baseline build passes (`go build ./pkg/... ./cmd/...`).
2. Edit Go library/runtime first (`pkg/enrich`, `pkg/runtime/services.go`, `pkg/gen` decode/generator/file/write, `pkg/runtime/filter.go` export + test, `pkg/gen/cmd` refactor, `pkg/create`) with temporary compile compatibility where generated flags still exist — or do `design/` + Go together and regenerate immediately.
3. Edit `design/cmds/gen.cue` (flags moved/removed, `adhoc` subcommand added, help strings split). Run `cue fmt design/cmds/gen.cue`.
4. Regenerate CLI code. Important: `veg gen` regenerates `cmd/veg/cmd/gen.go`, `cmd/veg/cmd/gen/adhoc.go`, and `cmd/veg/flags/{gen.go,gen__adhoc.go}`. Find how the repo runs just the `cli` generator for bootstrap (repo generator `Metadata.Name` is `"Cli"` — prior sessions confirmed `./bins/veg-local gen -G Cli` matches `Metadata.Name` while `gen list` NAME shows `cli,veg`). Options:
   - Run an existing installed `veg` (pre-refactor binary `/usr/local/bin/veg` supports `-T` etc. — careful: pre-refactor `gen` would still decode from modified Go? No, pre-refactor binary has old Go code baked in and ignores our Go edits; it renders CUE templates from `design/` and writes files to disk). Run `veg gen -G Cli` using an existing binary or `go run ./cmd/veg gen -G Cli` once Go compiles with temporarily retained struct fields until regen completes. Simplest deterministic path: keep `GenFlagpole` compiling against hand-edited `design` by first updating `design`, then using a **pre-change installed `veg` binary** (`/usr/local/bin/veg gen -G Cli`) to regenerate `cmd/` and `flags/`, then compile the new Go code. Check `git diff cmd/veg` afterwards to confirm only expected files changed and `.veg/shadow/cli` updated cleanly via diff3.
   - Never hand-edit generated `cmd/veg/cmd/gen.go` or `cmd/veg/flags/gen.go` as the final state — they must match `veg gen -G Cli` output (zero diff on re-run).
5. Run `gofmt` **only on files edited** (never broad `gofmt -w pkg/...` — prior session dirtied 8 unrelated files).
6. Build and test.

---

## 6. Mandatory verification (behavior, not just compilation)

1. **Build/unit/DAG gates:**
   - `go build ./pkg/... ./cmd/...`
   - `go test ./pkg/enrich ./pkg/runtime ./pkg/gen/... ./pkg/create`
   - `go test ./pkg/runtime -run 'TestAgentRuntimeAndEnrichDAG|TestRuntimesDoNotDependOnTheCLI'`
   - `rg` sweeps (zero hits in Go source outside `.veg/shadow`): `ResolveGenDiff3Defaults|ApplyGeneratorFlags|Diff3FlagSet|NoFormat`, `os.Args` in `pkg/gen`, `GenFlags.Template` outside `adhoc` paths (should be zero in `pkg/` — ad-hoc uses its own flagpole/args).
2. **Fresh binary:** `veg env sync veg-cli-local` then `veg env export veg-cli-local` (or `go build -o ./bins/veg-local ./cmd/veg`), and always invoke `./bins/veg-local` by explicit relative path with **no output pipes** (pipes mask exit codes).
3. **Project `veg gen` (CUE-only diff/format):**
   - `./bins/veg-local gen` (no extra flags, no pipes) → exit 0. Verify `UseDiff3` defaults true via stats/shadow behavior (e.g. `.veg/shadow/cli` consistent with `cmd/veg` output after regen, and a controlled test or unit assertion proves CUE `Diff3: false` disables diff3 while CUE `Formatting.Disabled` is honored).
   - `./bins/veg-local gen -G Cli` → regenerates CLI from CUE with clean `git diff` after committing or staging baseline check (confirm idempotent regen: second run produces no new file modifications).
   - `./bins/veg-local gen --diff3=false` and `--no-format` → exit non-zero (`unknown flag`), proving flags removed.
   - Check `git status` after runs — no unexpected generated/shadow modifications left behind.
4. **Ad-hoc (`veg gen adhoc`) using an existing repo template or small CUE value already in repo (avoid leaving scratch fixtures):**
   - `./bins/veg-local gen adhoc <input.cue> -T template.txt` to stdout: rendered output appears, is formatted (for a `.go` template verify gofmt-clean output even if template body is unformatted), and **no** `.veg/shadow` files are created or updated and pre-existing target file content is overwritten directly without merge conflict markers (verify `-T ...=existing.txt` or `-O` temp dir, then clean temp dir).
   - Data file mapping `-T :path=out.json` works and is encoded/formatted.
   - `veg gen -T ...` fails with unknown flag `template` (proving separation).
5. **Non-gen regression smokes:** `./bins/veg-local gen list`, `./bins/veg-local gen info`, `./bins/veg-local create --help` (and `datamodel list` / `agent list` if touched transitively — `create` compile/unit plus non-interactive `create` smoke if feasible).

---

## 7. Pitfalls checklist (from prior failed sessions)

- Never scan `os.Args` for flags; in this target design `--diff3` is removed entirely so no `Changed("diff3")` bit or `Diff3FlagSet` is needed at all.
- Never pass zero `GenOptions` flags that overwrite CUE `Diff3` to false: `DecodeFromCUE` now always calls `decodeDiff3()`, and nothing post-decode overwrites `UseDiff3` in `veg gen`.
- Never call `enrich.DecodeGenerators` a second time after `R.Enrich()` (`duplicate partial ...` from `Initialize()`).
- `Enrich()` replaces `R.Generators` with fresh instances; any post-filter or ad-hoc append must happen after `Enrich()`.
- Ad-hoc `AdhocGen` is built via `G.Initialize()`, not `DecodeFromCUE`, so explicitly setting `G.UseDiff3=false` and `f.FormattingDisabled=false` on it is the reliable way to guarantee "no diff, always format".
- Keep `enrich.GenOptions` free of run/write-time flags and free of `cmd/veg/flags` imports.
- Commit/push only if explicitly asked; verify hashes with `git log`.
