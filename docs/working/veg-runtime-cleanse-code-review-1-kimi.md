# Veg runtime cleanse — branch code review 1 (qwenf)

Review of `veg-runtime-cleanse` at `be8a6e4`, relative to merge-base `c744f58`. The review covers the full branch, with particular attention to the gen/adhoc work after `0d79faf`.

The six runtime-cleanse working documents and six referenced session summaries were read in full. Findings below distinguish confirmed defects from intentionally deferred architecture debt and pre-existing problems.

## Verdict

**Not ready to merge.** The central Enrich and generator cleanups are substantially correct, but the branch contains a broken test package, broken agent prompt loading, unreachable queue recovery, scaffolded modules that cannot load their templates, and several lifecycle/queue regressions. Required command-level validation is largely absent.

## Findings

### [FIXED] 1. `pkg/gen/cmd` tests do not compile (High)

<!-- dumb agent gave me a diff that removed it... -->

`pkg/gen/cmd/init_test.go:82` calls `load.Instances`, but the import block at lines 3–13 does not import `cuelang.org/go/cue/load`.

Confirmed with:

```sh
go test ./pkg/gen/... ./pkg/runtime/... ./pkg/create/... ./pkg/enrich/... ./pkg/agent/runtime/... ./pkg/agent/config/...
```

Result: `pkg/gen/cmd/init_test.go:82:15: undefined: load`. Other packages in that invocation passed. `veg env export veg-cli-local` succeeded, demonstrating that the build-only export does not gate on this test package.

### 2. Agentic CUE embeds are erased before prompts are rendered (High)

`pkg/agent/config/decode.go:98-114` registers `@agentic(embed)` templates in `cfg.Templates`. `PrepareTemplates` then unconditionally replaces that map at line 129 before importing `.veg/embed` from the filesystem.

The repository uses the CUE path directly: `.veg/agents.cue:4-10` imports `.veg/embed` and marks it `@agentic(embed)`, while agents reference `promptFiles` such as `agents/coding_assistant.md`. `pkg/agent/agents/prompt.go:43-49` fails when those entries are absent. Consequently normal session creation/prompt preparation cannot find required prompt files.

`TestDecodeAgenticsEmbeds` and `TestPrepareTemplatesLoadsAndCrossRegisters` test the stages separately, so both pass without covering their composition through `enrich.All`.

### [FIXED] 3. Queue recovery and resume APIs have no production callers (High)

`NewRuntime` deliberately performs no recovery or resume (`pkg/agent/runtime/runtime.go:86-89`), but no replacement startup path calls `RecoverPrompts` or `ResumeSessionQueue`. Repository-wide references to those methods are confined to their definitions and tests (`pkg/agent/runtime/prompt.go:182,198`).

Effects after restart:

- Rows left `running` are never marked failed and never receive the synthetic interrupted tool responses implemented in `RecoverPrompts`.
- Rows left `queued` are never resumed, even when their session is loaded in the TUI. `refreshQueueStateCmd` only lists them.

`TestNewRuntimeDoesNotRecoverOrResume` proves constructor behavior but does not prove that another layer supplies the required lifecycle.

### [FIXED] 4. Failure handling strands prompts enqueued during a failed run (High)

`NotifyPrompt` records arrivals during execution as `PromptPending` (`pkg/agent/runtime/prompt.go:35-48`). On execution failure, `runPrompts` calls `haltSessionQueue`, which clears both `PromptRunning` and `PromptPending` (`:82-86,98-104`).

Any prompt enqueued while the failed batch was running can therefore remain durable in `queued` state with no notification left to trigger another claim. The new tests initialize `PromptPending=true` and assert that it is cleared, encoding rather than detecting the loss.

The same halt policy also contradicts the comment that only later batches stay queued: notifications for later work are discarded along with the halt.

### 5. Adhoc module scaffolding embeds from the wrong directory (High)

`adhocAsModule` writes copied assets to root-level `templates/` and `partials/` (`pkg/gen/cmd/init.go:143-190,327-337`) but writes `gen/embed.cue` containing:

```cue
_templates: _ @embed(glob="templates/*",type=text)
_partials:  _ @embed(glob="partials/*",type=text)
```

at lines 490–494. Globs in `gen/embed.cue` resolve beneath `gen/`, so the expected files would be `gen/templates/*` and `gen/partials/*`, which are not created. `gen/gen.cue` then looks up root-style keys such as `templates/item.txt`.

The new test expects root-level copies and then tries to compile the generated package, so fixing finding 1 should expose this defect rather than require another fixture.

### 6. Scaffolding destructively overwrites the caller's current module (High)

