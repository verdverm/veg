# Veg runtime cleanse — review of `0d79faf` and the branch

Review of commit `0d79faf` ("refactor(enrich): run one unfiltered Enrich pass and migrate command callers") and the general state of `veg-runtime-cleanse`. Companion documents: `veg-runtime-cleanse-pitstop-plan.md` (binding plan) and `veg-runtime-cleanse-pitstop-report.md` (session history).

Branch: `veg-runtime-cleanse`, merge-base with `main` is `c744f58`. Commits since main:

| Commit | Subject | Assessment |
| --- | --- | --- |
| `60b4fd0` – `8bfc11a` | PR-1 through PR-7 (infra/agent/pipeline) | Landed, valid, keep |
| `c2f5324` | move feature enrich logic to pkg/enrich | Rejected shape (toggles, split decode, pre-filters, `EnrichLoad`) |
| `0e89868` / `7242366` | pitstop docs | Plans; the subject of this review's "plan quality" findings |
| `0d79faf` | run one unfiltered Enrich pass and migrate command callers | Mixed: the core `pkg/enrich` rework is right; the diff3/flag slop it introduced is wrong |

The code builds and passes tests (owner-confirmed; `go` was not run for this review).

---

## 1. The diff3 saga: the plan made bad recommendations, and the commit followed them

This is the headline problem. The pitstop plan (`veg-runtime-cleanse-pitstop-plan.md` §6.2) explicitly instructed the following, verbatim:

> "Legacy `runGen` rule ... preserved verbatim (`os.Args` strings stay `"--diff3"` or `"-D"` ...) Move this computation into a method `ResolveGenDiff3Defaults()` on `pkg/gen/cmd.Runtime` and call it in `prepRuntime` before `R.Load()`/`R.Enrich()`"

That recommendation is wrong at every level:

1. **`create` does not even use diff3.** `ResolveGenDiff3Defaults()` is now called in `pkg/create/create.go:200`, on a create runtime, where `GenFlags.Template` happens to be empty — so the "default Diff3 to true" rule fires unconditionally in a command that never renders through diff3. Legacy `create` never touched `GenFlags.Diff3` at all. The plan's "call it in prepRuntime (and create §7.3)" sentence manufactured a new behavior for `create` out of nothing.

2. **`os.Args` scanning must not exist in this code.** The legacy `runGen` block scanning `os.Args` for `--diff3`/`-D` was itself a hack to work around the flag not being resolvable at the point it was needed (and it missed the actual `-3` shorthand — `cmd/veg/flags/gen.go:34` defines `--diff3` with shorthand `-3`, so `-3` has never been detected by that scan). Cobra/pflag already knows whether the flag was set; there is `Changed` information available at parse time, or at minimum the flagpole should carry a "was set" bit. `0d79faf` did not remove the hack — it moved the `os.Args` scan from `gen.go` into `runtime.go:73` (`ResolveGenDiff3Defaults`), which is exactly the "slop is continuously reintroduced at every attempt to clean it up" failure mode the pitstop report documents as the reason the last five sessions thrashed. The plan §6.2 even wrote the bug in as a requirement ("preserved verbatim ... `-D` quirk is unchanged").

3. **Diff3 should already be known and resolved by the time generator code runs.** The flags are parsed before any runtime construction. The "flag set" knowledge belongs at flag-parse time (a `Diff3FlagSet`/`Changed` bit on the flagpole), and then one post-decode application of overrides onto generators. What landed instead is a three-mechanism pile:
   - `R.GenFlags.Diff3` mutated by `ResolveGenDiff3Defaults()` (os.Args scan),
   - `R.Diff3FlagSet` on `gen/cmd.Runtime`,
   - `ApplyGeneratorFlags()` → `applyGeneratorFlagsTo()` mutating `G.UseDiff3`/`G.Diff3FlagSet` post-decode — while `pkg/enrich/generator.go` also still seeds `G.UseDiff3 = opts.Diff3` / `G.Diff3FlagSet = opts.Diff3FlagSet` during decode, and `DecodeFromCUE` (`decode.go:95`) also conditionally decodes `Diff3` from CUE depending on `G.Diff3FlagSet`.

   That is the same setting decided in three places by three different mechanisms. Legacy had two places; the "cleanup" added a third.

