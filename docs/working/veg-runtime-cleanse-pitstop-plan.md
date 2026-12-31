# Veg runtime cleanse — superseding pitstop plan

Plan for completing the runtime cleanup on branch **`veg-runtime-cleanse`**, specifically the remaining **Enrich** unification and command migrations.

This plan is self-contained. All binding rules, code mechanics, file paths, statuses, and validation steps are written inline below. Companion evidence report (background and failure history only): [`veg-runtime-cleanse-pitstop-report.md`](./veg-runtime-cleanse-pitstop-report.md).

---

## 1. Target architecture and binding rules (complete, non-referential)

### 1.1 Goal
Core `pkg/runtime.Runtime` is the single owner of the application lifecycle: CUE load → node discovery → **one eager, unfiltered enrichment pass over all features** → shared services and subsystem runtimes (as selected by `Needs`). Commands and TUIs filter the already-enriched slices by flags/args/expressions **afterwards**.

### 1.2 Package and import rules
- `pkg/agent/runtime` (and its `handlers/...` subpackages) must **not** import `github.com/verdverm/veg/pkg/runtime`.
- `pkg/enrich` must **not** import `github.com/verdverm/veg/pkg/runtime` or `github.com/verdverm/veg/pkg/gen/cmd` (importing `pkg/gen/cmd` would create a cycle once `pkg/runtime` imports `pkg/enrich`), nor any `cmd/veg/cmd` packages. `pkg/runtime/deps_test.go` (`TestAgentRuntimeAndEnrichDAG`) already enforces this.
- `pkg/runtime` may import `pkg/enrich` and `pkg/agent/runtime`. `pkg/runtime` never imports `pkg/gen/cmd` or command packages.

### 1.3 The Enrich contract
1. **One method on core `Runtime`:** `func (R *Runtime) Enrich() error` — non-variadic, zero arguments. Delete `EnrichWith`. Do not make `Enrich` variadic (`Enrich(...enrich.Options)` is just `EnrichWith` renamed) and do not add a second top-level `Enrich` entry point.
2. **One pure pass in `pkg/enrich`:** `enrich.All(nodes []*veg.Node[any], opts enrich.Options) (*enrich.Result, error)` runs one unconditional sequence and returns `Result`. `R.Enrich()` calls `enrich.All` **once** and copies results onto core `Runtime` fields.
3. **No conditionals deciding whether a feature decodes:** remove from `enrich.Options` and `enrich.All`:
   - `SkipAgenticConfig bool`
   - `DecodeDatamodels bool`
   - `EnrichDatamodelValue bool`
   - pointer `Gen *GenOptions` used as an on/off toggle (use plain value `Gen GenOptions` on `Options` — `GenOptions` struct itself stays).
   - Remove the `enrichValue bool` parameter from `DecodeDatamodels` so it always enriches values.
4. **Deterministic pass order inside `enrich.All`:**
   1. Collect `agentics := Agentics(nodes)` (`node.Veg.Agentic.Root`); build `cfg := agentconfig.NewConfig()`; run `agentconfig.DecodeAgentics(cfg, agentics)` (strict errors preserved); run `agentconfig.PrepareTemplates(cfg, cwd)` with `cwd = opts.Cwd` (default `"."` if empty; `R.Enrich()` passes `R.WorkingDir`). Missing `.veg/embed` is a clean no-op. Store `cfg` in `Result.AgenticConfig`.
   2. Collect `envs := Envs(nodes)` (`node.Veg.Env.Root`) and `flows := Flows(nodes)` (`node.Veg.Flow.Root`, upgraded with `flow.NewFlow`). Collection only — there is no further CUE decode for env/flow at enrich time.
   3. Collect `dms := Datamodels(nodes)` using the exact structural rule `node.Veg.Datamodel.Root && node.Parent == nil` and initialize `dm.Snapshot` on upgraded `datamodel.Value`. Run `DecodeDatamodels(dms, opts.Value)` unconditionally on **all** collected datamodels (no `-D` filtering beforehand): for each `dm`, `dm.LoadHistory()` → `dm.CalcDiffs()` → `dm.EnrichValue()` → and if `root.Exists()`, `val := dm.Value.LookupPath(cue.ParsePath(dm.Veg.Label)); root = root.FillPath(cue.ParsePath(dm.Veg.Path), val)`. Preserve this exact `Label` lookup / `Path` fill pairing. Return updated `root` in `Result.Value`.
   4. Collect `gens := Generators(nodes, opts.RootModuleName)` (`node.Veg.Gen.Root`, fresh `gen.NewGenerator` instances — fresh `PartialsMap`/`TemplateMap` maps per instance). Run `DecodeGenerators(gens, rootVal, opts.Gen)` over that datamodel-filled root value: copy settings from `opts.Gen` onto each non-disabled `G`, then `G.DecodeFromCUE(rootVal)`.
