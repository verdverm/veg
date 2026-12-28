# Veg runtime cleanse — superseding pitstop plan

Plan for completing the runtime cleanup on branch **`veg-runtime-cleanse`**, specifically the remaining **Enrich** unification and command migrations.

This plan is **self-contained and supersedes all earlier runtime plan documents** (plan A and plan B, which the owner intends to delete). It does not reference or depend on those documents for any rule, option, or step. All binding rules, code mechanics, file paths, statuses, and validation steps are written inline below.

Companion evidence report: [`veg-runtime-cleanse-pitstop-report.md`](./veg-runtime-cleanse-pitstop-report.md) (background and failure history only — every rule needed to implement is stated here in full).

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
6. **No pre-filtering before decode:** `-G` (generators), `-D` (datamodels), `-F`/`@name` (flows), and agentic filters all run **after** `R.Enrich()` on `R.Generators`/`R.Datamodels`/`R.Workflows`/`R.Agentics`. Do not filter before `LoadHistory`/`CalcDiffs` or before `DecodeGenerators`.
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

## 2. Current status of every work item

### 2.1 Commits landed on `veg-runtime-cleanse` and good to keep
| Commit | Item | Status |
| --- | --- | --- |
| `60b4fd0` | PR-1 — vet fixes and dead-code hygiene | DONE |
| `fbf61d0` | `hr` → `vr` rename; dead commented-out `pkg/runtime/chat.go` deleted | DONE |
| `a14713b` | PR-2 — gen watch/reload loop disabled (`gen.go` runs `genOnce()` and warns `gen watch mode is temporarily disabled; ran once and exiting` on watch flags) | DONE |
| `e86bfc9` | PR-3 — `handlers/common` and `handlers/ws` dropped `pkg/runtime`; `SessionChat(ctx, cr, p)` and `SetupHandlers(ar)`; WS/API startup disabled | DONE |
| `25c396c` | PR-4 — decomposed `Needs` infra flags, `pkg/infra` helpers, idempotent `InitServices` (`dbMu`) and `DaggerInit` (`daggerMu`, host resolved from `VEG_EXPERIMENTAL_DAGGER_RUNNER_HOST` defaulting to `container://veg-dagger-engine` and exported as `_EXPERIMENTAL_DAGGER_RUNNER_HOST` with `dagclient.WithRunnerHost`), `R.Close()` closing `AR`, Dagger conn, `sql.DB`, and gorm log file | DONE |
| `ff60864` | PR-5 — `agentconfig.DecodeAgentics` and `agentconfig.PrepareTemplates(cfg, cwd)` moved to `pkg/agent/config` (missing `.veg/embed` succeeds; strict unknown/retired-kind errors retained) | DONE |
| `a200aea` | PR-6 — `aruntime.NewRuntime(Params{...})` plain params; `pkg/agent/runtime` free of `pkg/runtime`; `BackfillAgentic` deleted into `SetupModels`, `SetupTokenizer`, `StartModelInfoFetch`; shared Dagger environ over core `R.DAG`; queue halts on prompt failure/claim error without auto-resume or startup cross-process recovery | DONE |
| `c8717f0` | Fix agent prompt hangs on runner errors and stalled Dagger batches | DONE |
| `8bfc11a` | PR-7 lifecycle core — `NewWithNeeds` pipeline (`Init` → `Load` → `Enrich` → `InitAgent` + `Close` on error), idempotent `InitAgent` with `ar.Close()` cleanup on setup error, `Cwd: R.WorkingDir` passed to `PrepareTemplates`, `agent/cmd` `prepRuntime` using `NewWithNeeds` | DONE (baseline; keep) |

`pkg/runtime/deps_test.go` already contains `TestAgentRuntimeAndEnrichDAG` (verifies `pkg/agent/runtime/...` and `pkg/enrich` never transitively import `pkg/runtime` or `cmd/veg` except exact `cmd/veg/flags`) — already in tree, keep green.

