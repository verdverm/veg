# Veg generation architecture: project gen, adhoc, and feature removal

## Purpose and scope

This document defines the **target behavior and ownership boundaries** for generation after the runtime-cleanse work. It is not an implementation script. Code structure and call sites should be chosen from the current tree and these invariants, not copied mechanically from an earlier plan.

The change has four related goals:

1. Separate CUE-defined project generation from one-off template/data rendering.
2. Give diff3 and formatting each one source of truth.
3. Remove generator watch support completely rather than retaining its disabled shell.
4. Remove duplicated mechanisms introduced during earlier Enrich attempts without reopening the settled core runtime architecture.

Evidence reviewed includes the runtime-cleanse pitstop plan/report/review, the repeated-failure analysis, all six session summaries under `.sessions/veg/`, and the current gen/cmd, gen engine, runtime loading, create, CLI generator, schema, watch, and shadow code.

---

## 1. Architecture, not another compatibility layer

### Core runtime remains settled

`0d79faf` established the correct main architecture and it must remain intact:

- One non-variadic `R.Enrich()` calls one eager, unfiltered `enrich.All` pass.
- Every feature is decoded once; command selection happens afterward.
- There are no decode toggles, `EnrichWith`, variadic enrichment, `EnrichLoad`, `Reload`, or `Clear`.
- The five `EnrichX` adapters retain their signatures, callbacks, stats, and matcher behavior. `pkg/extension` remains on its current path; its duplicate agentic decode is a known deferral, not part of this work.
- `pkg/enrich` remains independent of `pkg/runtime`, `pkg/gen/cmd`, and the CLI.

Adhoc is not a new selective-enrichment exception to that architecture. It is a different operation with no project features to enrich. Its input needs `Load`; constructing and rendering a synthetic generator does not require agentic config, datamodel history, flows, envs, or decoded project generators.

### Two commands, two ownership models

| Concern | `veg gen` | `veg gen adhoc` |
| --- | --- | --- |
| Purpose | Run generators declared in CUE | Render flag-described template/data mappings |
| CUE work | `Load` → full `Enrich` | `Load` only |
| Generator source | Fresh instances decoded by `enrich.All` | One synthetic generator built from flags |
| Selection | Post-decode `-G` on `Veg.Metadata.Name`; empty selects all | None; never touches project generator slices |
| Diff3 | CUE `Diff3`, default true | Always false |
| Formatting | CUE generator/file `Formatting` | Always enabled for template output |
| Shadows | Project diff3 behavior | Never read, written, or cleaned |
| Flows | Existing PreFlow/PostFlow and `--exec` behavior | None |
| Execution | Exactly once | Exactly once |
| Watch | Removed | Removed |
| Flags | `-G`, `-O`, `--keep-deleted`, `--exec` | `-T`, `-P`, `-O`, `--as-module` |

`-O` has the same purpose in both commands but belongs independently to each flagpole. It is not shared runtime state. Adhoc must not synthesize a `GenFlagpole`, call project `prepRuntime`, append to `R.Generators`, or use the project `genOnce` path.

The remaining `init`, `list`, and `info` commands retain their current behavior. Parent flags are local Cobra flags, not persistent inherited flags. `info` owns `-e/--expr`; `list` has no local flags even though generated glue currently passes the global gen flagpole.

### Generated CLI remains source-driven

`design/cmds/gen.cue` is the source of truth. Generated command and flag files must not be hand-maintained. The new adhoc command naturally gets `Gen__AdhocFlagpole` / `Gen__AdhocFlags` from the existing generator.

The design should explicitly describe gen/adhoc run bodies and the existing init/list/info bodies rather than depending on user edits preserved by diff3. Current `.veg/shadow/cli/cmd/veg/cmd/gen.go` still contains `not implemented`, while the working file carries execution and mode-inspection edits. Moving those intentions into design removes both the hidden hand-edit dependency and obsolete mode/watch inspection.

---

## 2. One source of truth per behavior

### Diff3

For project generation, CUE `Diff3` is the only authority. The schema default remains true. Adhoc has a fixed false value; create has a fixed direct-write policy.

Remove the entire competing flag-resolution stack, not just its worst function:

- `--diff3` / `-3` and `GenFlags.Diff3`
- `ResolveGenDiff3Defaults` and its `os.Args` scan
- `ApplyGeneratorFlags` / `applyGeneratorFlagsTo`
- `Runtime.Diff3FlagSet`
- `Generator.Diff3FlagSet`
- `GenOptions.Diff3` and `GenOptions.Diff3FlagSet`

There is no replacement override and therefore no need for a Cobra `Changed` bit. `decodeDiff3()` always decodes CUE. Existing parent-to-subgenerator propagation during run/write remains; it is runtime composition behavior, not another configuration source.