5. **Decode exactly once — never twice on the same instances or over already-enriched state:**
   - `DecodeGenerators` is called **only** inside `enrich.All` (or by direct callers who never also call `R.Enrich()`). No command package may call `enrich.DecodeGenerators` or `enrich.DecodeDatamodels` after `R.Enrich()`.
   - Reason: `DecodeFromCUE` calls `G.Initialize()` which populates `G.PartialsMap` and `G.TemplateMap` without clearing them. A second decode on the same `G` pointers fails with `duplicate partial ...`. Fresh instances come from `enrich.Generators` on each `enrich.All` invocation.
6. **No pre-filtering before decode:** `-G` (generators), `-D` (datamodels), and agentic filters all run **after** `R.Enrich()` on `R.Generators`/`R.Datamodels`/`R.Agentics`. Do not filter before `LoadHistory`/`CalcDiffs` or before `DecodeGenerators`.
   - Consequences that are **explicitly accepted** (not bugs to "fix" with skip flags): an unselected broken generator can fail `Enrich`; `LoadHistory`/`CalcDiffs` run on unselected datamodels; non-gen entrypoints now decode agentics/templates, datamodels, and generators.
   - Only `G.Disabled` (per-generator metadata in `DecodeGenerators` / `RunGenerators`) remains as pre-existing generator-level behavior, not a CLI filter.
7. **Keep the five thin `EnrichX` wrappers in `pkg/runtime/`:** files `agentic.go`, `datamodel.go`, `env.go`, `flow.go`, `generator.go` and their methods `EnrichAgentic(agents []string, fn AgenticEnricher) error`, `EnrichDatamodels(...)`, `EnrichEnv(...)`, `EnrichFlows(...)`, `EnrichGenerators(...)` stay with their existing signatures, `XEnricher` callback loops, and `R.Stats.Add("enrich/...")` timings.
   - They delegate node collection to `pkg/enrich` collection helpers (`enrich.Agentics`, etc.) as they do today.
   - They are adapters for existing callers (`pkg/extension` uses `EnrichAgentic`), not the main `R.Enrich()` path and not a license to pre-filter inside `R.Enrich()`.
   - Do not delete them, do not invent zero-argument/collect-only replacements, and do not change `EnrichDatamodels` matching from its existing `matchRegexpName` (`regexp.MatchString` on `Metadata.Name`) to prefix matching.
8. **No `pkg/enrich` filter framework:** delete `pkg/enrich/filter.go` and `pkg/enrich/filter_test.go`. Pattern matching helpers needed by commands or by the retained `EnrichX` wrappers live outside `pkg/enrich` (command-local helpers; a private helper in `package runtime` for `flow.go`/`generator.go` wrappers).
9. **No `Reload`, no `Clear`, no `EnrichLoad`:** these must not exist on core or gen `Runtime`, not even renamed or under `Deprecated`. Gen watch mode stays disabled (PR-2 behavior: run once and print warning).
10. **Decouple `Enrich` from `Needs`:** `Needs` only controls side-effecting services and subsystem runtimes (`ContainerClient`, `Registry`, `DaggerEngine`, `Dagger`, `Database`, `Agent`, `Env`). It never toggles feature enrichment. `NewWithNeeds` runs:
    `New` → `R.Init(needs)` (infra prerequisites, `InitServices` when `Database` or `Agent`, `DaggerInit` when `Dagger`) → `R.Load()` → `R.Enrich()` → `R.InitAgent()` (when `needs.Agent`). Calls `R.Close()` on any failure.
11. **Back compat for agent consumers and TUI:**
    - `R.Agentics` and `R.AgentConfig()` populated by `Enrich()` (`commonStart` post-filters `R.Agentics`; old TUI `$preset` reads `R.Agentics`).
    - `R.Agent()` returns the single core-built `AR` (nil unless `Needs.Agent`); `commonStart` keeps its signature returning `(R, AR, matches, err)` so the old TUI continues receiving `(R, AR)`.
12. **`pkg/extension` scope:** compile upkeep only. Leave `pkg/extension/cmd.go` on its current `Load` → `InitServices` → `EnrichAgentic(nil, AgenticEnricher)` + local `DecodeAgentics`/`PrepareTemplates` flow. Do not migrate it to `R.Enrich()`, do not delete its no-op `AgenticEnricher` unless required for compilation.

---

## 2. Current baseline (already landed, keep)

- PR-1–PR-7 (`60b4fd0` through `8bfc11a`) are complete: `Needs` infra decomposition, idempotent `InitServices`/`DaggerInit`/`InitAgent`, `R.Close()` cleanup, `agentconfig.DecodeAgentics`/`PrepareTemplates` in `pkg/agent/config`, `aruntime.NewRuntime(Params)` with no `pkg/runtime` import, and `NewWithNeeds` running `New` → `Init` → `Load` → `Enrich` → `InitAgent` with `R.Close()` on failure. `gen` watch mode is already disabled (`gen.go` runs once and warns).
- `pkg/runtime/deps_test.go` contains `TestAgentRuntimeAndEnrichDAG` and `TestRuntimesDoNotDependOnTheCLI`. Keep them green.