Both `InitModule` and `adhocAsModule` write fixed relative paths including `cue.mod/module.cue`, `gen/gen.cue`, `gen/embed.cue`, and the supplied top-level CUE file (`pkg/gen/cmd/init.go:81-102,289-345`). There is no destination-directory argument, empty-directory check, or existing-file protection. Dependency fetching also runs in the current directory.

Running `veg gen adhoc ... --as-module example.com/scaffold` from this repository overwrote its `cue.mod/module.cue` before `mod tidy` failed. The original file was restored. This behavior existed before the branch, but the new adhoc command expands exposure to it and the new embedded-copy code adds more overwrites.

The implementation needs an explicit output root or a hard refusal to scaffold into a non-empty/current CUE module before any writes.

### 7. CLI creator scaffolds an obsolete CUE module (High)

`catalogs/gen/cli/creators/creator.cue:93-102` moved the old module template inline without modernizing it. Created projects still receive legacy `require` syntax, `cue: "0.6.0"`, and dependencies on `github.com/verdverm/vegmod-cli:v0.8.9` and `github.com/verdverm/veg:v0.6.8`.

The migrated generator uses current CUE v0.18 `language.version`/`deps` syntax and `@embed`. A newly created CLI therefore does not match either the current module format or the current generator implementation. The create test covers only decoded input propagation, not this command's output.

### 8. Agent runtimes are not closed by their callers (Medium)

`NewWithNeeds` documents that the caller owns `R.Close()` (`pkg/runtime/services.go:147-151`), and `Close` releases the agent context, Dagger client, DB, and log file.

All agent commands call `commonStart` and return without `R.Close`, including list/bulk/eval/serve/chat and TUI entrypoints. `pkg/extension/cmd.go` likewise initializes services and an agent runtime without closing either on success or most errors. One-shot processes mask some impact; TUI and repeated in-process use retain resources and background work.

### 9. Shared Dagger environment ownership is still first-wins (Medium)

`pkg/agent/services/environ/dagger_client.go:52-58` makes `SetDefault` first-wins, while `NewRuntime` accepts per-runtime DB/Dagger/ctx parameters. A second runtime silently leaves `environ.Client()` pointing at the first runtime's service, while the second `Runtime.environ` is unused by transitional callers.

Closing the first core runtime does not clear that default. Subsequent sessions can therefore use a closed DB/client and the wrong Dagger connection. This is not merely cosmetic global state; it violates the explicit parameter ownership introduced by PR-6.

### 10. Prompt queue batching mixes incompatible payloads (Medium)

`ClaimNextPrompts` claims all queued rows for a session. `executePrompt` unmarshals each into independent `ChatPayload` values but retains only `payload = next` for the first and concatenates only `Text` (`pkg/agent/runtime/prompt_execution.go:38-58`).

Agent, model, environment, and parallel-tool settings from later prompts are silently discarded. Worse, `payload.User = prompt.UserID` and `payload.Sid` come only from the first row, while `ClaimNextPrompts` does not require a user filter. If users share a session ID, later text can execute under the first user's identity. Either constrain claims to compatible identity/settings or execute separate batches.

### 11. `veg gen init` produces a generator with no embedded assets (Medium)

`newModuleGenTemplate` emits empty `EmbeddedTemplates`, `EmbeddedPartials`, and `EmbeddedStatics` (`pkg/gen/cmd/init.go:535-553`). `InitModule` creates asset directories but neither copies nor generates template content (`:108-116`).

This follows the mechanical removal of filesystem template loading, but leaves `gen init` as a stub rather than a useful generator scaffold. No test covers `InitModule` output or its subsequent use.

### 12. Custom formatter settings remain disconnected (Medium)

`pkg/gen/decode.go:372` looks up `Formatting.Foramtter`, a typo for `Formatter`. The schema and decode path expose `Formatter`, so per-file custom formatters never load.

Generator-level `Formatting.Formatters` is decoded into `Generator.FormattingConfigs`, but there are no consumers of that field. `File.FormatRendered` only uses `File.FormattingConfig`. The refactor's stated requirement to preserve custom formatting behavior is therefore unmet, although the typo is pre-existing.

### 13. Adhoc partial globs regressed to literal file reads (Medium)

The flag help describes `Partial` as file globs. `BuildAdhocGenerator` loops over `opts.Partial` and calls `os.ReadFile` directly (`pkg/gen/cmd/adhoc.go:151-158`), without the glob expansion used for templates. Existing `-P` glob usage now fails with a file-not-found error instead of registering matches.

### 14. Module scaffold mappings lose adhoc semantics (Medium)

`asModuleGenTemplate` still does not faithfully represent all accepted adhoc mappings:

- No emitted output defaults to stdout when `-O` is absent; direct adhoc uses `veg-stdout-%d`.
- `TrimPrefix` parsing is not represented in generated output paths.
- The schema case emits `In: {{ $cfg.Schema }}` rather than a CUE value/schema path rooted in the scaffold input.
- Mappings are flattened to base filenames. Two distinct directories with equally named templates cannot be scaffolded, even though direct adhoc supports them.

The new test covers only one repeated template and one partial, and cannot run until finding 1 is fixed.

### 15. Test coverage does not meet the branch's stated completion contract (Medium)

The latest plan requires real diff3 divergence, formatting configuration, adhoc isolation, scaffold validation, and a command-path create run. Current tests cover only CUE diff3 booleans, matcher behavior, input fill mechanics, and one non-compiling scaffold test.

There is no test for:

- Actual diff2/diff3 merging or shadow updates.
- Adhoc writing no shadows and ignoring a broken project generator.
- Project formatting overrides/custom formatters.
- Non-interactive `Create` with rendered output.
- Agentic decode followed by template preparation and prompt rendering.
- Startup recovery, queue resume, or notifications arriving during a failed run.

The export and `gen list` smoke are not substitutes for these behavioral gates.

### 16. Unrelated policy review documents were deleted (Low, scope)

`0e89868` deletes `docs/working/policy-error-message-code-review-1.md` and `docs/working/policy-error-message-report.md`, comprising 1,438 lines of completed review work unrelated to this branch. These should be restored independently of the runtime-cleanse document reorganization.

### 17. Minor residual cleanup (Low)

- `pkg/gen/cmd/init.go:497` leaves unused `initMsg`.
- `pkg/gen/generator.go:14` leaves unused `CUE_VENDOR_DIR`; `Generator.ExecFlows` is also unused.
- `pkg/agent/cmd/runtime.go:35-38` retains a dead no-op `AgenticEnricher`.
- `pkg/gen/cmd/runtime.go:140` still labels stats output `Hof`.

## Architecture and behavior that landed correctly

- `R.Enrich()` is non-variadic and calls one eager `enrich.All`; the rejected `EnrichWith`, `EnrichLoad`, decode toggles, and `GenOptions` are gone.
- Datamodel history/diff/value fill-back is unconditional and generator decode follows it.
- All five `EnrichX` adapters retain their signatures, callbacks, and stats; the import DAG remains in the intended direction.
- `pkg/runtime.FilterNames` is now shared by gen, flow, create, and the wrappers, with restored tests preserving slash/glob/prefix semantics. Datamodel and agent matchers correctly remain independent.
- Project diff3 is decoded only from CUE, default true; create explicitly forces direct writes. Shadow loading is skipped when diff3 is disabled.
- Adhoc uses `Load` only, builds a synthetic generator, formats template output, and bypasses project flows/shadow loading.
- Watch flags, schema fields, generator support, and `pkg/watch` were removed. `fsnotify` remains legitimately used by env/flow watch systems.
- CLI command bodies are now represented in `design/cmds/gen.cue`, and generated files/shadows no longer depend on `not implemented` hand edits.
- Agent construction now takes plain params and avoids the old core-runtime import cycle; setup errors close the partially built agent runtime.

## Deferred debt, not new findings

- `pkg/extension` intentionally retains its separate agentic decode path and the retained `EnrichAgentic` adapter. Migrating it was explicitly out of scope.
- The `Result.Timings` map and shared stats keys remain awkward and can overwrite wrapper timings with different meanings. This was already noted in the earlier review and was not part of the later cleanup.
- Eager decode of unselected broken generators/datamodels is intentional, not a reason to restore filtering.

## Validation record

Successful checks:

- `veg env export veg-cli-local` produced `./bins/veg-local`.
- `./bins/veg-local gen list` succeeded.
- `./bins/veg-local gen -G Cli -O .review-gen-out` succeeded; its generated and shadow outputs were removed.
- A repeated-template adhoc smoke produced `hello one` as expected; a deliberate diff against the unrendered template returned 1.
- Focused tests passed in `pkg/runtime`, `pkg/create`, `pkg/agent/runtime`, and `pkg/agent/config`.

Failed or incomplete checks:

- The combined test invocation failed to compile `pkg/gen/cmd` (finding 1).
- Adhoc `--as-module` failed during `mod tidy` after writing into the current module (findings 5–7).
- No valid end-to-end create, real diff3 divergence, custom formatting, queue restart, or agent prompt-rendering check was completed.
- `git diff --check c744f58..HEAD` reports trailing whitespace in one session summary and new blank lines at EOF in four generated gen command files.

The working tree was checked after cleanup; `cue.mod/module.cue` matches its original two-line content.