Shadow behavior follows the decoded value. Project generators with diff3 disabled should avoid `LoadShadow` as well as shadow writes and cleanup. Adhoc bypasses the project shadow path categorically, even though its false value would also make low-level shadow branches no-ops.

### Formatting

Remove `--no-format`, `GenFlags.NoFormat`, `Generator.NoFormat`, `GenOptions.NoFormat`, and the `NoFmt` render parameter. `RenderTemplate` always reaches `FormatRendered`.

For project files, `FormatRendered` continues honoring CUE `File.FormattingDisabled` and custom formatting config. Adhoc explicitly sets every file's `FormattingDisabled=false`, so "always format" is true by construction. Existing `NoFormatterError` tolerance and data-file encoding remain intact; "always format" does not mean routing data output through template formatting.

### Decode-only generator options


> - (imo) There should NOT be a GenOptions to enrich at all, this continues to be a code smell (imo)
> - DecodeFromCUE is redundent as a function name, we only ever decode from cue


`enrich.GenOptions` contains only values required by `DecodeFromCUE` / `Initialize`: verbosity, module roots/directories, working-directory relationships, and dependency mapping. Run/write policy does not belong there.

`RootModuleName` has one owner in `enrich.Options`. `enrich.Generators` already assigns it to collected generators, so duplicate assignment and silent backfill in `enrich.All` can disappear. The module-author warning can use each generator's recorded value.

---

## 3. Adhoc behavior is complete and self-contained

The current adhoc builder contains useful parsing and mapping behavior that should be retained, but its inputs and output should no longer depend on project runtime flags.

An explicit adhoc options value carries template mappings, partials, and outdir. The builder returns the synthetic generator rather than mutating a project generator slice. Its hand-built metadata should include `Veg.Metadata.Name = "AdhocGen"`; `FindVegs`' normal metadata fallback does not run for synthetic nodes.

Adhoc requires at least one `-T`, including when scaffolding a module. Empty invocation should explain that requirement rather than silently produce no output.

The stdout path convention `veg-stdout-%d` is shared knowledge between construction and `File.WriteOutput`; make it a named `pkg/gen` constant/prefix rather than duplicating string literals. File output overwrites directly and never merges existing content.

At the engine boundary, adhoc can use `GenerateFiles` and `Write` directly with its computed output base. Those are rendering primitives. It should not call `Runtime.RunGenerator`, `Runtime.WriteOutput`, or `genOnce`, which own project shadow loading, cleanup, flows, and merge reporting. `UseDiff3=false` prevents low-level shadow writes; skipping `LoadShadow` prevents shadow reads.

### `--as-module` scaffolds only what adhoc knows

Scaffolding receives the module name and adhoc options explicitly. It uses entrypoints, top-level input fields, templates, partials, and outdir. It has no project generator names and emits no composed subgenerator references.

Remove diff3 and watch values from scaffold data/templates so generated project modules inherit normal CUE defaults. Preserve the existing module rendering and initialization behavior unless required by the new input model.

The existing mapping logic also needs to represent its own configurations correctly:

- Data mappings (`DataFormat != ""`) emit `Val` and `DatafileFormat`, not an empty `TemplatePath`.
- Template mappings emit `TemplatePath`.
- Repeated mappings express iteration through CUE comprehensions; the generated output path does not retain the CLI-only `[]` marker.
- Per-element template input uses the iterated element (`In: el`), not the parent collection path.

Scaffold validation must compile/evaluate the generated CUE, not just prove files were written.

---

## 4. Watch removal means removal

Watch is already disabled by `a14713b`; deleting its warning while leaving its schema and helpers would be cosmetic. The target has no generator watch surface or dormant support:

- CLI `-w/--watch`, `-W/--watch-globs`, `-X/--watch-fast`, associated flagpole fields, and help examples.
- CUE `WatchFull` / `WatchFast` in `schemas/gen/generator.cue`.
- Go fields, decode methods/calls, and debug output in `pkg/gen`.
- `pkg/gen/cmd/watch.go`, `shouldWatch`, `buildWatchLists`, and the disabled-watch warning/test.
- Watch values emitted by `gen init` and adhoc module scaffolding.
- Residual `WatchGlobs` / `WatchExec` in root `veg.cue` and `WatchGlobs` in the CLI creator template. These are ignored by today's open generator schema but still document/scaffold a removed feature.
- Now-unreferenced `pkg/watch/watch.go` and direct `github.com/fsnotify/fsnotify` dependency. Confirm the dependency sweep before module cleanup and preserve intentional local replace directives.

This does not remove unrelated watch mechanisms in other subsystems.

---

## 5. Create and selection preserve important behavior

> This seems to be reintroducint multi-phase decode
> Decode/Enrich happens ONCE, before the create is even understood, creates cannot be found without the enrich first and foremost, they are part of generators.
> They only get a targeted Fill after the prompt handling - NO SECOND DECODE/ENRICH SHOULD BE NEEDED (aiui)