### 2.1 Rejected `c2f5324` state currently on disk (REWORK / REPLACE)
Local `veg-runtime-cleanse` is at `0e89868` (docs-only commit on top of `c2f5324`), so `c2f5324`'s Go code is what is on disk:
- `enrich.Options` has all 4 toggles and `enrich.All` branches on them.
- Bare `R.Enrich()` calls `R.EnrichWith(enrich.Options{})` and **does not decode datamodels or generators**.
- `pkg/gen/cmd/load.go` has `EnrichLoad(fast bool)`, pre-filters `-G` before decoding, and calls `enrich.DecodeGenerators` directly on the selected subset outside `enrich.All`.
- `datamodel/cmd` pre-filters `-D` then calls `enrich.DecodeDatamodels(..., false)`; `cuecmd` calls `EnrichWith(SkipAgenticConfig:true)` then separate `enrich.DecodeDatamodels(..., false)`.
- `env/cmd`, `datamodel/cmd`, and `cuecmd` pass `SkipAgenticConfig: true` (`flow/cmd` also does, out of scope except compile-only upkeep per §7.6).

### 2.2 Deferred work (do NOT do in this slice)
- Narrowing `commonStart` `Needs.Agent` for `agent list`/`serve`/`bulk`/`eval` subcommands: optional later cleanup, leave alone now unless a test forces it.
- New TUI real session adapter, prompt submit/streaming/page disposal (old PR-8/PR-9): NOT STARTED, deferred.
- Service wrapper registries (`pkg/runtime/services/<name>`), retiring global `environ.Client()`, general flags DI, `veg server`, and migrating `pkg/extension` to `R.Enrich()`: DEFERRED.
- Future hot config reload: must be a fresh `Load`+`Enrich` snapshot swap, never `Reload`/`Clear` — not implemented here.

---

## 3. Baseline

Implement on the current `veg-runtime-cleanse` checkout (`0e89868`) as a forward change. Verify `go build ./pkg/... ./cmd/...` passes before editing.

---

## 4. Target `pkg/enrich` (exact file-by-file spec)

### 4.1 `pkg/enrich/enrich.go`
- Keep package doc and the existing five collection helpers **unchanged**:
  - `Agentics(nodes)` — `node.Veg.Agentic.Root` → `&agent.Agentic{Node: node}`.
  - `Envs(nodes)` — `node.Veg.Env.Root` → `&env.Env{Node: node}`.
  - `Flows(nodes)` — `node.Veg.Flow.Root` → `veg.Upgrade` with `flow.NewFlow(n)`, sets `f.Node = u`.
  - `Datamodels(nodes)` — `node.Veg.Datamodel.Root && node.Parent == nil`, `veg.Upgrade` initializing `v.Snapshot = new(datamodel.Snapshot)`.
  - `Generators(nodes, rootModuleName)` — `node.Veg.Gen.Root` → `veg.Upgrade` with `gen.NewGenerator(n)`, sets `v.RootModuleName = rootModuleName`.
- Replace `Options` with:
  ```go
  type Options struct {
      Cwd            string
      RootModuleName string
      Value          cue.Value
      Gen            GenOptions // plain value struct; never nil / never an on-off toggle
  }
  ```
  No `bool` fields for decode toggles.
- `Result` keeps: `Agentics`, `AgenticConfig *agentconfig.Config`, `Envs`, `Flows`, `Datamodels`, `Generators`, `Value cue.Value`, and `Timings map[string]time.Duration` keyed by `"enrich/agent"`, `"enrich/env"`, `"enrich/flow"`, `"enrich/data"`, `"enrich/gen"` so core `R.Enrich()` can record `R.Stats`.
- `All(nodes, opts)` body — unconditional, sequential, with `time.Now()` captured per stage to populate `Result` timings:
  1. `agentics := Agentics(nodes)`; `cfg := agentconfig.NewConfig()`; `agentconfig.DecodeAgentics(cfg, agentics)`; `cwd := opts.Cwd` (default `"."`); `agentconfig.PrepareTemplates(cfg, cwd)`. Any error returns `nil, err`.
  2. `envs := Envs(nodes)`, `flows := Flows(nodes)`.
  3. `dms := Datamodels(nodes)`; `rootVal, err := DecodeDatamodels(dms, opts.Value)` (returns error if any dm fails history/diffs/value/fill).
  4. `gens := Generators(nodes, opts.RootModuleName)`; `gens, err = DecodeGenerators(gens, rootVal, opts.Gen)`.
  - Populate `Result{Agentics: agentics, AgenticConfig: cfg, Envs: envs, Flows: flows, Datamodels: dms, Generators: gens, Value: rootVal, ...timings}`.
  - Set `opts.Gen.RootModuleName = opts.RootModuleName` inside `All` when empty so `Generators` and `DecodeGenerators` agree. Datamodel fill is guarded by `root.Exists()` inside `DecodeDatamodels`.