### 2.2 Partially landed / rejected state on branch right now
- Branch `veg-runtime-cleanse` and `origin/veg-runtime-cleanse` both point at `c2f5324` (the rejected intermediate Enrich commit). Commit `10fd6d0` (which deleted the `EnrichX` wrappers) is **not** on any branch — unreachable.
- `c2f5324` must be treated as **REWORK / REPLACE**, not as a foundation to keep patching piecemeal without removing its toggles:
  - `enrich.Options` has all 4 toggle mechanisms and `enrich.All` branches on them.
  - Bare `R.Enrich()` delegates to `R.EnrichWith(enrich.Options{})` and therefore **does not decode datamodels or generators at all**.
  - `pkg/gen/cmd/load.go` has `EnrichLoad(fast bool)` (the renamed `Reload`), pre-filters `-G` before `DecodeGenerators`, and decodes only the selected subset via a direct `enrich.DecodeGenerators` call outside `enrich.All`.
  - `datamodel/cmd` pre-filters `-D` then calls `enrich.DecodeDatamodels(..., false)` separately; `cuecmd` calls `EnrichWith(SkipAgenticConfig:true)` then separate `enrich.DecodeDatamodels(..., false)`.
  - `env/cmd`, `flow/cmd`, `datamodel/cmd`, `cuecmd` all pass `SkipAgenticConfig: true`.

### 2.3 Explicitly discarded work (do not reuse patches from)
- `10fd6d0` (deleted `EnrichX` wrappers, variadic `R.Enrich(opts...)`, rewired `pkg/extension`): discarded wholesale.
- Three uncommitted session attempts from `f9d56d81`, `174aab9d`, and `7ab5282a`: all discarded by owner and never committed. Do not apply patches or cherry-pick from them; implement directly from §3–§6 of this plan.

### 2.4 Deferred work (do NOT do in this slice)
- Narrowing `commonStart` `Needs.Agent` for `agent list`/`serve`/`bulk`/`eval` subcommands: optional later cleanup, leave alone now unless a test forces it.
- New TUI real session adapter, prompt submit/streaming/page disposal (old PR-8/PR-9): NOT STARTED, deferred.
- Service wrapper registries (`pkg/runtime/services/<name>`), retiring global `environ.Client()`, general flags DI, `veg server`, and migrating `pkg/extension` to `R.Enrich()`: DEFERRED.
- Future hot config reload: must be a fresh `Load`+`Enrich` snapshot swap, never `Reload`/`Clear` — not implemented here.

---

## 3. Step 0 — Git baseline cleanup (do first, cleanly)

The owner previously decided to discard `c2f5324` (and `10fd6d0`) back to `8bfc11a`, but that reset was never executed and branch/origin still sit at `c2f5324`.