> Additionally, this section is merging to separate concepts, it should be split

### Create

Create retains one `Load` and one full `Enrich`, but has two distinct phases around it:

1. Collect and select **undecoded** creator candidates so prompt/input handling can operate on CUE values.
2. Fill `Create.Args`, inputs, and optional flows into `R.Value`.
3. Run the single full `Enrich`, which creates fresh decoded generators from the filled root, then select again because enrichment rebuilds the slice.

The pre-decode generator objects are intentionally discarded. `DecodeFromCUE` is not idempotent on the same pointers because `Initialize()` retains template/partial registrations. Do not "optimize" this into an early decode, a second decode, or a reload shim.

Create has no gen diff/format flags. Delete all default resolution and flag application from its path. Its direct-write policy is explicit: selected create generators use `UseDiff3=false` before run/write, including subgenerators through existing propagation. This preserves scaffolding behavior without allowing CUE's normal project default to reintroduce shadow merging into new projects.

### Selection and matcher ownership

`pkg/enrich` remains free of filtering frameworks. There should be one shared implementation for the existing `/re/` (slashes retained), glob, prefix, and empty-selects-all convention, reachable from runtime wrappers, gen, and flow through `pkg/runtime`.

The duplicate copies in `pkg/gen/cmd/load.go` and `pkg/flow/cmd/runtime.go` both disappear. Gen selection belongs with generator runtime/selection logic, not in a file named `load.go` that performs no loading. Datamodel plain-regexp and agent matcher conventions are independent and stay unchanged.

The shared matcher keeps the established print-and-reject error behavior; flow's current silent-skip divergence disappears rather than becoming a fourth convention. Focused tests restore the deleted matcher coverage, including invalid patterns and slash semantics. `-G` continues matching `Metadata.Name` (`Cli`), not the `gen list` display value (`cli,veg`).

---

## 6. Decision rules for implementation

These rules matter more than matching any proposed function name or file layout:

- Delete a mechanism rather than relocating, renaming, or wrapping it.
- Keep configuration ownership visible at the command/engine boundary. Do not add exported APIs for simple internal field assignments.
- Do not reintroduce old behavior to satisfy a sentence in an earlier plan. Earlier plans themselves generated several defects.
- Do not alter core Enrich, wrapper, extension, agentic-config, TUI, datamodel, or unrelated command scope to make this refactor more uniform.
- Preserve generator composition, formatting config, flow behavior, create input timing, and diff3 merging unless this contract explicitly changes them.
- Choose the smallest coherent implementation that satisfies these invariants; do not add a parallel runtime solely to avoid editing existing helpers.

---

## 7. Evidence required for completion

Validation must demonstrate behavior, not merely successful compilation.

> it needs to be clear that...
> 1. veg env sync is redundent, it should just be `veg env export veg-cli-local`
> 2. veg (/usr/bin/local/veg) is not updated by this command, any validation should be using ./bins/veg-local

### Structural evidence

- Repository validation via `veg env sync veg-cli-local`, focused gen/enrich/runtime/create tests, and DAG tests pass.
- Generated CLI output matches design and is stable across repeated `gen -G Cli` runs.
- Removed flags fail as unknown. Adhoc help exposes only its own flags plus globals.
- Source/dependency sweeps find no remaining diff/format flag stack, generator watch fields/helpers/settings, duplicate gen/flow matcher, or stale `GenFlags.Template` / `Partial` / `AsModule` access.

> for the love of god, DO NOT ADD tests to check for removed flags

### Behavioral evidence

- **Real project diff3:** using controlled divergence among generated content, user output, and shadow content, observe merge behavior and shadow updates. Clean regeneration, exit 0, or `NumSame` is not proof. CUE `Diff3:false` bypasses shadow reads/writes as intended.
- **Real formatting:** project CUE file settings still disable/customize formatting; adhoc template output formats even with unformatted template input; data encodings remain valid.
- **Real adhoc isolation:** stdout and file output work, existing files are overwritten, no shadow files change, and an unrelated broken project generator does not get decoded. Bare adhoc reports missing `-T`.
- **Real scaffolding:** generated adhoc modules, including template/data/repeated mappings, evaluate as CUE and contain no watch or CLI-diff settings.
- **Real create:** a non-interactive command-path run with `path=value` input places that input in rendered output through one Load/Enrich and performs direct writes. Helper-only tests are insufficient.
- **Regression smokes:** `gen list`, `gen info`, `gen init`, `datamodel list`, `env list`, `agent list`, `eval`/`export`, and flow `-F` / positional `@flow` selection work.

> these are not really regression "smokes" - they are wholly inadequate

Use a fresh exported `./bins/veg-local`, explicit paths, and no output pipes. Restore controlled divergence/temp output afterward. A formatter-status failure caused by an unavailable Docker socket is an environment blocker, not a passing behavioral test.