4. **`ApplyGeneratorFlags` should not exist as an API.** Per the plan's own §6.1 facts: `UseDiff3` and `NoFormat` are read only at run/write/shadow time. All that was needed is that the gen command layers set two fields on the generator slices at one call site. Instead the commit exported a public method on `Runtime`, called it in multiple places (`prepRuntime`, `create` at line 367), and then added a redundant second pass immediately after it in `pkg/gen/cmd/runtime.go:57-62`:
   ```go
   R.ApplyGeneratorFlags()
   for _, G := range R.Generators {
       if G.Name == "AdhocGen" {
           R.applyGeneratorFlagsTo(G)
       }
   }
   ```
   The loop is dead code in the general case (it no-ops when no AdhocGen exists, which is the normal case) and duplicates work when it exists — `ApplyGeneratorFlags` has already visited every generator in `R.Generators`, including AdhocGen. It also reveals the actual fragility: `AdhocGen` is appended to `R.Generators` by `CreateAdhocGenerator` after `SelectGenerators`, so the ordering (`SelectGenerators` → `CreateAdhocGenerator` → `ApplyGeneratorFlags`) is correct only by accident of call-site order — if `CreateAdhocGenerator` ran before `SelectGenerators` (the pitstop plan §2.7 warning), the adhoc generator would be filtered away or project generators would run under `-T` mode. Nothing documents or tests this ordering dependency.