- Confirm branch state first: `git status` and `git rev-parse veg-runtime-cleanse origin/veg-runtime-cleanse`. Do not touch `feat/agent-session-export` commits or unrelated dirty files in the current working tree (`TASKS.md`, `.gitignore`, `.veg/policy.cue`, `.sessions/`).
- Recommended: work on `veg-runtime-cleanse` reset to `8bfc11a` (`git checkout veg-runtime-cleanse && git reset --hard 8bfc11a`; only update remote history with owner approval using `git push --force-with-lease`). Note: resetting to `8bfc11a` restores `pkg/gen/cmd/enrich.go`, `pkg/runtime/common.go`, and pre-`c2f5324` `Reload` in `pkg/gen/cmd/load.go` and `pkg/create/create.go` — §4–§6 below then specify the **exact target file contents** so none of the reset code remains in the final tree.
- Alternative (no history rewrite): make a forward cleanup commit on `c2f5324` — the final target state specified in §4–§6 is **identical** under either route.
- Sanity check after baseline prep: run `go build ./pkg/... ./cmd/...` before editing to confirm starting tree compiles.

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
- `Result` keeps: `Agentics`, `AgenticConfig *agentconfig.Config`, `Envs`, `Flows`, `Datamodels`, `Generators`, and `Value cue.Value`. Add `Stats map[string]time.Duration` (or five duration fields — pick `Timings struct{ Agent, Env, Flow, Data, Gen time.Duration }` or `Stats map[string]time.Duration` keyed by the five `enrich/...` names; simplest is a small `Timings` map `map[string]time.Duration` populated with the exact five keys `"enrich/agent"`, `"enrich/env"`, `"enrich/flow"`, `"enrich/data"`, `"enrich/gen"`) so core `R.Enrich()` can record `R.Stats`.
- `All(nodes, opts)` body — unconditional, sequential, with `time.Now()` captured per stage to populate `Result` timings:
  1. `agentics := Agentics(nodes)`; `cfg := agentconfig.NewConfig()`; `agentconfig.DecodeAgentics(cfg, agentics)`; `cwd := opts.Cwd` (default `"."`); `agentconfig.PrepareTemplates(cfg, cwd)`. Any error returns `nil, err`.
  2. `envs := Envs(nodes)`, `flows := Flows(nodes)`.
  3. `dms := Datamodels(nodes)`; `rootVal, err := DecodeDatamodels(dms, opts.Value)` (returns error if any dm fails history/diffs/value/fill).
  4. `gens := Generators(nodes, opts.RootModuleName)`; `gens, err = DecodeGenerators(gens, rootVal, opts.Gen)`.
  - Populate `Result{Agentics: agentics, AgenticConfig: cfg, Envs: envs, Flows: flows, Datamodels: dms, Generators: gens, Value: rootVal, ...timings}`.
  - Note `RootModuleName` consistency: `Generators` takes `opts.RootModuleName`; ensure `opts.Gen.RootModuleName` matches it (or in `All` set `opts.Gen.RootModuleName = opts.RootModuleName` when empty so `DecodeGenerators` and `Generators` agree). If `opts.Value` is zero/empty (`(cue.Value{}).Exists() == false`), skip or guard fill gracefully — `R.Enrich()` always passes a loaded `R.Value`.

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
- For pure core `R.Enrich()` (non-gen entrypoints), what should `opts.Gen` contain for `Diff3`/`Diff3FlagSet`? **Set `Diff3FlagSet: false` from core** so `decodeDiff3()` decodes `Diff3` from CUE (schema default `*true` in `schemas/gen/generator.cue`) rather than forcing `UseDiff3=false` via `GenOptions{}` zero value. Explain in a short comment: core has no gen flagpole; CUE `Diff3` governs during pure `Enrich`, and gen/create command layers apply explicit CLI overrides post-decode before running (§5.2). Verify `opts.Gen.Diff3` is ignored when `Diff3FlagSet=false` — confirmed `decode.go:95`.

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
    for k, d := range res.Timings { // or the map field from §4.1
        R.Stats.Add(k, d)
    }
    return nil
}
```
- Keep `NewWithNeeds` pipeline order as-is (`Init` → `Load` → `Enrich` → `InitAgent` when `needs.Agent`).
- `InitAgent` fallback (`if cfg == nil { R.Enrich() }`): keep or remove — since `Enrich()` now always sets `agenticConfig` non-nil on success, keeping a simple guard or returning an error is fine, just never reintroduce options. Keep `Init(needs)` semantics unchanged (do not silently make `Needs.Agent` trigger Dagger engine infra unless already intended — `commonStart` passes `Dagger: needAgent` explicitly).

### 5.2 Retained `EnrichX` wrappers and `filter.go` removal fallout
- Leave `pkg/runtime/agentic.go`, `datamodel.go`, `env.go` function bodies and `matchRegexpName` untouched.
- `pkg/runtime/flow.go` and `pkg/runtime/generator.go` currently call `enrich.FilterNames` — which disappears when `pkg/enrich/filter.go` is deleted. Replace those two calls with a small unexported generic helper `filterNames[T any](items []T, nameFn func(T) string, patterns []string) []T` placed in `package runtime` (e.g. in `pkg/runtime/runtime.go` or a tiny `pkg/runtime/filter.go`), preserving the existing `KeepPattern` matching semantics (pattern starting and ending with `/` → `regexp.MatchString(pattern, name)` — keep exact legacy matching used by current tests rather than changing behavior silently; or simpler: preserve `strings.Contains(pattern, "*")` glob via `zglob.Match`, else prefix, matching what `FilterNames` currently does on disk — read `pkg/enrich/filter.go` before deleting and port its exact logic into the unexported `pkg/runtime` helper and a command-level helper so CLI behavior does not change unexpectedly).
- Update the five `XEnricher` wrappers so they do not import `pkg/enrich` for filtering (collection import `enrich.Agentics` etc. stays fine).

### 5.3 `pkg/runtime/deps_test.go`
Already has `TestAgentRuntimeAndEnrichDAG`. Verify it still passes; no new test plumbing needed.

---

## 6. Generator flags and diff3 resolution without touching `Enrich()` signature

This section resolves the hardest technical trap that sank prior attempts. Follow it precisely and add the unit tests in §8.

### 6.1 Facts governing the design
- `G.UseDiff3` and `G.NoFormat` are **not used by `DecodeFromCUE` or `Initialize()`** (except `decodeDiff3()` setting `UseDiff3` from CUE when `!G.Diff3FlagSet`). They are read at `LoadShadow`/`GenerateFiles`/`Write`/`Render` time. Therefore setting them on `R.Generators` **after** `R.Enrich()` and **before** `RunGenerators()` is 100% mechanically sound and requires **no second decode**.
- Directory/module fields (`RootModuleName`, `CueModuleRoot`, `CueExtractDir`, `WorkingDir`, `CwdToRoot`, `DepMapping`, `Verbosity`) **are** used during `Initialize()` inside `DecodeFromCUE` — and all of them are passed into `enrich.All` from core `R` in §5.1. So `DecodeFromCUE` receives every decode-time field it needs inside `R.Enrich()`.
- Subgenerators: `RunGenerator` (`pkg/gen/cmd/runtime.go:115`) and `write.go:104` already copy `sg.UseDiff3 = G.UseDiff3` to subgenerators at run/write time. If applying `NoFormat` or `UseDiff3` post-decode, also recurse into `G.Generators` (subgens map) to keep subgen flags consistent (`NoFormat` is not propagated by `RunGenerator` today — check `write.go:30` which reads `G.NoFormat` on each generator in recursion; setting `UseDiff3` and `NoFormat` on top-level and subgen `G` values in one small helper in `pkg/gen/cmd` is safe and idempotent).

### 6.2 Exact diff3 default rule and its placement
Legacy `runGen` rule (`pkg/gen/cmd/gen.go`) to preserve verbatim (do not "fix" the `-D` scan without flagging it, since `-3` is the real `--diff3` shorthand and changing scan flags changes user behavior — leave `os.Args` strings exactly as `"--diff3"` or `"-D"` unless owner asks):
- `hasDiff3Flag` = whether `os.Args` contains `"--diff3"` or `"-D"`.
- If `len(R.GenFlags.Template) == 0`:
  - if `!hasDiff3Flag` → `R.GenFlags.Diff3 = true`;
  - `R.Diff3FlagSet = hasDiff3Flag`.

Move this computation into a small method `resolveGenDiff3Defaults()` on `pkg/gen/cmd.Runtime` and call it **in `prepRuntime` before `R.Load()`/`R.Enrich()`** (and remove the duplicated late mutation from `runGen` so `runGen` only executes `genOnce()` + watch-disabled warning). Calling it early guarantees `R.GenFlags.Diff3` and `R.Diff3FlagSet` are already resolved when any generator flag application runs.

### 6.3 Applying flags to decoded generators (post-`Enrich`, pre-run — zero extra decode)
Add an unexported method in `pkg/gen/cmd` (e.g., in `load.go` or `runtime.go`):
```go
func (R *Runtime) applyGeneratorFlags() {
    for _, G := range R.Generators {
        R.applyGeneratorFlagsTo(G)
    }
}