### 4.2 `pkg/enrich/datamodel.go`
Change signature to `func DecodeDatamodels(dms []*datamodel.Datamodel, root cue.Value) (cue.Value, error)` — remove `enrichValue bool`:
```go
for _, dm := range dms {
    if err := dm.LoadHistory(); err != nil { return root, err }
    if err := dm.CalcDiffs(); err != nil { return root, err }
    if err := dm.EnrichValue(); err != nil { return root, err }
    if root.Exists() {
        val := dm.Value.LookupPath(cue.ParsePath(dm.Veg.Label))
        root = root.FillPath(cue.ParsePath(dm.Veg.Path), val)
    }
}
return root, nil
```

### 4.3 `pkg/enrich/generator.go`
Keep `GenOptions` struct (10 fields: `Verbosity`, `Diff3`, `Diff3FlagSet`, `NoFormat`, `RootModuleName`, `CueModuleRoot`, `CueExtractDir`, `WorkingDir`, `CwdToRoot`, `DepMapping`) and `DecodeGenerators(gens, root, opts)` logic as they are.
- Core `R.Enrich()` passes `Diff3FlagSet: false` in `opts.Gen` so `decodeDiff3()` decodes `Diff3` from CUE (schema default `*true` in `schemas/gen/generator.cue`) rather than forcing `UseDiff3=false` via zero values. Core has no gen flagpole; CUE `Diff3` governs during pure `Enrich`, and gen/create command layers apply explicit CLI overrides post-decode before running (§6). `opts.Gen.Diff3` is ignored by `DecodeFromCUE` when `Diff3FlagSet=false` (`decode.go:95`).

### 4.4 Filter files
Delete `pkg/enrich/filter.go` and `pkg/enrich/filter_test.go`. Remove `TestAllSkipAgenticConfig` along with them. If unit-testing `enrich.All`, write a new focused `enrich_test.go` with no pattern-filter tests (note: `enrich.All` requires real CUE nodes/generators with schema defaults — keep unit tests small or test `DecodeDatamodels`/filter-free pure helpers rather than brittle synthetic nodes missing `Out`/`Templates`).

---

## 5. Core `Runtime` changes (`pkg/runtime`)

### 5.1 `pkg/runtime/services.go` (`Enrich`, `EnrichWith` removal, `NewWithNeeds`, `InitAgent`)
Delete `EnrichWith` and the now-unused `"cuelang.org/go/cue"` import. Implement:
```go
func (R *Runtime) Enrich() error {
    rootModule := ""
    if len(R.BuildInstances) > 0 {
        rootModule = R.BuildInstances[0].Module
    }
    res, err := enrich.All(R.Nodes, enrich.Options{
        Cwd:            R.WorkingDir,
        RootModuleName: rootModule,
        Value:          R.Value,
        Gen: enrich.GenOptions{
            Verbosity:      R.Flags.Verbosity,
            RootModuleName: rootModule,
            CueModuleRoot:  R.CueModuleRoot,
            CueExtractDir:  R.CueExtractDir,
            WorkingDir:     R.WorkingDir,
            CwdToRoot:      R.CwdToRoot,
            DepMapping:     R.DepMapping,
            Diff3FlagSet:   false, // let CUE Diff3 value (default true) decide in pure Enrich
        },
    })
    if err != nil {
        return err
    }
    R.Agentics = res.Agentics
    R.agenticConfig = res.AgenticConfig
    R.Envs = res.Envs
    R.Workflows = res.Flows
    R.Datamodels = res.Datamodels
    R.Generators = res.Generators
    if res.Value.Exists() {
        R.Value = res.Value
    }
    for k, d := range res.Timings {
        R.Stats.Add(k, d)
    }
    return nil
}
```
- Keep `NewWithNeeds` pipeline order as-is (`Init` → `Load` → `Enrich` → `InitAgent` when `needs.Agent`).
- `InitAgent` fallback (`if cfg == nil { R.Enrich() }`): keep the guard (`Enrich()` always populates `agenticConfig` on success). Keep `Init(needs)` semantics unchanged (`commonStart` passes `Dagger: needAgent` explicitly).

