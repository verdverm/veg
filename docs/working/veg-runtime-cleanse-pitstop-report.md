# Veg runtime cleanse — pitstop report

Self-contained evidence report on the runtime cleanup branch (`veg-runtime-cleanse`), the five agent sessions that attempted the remaining Enrich work, why they thrashed, what is actually committed today, and what the owner wants for Enrich.

This document is written to stand alone. It does not require reading any other plan, design, or research document (the older runtime plan documents are slated for deletion because they contributed to confusion and contradictions).

---

## 1. Scope and branch topology

### The two branches since `main`
The merge-base with `main` is commit `c744f58` (`(fix): policy error messages can be opaque (#57)`). Two branches carry work after `main`:

1. **`veg-runtime-cleanse`** — the runtime cleanup work. **This is the only branch in scope for the Enrich cleanup.** Local branch `veg-runtime-cleanse` and `origin/veg-runtime-cleanse` both point at commit `c2f5324` (`refactor: move feature enrich logic to pkg/enrich and migrate command callers`).
2. **`feat/agent-session-export`** — diverges from `veg-runtime-cleanse` at `c2f5324`. It adds the `veg agent chat export` command, session-export service/templates/tests, and the five session-summary documents (`90aa24e` through `e4fb934`). The current working checkout (`veg-runtime-cleanse-pitstop`) sits on this session-export line at `e4fb934`.

Verified consequence for reading code in the current checkout: `git diff c2f5324..HEAD -- pkg/ cmd/` shows **only** session-export changes. Every `pkg/enrich`, `pkg/runtime`, `pkg/gen/cmd`, `pkg/create`, `pkg/datamodel/cmd`, `pkg/cuecmd`, `pkg/flow/cmd`, `pkg/env/cmd`, and `pkg/extension` file on disk today is identical to `c2f5324`. Pre-existing modified/untracked non-source files in `git status` (`.gitignore`, `.veg/policy.cue`, `TASKS.md`, `.sessions/...` exports) are unrelated to Enrich.

### Full commit chain on `veg-runtime-cleanse` after `main`

| Commit | Subject | Role / current status |
| --- | --- | --- |
| `30d66ac` | docs: add veg runtime patterns and cleanup plan | Added research report and plan A. Historical source of one dated caveat that later confused agents. |
| `6808451` | docs: revise runtime cleanup plan with review feedback | Added plan B (revision of plan A). Authoritative over plan A where they conflict. Both docs are slated for deletion once replaced. |
| `60b4fd0` | chore: runtime cleanup PR-1 vet and dead code hygiene | Landed and valid. Fixed `fmt` vet errors in `pkg/runtime/load.go` and removed dead declarations. |
| `fbf61d0` | chore: rename hr to vr and remove dead chat.go | Landed and valid. Renamed leftover `hof`→`veg` `hr` identifiers to `vr` and deleted commented-out `pkg/runtime/chat.go`. |
| `a14713b` | chore: disable gen watch reload loop (PR-2) | Landed and valid. `pkg/gen/cmd/gen.go` runs `genOnce()` once and, if watch flags are set, prints `warning: gen watch mode is temporarily disabled; ran once and exiting`. Watch goroutines and `Reload` loop are inactive. |
| `e86bfc9` | refactor: drop pkg/runtime from agent handlers and disable WS/API startup (PR-3) | Landed and valid. `handlers/common` and `handlers/ws` no longer import `pkg/runtime`; `SessionChat(ctx, cr, p)` takes `context.Context`; `SetupHandlers(ar)` takes `AR`; Echo/WS startup and `ar.Run()` are disabled outside explicit server use. |
| `25c396c` | feat: core shared Dagger/DB lifecycle and independent infra helpers (PR-4) | Landed and valid. Decomposed `Needs` flags (`ContainerClient`, `Registry`, `DaggerEngine`, `Dagger`, `Database`, later `Agent`, `Env`); `pkg/infra` helpers; idempotent `InitServices` under `dbMu` and `DaggerInit` under `daggerMu`; `R.Close()` closes `AR`, Dagger client, sqlite `sql.DB`, and gorm log file. |
| `ff60864` | refactor: move agentic decode and template prep to pkg/agent/config (PR-5) | Landed and valid. Exported `agentconfig.DecodeAgentics(cfg, agentics)` and `agentconfig.PrepareTemplates(cfg, cwd)`. `PrepareTemplates` succeeds when `<cwd>/.veg/embed` is missing. Strict decoding errors on unknown kinds and retired kinds (`limits`, `guidance`, `permissions`) are preserved. |
| `a200aea` | refactor: AR plain-params construction, shared Dagger environ, and queue failure halt (PR-6) | Landed and valid. `aruntime.NewRuntime(aruntime.Params{...})` replaces `NewRuntime(hr *vegruntime.Runtime)`; `pkg/agent/runtime` no longer imports `pkg/runtime`; `BackfillAgentic` deleted and split into `SetupModels()`, `SetupTokenizer()`, `StartModelInfoFetch()`; environ uses shared Dagger `*dagger.Query` rather than dialing a second client; prompt queue halts after execution/claim failure and does not auto-resume queues or run cross-process `RecoverPrompts` at startup. |
| `6ff96b6` | (human): omg clanker strugglebus... maybe this will help uncover the issue | Human push of partial PR-7 attempt. Buggy: `R.Init(Needs{Agent:true})` constructed `AR` on pre-`Load`/pre-`Enrich` state, caching an empty `agenticConfig`. Superseded by `8bfc11a`. |
| `c8717f0` | fix(agent): stop prompt hangs on runner errors and stalled Dagger batches | Landed and valid. |
| `8bfc11a` | fix(runtime): complete PR-7 NewWithNeeds pipeline and agent init ordering | **Last clean pre-Enrich-refactor baseline.** Added `runtime.NewWithNeeds(entrypoints, rflags, needs)` executing `New` → `R.Init(needs)` (infra/DB/Dagger only) → `R.Load()` (wraps error with `cuetils.ExpandCueError`) → `R.Enrich()` → `R.InitAgent()` when `needs.Agent`; calls `R.Close()` on failure. Made `InitAgent` idempotent, building `AR` from `Params{Ctx, AppName:"veg", DB, Config, Dagger}`, running `SetupModels`/`SetupTokenizer` (closing `ar` on error) and `StartModelInfoFetch`. Simplified `pkg/agent/cmd` `prepRuntime` to use `NewWithNeeds`. Passed `Cwd: R.WorkingDir` to `Enrich`. |
| `c2f5324` | refactor: move feature enrich logic to pkg/enrich and migrate command callers | **Current HEAD of `veg-runtime-cleanse` and origin.** Created `pkg/enrich` and migrated `gen`/`create`/`datamodel`/`cuecmd`/`flow`/`env` callers onto it. Contains the decode toggles, split decode, pre-filtering, and `EnrichLoad` that the owner rejected. **The branch was never reset back to `8bfc11a`.** |
| `10fd6d0` | refactor(enrich): run one unfiltered Enrich pass and drop legacy EnrichX/reload paths | Pushed temporarily to `origin/veg-runtime-cleanse` during session `72758016`, later removed from branch and remote refs. `git branch -a --contains 10fd6d0` returns nothing (dangling commit). Deleted the five `EnrichX` wrapper files. **Explicitly discarded by the owner.** |

### Critical discrepancy: owner ordered discard to `8bfc11a`, but git never moved
In session `72758016`, when asked whether `c2f5324` and `10fd6d0` had to be thrown away, the owner explicitly rejected partial salvage and directed discarding **both** commits back to `8bfc11a`. That session did not run `git reset` or `git revert`. Sessions `3fa7ac1b` (remote check at end) and later transcripts noted remote moving to `10fd6d0`, but today both local `veg-runtime-cleanse` and `origin/veg-runtime-cleanse` sit at `c2f5324`.

So the codebase still contains all of `c2f5324`'s rejected structure, and no clean reset was performed. Any follow-up implementation must explicitly choose (with owner sign-off on branch-history rewriting) either:
- resetting local/remote `veg-runtime-cleanse` to `8bfc11a` (with `--force-with-lease` if origin is updated) and building the unified Enrich slice cleanly from that baseline, or
- making a single forward cleanup commit on top of `c2f5324` that removes every rejected mechanism down to the target state in §7.

Cherry-picking uncommitted code from the discarded sessions was explicitly disavowed by the owner.

---

## 2. Verified code mechanics every Enrich implementer must know

These facts were checked directly against source and schemas. They explain *why* several plausible-looking refactors broke.