func (R *Runtime) applyGeneratorFlagsTo(G *gen.Generator) {
    if R.GenFlags.Template == "" ... // NO: apply uniformly like legacy EnrichGeneratorBuilder did
}
```
Match legacy `EnrichGeneratorBuilder` + `DecodeFromCUE` precedence cleanly:
- If `R.Diff3FlagSet` (user explicitly passed `--diff3`/`-D` for `gen`): set `G.Diff3FlagSet = true` and `G.UseDiff3 = R.GenFlags.Diff3` on `G`.
- Else (flag not explicitly set on `gen` runs): legacy `runGen` intended `R.GenFlags.Diff3 = true` default for `veg gen` while `DecodeFromCUE` with `Diff3FlagSet=false` decoded CUE `Diff3`. Legacy actually assigned `G.UseDiff3 = R.GenFlags.Diff3` (false at `prepRuntime` time) before `DecodeFromCUE` then overwrote `UseDiff3` from CUE because `Diff3FlagSet=false` — so **CUE `Diff3` (default true) was what won in legacy non-flag runs**. Preserve that: when `!R.Diff3FlagSet`, leave `G.UseDiff3` as decoded from CUE by `Enrich()` (and leave `G.Diff3FlagSet = false`), only setting `G.Diff3 = ...` if desired — simplest faithful behavior: leave `G.UseDiff3` untouched from `Enrich()`'s CUE decode when `!R.Diff3FlagSet`.
- `G.NoFormat = R.GenFlags.NoFormat` (and propagate to subgens) — `NoFormat` is pure run-time config, never affects `DecodeFromCUE`.
- Document the exact precedence in 3 lines of code comments and add a unit test asserting: (a) default non-flag run yields `UseDiff3 == true` on schema-default generators, (b) explicit `--diff3` sets `UseDiff3=true`/`Diff3FlagSet=true`, (c) explicit negative diff3 (e.g., CUE `Diff3: false` with no flag, and flag override when `Diff3FlagSet=true`) sets `UseDiff3=false`. This makes it impossible for `UseDiff3=false` everywhere to pass unnoticed.
- `SelectGenerators()` order vs `applyGeneratorFlags()`: run `applyGeneratorFlags()` on all decoded `R.Generators` (or on the selected slice after `SelectGenerators()` — both fine since no decode is involved; applying to selected generators just before running is cleanest and avoids touching unselected gens). For `create`, apply to selected generators after final `R.Enrich()` and before `RunGenerators`.

---

## 7. Command migrations — exact target per file

### 7.1 `pkg/gen/cmd/load.go` (full rewrite — ~45 lines)
Delete `EnrichLoad`, `localEnrich`, and `genOptionsValue` completely. File should contain only:
- `SelectGenerators()`: post-filters `R.Generators` using the command-level pattern matcher (`filterNames` helper local to `pkg/gen/cmd` — port the exact non-framework logic from `pkg/enrich/filter.go` before deleting that file so `-G` glob/prefix/regexp matching stays identical). Apply adhoc omission rule: `gens := R.GenFlags.Generator`; if `len(R.GenFlags.Template) > 0 && len(gens) == 0`, filter out all project generators (can use `FilterNames` with non-matching pattern slice, or explicitly `R.Generators = nil` project slice before adhoc creation — explicit nil/none project selection is cleaner than the magic string `"VEG_ADHOC_OMIT_GENERATORS"`, but either produces identical slice contents). Assign filtered slice to `R.Generators`.
- Keep `Initialize()` (`return R.CreateAdhocGenerator()`) or call `R.CreateAdhocGenerator()` directly from `prepRuntime` and drop `Initialize()` (nothing else external uses `R.Initialize()` — verify with `rg` first). Prefer direct `CreateAdhocGenerator()` for clarity, removing the confusing `Initialize()` wrapper.
- Unexported `filterNames` (or small `matchPattern` + `slices` loop) for `-G` matching.

### 7.2 `pkg/gen/cmd/runtime.go` (`prepRuntime`)
Sequence:
1. `r, err := runtime.New(args, rflags)`; `R := NewGenRuntime(r, gflags)`.
2. Call `R.resolveGenDiff3Defaults()` (moved early per §6.2).
3. `R.Load()` (if error: `cuetils.PrintCueError(err)` and return `R, fmt.Errorf("while loading generators: %w", err)` — wrapping original error instead of dropping cause is fine, keep behavior).
4. `R.Enrich()` (single pass; error → print CUE error and return `while loading generators` / wrapped err).
5. `R.SelectGenerators()` → `R.CreateAdhocGenerator()`.
6. `R.applyGeneratorFlags()` (on selected project generators; also apply `UseDiff3`/`NoFormat` consistently if desired for adhoc or leave legacy adhoc defaults).
7. Keep `if len(R.Generators) == 0 { return R, fmt.Errorf("no generators found") }` — **check placement with adhoc:** previously `EnrichLoad` ran `Initialize()` (`CreateAdhocGenerator`) inside `localEnrich` before `prepRuntime`'s length check, so adhoc `-T` runs with `-T` produced a non-empty `R.Generators` (`AdhocGen` appended). Keeping `CreateAdhocGenerator()` before the `len == 0` check preserves that. Note: pure `-T` with no project gens previously omitted project gens via sentinel leaving `AdhocGen` in slice — same here.
- Verify callers of `prepRuntime`: `pkg/gen/cmd/run.go` (`run`), `list.go` (`List`), `info.go` (`Info`). `List` and `Info` now also run full `Enrich()` decode — intended under unified Enrich. In `run.go`, `PreFlow` loop runs on decoded `R.Generators` between `prepRuntime` and `runGen` (uses `G.CueValue` `PreFlow` lookups) — unchanged.
- `pkg/gen/cmd/gen.go` `runGen`: delete the `os.Args` diff3-default block at top (now in `resolveGenDiff3Defaults` called pre-`Enrich`), leaving `err = R.genOnce()`, watch-disabled warning, return `nil`.

### 7.3 `pkg/create/create.go` (one `Load`, one `Enrich`, fresh `In`)
In `Create(...)` (around line 180–203) and `runCreator` (around line 345–355):
1. Replace `R.EnrichLoad(false)` in `Create` with:
   - `R.resolveGenDiff3Defaults()` — note this is an unexported method on `pkg/gen/cmd.Runtime`; since `create` is a different package (`package create`) embedding `*gencmd.Runtime`, export the tiny helpers it needs (`ResolveGenDiff3Defaults` or apply defaults inline in `create` — simplest: export `ApplyGenFlagsAndDiff3Defaults()` or just set `G.UseDiff3`/`G.NoFormat` via a small exported `ApplyGeneratorFlags()` method on `gencmd.Runtime`; export `SelectGenerators()` and `ApplyGeneratorFlags()`). Choose exported methods `SelectGenerators()` and `ApplyGeneratorFlags()` on `gencmd.Runtime`, with `SelectGenerators`/`prepRuntime` internally resolving diff3 defaults. In `create`, before `Enrich`, set `R.GenFlags.Diff3` default via exported `ResolveGenDiff3Defaults()`.
   - `R.Load()` (returns error).
   - Pure collection + pre-selection of creators for input prompting, **without decoding**: `gens := enrich.Generators(R.Nodes, rootModule)` (import `github.com/verdverm/veg/pkg/enrich`; collection-only — creates fresh structs with `CueValue = node.Value`, no `Initialize`/`DecodeFromCUE`). Assign `R.Generators = gens`, then call `R.SelectGenerators()` (which post-filters by `R.GenFlags.Generator` + adhoc rule — note in `create` `-T` adhoc isn't typical; confirm creator flows don't pass `-T`; if they can, `CreateAdhocGenerator` also needs handling — check `create` flags: `create` uses `-G` generator selection on creator generators, so `SelectGenerators` works).
   - Run `runCreator(R, cmdflags, extra, inputs)` where `runCreator` performs the existing loop over `R.Generators` calling `handleGeneratorCreate(G, ...)` and `R.Value = R.Value.FillPath(cue.ParsePath(G.Veg.Path), G.CueValue)` — **then instead of `R.EnrichLoad(true)`, `runCreator` calls:**
     a. `R.Enrich()` (the **one** full `Enrich` for the whole `create` command — decodes fresh generator instances over the prompt/input-filled `R.Value`).
     b. `R.SelectGenerators()` again to re-apply `-G` post-filter on the newly rebuilt `R.Generators` (mandatory: `Enrich()` replaces `R.Generators` with all project generators).
     c. `R.ApplyGeneratorFlags()` to set `UseDiff3`/`NoFormat`.
     d. Existing `RunGenerators` / `WriteOutput` / `PostFlow` / `After` logic unchanged.
2. Resulting call counts for `create`: `Load` ×1, `Enrich` ×1, `DecodeFromCUE` per generator ×1 (plus subgen recursion inside `DecodeFromCUE` as normal). `handleGeneratorCreate` reads only `G.CueValue` CUE paths and `G.Name`/`G.Veg.Path`/`G.Verbosity` (all populated by `enrich.Generators` — verify `enrich.Generators` sets `Verbosity`? `gen.NewGenerator` doesn't set `Verbosity`; `enrich.Generators` sets `v.RootModuleName`. So set `G.Verbosity = R.Flags.Verbosity` in the collection loop or pass verbosity into collection loop in `create` — note that detail explicitly so `if G.Verbosity > 0` logs behave). Also ensure `G.CueValue` on `enrich.Generators` equals `node.Value` (`NewGenerator` sets `CueValue: node.Value`) and `G.Veg.Path` path lookup is `R.Value.LookupPath(cue.ParsePath(G.Veg.Path))` — safer: set `G.CueValue = R.Value.LookupPath(cue.ParsePath(G.Veg.Path))` right before `handleGeneratorCreate` to mirror `DecodeFromCUE`.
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

### 7.6 `pkg/flow/cmd/runtime.go`
- Replace `R.EnrichWith(enrich.Options{SkipAgenticConfig: true})` with `R.Enrich()` and keep post-filter `R.Workflows = filterWorkflowNames(R.Workflows, cflags.Flow)` (port the exact matcher logic used by `FilterNames` into a local unexported helper in `pkg/flow/cmd/runtime.go` so `-F` behavior stays identical to current tree). Remove `enrich` import. Keep `no workflows found` check.

### 7.7 `pkg/env/cmd/runtime.go`
- `prepRuntime`: `r.Load()` → `r.Enrich()`. Remove `pkg/enrich` import if no longer used in that file. (`commonStart` already post-filters envs via `matchValRegexp`.)

### 7.8 Files explicitly left untouched
- `pkg/extension/cmd.go` — keep on `EnrichAgentic` wrapper + local decode; only touch if compilation breaks (it won't).
- `pkg/agent/cmd/runtime.go` — keep `commonStart`/`prepRuntime` as-is (already on `NewWithNeeds`); leave no-op `AgenticEnricher` alone.
- `pkg/runtime/{agentic,datamodel,env,flow,generator}.go` — keep (only update `FilterNames` references in `flow.go`/`generator.go` to local `package runtime` helper per §5.2).
- Do not touch generated `cmd/veg/cmd` or `cmd/veg/flags` files, or `design/` — no Cobra signature changes are required.

---

## 8. Tests and validation (mandatory gates before reporting done)

### 8.1 What does NOT count as verification
- `go build` passing, package unit tests passing, or `veg env sync veg-cli-local` passing — these only prove compilation (and `veg env sync` leaves `./bins/veg-local` inside the Dagger container).
- `./bins/veg-local gen list` — only prints a table.
- Running `./bins/veg-local gen -G cli ... | tail -30` — pipes mask the exit status and `-G` skips unselected generators.
- `veg gen` exiting 0 with `NumSame 116` while `UseDiff3` is false — bypasses diff3/shadow merging and proves nothing.

### 8.2 Unit and DAG tests to run/add
- Format all touched Go files with `gofmt`.
- `go build ./pkg/... ./cmd/...`
- `go test ./pkg/enrich ./pkg/runtime ./pkg/gen/cmd ./pkg/datamodel/... ./pkg/cuecmd ./pkg/flow/cmd ./pkg/env/cmd ./pkg/create ./pkg/agent/config ./pkg/agent/runtime` — note pre-existing `go vet` printf failures in untouched `pkg/flow/tasks/api` and `pkg/flow/tasks/os` (and possibly `pkg/env/dag` per prior runs): do not edit those unrelated files; run targeted package tests or `-vet=off` for pre-existing vet failures and state clearly when `-vet=off` was used. `pkg/repos/remote` OCI network test is pre-existing offline-failing — don't chase it.
- Required new assertions:
  1. In `pkg/runtime` (or `pkg/gen/cmd` test): after decoding generators with core `R.Enrich()` options (`Diff3FlagSet: false`), schema-default generators have `G.UseDiff3 == true` (CUE `Diff3` default `*true`) and after `ApplyGeneratorFlags` they still have `UseDiff3 == true`; with explicit `Diff3FlagSet: true, Diff3: false` the value is `false`.
  2. Test that `create` input filling before `R.Enrich()` produces generators whose decoded `G.In` contains the filled input value (proving `decodeIn` ran over filled `R.Value` and no stale `In` remains) and that `R.Generators` selected by `-G` is filtered after `Enrich`.
  3. Run `go test ./pkg/runtime -run 'TestAgentRuntimeAndEnrichDAG|TestRuntimesDoNotDependOnTheCLI'` to verify import DAG.

### 8.3 Build/export fresh binary
- Run `veg env sync veg-cli-local` (primary Dagger build check).
- Run `veg env export veg-cli-local` so `./bins/veg-local` exists on the local filesystem and `/usr/local/bin/veg` is updated; verify binary timestamp / `ls -la ./bins/veg-local` before using it (or `go build -o ./bins/veg-local ./cmd/veg` as an explicit local build path — state which method produced the binary, and always invoke `./bins/veg-local` by explicit relative path rather than a possibly stale global binary).

### 8.4 Real CLI checks (against existing repo inputs — no ad-hoc scratch fixtures)
1. **`veg gen` end-to-end:** run `./bins/veg-local gen` with **no extra flags and no pipes** from `/work` (repo root, where `.veg` generators exist). Record true exit code and output.
   - **Docker constraint:** `pkg/gen/cmd/run.go:41` calls `hfmt.UpdateFormatterStatus()` before `prepRuntime`, which shells out to `docker image ls --filter reference=ghcr.io/hofstadter-io/fmt-*`. Without `/var/run/docker.sock` it fails immediately with `update formatter status: ... dial unix /var/run/docker.sock: no such file or directory`. **This failure occurs before `Load`/`Enrich`** — it is an environment/infra limitation, not an Enrich bug. Check first with `docker info` or `ls /var/run/docker.sock` whether Docker is reachable. If Docker is unavailable in this container, do not claim `veg gen` was verified and do not hack `UpdateFormatterStatus` to skip Docker without owner approval; report the exact blocker and ask owner where Docker-enabled `veg gen` verification should run (e.g. via `veg env` / Dagger environment or host with Docker).
   - When `veg gen` can run: confirm `.veg/shadow/` files update normally and diff3 engages (for a real merge/conflict check, compare a known shadow divergence such as `go.mod` `go 1.27.4` vs `.veg/shadow/cli/go.mod` `go 1.27`, or verify via `G.Debug`/`UseDiff3` test and shadow write stats `NumWritten`/`NumConflicted` rather than only `NumSame`). Check `git status` and `git diff` on generated directories afterwards so repo files are not left dirtied by unexpected generation changes.
2. **Non-gen command smokes** with `./bins/veg-local` (verify these commands' exact subcommand names via `./bins/veg-local --help` before running):
   - `./bins/veg-local datamodel list` (runs full `Enrich` + `-D` post-filter path).
   - `./bins/veg-local gen list` and `./bins/veg-local gen -G cli` (verify `-G` post-filter and `UseDiff3` application).
   - `./bins/veg-local flow list` (or a light non-mutating flow command — note `flow list` prints flow table via `prepRuntime`).
   - An `env` list command and an agent read command like `./bins/veg-local agent list` (exercises `NewWithNeeds` with full eager `Enrich` including datamodel+generator decode — watch for startup latency or generator decode errors on repo `.veg` generators).
   - A `cuecmd` command (`eval`/`export`/`vet` as exposed by CLI) on a simple repo CUE expression to ensure full `Enrich` + `FillPath` into `R.Value` does not introduce spurious CUE errors.
3. **`create` check:** if an existing repo creator can be invoked non-interactively with `path=value` inputs (`create` flags/inputs supported), run it in a safe temporary output dir or dry mode (and clean up outputs) verifying filled inputs reach generated output without double `Load`/`Enrich`. If interactive-only and impractical non-interactively, cover the sequencing with the Go test in §8.2 and state honestly that interactive `create` was not run manually.

### 8.5 Commit and reporting rules
- Detailed commit message body listing: moved decode logic kept in `pkg/enrich`, removed cruft (`EnrichWith`, decode toggles, `EnrichLoad`, `pkg/enrich` filter files, pre-filtering), retained `EnrichX` wrappers, command post-filter migrations, diff3 handling, and **exact validation commands run and their real results** (explicitly marking anything not run due to Docker or interactivity). Do not commit partially compiling intermediate states.
- Never cherry-pick or paste code from the discarded session working trees.

---

## 9. Done-when checklist

- [ ] Branch baseline explicitly resolved (either cleanly reset to `8bfc11a` with owner-approved branch update, or a forward cleanup on `c2f5324` reaching the exact same tree).
- [ ] `rg` checks across `pkg/`: zero occurrences of `EnrichWith`, `EnrichLoad`, `SkipAgenticConfig`, `EnrichDatamodelValue`, `func (R *Runtime) Reload`, `func (R *Runtime) Clear`, and `enrich.FilterNames` / `enrich.KeepPattern`.
- [ ] `R.Enrich` is non-variadic `func (R *Runtime) Enrich() error`; no `Enrich(...)` variadic signature anywhere.
- [ ] `pkg/enrich` contains pure collection helpers, unconditional `All`, two-arg `DecodeDatamodels` with unconditional `EnrichValue`/`FillPath`, `GenOptions` + `DecodeGenerators`, and **no** `filter.go`/`filter_test.go`. Import DAG tests pass.
- [ ] All five `EnrichX` wrapper files and original method signatures exist in `pkg/runtime`, with `R.Stats` keys, callbacks, and `pkg/extension` untouched and compiling.
- [ ] Every command (`gen`, `create`, `datamodel`, `cuecmd`, `flow`, `env`) runs `Load` → `Enrich()` → local post-filter, with no direct calls to `enrich.DecodeGenerators` or `enrich.DecodeDatamodels` after `R.Enrich()`.
- [ ] `gen` diff3 defaults resolved before flag application; `create` fills prompt/input CUE values before its single `Enrich()` so decoded `G.In`/`Out` are fresh.
- [ ] `gofmt` clean, `veg env sync veg-cli-local` passes, focused unit/DAG tests pass (including `UseDiff3` and `create` `G.In` freshness assertions).
- [ ] Real fresh-binary `./bins/veg-local gen` (no flags, no pipes) and non-gen command smokes executed and reported truthfully — with Docker socket blocker called out explicitly and never misrepresented as tested if blocked.
- [ ] No PR-8/PR-9 TUI work, no `pkg/extension` showcase migration, no `Reload`/`Clear` restoration, and no unrelated drive-by edits.