5. **The `hasDiff3Flag` semantics still fire the default in unrelated commands.** `ResolveGenDiff3Defaults` gates on `len(R.GenFlags.Template) == 0` — but in `create` that's always true, so the "default Diff3 to true" rule fires on every `create` run for a mechanism that has nothing to do with create. In `gen` with `-T` it's false, so neither default nor flag-set bit is applied, leaving `Diff3FlagSet=false` and `GenFlags.Diff3=false` for ad-hoc templates — fine for ad-hoc (`AdhocGen` doesn't render with diff3), except the entire mechanism exists only to distinguish these two cases and does so via an unrelated flag's emptiness. The whole thing should collapse into: "CUE `Diff3` is the single source of truth; an explicitly-set CLI `--diff3` overrides it." One flagpole bit, one application, no scan, no `ResolveGenDiff3Defaults`, no exported `ApplyGeneratorFlags`.

6. **`GenOptions` in `enrich` still carries the diff3 flags, unused.** `pkg/enrich/generator.go` `GenOptions` retains `Diff3`, `Diff3FlagSet`, `NoFormat` — and `DecodeGenerators` seeds `G.UseDiff3 = opts.Diff3` and `G.Diff3FlagSet = opts.Diff3FlagSet` before `DecodeFromCUE`. Since core `R.Enrich()` passes `Diff3FlagSet: false, Diff3: false` (`pkg/runtime/services.go:139`), the seed value is `false`, and `decodeDiff3()` then reads CUE's `Diff3` (schema default `*true`) — meaning the `GenOptions.Diff3` seed is always wrong when non-zero and always discarded when zero. The only reason the current behavior is correct is the interaction between three mutually-cancelling mechanisms (seed → decode → re-apply). That is not a design; it is an accident that happens to sum to zero. The plan's "keep GenOptions as-is" (§4.3) recommendation carried these three fields straight through, which is how the mess survived the rewrite.

## 2. `GenOptions` in `enrich` is a code smell from the diff3 pile

`pkg/enrich/generator.go`'s `GenOptions` bundles two different categories of data:

- **Decode-time inputs** (used during `DecodeFromCUE`/`Initialize`): `Verbosity`, `RootModuleName`, `CueModuleRoot`, `CueExtractDir`, `WorkingDir`, `CwdToRoot`, `DepMapping`. These are legitimately needed before decode and belong in options.
- **Run-time overrides** (`Diff3`, `Diff3FlagSet`, `NoFormat`): consumed only at shadow/write time, and in this architecture applied post-decode by the gen command layer (`ApplyGeneratorFlags`). They do not belong in decode options at all — they are there only because `DecodeGenerators` seeds them onto `G` before `DecodeFromCUE`, a legacy habit that the post-decode application path now duplicates.

The honest target: `GenOptions` shrinks to the seven decode-time fields, `DecodeGenerators` stops touching `UseDiff3`/`Diff3FlagSet`/`NoFormat`, and gen/create applies the CLI overrides exactly once post-decode. The pitstop report §7.1 even wrote this analysis down ("Only `Diff3`...`NoFormat` are gen-command flag overrides applied on top of decoded generators") and the plan still failed to act on it, instead mandating that `GenOptions` keep all 10 fields (§4.3: "Keep `GenOptions` struct (10 fields ...) and `DecodeGenerators` logic as they are"). That is the plan preserving slop it had just diagnosed.

There is also a lesser smell: `enrich.All` silently patches `opts.Gen.RootModuleName` from `opts.RootModuleName` when empty (`pkg/enrich/enrich.go:105`), so the same value is passed twice into one options tree and reconciled by a defaulting rule. `R.Enrich()` (services.go:124-140) already sets `RootModuleName` in both places, both sourced from `R.BuildInstances[0].Module`. Pass it once.

## 3. The agent subsystem is decoded differently — and agentic config is handled inconsistently by `enrich`

Two related findings:

### 3.1 Agentic decode is a special case inside `enrich.All` while everything else is uniform

`enrich.All` (`pkg/enrich/enrich.go:48-101`) runs five stages. Stages 2–5 are uniform: collect nodes, decode/enrich, done. Stage 1 (agentic) is structurally different:

- It constructs `cfg := agentconfig.NewConfig()` inside `enrich`, calls `agentconfig.DecodeAgentics(cfg, agentics)`, then `PrepareTemplates(cfg, cwd)`, and returns `cfg` in the result.
- The other features return "collected + decoded entities" (datamodels, generators), while agentic returns a config object owned by a different subsystem (`pkg/agent/config`).
- `R.Enrich()` then assigns it to the private `R.agenticConfig` field, and `R.Agent()`/`R.AgentConfig()` read it back out.

This is the "agent subsystem is decoded differently" smell. The agent feature is the only one whose enrichment output is a config struct rather than a slice of feature entities. Two acceptable resolutions exist and one should be picked deliberately:

- (a) Move the `cfg` construction out of `enrich.All`: `enrich.All` returns `Agentics []*agent.Agentic` like the others; `R.Enrich()` (or better, `InitAgent`) calls `agentconfig.DecodeAgentics`/`PrepareTemplates` itself. This puts the agentic config assembly in the same layer that owns the agent runtime.
- (b) Keep the decode inside enrich but acknowledge `pkg/agent/config` as a first-class decoder like `DecodeGenerators`/`DecodeDatamodels`, and drop the two-step `DecodeAgentics` + `PrepareTemplates` pair being re-invoked manually elsewhere (see below).

What is not acceptable is the current middle state, where `enrich` is one caller of the pair and a manual second path still exists.

### 3.2 `pkg/extension` still does a second, manual agentic decode — the thing enrich was supposed to centralize

`pkg/extension/cmd.go:38-48`:

```go
err = r.EnrichAgentic(nil, AgenticEnricher)   // collects Agentics via enrich.Agentics
...
cfg := agentconfig.NewConfig()
if err := agentconfig.DecodeAgentics(cfg, r.Agentics); err != nil { ... }
cwd, _ := os.Getwd()
if err := agentconfig.PrepareTemplates(cfg, cwd); err != nil { ... }
ar, err := aruntime.NewRuntime(aruntime.Params{ DB: r.DB, Config: cfg })
```

This is the exact work `R.Enrich()` now does (including `agenticConfig` population) duplicated manually: collect → decode → prepare → build AR. The plan explicitly said (§12, §7.8) "`pkg/extension` — compile upkeep only; do not migrate it to `R.Enrich()` as a showcase." The result is a documented decision to leave a duplicate agent-config pipeline standing next to the unified one — the "one thing for the agent subsystem" rule violated by design decision rather than accident. Acceptable as a scoped deferral, but it must be recorded as the remaining second decode of the agent subsystem, not treated as settled. Any future change to `DecodeAgentics`/`PrepareTemplates` semantics now has to be validated against two call paths.

The plan's justification (keep `EnrichX` wrappers alive for `pkg/extension`) also produced a self-inflicted inconsistency: `EnrichAgentic` (the wrapper) exists so that `pkg/extension` can collect nodes before doing its own manual decode — and `pkg/agent/cmd/runtime.go` still defines a no-op `AgenticEnricher` function that nothing calls. That dead no-op should go the moment extension is migrated.

## 4. `pkg/gen/cmd/load.go` does zero loading — it is a copy-slop dumping ground

The file is 68 lines. Contents:

1. `SelectGenerators()` — a post-filter method. Reasonable, but named as if it belonged to a loading flow, and it lives in a file called `load.go`.
2. `keepPattern(name, patterns)` — a verbatim copy of the private `keepPattern` in `pkg/runtime/filter.go` (same body, line for line: `/re/` regexp with slashes kept, `*glob*` via `zglob.Match`, else prefix; same `fmt.Println("error:", err)` side effects).
3. `filterNames[T any]` — a verbatim copy of the private generic in `pkg/runtime/filter.go`.

So the commit renamed `pkg/enrich/filter.go` → `pkg/runtime/filter.go` (per plan §5.2: "an unexported generic ... in `package runtime` ... Use the same ported matcher in `pkg/gen/cmd`'s `-G` post-filter") and then, instead of sharing it, copy-pasted both functions into `pkg/gen/cmd/load.go`. The copy was not even forced by an import direction — `pkg/gen/cmd` may import `pkg/runtime` (`deps_test.go` allows `pkg/gen/cmd → pkg/runtime`), so a shared helper was legal; the plan's "use the same ported matcher" wording was simply not followed.

Three copies of the same matcher now exist in the tree:

| File | Function | Visibility |
| --- | --- | --- |
| `pkg/runtime/filter.go` | `keepPattern`, `filterNames` | private, used by `flow.go`/`generator.go` wrappers |
| `pkg/gen/cmd/load.go` | `keepPattern`, `filterNames` | private, used by `SelectGenerators` |
| `pkg/flow/cmd/runtime.go` | `filterWorkflows` | private, a third hand-inlined variant |

`filterWorkflows` in `flow/cmd` is worse than a copy: it is an inlined, differently-shaped duplicate (closure `keep` inside the filter function) of the same logic, with the error-handling behavior silently changed (`err == nil && match` — skip-and-continue, versus `load.go`'s `fmt.Println("error:", err); return false` — abort-on-error). Same input, different behavior for invalid patterns.

Additionally: the needless generic is now present twice. `filterNames[T any]` is a trivial map-over-slice; a generic here is not needed (it was inherited from the original `enrich.FilterNames`, but the criticism applies to both copies). And neither copy is tested anymore — `pkg/enrich/filter_test.go` was deleted and no replacement test covers the matcher, despite three implementations now existing. The pitstop plan's §8 mandated keeping that coverage; deleting it while tripling the implementation is the opposite of the intent.

What `load.go` should be: either actually own the generator loading (it currently holds none of it — loading is `Enrich()` + `SelectGenerators` + `CreateAdhocGenerator` spread over `runtime.go`, `adhoc.go`, and core services), or be deleted with `SelectGenerators` moving next to its sibling selection/flag logic in `runtime.go`. The name `load.go` is a leftover from the deleted `EnrichLoad(fast bool)` and is now misleading.

The filter machinery itself is the deeper smell: "match a metadata name against `/regex/`, glob, or prefix patterns" is now needed by gen (`-G`), flow (`-F`), datamodel (`-D` uses a fourth matcher — plain `regexp.MatchString` in `pkg/datamodel/cmd/run.go:49`), and agent (`matchValRegexp` in `pkg/agent/cmd/runtime.go`). Four different pattern semantics across four commands. The pitstop plan's answer was "filter helpers live in command packages" — which maximized duplication and minimized consistency. One shared helper with one documented syntax would collapse the divergent behaviors; the plan's own §5.2/§7.6 wording prevented this convergence, and this commit compounded it with a copy in `gen/cmd`.

## 5. Other findings from the commit

### 5.1 `enrich.All` timing bookkeeping is misplaced

`enrich.All` now populates `Timings map[string]time.Duration` and `R.Enrich()` copies them into `R.Stats` guarded by `if R.Stats != nil`. Two problems:

- The timing keys duplicate the five `enrich/*` keys that the `EnrichX` wrappers also record into `R.Stats` with their own `defer`. If a command runs a wrapper and `R.Enrich()`, the stats double-count.
- The `R.Stats != nil` guard is noise: core `R` always initializes `Stats` in `New`; and a pure function returning a `Timings` map is over-engineering — it should take the stats collector or not report at all.

Minor, but it is exactly the kind of "add a map to keep parity with a legacy mechanism" move that multiplies mechanisms instead of collapsing them.

### 5.2 `create` does the collection/selection dance twice, with a manual replication of what enrich provides

`pkg/create/create.go:194-211` now inlines, by hand:

```go
if err = R.Load(); err != nil { return err }
R.ResolveGenDiff3Defaults()
rootModule := ""
if len(R.BuildInstances) > 0 { rootModule = R.BuildInstances[0].Module }
R.Generators = enrich.Generators(R.Nodes, rootModule)
R.SelectGenerators()
for _, G := range R.Generators {
    G.Verbosity = R.Flags.Verbosity
    G.CueValue = R.Value.LookupPath(cue.ParsePath(G.Veg.Path))
}
```

This is a manual re-implementation of "collect generators + post-filter + set basic fields" — a second copy of logic that `enrich.Generators` + `R.Enrich()` already provide. The plan §7.3 prescribed exactly this pre-selection dance, so the plan again produced the duplication. The flow is correct but fragile: `G.CueValue` is set here from `R.Value` pre-input-fill, then `handleGeneratorCreate` mutates `G.CueValue`, then `R.Value` is filled back, then `R.Enrich()` decodes fresh instances — so the `G` objects the create prompt loop mutated are thrown away, and only `R.Value`'s fill matters. That works only because `enrich.Generators` returns fresh instances; nothing in `create` documents this dependency.

Also in `create`: the input test (`create_test.go`) calls `enrich.DecodeGenerators(gens, root, enrich.GenOptions{})` directly from the test — acceptable as a unit test, but it encodes the mechanism (collection → handleGeneratorCreate → FillPath → DecodeGenerators) rather than the command path. A real end-to-end `create` smoke (plan §8.4 item 3) is still the missing validation.

### 5.3 `DecodeDatamodels` signature collapse is good — and callers are consistent

`pkg/enrich/datamodel.go` now always runs `LoadHistory`+`CalcDiffs`+`EnrichValue`+`FillPath`. Correct per the plan. `pkg/datamodel/cmd/run.go` correctly post-filters. `pkg/cuecmd/common.go` correctly relies on the unified pass. This part of the commit is clean.

### 5.4 `flow/cmd` grew a 30-line hand-inlined filter for a compile-only requirement

Plan §7.6: "`pkg/flow/cmd` — out of scope (compile-only if forced) ... apply the minimum compile-only edits". The commit added 30 lines of `filterWorkflows` (a fourth matcher variant). The minimal edit was reusing a shared helper — `pkg/flow/cmd` imports `pkg/runtime`, so an exported `filterNames`/`keepPattern` there was reachable without any copy. Compile-only scope was expanded into a new copy of slop in an out-of-scope package.

### 5.5 Test coverage added in `enrich_test.go` tests the mechanism, not the command

`pkg/gen/cmd/enrich_test.go` builds a synthetic `Runtime` and calls `ApplyGeneratorFlags`/`SelectGenerators` directly. The diff3 assertions (schema-default true; explicit flag override; CUE false) are the ones the plan §8.2 mandated, and their existence is a net win. But:

- They never exercise `ResolveGenDiff3Defaults` (the os.Args scan) — the one function whose behavior depends on process-level input, i.e., the least unit-testable and most suspect code in the pile. The scan is untested and untestable without refactor; that alone argues for deleting it in favor of a flagpole-level "set" bit.
- They don't cover `prepRuntime`'s actual ordering (`SelectGenerators` → `CreateAdhocGenerator` → `ApplyGeneratorFlags` → adhoc-loop), which is where the `-T` regression risk lives.

### 5.6 Naming/documentation drift

- `pkg/gen/cmd/load.go`'s filename is misleading (see §4).
- `applyGeneratorFlagsTo`'s comment says "Explicit --diff3 flag overrides CUE Diff3; otherwise CUE's decoded Diff3 (default true) stands" — accurate, but it documents precedence that is implemented across three files (`DecodeGenerators` seeding, `decodeDiff3` conditional, this method). The precedence cannot be understood from one place.

## 6. What the commit got right

Credit where due — these are the real fixes and should be preserved:

1. `enrich.Options` is now `{Cwd, RootModuleName, Value, Gen}` — all decode toggles (`SkipAgenticConfig`, `DecodeDatamodels`, `EnrichDatamodelValue`, pointer `Gen *GenOptions`) deleted; `Gen` is a plain value.
2. `R.Enrich()` is non-variadic, no `EnrichWith` sibling, one unconditional pass; `EnrichLoad`/`localEnrich`/`genOptionsValue`/`Initialize()`-wrapper deleted from `gen/cmd/load.go`.
3. The runGen `os.Args` scan was removed from `gen.go`'s hot path (moved, not deleted — see §1 — but the late-mutation ordering trap that sank session `7ab5282a` is gone).
4. `DecodeDatamodels` lost the `enrichValue bool`; datamodel fill-back is unconditional; all command paths (`cuecmd`, `datamodel`, `env`, `flow`, `gen`, `create`) run `Load → Enrich → post-filter`.
5. `pkg/enrich/filter.go` + `filter_test.go` deleted from enrich (though mishandled — see §4).
6. `Timings` flow into `R.Stats` with the legacy five keys (implementation nit in §5.1, intent is right).
7. `create` fills inputs before the single `Enrich()`, so `G.In`/`file.In` are fresh (the exact stale-input regression of session `7ab5282a` avoided), with a unit test asserting it.

## 7. Recommended actions (priority order)

1. Kill `ResolveGenDiff3Defaults` and the `os.Args` scan. Replace with a `Diff3FlagSet`-style bit recorded at flag parse time on `flags.GenFlagpole` (pflag knows what was set). Delete `GenOptions.Diff3`/`Diff3FlagSet`/`NoFormat` seeding in `DecodeGenerators`. The precedence becomes: CUE `Diff3` decodes freely; the gen command layer applies an explicit CLI override post-decode in exactly one place.
2. Un-export or dissolve `ApplyGeneratorFlags`. One unexported helper applied once per command path (gen: after select+adhoc; create: after final select). Delete the duplicated AdhocGen re-application loop in `prepRuntime`.
3. Delete the copies in `pkg/gen/cmd/load.go` and `pkg/flow/cmd/runtime.go`. Move `keepPattern`/`filterNames` to one shared home (exported from `pkg/runtime` is fine given the existing import DAG) with one documented pattern syntax; restore the deleted `TestKeepPattern` coverage against the single implementation. Reconcile `filterWorkflows`' skip-on-error semantics with the shared matcher (pick one).
4. Rename or empty `pkg/gen/cmd/load.go`. `SelectGenerators` belongs next to the gen flag logic in `runtime.go`; the file otherwise contains two stolen helpers and nothing that loads.
5. Trim `GenOptions` to the seven decode-time fields and stop passing `RootModuleName` twice into `Options`/`Options.Gen`.
6. Pick an owner for agentic config assembly. Either move `DecodeAgentics`+`PrepareTemplates` out of `enrich.All` into `InitAgent`, or migrate `pkg/extension/cmd.go` off its manual second decode. Delete the no-op `AgenticEnricher` in `pkg/agent/cmd/runtime.go` at the same time. Do not leave multiple call paths for the same decode.
7. Add the missing behavior gates the plan already demanded and were skipped: real `./bins/veg-local gen` (no flags/pipes) with shadow merge verification, and a non-interactive `create` run proving filled inputs reach output through the command path.
8. Scope regression to check: `veg flow` with `-F`/positional `@flow` args still matches only via the flow/cmd matcher (skip-on-error semantics); verify no user-visible behavior change if/when the matcher is unified.

## 8. Structural verdict

The branch's core direction (one `Enrich`, unfiltered, exactly-once decode, post-decode filtering in commands) is correct and is now implemented. What remains is the residue the pitstop report documented five times: the diff3/flag plumbing got rewritten into new shapes rather than resolved, the filter matcher got copied into three packages rather than shared, the agent config decode got left duplicated rather than owned, and `load.go` kept its name while losing its purpose. Each of these traces directly to a plan recommendation (§6.2 os.Args preservation, §4.3 keep GenOptions as-is, §5.2 "same ported matcher" without a home, §12 extension deferral) — the plans are not merely descriptive of the mess, they are generative of it. Any future session working this branch should treat plan §6 as suspect and re-derive the diff3 design from the facts in report §2.3/§7.1 rather than from the plan's instructions.