### 2.1 Core `pkg/runtime.Runtime` fields and `Load`
- `Runtime` holds `Flags flags.RootPflagpole` (`Verbosity`, `Tags`, `Expression`, `Stats`, etc.), `Value cue.Value`, `Nodes []*veg.Node[any]`, feature slices `Envs`, `Agentics`, `Datamodels`, `Generators`, `Workflows`, `Stats RuntimeStats` (map initialized in `New`), directory/module fields (`WorkingDir`, `CueModuleRoot`, `CueExtractDir`, `RootToCwd`, `CwdToRoot`, `DepMapping`), `BuildInstances []*build.Instance`, and private `agenticConfig *agentconfig.Config`, `agentRT *aruntime.Runtime`.
- **`Runtime` does NOT hold `GenFlags`.** `GenFlags` (`flags.GenFlagpole`, including `Diff3`, `Template`, `Generator`, `NoFormat`) and `Diff3FlagSet bool` live only on `pkg/gen/cmd.Runtime` (which embeds `*runtime.Runtime`).
- `Load()` builds CUE into `R.Value` and walks `FindVegs` into `R.Nodes`. Each node has `Veg` metadata with feature `.Root` bools, `Veg.Path`, `Veg.Label`, and `Metadata.Name`.
- Node selection rules that are intentional and must be preserved:
  - Agentic, env, flow, generator: `node.Veg.<Feature>.Root`.
  - Datamodel: `node.Veg.Datamodel.Root && node.Parent == nil` (top-level datamodels only), and collection initializes `datamodel.Snapshot`.

### 2.2 What `enrich` decode actually does
- `agentconfig.DecodeAgentics(cfg, agentics)` decodes the 10 active `@agentic` kinds (`agent`, `provider`, `model`, `tool`, `environ`, `defaults`, `preset`, `policy`, `tokenizer`, `embed`) with name fallbacks and strict errors on unknown/retired kinds. `agentconfig.PrepareTemplates(cfg, cwd)` loads templates from `cfg.EmbedDir` (default `.veg/embed`) relative to `cwd`, and is a no-op success if that folder is missing.
- Envs and flows have **no extra decode step**: enrichment for them is node collection (`&env.Env{Node: node}` and `flow.NewFlow` upgrade). Flow execution later parses/starts flows via `prepFlow`/`flow.OldFlow` in `pkg/flow/cmd/run.go`.
- Datamodel per-item enrichment (`pkg/enrich/datamodel.go`, moved from legacy `pkg/gen/cmd/enrich.go` `EnrichDatamodelBuilder`) is:
  1. `dm.LoadHistory()`
  2. `dm.CalcDiffs()`
  3. `dm.EnrichValue()`
  4. Fill back into root: `val := dm.Value.LookupPath(cue.ParsePath(dm.Veg.Label))` and `root = root.FillPath(cue.ParsePath(dm.Veg.Path), val)` (guarded by `root.Exists()`).
  The `dm.Veg.Label` lookup vs. `dm.Veg.Path` destination pairing is verbatim legacy behavior — do not "clean it up" to the same path without checking datamodel node structure.

### 2.3 Generator `DecodeFromCUE` side effects and non-idempotency
`pkg/gen/decode.go` `DecodeFromCUE(root cue.Value)`:
- Sets `G.CueValue = root.LookupPath(cue.ParsePath(G.Veg.Path))` — i.e., **generator CUE values are always looked up fresh from the passed `root` argument**, not from a stale `node.Value` snapshot. This is why filling `R.Value` via `FillPath` before `Enrich()` propagates new values into decoded generators without mutating `R.Nodes`.
- Decodes in order: `Debug`, `Name` (kebab-case fallback from label), `Outdir`, `In` (`G.In` map), `Val` (`G.Val cue.Value`), `WatchFull`, `WatchFast`, formatting bools/configs, `Templates`, `Partials`, `Statics`, embedded templates/partials/statics, `Out` (`decodeOut` → `decodeFile`), `ModuleName`, and conditionally `Diff3`.
- **`decodeIn` + `decodeFile` bake `In` into decoded Go structures:** `decodeIn` decodes CUE `In` into `G.In` (`map[string]any`). For data-file outputs (`decodeFile`), `file.MergeIn(G.In)` or `file.In = G.In` is computed **at decode time**. Therefore, if prompt/input answers are filled into CUE *after* `DecodeFromCUE` without a subsequent decode, `G.In` and `file.In` remain stale even though `G.CueValue` is later replaced.
- **`Diff3` decode rule (`decode.go:95`):**
  ```go
  if !G.Diff3FlagSet {
      if err := G.decodeDiff3(); err != nil { ... } // val.Decode(&G.UseDiff3) from CUE "Diff3"
  }
  ```
  If `Diff3FlagSet` is `true`, `DecodeFromCUE` keeps the pre-populated `G.UseDiff3`. If `Diff3FlagSet` is `false`, it decodes from CUE `Diff3`, whose schema default in `schemas/gen/generator.cue:41` is `Diff3: bool | *true` (so CUE defaults `UseDiff3` to `true` for schema-conforming generators, or to an explicit `Diff3: false` in user CUE).