### 5.2 Retained `EnrichX` wrappers and `filter.go` removal fallout
- Leave `pkg/runtime/agentic.go`, `datamodel.go`, `env.go` function bodies and `matchRegexpName` untouched.
- Replace `enrich.FilterNames` in `pkg/runtime/flow.go` and `pkg/runtime/generator.go` with an unexported generic `filterNames[T any](items []T, nameFn func(T) string, patterns []string) []T` in `package runtime` that ports the exact `KeepPattern`/`FilterNames` logic from `pkg/enrich/filter.go` before deleting that file (`/re/` passed with slashes to `regexp.MatchString`, `*glob*` via `zglob.Match`, else prefix). Use the same ported matcher in `pkg/gen/cmd`'s `-G` post-filter so CLI matching stays identical.
- Update the five `XEnricher` wrappers so they do not import `pkg/enrich` for filtering (collection import `enrich.Agentics` etc. stays fine).

### 5.3 `pkg/runtime/deps_test.go`
Already has `TestAgentRuntimeAndEnrichDAG`. Verify it still passes; no new test plumbing needed.

---

## 6. Generator flags and diff3 resolution without touching `Enrich()` signature

Diff3 must remain fully functional and user-configurable (CLI `--diff3` and CUE `Diff3` both respected; shadow/diff3 merging never silently bypassed).

This section resolves the hardest technical trap that sank prior attempts. Follow it precisely and add the unit tests in §8.

### 6.1 Facts governing the design
- `G.UseDiff3` and `G.NoFormat` are **not used by `DecodeFromCUE` or `Initialize()`** (except `decodeDiff3()` setting `UseDiff3` from CUE when `!G.Diff3FlagSet`). They are read at `LoadShadow`/`GenerateFiles`/`Write`/`Render` time. Therefore setting them on `R.Generators` **after** `R.Enrich()` and **before** `RunGenerators()` is 100% mechanically sound and requires **no second decode**.
- Directory/module fields (`RootModuleName`, `CueModuleRoot`, `CueExtractDir`, `WorkingDir`, `CwdToRoot`, `DepMapping`, `Verbosity`) **are** used during `Initialize()` inside `DecodeFromCUE` — and all of them are passed into `enrich.All` from core `R` in §5.1. So `DecodeFromCUE` receives every decode-time field it needs inside `R.Enrich()`.
- Subgenerators: `RunGenerator` (`pkg/gen/cmd/runtime.go:115`) and `write.go:104` already copy `sg.UseDiff3 = G.UseDiff3` to subgenerators at run/write time. If applying `NoFormat` or `UseDiff3` post-decode, also recurse into `G.Generators` (subgens map) to keep subgen flags consistent (`NoFormat` is not propagated by `RunGenerator` today — check `write.go:30` which reads `G.NoFormat` on each generator in recursion; setting `UseDiff3` and `NoFormat` on top-level and subgen `G` values in one small helper in `pkg/gen/cmd` is safe and idempotent).

### 6.2 Exact diff3 default rule and its placement
Legacy `runGen` rule (`pkg/gen/cmd/gen.go`) preserved verbatim (`os.Args` strings stay `"--diff3"` or `"-D"` — the pre-existing `-D` vs `-3` quirk is unchanged):
- `hasDiff3Flag` = whether `os.Args` contains `"--diff3"` or `"-D"`.
- If `len(R.GenFlags.Template) == 0`:
  - if `!hasDiff3Flag` → `R.GenFlags.Diff3 = true`;
  - `R.Diff3FlagSet = hasDiff3Flag`.

Move this computation into a method `ResolveGenDiff3Defaults()` on `pkg/gen/cmd.Runtime` and call it **in `prepRuntime` before `R.Load()`/`R.Enrich()`** (and remove the duplicated late mutation from `runGen` so `runGen` only executes `genOnce()` + watch-disabled warning). Calling it early guarantees `R.GenFlags.Diff3` and `R.Diff3FlagSet` are already resolved when any generator flag application runs.

### 6.3 Applying flags to decoded generators (post-`Enrich`, pre-run — zero extra decode)
Add an exported method in `pkg/gen/cmd` (in `load.go` or `runtime.go`):
```go
func (R *Runtime) ApplyGeneratorFlags() {
    for _, G := range R.Generators {
        R.applyGeneratorFlagsTo(G)
    }
}

func (R *Runtime) applyGeneratorFlagsTo(G *gen.Generator) {
    // body per precedence rules below, recursing into G.Generators
}
```
Match legacy `EnrichGeneratorBuilder` + `DecodeFromCUE` precedence cleanly:
- If `R.Diff3FlagSet` (user explicitly passed `--diff3`/`-D` for `gen`): set `G.Diff3FlagSet = true` and `G.UseDiff3 = R.GenFlags.Diff3` on `G`.
- If `!R.Diff3FlagSet`: leave `G.UseDiff3` and `G.Diff3FlagSet` as decoded from CUE by `Enrich()` — legacy non-flag runs let CUE `Diff3` (default `true`) decide via `decodeDiff3()`.
- `G.NoFormat = R.GenFlags.NoFormat` (and propagate to subgens) — `NoFormat` is pure run-time config, never affects `DecodeFromCUE`.
- Document the exact precedence in 3 lines of code comments and add a unit test asserting: (a) default non-flag run yields `UseDiff3 == true` on schema-default generators, (b) explicit `--diff3` sets `UseDiff3=true`/`Diff3FlagSet=true`, (c) explicit negative diff3 (e.g., CUE `Diff3: false` with no flag, and flag override when `Diff3FlagSet=true`) sets `UseDiff3=false`. This makes it impossible for `UseDiff3=false` everywhere to pass unnoticed.
- `SelectGenerators()` order vs `ApplyGeneratorFlags()`: run `ApplyGeneratorFlags()` on selected generators after `SelectGenerators()` just before running. For `create`, apply to selected generators after final `R.Enrich()` and before `RunGenerators`.