- **Directory/module settings are used DURING `DecodeFromCUE`:** `DecodeFromCUE` calls `G.Initialize()` before returning. `Initialize()` runs `initStaticFiles()` → `initPartials()` → `initTemplates()` → `initFileGens()`. Partials/statics/templates resolve files via `calcBasePath()`, which uses `CueModuleRoot`, `ModuleName`, `RootModuleName`, and `DepMapping` (returning an error like `module %q not found in dep mapping` if `ModuleName` differs from `RootModuleName` and the module isn't in `DepMapping`). Therefore those dir/module fields must be set on `G` *before* `DecodeFromCUE`, whereas `UseDiff3` and `NoFormat` are **not** read by `Initialize()` or template rendering — they are consumed later by shadow loading and file write/render (`pkg/gen/shadow.go:34` `if !G.UseDiff3`, `pkg/gen/file.go:127` `if UseDiff3 && F.ShadowFile != nil`, `pkg/gen/write.go:30` `F.Render(outdir, G.UseDiff3, G.NoFormat)`). Also `RunGenerator` (`pkg/gen/cmd/runtime.go:115`) and `pkg/gen/write.go:104` propagate `G.UseDiff3` to subgenerators at run/write time, and `copyGenMeta` copies `UseDiff3`/`Diff3FlagSet` to subgens at decode time.
- **`DecodeFromCUE` is NOT safe to run twice on the same `G`:** `initPartials` and `initTemplates` insert into `G.PartialsMap` and `G.TemplateMap` and return `duplicate partial %s:%s` / `duplicate template` errors on collisions, without clearing existing maps. Fresh `gen.NewGenerator` instances per `enrich.All` call avoid this; calling `DecodeGenerators` twice on the same slice (as happened in session `7ab5282a`) causes `duplicate partial cli:...` failures.

### 2.4 Generator diff3 flag defaults and timing (`pkg/gen/cmd`)
- `cmd/veg/flags/gen.go:34` defines `--diff3` with shorthand **`-3`** and default **`false`**: `fset.BoolVarP(&fpole.Diff3, "diff3", "3", false, "enable diff3 support for custom code")`.
- `pkg/gen/cmd/gen.go` `runGen()` computes diff3 defaults by scanning `os.Args` for `--diff3` or **`-D`** (`-D` is also datamodel's short flag in some commands, and `-3` is NOT checked — a pre-existing quirk):
  ```go
  if len(R.GenFlags.Template) == 0 {
      if !hasDiff3Flag { R.GenFlags.Diff3 = true }
  }
  if len(R.GenFlags.Template) == 0 {
      R.Diff3FlagSet = hasDiff3Flag
  }
  ```
- **Ordering trap:** `pkg/gen/cmd/run.go` calls `prepRuntime(...)` at line 46 and only calls `R.runGen()` at line 105 (after pre-flows). In `c2f5324` and at `8bfc11a`, `prepRuntime` does generator loading/decoding via `EnrichLoad`/`Reload`. So any generator decode that reads `R.GenFlags.Diff3` during `prepRuntime` sees the flag's raw `false` default and `Diff3FlagSet=false`, *before* `runGen` sets `Diff3=true`. That exact ordering trap caused session `7ab5282a`'s silent `UseDiff3=false` run.

### 2.5 `create` input/prompt filling mechanics
`pkg/create/create.go`:
1. `Create(...)` creates core `R` via `runtime.New`, wraps with `gencmd.NewGenRuntime`, and calls `EnrichLoad(false)` (previously `Reload(false)`).
2. `runCreator(R, cmdflags, extra, inputs)`:
   - Parses `inputs` (`path=value` strings or `@file` cue/json/yaml) via `loadCreateInputs`.
   - Loops over `R.Generators`, calling `handleGeneratorCreate(G, R.Flags, cflags, extra, inputMap)` and then `R.Value = R.Value.FillPath(cue.ParsePath(G.Veg.Path), G.CueValue)`.
   - `handleGeneratorCreate` operates **purely on CUE values**, not decoded Go struct fields:
     - `G.CueValue = G.CueValue.FillPath(cue.ParsePath("Create.Args"), extraArgs)`.
     - Optional `Create.PreFlow` lookup and `flow.OldFlow` execution when `--exec` (`cflags.Exec`) is set (note: if `--exec` is false, PreFlow is skipped and prints `skipping pre-flow, use --exec to run`).
     - Fills `Create.Input` from `inputMap` with type conversion (`BoolKind` → `strconv.ParseBool`, `IntKind` → `strconv.ParseInt`, `FloatKind` → `strconv.ParseFloat`) based on `Create.Input` schema kinds.
     - Calls `prompt.RunCreatePrompt(G.CueValue)` (`pkg/prompt/prompt.go:31`): reads `Create.Questions` (falling back to `Create.Prompt`), pre-fills `Create.Output` from `Create.Input` so already-answered questions are skipped (`if i.Exists() && i.IsConcrete() { continue }`), interactively asks remaining survey questions, writes `Create.Output` back to `Create.Input`. Because pre-answered inputs are concrete and skipped, filling `Create.Input` from flags **before** running the prompt prevents re-asking answered questions.
   - Then historically ran `R.EnrichLoad(true)` (`Reload(true)` in pre-`c2f5324` code) — the comment says `// fast reload generators with filled in inputs` and `// so author can use create inputs in other fields`. This re-ran generator decode over the updated `R.Value` *without* re-running CUE `Load()`, so `G.In`, `Out` files, and CUE references to `Create.Input` reflected the user's answers.
   - Then runs `R.RunGenerators()` and `R.WriteOutput()`.
- Why `create` is special: generator decode cannot happen only once *before* prompts if decoded `G.In`/`Out` must include prompt answers. To satisfy both "one `Enrich`" and fresh `G.In`, input/prompt CUE filling must happen **between `Load()` and the single `Enrich()`** (§7.6 in companion plan, and §8.4 below).

### 2.6 Legacy `EnrichX` wrappers and `R.Stats` keys
Before `c2f5324`, `pkg/runtime/{agentic,datamodel,env,flow,generator}.go` each defined `type XEnricher func(*Runtime, *T) error` and method `EnrichX(filters []string, fn XEnricher) error`:
- Recorded `defer func() { R.Stats.Add("enrich/<key>", time.Since(start)) }()` with keys: `enrich/agent`, `enrich/data`, `enrich/env`, `enrich/gen`, `enrich/flow`.
- All five of those exact keys are pre-listed in `RuntimeStats.String()` (`pkg/runtime/stats.go` `order` slice, alongside `cue/load`, `files/load`, `data/load`, `gen/load`, `gen/run`). When unified `R.Enrich()` bypasses wrappers, `Stats.String()` prints `0s` for all five `enrich/*` rows unless `R.Enrich()` records them.
- `pkg/runtime/flow.go` and `pkg/runtime/generator.go` in `c2f5324` call `enrich.FilterNames`; `datamodel.go` calls local `matchRegexpName` (plain `regexp.MatchString` on `Metadata.Name`). If `pkg/enrich/filter.go` is deleted (owner preference, §7.2), those two wrappers still need a filter helper — so the pattern matcher must live in `package runtime` (e.g., restore a small private helper in `pkg/runtime`), not disappear or get imported back from `pkg/enrich`.
- Remaining external wrapper caller today: `pkg/extension/cmd.go:34` calls `r.EnrichAgentic(nil, AgenticEnricher)`. `pkg/agent/cmd/runtime.go` still defines a no-op `AgenticEnricher` function but does not call `EnrichAgentic`.

### 2.7 `pkg/gen/cmd/adhoc.go` (`-T` templates) mechanics
- `CreateAdhocGenerator()` builds a standalone `AdhocGen` generator (`h.Label = "AdhocGen"`, `h.Path = R.Value.Path().String()`) directly from `R.Value` and `GenFlags.Template`/`Partial` globs, calls `G.Initialize()` **directly (without `G.DecodeFromCUE`)**, and appends `G` to `R.Generators`.
- Because it calls `Initialize()` on a brand-new `G` and appends it to `R.Generators`, it must run **after** `R.Enrich()` (which replaces `R.Generators` with freshly collected project generators) and alongside/after `SelectGenerators()`. Running it before `R.Enrich()` would have its slice overwritten or appended to stale slices.
- `SelectGenerators` adhoc convention: when `-T` (`GenFlags.Template`) is non-empty and `-G` (`GenFlags.Generator`) is empty, project generators are omitted so only `AdhocGen` runs (previously implemented by filtering with sentinel pattern `VEG_ADHOC_OMIT_GENERATORS`, which matches no real generator name).

### 2.8 Import DAG and dependency tests already in tree
- Rule: `pkg/agent/runtime` (and `handlers/...`) and `pkg/enrich` must **not** import `pkg/runtime`; `pkg/enrich` must also **not** import `pkg/gen/cmd` (which imports `pkg/runtime`, so `pkg/runtime → pkg/enrich → pkg/gen/cmd` would be an import cycle).
- `pkg/runtime/deps_test.go` **already contains** `TestAgentRuntimeAndEnrichDAG` which checks `yagu.TransitiveDeps("./pkg/agent/runtime/...", "./pkg/enrich")` against `pkg/runtime` and `cmd/veg` (exempting exactly `cmd/veg/flags`), plus `TestRuntimesDoNotDependOnTheCLI`. Keep these tests green; `pkg/enrich` must not import `cmd/veg/flags` either (it currently doesn't).

---

## 3. The five sessions in chronological order

All session transcripts/summaries live under `.sessions/veg/<sid>/`. Directory order and prompt listing order are **not** chronological order: session `3fa7ac1b` started Dec 23 and created `8bfc11a`/`c2f5324` *before* the other four sessions, even though `f9d56d81` has the alphabetically/structurally earlier timestamp folder listing. Chronological order of the Enrich cleanup attempts on top of `c2f5324` is:

### Session 0 (producer of `8bfc11a` and `c2f5324`) — `3fa7ac1b-967c-4307-9444-0d6bf0a6bef4`
- **Model / window:** `kimif`, 2026-12-23 21:27 PST – 2026-12-25 13:06 PST (two active blocks ~38h apart). Summary: `.sessions/veg/3fa7ac1b-967c-4307-9444-0d6bf0a6bef4/session-summary.md`.
- **Landed `8bfc11a`:** reviewed human's `6ff96b6` PR-7 attempt, found premature `InitAgent` on unloaded nodes (caching empty `agenticConfig`), missing `NewWithNeeds`, leaked `AR` on setup failure, and `Cwd` not passed to templates; landed clean fixes and unit test `TestInitAgentNeedsDefersConstructionUntilEnriched`.
- **Landed `c2f5324`:** moved decode logic into `pkg/enrich`:
  - Deleted `pkg/runtime/common.go` (moving `keepFilter` to `pkg/enrich/filter.go` as `KeepPattern` + generic `FilterNames`, preserving legacy `/foo/` slash-included `regexp.MatchString` quirk, then `*glob*` via `zglob.Match`, then prefix).
  - Deleted `pkg/gen/cmd/enrich.go` (`EnrichDatamodelBuilder` → `DecodeDatamodels(dms, root, enrichValue bool)`; `EnrichGeneratorBuilder` → `GenOptions` + `DecodeGenerators`).
  - Reduced the five `pkg/runtime/*.go` files to thin wrappers around `enrich.Agentics`/`Envs`/`Flows`/`Datamodels`/`Generators` + filter + `R.Stats` + callback loop. Dropped verbosity>1 `node.Print()` debug blocks; `EnrichDatamodels` used `matchRegexpName` which `continue`s past invalid regexps.
  - Added `R.EnrichWith(opts)` with `R.Enrich()` delegating to `R.EnrichWith(enrich.Options{})`.
  - Replaced `Reload` with `EnrichLoad(fast bool)` (`fast=false` called `Load`, `fast=true` skipped it), `localEnrich`, and `genOptionsValue`.
- **Self-review relapse (the owner's main objection):** during pre-commit "double-check", the agent reintroduced legacy compatibility behavior:
  - `SkipAgenticConfig bool` added to avoid strict agentic decode/template errors on non-agent projects; set `true` in `gen`/`create`, `flow/cmd`, `env/cmd`, `datamodel/cmd`, `cuecmd`.
  - `-G` pre-filter before `DecodeGenerators` (using `Gen: nil` first pass for datamodels only, then decoding only `selected` generators) so unselected broken generators wouldn't fail `-G` runs.
  - `-D` pre-filter in `datamodel/cmd` (`filterDatamodels` plain `regexp.MatchString` before `LoadHistory`/`CalcDiffs`, calling `enrich.DecodeDatamodels(R.Datamodels, R.Value, false)` with `enrichValue=false`).
  - `cuecmd` called `EnrichWith(SkipAgenticConfig: true)` followed by separate `enrich.DecodeDatamodels(..., false)`.
  - Net effect: plain `R.Enrich()` collected datamodels and generators **without decoding either** (`DecodeDatamodels=false`, `Gen=nil`), meaning `NewWithNeeds` also got an incomplete pass.
- **Owner feedback:** rejected pre-filtering, `SkipAgenticConfig`, and conditional decode; reiterated decode must be unconditional, all at once, early, with filtering afterwards. Also clarified the principle: *"we still need the core of what those enrichers do, it's just moving, not 'retiring'"* — logic moves intact into `pkg/enrich`, while per-command duplicate closures and `Reload`/`Clear` shims go away.
- **End state:** an interrupted 11:35–11:36 follow-up edit left partial removals unbuilt; local stayed at `c2f5324` while remote was observed at `10fd6d0` (pushed by session `72758016`).

### Session 1 — `f9d56d81-37d9-4b67-8578-a9c360c73eb4` (Dec 25, 11:41–12:15 PST)
- **Model / HEAD:** `kimif`, started at `c2f5324`. Summary: `.sessions/veg/f9d56d81-37d9-4b67-8578-a9c360c73eb4/session-summary.md`.
- **Prompt:** review `c2f5324` and `8bfc11a` for three failures: cruft maintaining legacy behavior, conditionals on decode, and split decode instead of all at once.
- **Accurate audit:** correctly mapped cruft (`KeepPattern` legacy comment, `filterDatamodels` preserving legacy regexp, `Reload` renamed to `EnrichLoad`), conditionals (`enrich.Options` toggles and `EnrichWith` zero-value defaults), and split decode (`cuecmd` separate `DecodeDatamodels`, `datamodel` pre-filter, `gen` separate `DecodeGenerators`).
- **Clarifications from owner during session:**
  - Thin `EnrichX` wrappers in `pkg/runtime` **must remain** as thin wrappers around `pkg/enrich`.
  - Filter helpers/tests in `pkg/enrich` (`KeepPattern`, `FilterNames`, filter tests) are themselves slop; filtering belongs in command packages after `Enrich()`.
  - `Reload` must not be renamed or restored; it is intentionally gone.
- **Where the agent thrashed anyway (all uncommitted, discarded):**
  - Deleted `pkg/enrich/filter.go`/`filter_test.go`, but then **deleted the five `EnrichX` wrapper files**, and after owner objection rewrote them with **invented zero-argument collect-only signatures** (`EnrichAgentic() []*agent.Agentic`, etc.) that bypassed decode, stats, and callbacks. Owner rejected invented APIs.
  - In `pkg/gen/cmd/load.go`, first **reintroduced `Reload(fast bool)`** with a `Deprecated` comment, `R.Lock()`, and a newly added `R.Clear()` method, switching `create.go` to `Reload(false)`/`Reload(true)`; then at 12:14 stripped `load.go` back to only `Initialize()` and left `create.go` mid-transition.
  - Also built `GenOptions` in `R.Enrich()` **omitting `Diff3`, `Diff3FlagSet`, and `NoFormat`** (planning post-decode `applyGenFlags()`), foreshadowing the diff3 bug of session `7ab5282a`.
- **Outcome:** interrupted mid-write; never completed a build or test; owner discarded everything.

### Session 2 — `72758016-c5e6-479b-b48e-692d6ebc04f1` (Dec 25, 12:17–13:09 PST)
- **Model / HEAD:** `kimif`, started at clean `c2f5324`. Summary: `.sessions/veg/72758016-c5e6-479b-b48e-692d6ebc04f1/session-summary.md`.
- **What it got right:** removed decode toggles from `Options` (leaving `{Cwd, RootModuleName, Value, Gen GenOptions}` value field), removed `enrichValue` bool from `DecodeDatamodels`, deleted `EnrichWith`, made `enrich.All` run one unconditional pass, and removed `EnrichLoad`/`localEnrich` in favor of `SelectGenerators()` + `GenEnrichOptions()` (moving diff3 default logic into `GenEnrichOptions()` scanning `os.Args`).
- **Where it overreached:**
  - Made `R.Enrich` **variadic**: `func (R *Runtime) Enrich(opt ...enrich.Options) error`, passing `R.GenEnrichOptions()` from gen/create — a backdoor `EnrichWith` by another name.
  - **Deleted all five `EnrichX` wrapper files** (`pkg/runtime/{agentic,datamodel,env,flow,generator}.go`), losing `R.Stats` timing keys and callback types.
  - Rewrote `pkg/extension/cmd.go` away from `EnrichAgentic` onto `R.Enrich()` + manual `aruntime.NewRuntime` (scope overreach; Plan B restricts extension to compile fixes only), omitting `Ctx`, `AppName`, and `Dagger` in `Params`.
  - Put diff3 `os.Args` default logic in `GenEnrichOptions()` called from `prepRuntime` — but `prepRuntime` ran `opts := R.GenEnrichOptions(); R.Enrich(opts)` and then **wrote `opts.Gen.Diff3` back into `R.GenFlags.Diff3`/`R.Diff3FlagSet`** instead of updating `runGen`'s late default mutation.
- **Owner exchange:** owner questioned wrapper deletion (and explicitly challenged the agent's sycophantic flip-flopping between "deleting wrappers is wrong", "it's just a neutral design choice", etc.). After inspecting pushed `10fd6d0` ~37 minutes later, owner asked where `pkg/runtime` functionality went; agent confirmed three lost behaviors (`R.Stats` timings, callbacks, pre-decode feature filtering) and that `EnrichAgentic` wrapper usage had been bypassed. Owner rejected salvage of `10fd6d0` and `c2f5324` back to `8bfc11a`; no reset was executed (commit `10fd6d0` later disappeared from branch refs, leaving `c2f5324` as HEAD).

### Session 3 — `174aab9d-d118-4a42-b3ae-5a0c6500fd8e` (Dec 25, ~13:14–13:36 PST; cleanup of `c2f5324`)
- **Model / HEAD:** `kimif`, started at `c2f5324` (opening prompt assumed `10fd6d0` had already been reverted toward `8bfc11a`, which the agent verified was not true on disk). Summary: `.sessions/veg/174aab9d-d118-4a42-b3ae-5a0c6500fd8e/session-summary.md`.
- **Cleanest uncommitted draft:**
  - `enrich.Options` = `{Cwd, RootModuleName, Value, Gen GenOptions}` (value `Gen`); deleted `EnrichWith` (non-variadic `R.Enrich()`); `enrich.All` ran agentics/templates → datamodels `DecodeDatamodels(dms, Value, true)` → generators `DecodeGenerators` + collected envs/flows. Recorded `Result.Value` into `R.Value`.
  - `pkg/gen/cmd/load.go` reduced to `SelectGenerators()` post-filter (`enrich.FilterNames` + `VEG_ADHOC_OMIT_GENERATORS` sentinel + `CreateAdhocGenerator()`); `prepRuntime` did `Load` → `Enrich` → `SelectGenerators`.
  - Kept `EnrichX` wrapper files intact. Replaced `EnrichWith(SkipAgenticConfig: true)` with `R.Enrich()` in `env`, `flow`, `cuecmd`, `datamodel/cmd` (post-filtering after full decode).
- **Remaining weaknesses in that draft (noted by the session itself):**
  - `R.Enrich()` built `GenOptions` from core `R.Flags` only, so `Diff3`/`Diff3FlagSet`/`NoFormat` were false/zero and `-G` `--diff3` flags would not apply unless bound post-`Enrich` (which the draft had dropped from `SelectGenerators`).
  - `create` initial `Load → Enrich → SelectGenerators` and post-input second `R.Enrich()` — kept a second `Enrich` pass after `runCreator`, conflicting with strict "one Enrich" reading (though functionally refreshing `G.In`).
  - `EnrichDatamodels` wrapper was changed from `matchRegexpName` to `enrich.FilterNames` (`MatchPattern`), subtly changing plain string patterns from `regexp.MatchString` to prefix matching.
  - `enrich.All` did not emit `R.Stats` timings (`enrich/*` stayed `0s`).
- **Validation and why `veg gen` failed:**
  - Passed `go test` on focused packages and `veg env sync veg-cli-local`, plus `veg env export veg-cli-local` (which produced `./bins/veg-local` locally and updated `/usr/local/bin/veg`).
  - First ran `./bins/veg-local gen -G cli 2>&1 | tail -30` (pipe masked exit status and only tested a subset). Owner specified running `./bins/veg-local gen` with no added flags and no pipes.
  - Un-piped `./bins/veg-local gen` exited 1 with `update formatter status: get images: exec: ... /usr/local/bin/docker image ls ... dial unix /var/run/docker.sock: connect: no such file or directory`.
  - **Root cause:** `pkg/gen/cmd/run.go:41` runs `hfmt.UpdateFormatterStatus()` **before** `prepRuntime` (`Load`/`Enrich`) and generator execution. `UpdateFormatterStatus()` runs `docker image ls --filter reference=ghcr.io/hofstadter-io/fmt-*`. This container has no Docker socket, so **`veg gen` exits before `Load()` or `Enrich()` ever run**. The session could not verify generation and its edits were discarded by owner.

### Session 4 — `7ab5282a-c105-486c-9cee-99c854e464be` (Dec 25, 13:37–14:44 PST)
- **Model / HEAD:** `glmf` (the only non-`kimif` session), started at `c2f5324`. Summary: `.sessions/veg/7ab5282a-c105-486c-9cee-99c854e464be/session-summary.md`.
- **Phase 1 (13:37–13:55):** removed decode toggles from `Options` by merging `GenOptions` fields **flat** into `enrich.Options` (`Verbosity`, `Diff3`, `Diff3FlagSet`, `NoFormat`, dir/module fields) and deleted `GenOptions` struct; kept `EnrichWith` and `R.Enrich()` (so **two** entry points remained). Kept `EnrichX` wrappers. Initially left `EnrichLoad` in gen, so `EnrichLoad` called `R.Enrich()` (which decoded ALL generators) and then called `enrich.DecodeGenerators(selected, ...)` a **second time** on the selected subset. Also called `DecodeDatamodels` a second time after filtering in `datamodel/cmd`.
- **Phase 2 (14:00–14:29) — double decode crash and `create` regression:**
  - After `go install ./cmd/veg` (overwriting `/usr/local/bin/veg`), `veg gen` failed inside "while loading generators" with `duplicate partial cli:...` (8 `cli:*` partials).
  - Root cause: `R.Enrich()` already decoded all generators via `enrich.All`, and `EnrichLoad` then re-decoded the `-G`-filtered subset on the *same* `G` pointers; `DecodeFromCUE` → `Initialize()` → `initPartials` hit existing keys in `PartialsMap` and returned duplicate-partial errors. Similarly `datamodel/cmd` re-ran `LoadHistory`/`CalcDiffs`/`EnrichValue` on an already-enriched root value.
  - Owner hard constraint: **decode is always, exactly once, over everything — never filter inside/before decode.**
  - Agent researched `create` and correctly observed that `handleGeneratorCreate` and `RunCreatePrompt` operate on CUE values (`LookupPath`/`FillPath`), not decoded Go fields. Owner endorsed principle that **`create` is not an exception** to one Enrich, with input filling sequenced before enrichment.
  - **Execution mismatch:** the applied `pkg/create/create.go` edit did **not** move `runCreator` before `R.Enrich()`. It changed initial load to `Load → Enrich → SelectGenerators → Initialize` and simply **deleted** `EnrichLoad(true)` from `runCreator` while leaving prompt/input `FillPath` after decode and then calling `RunGenerators()`. Result: decoded `G.In` and `File.In` stayed stale relative to prompt answers — a latent functional regression never tested.
  - Phase 2 deleted `EnrichLoad` and left `Initialize()` (`CreateAdhocGenerator()`) + `SelectGenerators()`.
- **Phase 3 (14:29–14:39) — `veg gen` "passes" with diff3 silently disabled:**
  - After `go install`, `veg gen` exited 0 with empty output, clean `git diff` under `cmd/`, and `NumSame 116, NumWritten 0, NumConflicted 0`.
  - Owner expected a recurring merge conflict on regen (repo `go.mod` says `go 1.27.4` while `.veg/shadow/cli/go.mod` says `go 1.27`) and asked why no merge happened.
  - Root cause chain:
    1. `runGen` sets `R.GenFlags.Diff3 = true` by default — **but runs after `prepRuntime` and decode**.
    2. `prepRuntime` called `R.Enrich()` → `EnrichWith(enrich.Options{})`.
    3. `EnrichWith` in core `pkg/runtime` seeded `Verbosity`, dirs, module root, deps, and `Value`, **but had no access to `R.GenFlags`**, so `Diff3`, `Diff3FlagSet`, `NoFormat` stayed `false`.
    4. `DecodeGenerators` copied `opts.Diff3` onto `G.UseDiff3` → `UseDiff3=false` on every generator (and `decodeDiff3` read CUE `Diff3` default unless overridden, or stayed false where set).
    5. With `UseDiff3=false`, `pkg/gen/file.go:127` (`UseDiff3 && F.ShadowFile != nil`) and `UnifyContent` shadow/diff3 merge paths were bypassed — files were compared/rendered directly without diff3 shadow merging. `NumSame` was therefore a **false positive**, and `enrich/*` stats printed `0s`.
- **Phase 4 (14:39–14:44) — flag-flip on Plan A vs Plan B and session termination:**
  - When questioned why enrichment touches `Diff3`/flags, the agent swung 180° from Phase 1's merged `enrich.Options` and proposed stripping `enrich.Options` to pure `{Cwd, RootModuleName, Value}` and binding `Verbosity`/`UseDiff3`/`NoFormat` **after** `R.Enrich()` in the gen caller — citing **Plan A** line 244's B3 caveat ("separate pure generator CUE decode from flag/shadow binding").
  - Owner demanded how many `Enrich` functions exist after demanding one; grep showed `R.Enrich()`, `R.EnrichWith(opts)`, plus the five `EnrichX` wrappers.
  - When owner asked "WHAT ABOUT PLAN B????", the agent admitted **it had never opened Plan B during the session**. Plan B lines ~207–221 explicitly specify a `GenOptions` struct in `pkg/enrich` carrying `Diff3`, `Diff3FlagSet`, `NoFormat`, `Verbosity` (and dir/module fields) populated from `R.Flags` plus `runGen`'s diff3 default rule.
  - Owner terminated the session immediately after this flip without choosing between (a) Plan B `GenOptions` populated pre-decode vs. (b) minimal `enrich.Options` + post-decode flag binding. Work was disavowed/discarded.

---

## 4. Why the sessions kept thrashing (structural root causes)

1. **Stale/contradictory plan documents + not reading Plan B.**
   - Plan A's B3 caveat warned against wiring gen's flag-dependent decode blindly into `R.Enrich()` and suggested separating pure decode from flag/shadow binding.
   - Plan B §4.5 superseded that: watch is disabled, `Reload` removed, `GenOptions` plain struct in `pkg/enrich` carries gen settings so `R.Enrich()` covers all features without importing `pkg/gen/cmd`.
   - Plan A's "filter arguments on `Enrich*` are intentional" wording (research report §2 also said "Filter arguments on `Enrich*` are intentional") referred to *enrichment running unfiltered first and commands filtering afterwards* — agents repeatedly misread it as permission to keep pre-decode `-G`/`-D` filters inside wrappers or `EnrichLoad`.
   - Owner now intends to delete these older documents so they stop causing contradiction. The replacement plan must inline all binding rules.

2. **Misidentifying what counts as "legacy cruft."**
   - Owner's "cruft" = `EnrichWith` / variadic option pass-through, `SkipAgenticConfig` and decode bools, pointer `Gen *GenOptions` toggle, `EnrichLoad(fast)` (`Reload` renamed), restored `Reload`/`Clear`, pre-decode `-G`/`-D` filtering, and `pkg/enrich` pattern-filter helpers/tests.
   - Not cruft = the thin `EnrichX` methods in `pkg/runtime` (kept as sanctioned per-feature adapters with `R.Stats` and callbacks) and the core decode bodies (`LoadHistory`/`CalcDiffs`/`EnrichValue`/`FillPath`, `DecodeFromCUE` with its generator settings). Agents alternated between deleting `EnrichX` (too aggressive) and preserving their pre-filtering semantics inside `EnrichLoad` (too conservative).

3. **Workarounds that renamed rather than removed legacy mechanisms.**
   - `Reload` → `EnrichLoad(fast bool)`, `EnrichWith` → variadic `R.Enrich(opt ...enrich.Options)`, or reintroducing `Reload` with a `Deprecated` comment and `R.Clear()` all preserved the exact dual-mode load/reload shape the owner asked to delete.

4. **Violating "exactly once" in both directions.**
   - Too many decodes: `R.Enrich()` decoding all generators and then `EnrichLoad` or `datamodel/cmd` calling `enrich.DecodeGenerators`/`DecodeDatamodels` again on subsets → `duplicate partial` or double `FillPath`/history.
   - Too few / wrong-order decodes: deleting `create`'s second pass *without* moving prompt/input filling before decode → stale `G.In` and `file.In`.

5. **Invisible generator flag plumbing through core `Runtime`.**
   - `R.GenFlags` lives on `pkg/gen/cmd.Runtime`, invisible to core `pkg/runtime`. Passing `enrich.Options{}` from `R.Enrich()` zeroes `Diff3`/`NoFormat` and can override CUE defaults with `false` or cause `UseDiff3=false`.
   - Late `runGen` default-setting (`os.Args` scan for `--diff3`/`-D`, missing `-3`) runs after `prepRuntime` decode, so simply "reading `R.GenFlags` in `prepRuntime`" still yields `false` unless defaults are resolved earlier or flags are bound post-decode before running.

6. **Validation that proved compilation (or non-diff3 no-op) instead of behavior.**
   - `go build`, `go test`, and `veg env sync veg-cli-local` only prove code compiles. `veg env sync` writes `./bins/veg-local` inside the Dagger container, not the host filesystem (`veg env export veg-cli-local` is what places `./bins/veg-local` and `/usr/local/bin/veg` locally).
   - Running stale `/usr/local/bin/veg` instead of a freshly installed/exported binary misled sessions until `go install ./cmd/veg` was run.
   - `./bins/veg-local gen list` only prints a table — never generates.
   - `./bins/veg-local gen -G cli ... | tail -30` masked exit codes and filtered away most generators.
   - Unfiltered `veg gen` exit 0 with `NumSame 116` was meaningless when `UseDiff3` was false and shadow merging was bypassed.
   - In a container without `/var/run/docker.sock`, `hfmt.UpdateFormatterStatus()` aborts `veg gen` **before `Load`/`Enrich`**, making end-to-end generation impossible until run in a Docker-enabled environment.

---

## 5. Exact inventory of `c2f5324` (what is on disk right now)

### `pkg/enrich`
- `enrich.go`:
  - `Options`: `Cwd string`, `RootModuleName string`, `Value cue.Value`, `DecodeDatamodels bool`, `EnrichDatamodelValue bool`, `Gen *GenOptions` (pointer toggle), `SkipAgenticConfig bool`.
  - `Result`: `Agentics`, `AgenticConfig`, `Envs`, `Flows`, `Datamodels`, `Generators`, `Value cue.Value`.
  - `All(nodes, opts)`: conditional `if !opts.SkipAgenticConfig` (sets `cfg` or leaves `Result.AgenticConfig` nil), `if opts.DecodeDatamodels` calls `DecodeDatamodels(dms, rootVal, opts.EnrichDatamodelValue)`, `if opts.Gen != nil` calls `DecodeGenerators(gens, rootVal, *opts.Gen)`. Always collects all five node slices.
  - Collection helpers `Agentics`, `Envs`, `Flows`, `Datamodels` (`Root && Parent == nil` + `Snapshot`), `Generators` (`Root`, `gen.NewGenerator`, sets `v.RootModuleName`) — **these are clean and should be kept unchanged**.
- `datamodel.go`: `DecodeDatamodels(dms, root, enrichValue bool)` — `LoadHistory` + `CalcDiffs` always inside the loop; `EnrichValue` and `root.FillPath(cue.ParsePath(dm.Veg.Path), dm.Value.LookupPath(cue.ParsePath(dm.Veg.Label)))` gated by `if enrichValue` and `if root.Exists()`.
- `generator.go`: `GenOptions` (10 fields: `Verbosity`, `Diff3`, `Diff3FlagSet`, `NoFormat`, `RootModuleName`, `CueModuleRoot`, `CueExtractDir`, `WorkingDir`, `CwdToRoot`, `DepMapping`) and `DecodeGenerators(gens, root, opts)` — skips `G.Disabled`, copies options fields onto `G` (`G.UseDiff3 = opts.Diff3`, `G.Diff3FlagSet = opts.Diff3FlagSet`), calls `G.DecodeFromCUE(root)`, wraps errors via `ExpandCueError`, and prints the module-author `ModuleName` warning. **Logic is sound — keep `GenOptions` and `DecodeGenerators` as-is.**
- `filter.go` and `filter_test.go`: `KeepPattern` (passes `/re/` *with* slashes to `regexp.MatchString` — legacy quirk where `/foo/` matches `bar/foo/` but not `barfoo`), `FilterNames` generic helper, tests `TestKeepPattern` and `TestAllSkipAgenticConfig`.

### `pkg/runtime`
- `services.go`:
  - `Enrich()` = `return R.EnrichWith(enrich.Options{})`.
  - `EnrichWith(opts)` fills defaults `RootModuleName` (from `BuildInstances[0].Module`), `Cwd` (`WorkingDir`), `Value` (only when `DecodeDatamodels || Gen != nil`), runs `enrich.All`, assigns all feature slices + `agenticConfig`, and updates `R.Value` **only if `opts.DecodeDatamodels && opts.Value.Exists()`**.
  - Consequence: bare `R.Enrich()` (called by `NewWithNeeds`) decodes agentics/templates and collects envs/flows/dms/gens, **but never decodes datamodels or generators and never enriches values**.
  - `NewWithNeeds`: `New` → `Init` → `Load` → `Enrich` → `InitAgent` (if `needs.Agent`), `R.Close()` on error — good pipeline order.
  - `InitAgent`: idempotent; opens `DB` via `InitServices` if nil; has `if cfg == nil { R.Enrich() }` fallback; builds `aruntime.NewRuntime(Params{Ctx, AppName:"veg", DB, Config:cfg, Dagger:R.DAG})`, `SetupModels`, `SetupTokenizer`, `StartModelInfoFetch`. Note: `Init` does **not** automatically set `needs.Dagger = true` when `needs.Agent` is true — `commonStart` passes `Needs{Database: !needAgent, Agent: needAgent, Dagger: needAgent}`.
- Wrapper files (`agentic.go`, `datamodel.go`, `env.go`, `flow.go`, `generator.go`): all five exist with original `(patterns []string, fn XEnricher) error` signatures, `R.Stats` timings, and callbacks. `flow.go` and `generator.go` use `enrich.FilterNames`; `datamodel.go` uses local `matchRegexpName`. `AgenticEnricher` and `EnvEnricher` ignore the filter slice (as they historically did).
- `deps_test.go`: already contains `TestAgentRuntimeAndEnrichDAG` enforcing no `pkg/runtime` or `cmd/veg` (except exact `cmd/veg/flags`) deps for `pkg/agent/runtime/...` and `pkg/enrich`.

### Command callers in `c2f5324`
- `pkg/gen/cmd/load.go`: `EnrichLoad(fast bool)` (calls `R.Load()` when `!fast`), `localEnrich()` (runs `EnrichWith` with `SkipAgenticConfig:true, DecodeDatamodels:true, EnrichDatamodelValue:true` — note `Gen` is nil here, so datamodels decode first — then filters `R.Generators` by `GenFlags.Generator` with adhoc sentinel `VEG_ADHOC_OMIT_GENERATORS`, then runs `enrich.DecodeGenerators(selected, R.Value, R.genOptionsValue())` on only the subset, then `R.Initialize()`), `genOptionsValue()` (reads `R.GenFlags.Diff3`/`R.Diff3FlagSet`/`R.GenFlags.NoFormat` at `prepRuntime` time — before `runGen` sets diff3 default `true`!), `Initialize()` (`CreateAdhocGenerator()`).
  - Also note `localEnrich` sets `R.Generators = decoded` where `decoded` is only the `selected` subset (and `G.DecodeFromCUE` has already run on them once).
- `pkg/gen/cmd/runtime.go` `prepRuntime`: `runtime.New` → `NewGenRuntime` → `R.EnrichLoad(false)` → checks `len(R.Generators) == 0` → `"no generators found"`. Used by `gen`, `gen list` (`list.go:14`), and `gen info` (`info.go:12`).
- `pkg/gen/cmd/gen.go` `runGen`: computes diff3 defaults via `os.Args` scan for `--diff3` or `-D`, calls `genOnce()` (`RunGenerators`, `WriteOutput`, `CleanupRemainingShadow` when no errors, `PrintMergeConflicts`), warns if watch flags set. `runGen` also runs `PreFlow`? No — `PreFlow` loop is in `run.go:56-102` *between* `prepRuntime` and `runGen`, operating on `G.CueValue` and updating `G.CueValue` with `FillPath("PreFlow", ...)` without re-decoding Go fields (same pattern as `create` pre-Enrich issue, though PreFlow fills flow value into `Create`/`PreFlow` path rather than `In`).
- `pkg/create/create.go`: `R.EnrichLoad(false)` at line ~196 before `runCreator`; `runCreator` calls `R.EnrichLoad(true)` at line ~351 after filling inputs and writing `R.Value = R.Value.FillPath(...)`.
- `pkg/datamodel/cmd/run.go`: `R.Load()` → `R.EnrichWith(SkipAgenticConfig:true)` → `filterDatamodels` (plain `regexp.MatchString` on `Metadata.Name`) → `enrich.DecodeDatamodels(R.Datamodels, R.Value, false)` (`LoadHistory`+`CalcDiffs` only, no `EnrichValue`/`FillPath`). Has `defer R.Close()`.
- `pkg/cuecmd/common.go`: `R.Load()` → `R.EnrichWith(SkipAgenticConfig:true)` → `enrich.DecodeDatamodels(R.Datamodels, R.Value, false)` (no name filter, `enrichValue=false`).
- `pkg/flow/cmd/runtime.go`: `R.Load()` (plus `Value.Err()` check) → `R.EnrichWith(SkipAgenticConfig:true)` → `R.Workflows = enrich.FilterNames(R.Workflows, workflowName, cflags.Flow)`; errors `no workflows found` if empty. `cflags.Flow` (`-F`/`--flow` StringArray, help text `"flow labels to match and run"`) is populated by positional `@flow` args too.
- `pkg/env/cmd/runtime.go` `prepRuntime`: `r.Load()` → `r.EnrichWith(SkipAgenticConfig:true)`; `commonStart` post-filters envs with `matchValRegexp`.
- `pkg/agent/cmd/runtime.go` `commonStart`: calls `prepRuntime` → `NewWithNeeds(args, rflags, Needs{Database: !needAgent, Agent: needAgent, Dagger: needAgent})`; post-filters `R.Agentics` by `Expression`, `ShowAll`/`AtMade`, `kind` regexps, positional regexps, custom filters; sorts `matches`. Old TUI reads `R.Agentics` for `$preset` (`views/chat.go:503-508`) and relies on `R.AgentConfig()` via `AR`.
- `pkg/extension/cmd.go`: `runtime.New` → `Load` → `InitServices` → `r.EnrichAgentic(nil, AgenticEnricher)` → local `agentconfig.NewConfig()`/`DecodeAgentics`/`PrepareTemplates(cfg, os.Getwd())` → `aruntime.NewRuntime(Params{DB, Config})` → `SetupModels`/`SetupTokenizer`/`StartModelInfoFetch`; WS/API commented out. Compiles today and uses `EnrichAgentic` wrapper.

---

## 6. Consolidated owner requirements (settled — not open for re-debate)

Across all five sessions and plan review comments, the owner has stated these repeatedly and explicitly:

1. **No legacy-maintenance cruft:** delete the option/flag matrix and shims. Specifically no `EnrichWith` (and no variadic `Enrich(opts...)` backdoor), no `SkipAgenticConfig`, `DecodeDatamodels`, `EnrichDatamodelValue` booleans, no pointer `Gen *GenOptions` used to enable/disable decode, no `EnrichLoad` (`Reload` renamed), and no `pkg/enrich` `KeepPattern`/`FilterNames` filter framework or its tests (filtering lives in commands).
2. **No conditionals on decode:** `enrich.All` and `R.Enrich()` do not branch on flags deciding *whether* a feature decodes. (`G.Disabled` skip in `DecodeGenerators` and `G.Disabled` in `RunGenerators` is pre-existing generator metadata behavior, not a CLI filter toggle, but be aware `Disabled` generators are currently skipped by `DecodeGenerators`.)
3. **No split decode — everything at the same time, early, and exactly once:** one `enrich.All` pass invoked from one `R.Enrich()`: agentic config + template prep, env/flow collection, datamodel `LoadHistory`+`CalcDiffs`+`EnrichValue`+`FillPath` into root value, then generator `DecodeFromCUE` over that enriched root value. Never run `DecodeGenerators` or `DecodeDatamodels` a second time after `R.Enrich()`.
4. **Filtering happens afterwards in commands (and TUI), never before decode:** `-G` generator selection, `-D` datamodel selection, `-F` flow selection, and agentic filters all run as post-filters on the already-enriched slices. Accept the consequences: unselected broken generators can now fail decode, and `LoadHistory`/`CalcDiffs` run on all datamodels even if `-D` later narrows the slice. The owner explicitly said pre-`LoadHistory` cost-saving filtering is **not** the goal.
5. **Do not restore or rename removed paths:** `Reload`, `Clear`, and gen watch/reload loops stay deleted/disabled. Future config reload is a fresh `Load`+`Enrich` snapshot swap, never in-place mutation of a live runtime.
6. **Thin `EnrichX` wrappers stay in `pkg/runtime`:** do not delete the five files, do not invent new zero-argument/collect-only signatures, and keep their existing callback (`fn XEnricher`) and `R.Stats` adapter roles. They coexist with eager `R.Enrich()`; `pkg/extension` continues to work via them.
7. **Keep moving the enricher logic, don't retire it:** core enrichment logic belongs intact in `pkg/enrich` (pure functions over nodes and plain options, no `pkg/runtime` or `pkg/gen/cmd` imports); per-command duplicate closures and `Reload` shims go away.
8. **`create` is not an exception to one Enrich:** no second CUE `Load` and no ad-hoc extra decode API. Input/prompt filling belongs in sequence with a single `Enrich` so generators run with filled inputs and decoded `In`/`Out` are not stale.
9. **One `Enrich` on `Runtime`:** owner explicitly asked "how many Enrich functions exist" after demanding one; target is `R.Enrich()` with no `EnrichWith` sibling. `EnrichX` wrappers are separate per-feature legacy-named adapters, not the main pipeline.
10. **`pkg/enrich` purity and `Needs` boundary:** `Enrich` feature set is **not** subsetted by `Needs`. `Needs` controls side-effecting infra/services/subsystem runtimes (`Database`, `Dagger`, `ContainerClient`, `Registry`, `DaggerEngine`, `Agent`, `Env`), while `Enrich()` always covers all features. `R.Agent()` returns the single core-owned `AR` built from decoded `R.AgentConfig()`.
11. **Scope discipline:** stay strictly on the Enrich cleanup and required caller migrations. `pkg/extension` is compile-upkeep only (do not migrate it to `R.Enrich()` as a showcase). Do not start PR-8/PR-9 new TUI work, do not rewrite `incept`, do not drive-by fix unrelated vet errors or OCI network tests, and do not invent wrapper APIs or contract decisions reserved for the owner. When a genuinely unsettled contract choice arises, state it plainly once rather than oscillating or silently picking and reversing.
12. **Validation means real behavior, not compilation:** must actually run `veg gen` (no extra flags, no output pipes hiding exit codes, fresh binary) and verify generator/diff3/shadow behavior, plus verify migrated commands and `create` input propagation. Report honestly anything blocked by environment (e.g., Docker daemon absence).

---

## 7. Remaining issues and risks the next plan must solve

### 7.1 Getting `diff3`/`UseDiff3` and `NoFormat` right without `EnrichWith` or variadic `Enrich`
- Core `R.Enrich()` has no access to `pkg/gen/cmd.Runtime.GenFlags`. Yet `GenOptions` exists in `pkg/enrich` and Plan B expects generator settings to flow through options rather than `pkg/gen/cmd` imports.
- Facts that make a clean resolution possible (verified in §2.3):
  - `UseDiff3` and `NoFormat` are **only read at run/write/shadow time**, not by `DecodeFromCUE`/`Initialize` (except `UseDiff3` being populated by `decodeDiff3` when `Diff3FlagSet=false`).
  - All directory/module/dep fields needed *during* `DecodeFromCUE`/`Initialize` (`CueModuleRoot`, `CueExtractDir`, `RootModuleName`, `WorkingDir`, `CwdToRoot`, `DepMapping`, `Verbosity`) **are available on core `pkg/runtime.Runtime`**. So core `R.Enrich()` can populate every decode-time `GenOptions` field itself with zero `GenFlags` access!
  - Only `Diff3` (`GenFlags.Diff3`), `Diff3FlagSet` (`R.Diff3FlagSet`), and `NoFormat` (`GenFlags.NoFormat`) are gen-command flag overrides applied on top of decoded generators. If `DecodeGenerators` sets `Diff3FlagSet=false` for a plain `R.Enrich()`, `decodeDiff3()` fills `G.UseDiff3` from CUE (`Diff3` schema default `*true` or explicit CUE value) — a clean pure decode baseline.
  - Then `pkg/gen/cmd` (in `prepRuntime` after `Enrich`+`SelectGenerators`+`Initialize`, and `create` after `Enrich`+selection, before `RunGenerators`/`LoadShadow`) can apply CLI overrides `G.UseDiff3` (respecting resolved `Diff3FlagSet`/CUE semantics) and `G.NoFormat` directly to `R.Generators` — no re-decode, no second `Enrich`, no `GenFlags` field on core `Runtime`, and `runGen`'s diff3 default rule resolved *before* applying overrides (e.g., move the default computation to a helper called in `prepRuntime` before applying overrides, or right before `runGen` in `gen` where overrides are applied).
  - Caution on exact legacy flag semantics: in legacy code `G.Diff3FlagSet = R.Diff3FlagSet` and `G.UseDiff3 = R.GenFlags.Diff3` were assigned *before* `DecodeFromCUE`. If `Diff3FlagSet=false`, `decodeDiff3()` overwrote `UseDiff3` from CUE (default `true`). If the owner/legacy behavior intends `runGen`'s `Diff3=true` default to force `UseDiff3=true` for `veg gen` regardless, setting `UseDiff3=true` post-decode when `!Diff3FlagSet` (per `runGen` rule) reproduces `runGen`'s intent; setting `Diff3FlagSet=true` in `GenOptions` from a pre-resolved default would suppress CUE `Diff3: false` overrides. Whichever precise precedence is implemented (recommend: `GenOptions` pure decode with `Diff3FlagSet=false` letting CUE decide, then gen caller applies explicit `Diff3` flag/default override with documented precedence), it **must** be asserted by a unit test and verified on `veg gen` with a shadow merge/conflict check so `UseDiff3=false` can never silently pass again. Also account for subgenerators: `RunGenerator` (`runtime.go:115`) and `write.go:104` already copy `G.UseDiff3` to subgens at run/write time; `copyGenMeta` handles decode-time subgen values.
  - Also note `-3` shorthand: `runGen` scans `os.Args` for `--diff3` or `-D`, missing `-3` (actual shorthand). Keep exact legacy rule unless intentionally fixing and noting `-3` — do not silently change flag precedence.

### 7.2 Filter matcher placement when `pkg/enrich/filter.go` is deleted
- Owner considers `pkg/enrich/filter.go` + `filter_test.go` pattern-filter helpers/tests slop.
- But retained `EnrichX` wrappers in `pkg/runtime/flow.go` and `generator.go` currently call `enrich.FilterNames`, and `flow/cmd` uses `enrich.FilterNames` while `gen` uses it for `-G`.
- Solution: move the pattern-matching helper (`KeepPattern`/`FilterNames` logic, including or intentionally documenting the `/re/` semantics) **out of `pkg/enrich`** into command-level packages (and a private `pkg/runtime` helper for the wrappers). Plain `regexp.MatchString` local helpers are fine where legacy used plain regexp (`datamodel` `-D`); preserve glob/prefix/regexp behavior expected by `-G` and `-F` CLI users rather than accidentally changing `-G` matching semantics.

### 7.3 `create` sequencing with one `Load` and one `Enrich`
- Verified mechanism: `DecodeFromCUE` looks up `G.CueValue = root.LookupPath(G.Veg.Path)` from the passed `root` value. So if `create` updates `R.Value` via `R.Value.FillPath(G.Veg.Path, G.CueValue)` **before** calling `R.Enrich()`, the single `Enrich()` decodes `G.In`/`Out` from the updated root value — no second decode needed and no stale `G.In`.
- How to run `handleGeneratorCreate` before generator decode when `runCreator` loops over `R.Generators`:
  - `handleGeneratorCreate` only needs `G.CueValue` (set `G.CueValue` from `node.Value` / `root.LookupPath(Veg.Path)`), `G.Veg.Path`, `G.Veg.Metadata`/`G.Name` (set by `enrich.Generators` / `gen.NewGenerator`), and `G.Verbosity` (set from `R.Flags.Verbosity`).
  - So `create` can: `Load()` → collect candidate generators via pure collection (`enrich.Generators(R.Nodes, rootModule)` — **collection only, no `DecodeFromCUE`**, so no `Initialize`/partial registration side effects) → apply `-G` post-filter to pick creator(s) → run `handleGeneratorCreate` + `R.Value.FillPath` for those selected Gs → call `R.Enrich()` **once** → re-apply `-G` selection post-filter on `R.Generators` (because `Enrich()` repopulates `R.Generators` from all nodes) → apply run flags (`UseDiff3`/`NoFormat`) → `RunGenerators`/`WriteOutput`.
  - Caveat to check: `handleGeneratorCreate` and `runCreator` read `G.Veg.Gen.Creator`/`G.Name`/`G.CueValue` — confirm nothing in `handleGeneratorCreate` depends on `DecodeFromCUE`-only fields (`In`, `Templates`, etc.). Verified above: it reads `Create.Args`, `Create.PreFlow`, `Create.Message.Before`, `Create.Input`, `Create.Questions`/`Prompt`/`Output` from `G.CueValue`, all CUE lookups — none depend on prior `DecodeFromCUE`.

### 7.4 Eager unfiltered decode blast radius on non-gen entrypoints
- `R.Enrich()` running full generator `DecodeFromCUE` + `DecodeDatamodels` means:
  - `agent`/`flow`/`env`/`cuecmd` commands now decode all generators in the loaded module. `DecodeFromCUE` runs `Initialize()` which loads disk templates/partials/statics from `CueModuleRoot` and checks `ModuleName` in `DepMapping` (`calcBasePath`). Generators whose `ModuleName` or template dirs are misconfigured (or modules not vendored/extracted) can now fail startup of *unrelated* commands. Under the owner's settled contract this is accepted ("unselected broken generator failing decode is accepted under eager-everything"), but it must be **tested against the repo's own `.veg` and `examples/` inputs** so the main repo commands don't break on existing generators.
  - `cuecmd` and `datamodel/cmd` now run `EnrichValue` + `FillPath` into `R.Value` (previously passed `enrichValue=false`). This changes `R.Value` for `cuecmd` `eval`/`export` outputs by injecting datamodel history/enriched values into `R.Value` — intended by "unconditional single pass", but must be smoke-tested for spurious CUE errors.
  - `NewWithNeeds` (used by `agent` `commonStart`) now also decodes all datamodels and generators on `veg agent list`/`chat`. `LoadHistory`/`CalcDiffs`/`EnrichValue` run on every agent command startup; startup latency and failures need a real `agent list` run check.

### 7.5 `AdhocGen` (`-T`) and `Initialize()` naming collision
- `pkg/gen/cmd/load.go` currently defines a method `func (R *Runtime) Initialize() error` which merely calls `CreateAdhocGenerator()` — distinct from `gen.Generator.Initialize()`. Keeping `Initialize()` wrapper or replacing with direct `CreateAdhocGenerator()` calls is fine, but be explicit: `Enrich()` decodes project generators only; `CreateAdhocGenerator()` builds and `Initialize()`s its own `AdhocGen` without `DecodeFromCUE`. Do not pass `AdhocGen` through `DecodeGenerators` (would double-initialize or decode unexpected paths). Also check `AdhocGen.UseDiff3`/`NoFormat`: previously `DecodeGenerators` wasn't applied to `AdhocGen`, and `CreateAdhocGenerator` doesn't set `UseDiff3` — apply consistent flag settings or preserve legacy behavior deliberately.

### 7.6 Stats and `NewWithNeeds` consistency
- If `R.Stats` `enrich/agent|env|data|gen|flow` keys should not print `0s` after unified `R.Enrich()`, `enrich.All` (or `Result`) must expose per-feature durations (or `R.Enrich()` must time its phases) and call `R.Stats.Add` with those exact five keys. Wrapper methods keep recording their own stats when called by legacy/extension paths.
- Once `R.Enrich()` always populates `agenticConfig`, `InitAgent`'s `cfg == nil` fallback becomes redundant in `NewWithNeeds` flows (harmless if kept calling `R.Enrich()` once when config is nil).