---

## 7. Command migrations — exact target per file

### 7.1 `pkg/gen/cmd/load.go` (full rewrite — ~45 lines)
Delete `EnrichLoad`, `localEnrich`, and `genOptionsValue` completely. File should contain only:
- `SelectGenerators()`: post-filters `R.Generators` by `R.GenFlags.Generator` using local unexported `filterNames`/`matchPattern` (ported verbatim from `pkg/enrich/filter.go`'s `KeepPattern` logic so `-G` matching is unchanged). Adhoc omission: if `len(R.GenFlags.Template) > 0 && len(R.GenFlags.Generator) == 0`, set `R.Generators = nil` (omitting all project generators before `CreateAdhocGenerator` adds `AdhocGen`). Assign the filtered slice to `R.Generators`.
- Drop `Initialize()` and call `R.CreateAdhocGenerator()` directly from `prepRuntime`.

### 7.2 `pkg/gen/cmd/runtime.go` (`prepRuntime`)
Sequence:
1. `r, err := runtime.New(args, rflags)`; `R := NewGenRuntime(r, gflags)`.
2. Call `R.ResolveGenDiff3Defaults()` (moved early per §6.2).
3. `R.Load()` (if error: `cuetils.PrintCueError(err)` and return `R, fmt.Errorf("while loading generators: %w", err)` — wrapping original error instead of dropping cause is fine, keep behavior).
4. `R.Enrich()` (single pass; error → print CUE error and return `while loading generators` / wrapped err).
5. `R.SelectGenerators()` → `R.CreateAdhocGenerator()`.
6. `R.ApplyGeneratorFlags()` on selected generators (and on `AdhocGen` as well, so `UseDiff3` and `NoFormat` flags apply uniformly).
7. Keep `if len(R.Generators) == 0 { return R, fmt.Errorf("no generators found") }` **after** `CreateAdhocGenerator()`, so `-T` adhoc runs with `AdhocGen` in `R.Generators` pass the check.
- Verify callers of `prepRuntime`: `pkg/gen/cmd/run.go` (`run`), `list.go` (`List`), `info.go` (`Info`). `List` and `Info` now also run full `Enrich()` decode — intended under unified Enrich. In `run.go`, `PreFlow` loop runs on decoded `R.Generators` between `prepRuntime` and `runGen` (uses `G.CueValue` `PreFlow` lookups) — unchanged.
- `pkg/gen/cmd/gen.go` `runGen`: delete the `os.Args` diff3-default block at top (now in `ResolveGenDiff3Defaults` called pre-`Enrich`), leaving `err = R.genOnce()`, watch-disabled warning, return `nil`.

### 7.3 `pkg/create/create.go` (one `Load`, one `Enrich`, fresh `In`)
In `Create(...)` (around line 180–203) and `runCreator` (around line 345–355):
1. Expose two exported methods on `pkg/gen/cmd.Runtime` and use them consistently everywhere:
   - `ResolveGenDiff3Defaults()` — runs the `os.Args` diff3 default rule from §6.2 once and sets `R.GenFlags.Diff3` and `R.Diff3FlagSet`.
   - `ApplyGeneratorFlags()` — applies `UseDiff3` (per the `Diff3FlagSet` precedence in §6.3) and `NoFormat` onto `R.Generators` (recursing into subgens) without re-decoding.
   Replace `R.EnrichLoad(false)` in `Create` with:
   - `R.Load()` (returns error).
   - Pure collection + pre-selection of creators for input prompting, **without decoding**: `gens := enrich.Generators(R.Nodes, rootModule)` (import `github.com/verdverm/veg/pkg/enrich`; collection-only — fresh structs with `CueValue = node.Value`, no `Initialize`/`DecodeFromCUE`). Assign `R.Generators = gens` and call `R.SelectGenerators()` to post-filter by `-G` (`R.GenFlags.Generator`). Before `handleGeneratorCreate`, set `G.Verbosity = R.Flags.Verbosity` and `G.CueValue = R.Value.LookupPath(cue.ParsePath(G.Veg.Path))` (`gen.NewGenerator` does not set `Verbosity` and defaults `CueValue` to `node.Value`).
   - Run `runCreator(R, cmdflags, extra, inputs)` where `runCreator` performs the existing loop over `R.Generators` calling `handleGeneratorCreate(G, ...)` and `R.Value = R.Value.FillPath(cue.ParsePath(G.Veg.Path), G.CueValue)` — **then instead of `R.EnrichLoad(true)`, `runCreator` calls:**
     a. `R.Enrich()` (the **one** full `Enrich` for the whole `create` command — decodes fresh generator instances over the prompt/input-filled `R.Value`).
     b. `R.SelectGenerators()` again to re-apply `-G` post-filter on the newly rebuilt `R.Generators` (mandatory: `Enrich()` replaces `R.Generators` with all project generators).
     c. `R.ApplyGeneratorFlags()` to set `UseDiff3`/`NoFormat`.
     d. Existing `RunGenerators` / `WriteOutput` / `PostFlow` / `After` logic unchanged.
2. Resulting call counts for `create`: `Load` ×1, `Enrich` ×1, `DecodeFromCUE` per generator ×1. `handleGeneratorCreate` reads only `G.CueValue` CUE paths (`Create.Args`, `Create.PreFlow`, `Create.Message.Before`, `Create.Input`) plus `G.Name`/`G.Veg.Path`/`G.Verbosity` — no `DecodeFromCUE`-only fields.
3. Add or run a `create` test verifying prompt/input answer lands in rendered output via `In` (non-interactive `path=value` flags fill `Create.Input` and skip survey prompt for answered fields).

### 7.4 `pkg/datamodel/cmd/run.go`
- Replace `R.EnrichWith(enrich.Options{SkipAgenticConfig: true})` + `filterDatamodels` + `enrich.DecodeDatamodels(...)` with:
  ```go
  if err = R.Enrich(); err != nil { return err }
  R.Datamodels = filterDatamodels(R.Datamodels, dflags.Datamodels)
  ```
- Keep local `filterDatamodels` (`regexp.MatchString` on `dm.Veg.Metadata.Name`) in `package cmd` (`pkg/datamodel/cmd/run.go`), removing its stale comment about preserving pre-history filtering (update comment to note it post-filters enriched datamodels). Remove unused `github.com/verdverm/veg/pkg/enrich` import. Keep `defer R.Close()`.

### 7.5 `pkg/cuecmd/common.go`
- `makeRuntime`: `R.Load()` → `R.Enrich()`, return `R`. Delete the `EnrichWith` and separate `enrich.DecodeDatamodels` calls and remove unused `pkg/enrich` import.

### 7.6 `pkg/flow/cmd` — out of scope (compile-only if forced)
Leave `pkg/flow/cmd` and all `veg flow` behavior out of this slice — do not migrate it, change its filters, or run flow smoke commands. Because this slice deletes `R.EnrichWith` and `enrich.FilterNames`, apply the minimum compile-only edits needed in `pkg/flow/cmd/runtime.go` so `go build ./pkg/... ./cmd/...` succeeds (call `R.Enrich()` in place of `R.EnrichWith(...)` and use a local copy of the existing pattern helper for `R.Workflows`), changing no other flow logic or flags.

### 7.7 `pkg/env/cmd/runtime.go`
- `prepRuntime`: `r.Load()` → `r.Enrich()`. Remove `pkg/enrich` import if no longer used in that file. (`commonStart` already post-filters envs via `matchValRegexp`.)

### 7.8 Files explicitly left untouched
- `pkg/extension/cmd.go` — keep on `EnrichAgentic` wrapper + local decode; only touch if compilation breaks (it won't).
- `pkg/agent/cmd/runtime.go` — keep `commonStart`/`prepRuntime` as-is (already on `NewWithNeeds`); leave no-op `AgenticEnricher` alone.
- `pkg/runtime/{agentic,datamodel,env,flow,generator}.go` — keep (only update `FilterNames` references in `flow.go`/`generator.go` to local `package runtime` helper per §5.2).
- Do not touch generated `cmd/veg/cmd` or `cmd/veg/flags` files, or `design/` — no Cobra signature changes are required.

---

## 8. Tests and validation (mandatory gates before reporting done)

### 8.1 Required verification standard
`go build`, unit tests, and `veg env sync veg-cli-local` only prove compilation. `gen list` only prints a table, and piping `gen` hides its exit code and subset behavior. Behavior is verified by §8.2–§8.4 below.

### 8.2 Unit and DAG tests to run/add
- Format all touched Go files with `gofmt`.
- `go build ./pkg/... ./cmd/...`
- `go test ./pkg/enrich ./pkg/runtime ./pkg/gen/cmd ./pkg/datamodel/... ./pkg/cuecmd ./pkg/env/cmd ./pkg/create ./pkg/agent/config ./pkg/agent/runtime`
- Required new assertions:
  1. In `pkg/runtime` (or `pkg/gen/cmd` test): after decoding generators with core `R.Enrich()` options (`Diff3FlagSet: false`), schema-default generators have `G.UseDiff3 == true` (CUE `Diff3` default `*true`) and after `ApplyGeneratorFlags` they still have `UseDiff3 == true`; with explicit `Diff3FlagSet: true, Diff3: false` the value is `false`.
  2. Test that `create` input filling before `R.Enrich()` produces generators whose decoded `G.In` contains the filled input value (proving `decodeIn` ran over filled `R.Value` and no stale `In` remains) and that `R.Generators` selected by `-G` is filtered after `Enrich`.
  3. Run `go test ./pkg/runtime -run 'TestAgentRuntimeAndEnrichDAG|TestRuntimesDoNotDependOnTheCLI'` to verify import DAG.

### 8.3 Build fresh binary
Run `veg env sync veg-cli-local` and `veg env export veg-cli-local` (exports `./bins/veg-local` locally), or `go build -o ./bins/veg-local ./cmd/veg`. Always run `./bins/veg-local` by explicit relative path so a stale global `veg` is never tested.

### 8.4 Real CLI checks (against existing repo inputs — no ad-hoc scratch fixtures)
1. **`veg gen` end-to-end:** run `./bins/veg-local gen` with **no extra flags and no pipes** from `/work`. Confirm exit 0, `.veg/shadow/` updates with diff3 merging engaged, and explicit `--diff3` / CUE `Diff3: false` take effect (compare a known shadow divergence such as `go.mod` `go 1.27.4` vs `.veg/shadow/cli/go.mod` `go 1.27`, plus `UseDiff3` unit tests and shadow write stats rather than only `NumSame`). Check `git status`/`git diff` afterwards so generated files are not left unexpectedly modified.
2. **Non-gen command smokes** with `./bins/veg-local`:
   - `./bins/veg-local datamodel list`
   - `./bins/veg-local gen list` and `./bins/veg-local gen -G cli`
   - `./bins/veg-local env list` and `./bins/veg-local agent list` (checks `NewWithNeeds` eager `Enrich` latency and that repo `.veg` generators decode cleanly)
   - A `cuecmd` command (`eval`/`export`/`vet`) confirming `Enrich` + datamodel `FillPath` into `R.Value` introduces no CUE errors.
3. **`create` check:** run an existing repo creator non-interactively with `path=value` inputs into a temporary output dir (removed afterwards), verifying filled inputs reach rendered output with one `Load` and one `Enrich`.

---

## 9. Done-when checklist

- [ ] Baseline compiles (`go build ./pkg/... ./cmd/...`) before changes.
- [ ] `R.Enrich` is non-variadic `func (R *Runtime) Enrich() error`; zero occurrences of `EnrichWith`, `EnrichLoad`, `SkipAgenticConfig`, `EnrichDatamodelValue`, `Reload`, `Clear` on runtimes, or `enrich.FilterNames`/`enrich.KeepPattern` anywhere under `pkg/` (the compile-only `flow/cmd` replacement uses a local helper, not `enrich.FilterNames`).
- [ ] `pkg/enrich` contains pure collection helpers, unconditional `All`, two-arg `DecodeDatamodels` with unconditional `EnrichValue`/`FillPath`, `GenOptions` + `DecodeGenerators`, and **no** `filter.go`/`filter_test.go`. Import DAG tests pass.
- [ ] All five `EnrichX` wrapper files and original method signatures exist in `pkg/runtime`, with `R.Stats` keys, callbacks, and `pkg/extension` untouched and compiling.
- [ ] Every migrated command (`gen`, `create`, `datamodel`, `cuecmd`, `env`) runs `Load` → `Enrich()` → local post-filter, with no direct calls to `enrich.DecodeGenerators` or `enrich.DecodeDatamodels` after `R.Enrich()`. `pkg/flow/cmd` receives compile-only edits at most; `veg flow` behavior is untouched.
- [ ] `gen` diff3 defaults resolved before flag application; `create` fills prompt/input CUE values before its single `Enrich()` so decoded `G.In`/`Out` are fresh.
- [ ] `gofmt` clean, `veg env sync veg-cli-local` passes, focused unit/DAG tests pass (including `UseDiff3` and `create` `G.In` freshness assertions).
- [ ] Real fresh-binary `./bins/veg-local gen` (no flags, no pipes) and non-gen command smokes execute cleanly, with diff3 functional and user-configurable.
- [ ] No PR-8/PR-9 TUI work, no `pkg/extension` showcase migration, no `Reload`/`Clear` restoration, and no unrelated drive-by edits.
