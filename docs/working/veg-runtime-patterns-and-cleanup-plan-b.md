# veg runtime patterns and cleanup plan B

Companion and successor draft to [`veg-runtime-patterns-and-cleanup-plan.md`](./veg-runtime-patterns-and-cleanup-plan.md) ("plan A") and [`veg-runtime-patterns-and-cleanup.md`](./veg-runtime-patterns-and-cleanup.md) (the current-state research report). Plan A's verified code citations remain the factual baseline; this draft reconsiders the architecture and sequencing after the owner comments in plan A §8 and §Track A. Citations checked while preparing plan B were re-verified against the working tree.

---

## 1. What changes from plan A

Plan A had five structural blind spots exposed by review:

1. **It treated `pkg/extension` and the Echo/WS server as first-class migration targets.** The extension and its HTTP/WS API are unused and are not a compatibility priority. The future server is a `veg server` command (not yet built), with a later extension update after that. Consequently, `AR` construction must not require Echo, `api.Setup`, WS handler registration, port `:2257`, `ar.Run()`, or registrar goroutines. `pkg/extension` gets mechanical compile fixes only when shared signatures change — no dedicated migration branch, no preserved `ar.Run()` design constraint, and no migration-order slot ahead of real consumers.
2. **It preserved prompt recovery/resume semantics instead of questioning them.** Auto-recovery followed by auto-resume contradicts the stated purpose of recovery (no automatic re-execution because tool side effects cannot be undone) and can restart work after failures or crashes. Beyond startup, `runPrompts` currently keeps claiming queued work after `executePrompt` fails. Failure must stop queue draining for that session.
3. **It buried `Needs.Infra` late in Track C.** Infra ensuring plus a single core-owned Dagger client is exactly the kind of isolated slice that helps the bigger tasks and should land early on its own merits.
4. **It treated `Reload` and `gen` watch coupling as an architectural constraint on `Enrich`.** The only reason `gen` reloads in a loop is watch mode. Watch/reload is to be disabled or commented out for now so new shapes are not bent around it. Future config hot-reload (for example in `veg server`) is a fresh load/enrich snapshot swap, not in-place `Clear()` on a live runtime.
5. **It over-corrected on core ownership into "subsystems receive only copied values and never reach core services."** The cleaner model separates **import direction** from **service ownership and runtime access**:
   - Shared services (sqlite DB, Dagger client connection/query, and later the service registry entries such as Echo) live on the core `pkg/runtime.Runtime` and are owned for application lifetime.
   - Subsystems get access to those core-owned services. Where a package already sits above `pkg/runtime` (for example `pkg/env/cmd`, `pkg/tui`, CLI entrypoints), direct access to `*runtime.Runtime` is natural. Where a package must not import `pkg/runtime` (`pkg/agent/runtime` and its handlers), access comes through narrow, consumer-defined capability interfaces or shared service handles passed in `Params` — not a fake copy of `Runtime` and not a factory abstraction mirroring all of core.
   - At a CLI entrypoint, the composition root can legitimately use both core and multiple subsystem runtimes. `veg tui` will eventually compose every subsystem; its near-term set is `env` and `agent`, with both sharing the **same** core Dagger client.
   - `./pkg/agent` only looks like an exception because the old TUI is wired through `commonStart` returning `(R, AR)`. Keeping `(R, AR)` for the old TUI is compatible with this model; it does not justify making `AR` server-shaped or Dagger-duplicating.

Small naming correction carried forward: the constructor parameter/local `hr` (`hr *vegruntime.Runtime`, `pkg/agent/runtime/runtime.go:85,92-95`) is leftover `hof`→`veg` naming. Wherever a core runtime variable is still needed during transition, rename `hr` → `vr` (and do the same in comments/helpers touched by these edits), rather than renaming it to something new or leaving `hr`. Plan A's `A2` snippet that hardcoded `hr.DB` is superseded.

### Binding rules that stay unchanged

- `pkg/agent/runtime` (and its `handlers/...` packages) must not import `github.com/verdverm/veg/pkg/runtime`. Guard with a dependency test.
- `BackfillAgentic` is deleted as a function: decode/template prep goes to enrichment; models, tokenizer, model-info fetch, and queue lifecycle go to explicit startup steps.
- Target `Enrich()` runs all features eagerly and unfiltered at config-load time; filtering by args/flags/expressions happens in commands/TUI afterwards. Watch/reload removal removes the excuse to leave `gen` outside that target (§4.5).
- Subsystem runtime state is not spread across exported fields on core `Runtime`. Subsystem access is via accessors (for example `R.Agent()`); shared services such as DB and Dagger are explicitly core-level and belong on core behind its service ownership/lifecycle.
- Old TUI keeps working with `(R, AR)` from `commonStart` and keeps reading `R.Agentics` for `$preset` (`pkg/agent/cmd/tui/views/chat.go:503-508`) and `common.SessionChat` (`views/root.go:986`).
- `veg env` dialing Dagger unconditionally is intentional. Flow task backends are per-run machinery, never registry services.
- One TUI composition root in `pkg/tui`: modules are handed the core runtime and resolve real services from it; configuration is resolved before module construction. Mock stores exist only in explicit test composition.

---

## 2. Import direction vs. access to core and sibling subsystems

The apparent contradiction — "each subsystem should have access to the core runtime" versus "`pkg/agent/runtime` must not import `pkg/runtime`" — dissolves once three mechanisms are distinguished:

| Subsystem / layer | May import `pkg/runtime`? | How it reaches core state and services | How it reaches sibling subsystems |
| --- | --- | --- | --- |
| `pkg/env/cmd`, `pkg/flow/cmd`, `pkg/datamodel/cmd`, `pkg/cuecmd` | Already does | Holds/uses `*runtime.Runtime` directly (or embeds it today) | Via `R` accessors/enriched slices and core services (for `env`, `R.DAG`) |
| `pkg/tui` (composition root and `modules/...`) | Already does | Receives `*runtime.Runtime` in `Module(R)` and `compose(R)` | Via `R.Agent()` and other core accessors (`R.Agentics`, `R.Envs`, env helpers); modules never construct subsystem runtimes themselves |
| CLI entrypoints (`pkg/agent/cmd`, future `veg server`) | Already does | Owns `R` lifecycle (`New`/`Init`/`Close`), passes `R` to `commonStart`/`tui.InitialModel` | May hold both `R` and `AR` (old TUI); wires cross-subsystem needs once at startup |
| `pkg/agent/runtime` (`AR`) and `handlers/{common,api,ws}` | **No** | Receives narrow interfaces/handles in `Params`: `DB *gorm.DB` (or session service), shared Dagger handle / `Environ` service, session service, config, context | Does **not** import env/gen/flow runtimes. Uses core-shared services (Dagger + DB + enriched `agentconfig.Config` environ specs); if an env-specific capability is needed later, define a small consumer interface in the consuming package and satisfy it at the composition root |

Two guardrails prevent repeating past tangles:

1. **Narrow consumer interfaces are not the rejected `Runtime` wrapper.** Plan A and Report §2 reject an interface/factory that mirrors `*runtime.Runtime` just to hide an import. Passing a core-owned `*dagger.Query` (or Dagger service handle) and `*gorm.DB`, or an `EnvironProvider`/`DaggerHandle` interface with only the two or three methods `environ` uses, is ordinary dependency injection of a service. Never pass a catch-all `Core interface{ ... 30 methods ... }`.
2. **Core does not import sibling command packages.** `pkg/runtime` importing `pkg/gen/cmd` would cycle (`pkg/gen/cmd` already imports `pkg/runtime` — verified in `pkg/gen/cmd/runtime.go:12`). Likewise `pkg/runtime` importing `handlers/ws` works only after `handlers/ws` drops `pkg/runtime`, but WS registration belongs to server composition, not default `AR` construction.

### Revised package DAG

```text
pkg/veg, pkg/agent/config, pkg/agent/services/*, pkg/agent/models
  ↑
pkg/agent/runtime (AR: sessions, prompt executor, subscriptions, models, config)
  ├─ handlers/common (context + ChatRuntime/common.Runtime interfaces; no pkg/runtime import)
  ├─ handlers/api    (optional REST route mounting onto a supplied *echo.Echo)
  └─ handlers/ws     (above AR for WS handler map registration; imports AR, not pkg/runtime; not imported by AR)
pkg/enrich (pure feature decode over nodes + explicit options; NO pkg/runtime, NO pkg/gen/cmd import)
pkg/runtime (core: CUE Load, R.Nodes, Enrich, shared services DB/Dagger, private agentRT + R.Agent())
  ↑
pkg/tui, pkg/agent/cmd (old TUI via commonStart -> (R, AR)), pkg/extension (minimal compile upkeep only)
  (future) veg server composition (Echo/API + WS SetupHandlers + listener lifecycle + server-owned executor policy)
```

Note that `pkg/agent/runtime` importing `handlers/api` and `handlers/common` (today's state) is fine as long as `initServer` is no longer run unconditionally by `NewRuntime`. `handlers/ws` remains outside `AR`'s constructor and is wired by whichever server entrypoint actually serves WS (future `veg server`), not by `pkg/runtime` on behalf of `veg tui`.

---

## 3. Shared services on core, especially Dagger

### 3.1 What exists today (verified)

- `pkg/runtime.Runtime` already has `DB *gorm.DB`, `API *echo.Echo` (never assigned), and `DAG *dagger.Query` (`pkg/runtime/runtime.go:38-40`).
- `R.InitServices()` opens sqlite non-idempotently (`pkg/runtime/services.go:16-43`); only `pkg/agent/cmd/runtime.go:46`, `pkg/extension/cmd.go:28`, and `pkg/tui/app.go:65` call it.
- `R.DaggerInit()` (`pkg/runtime/runtime.go:248-259`) sets `VEG_EXPERIMENTAL_DAGGER_RUNNER_HOST` (a name the Dagger SDK does not read) and dials `dagclient.Connect(R.Ctx)` into `R.DAG`. Every `veg env` subcommand calls `DaggerInit()` and uses `R.DAG`. Today the effective `_EXPERIMENTAL_DAGGER_RUNNER_HOST` for `veg env` is set as a side effect of importing `pkg/env/incept` (`pkg/env/incept/engine.go:45-47` sets it to `container://veg-dagger-engine` in `init()`).
- Agent environ independently dials in `environ.Initialize(ctx, db)` (`pkg/agent/services/environ/dagger_client.go:29-46`): sets `_EXPERIMENTAL_DAGGER_RUNNER_HOST=container://veg-dagger-engine`, overwrites global `LE` without synchronization, runs `AutoMigrate`, calls `dagclient.Connect(ctx)` a **second** time, keeps only `dagger.NewQuery(conn)` on `localEnviron.dag`, and drops `conn` so it is never closed. `environ.Client()` panics when `LE == nil` (`:49-54`).
- `localEnviron` already holds `ctx`, `db`, `dag`, and an internal `containers` map (`dagger_client.go:17-22`). All its Dagger operations already run through `le.dag` — it does not fundamentally need to own the connection, only to use the shared one.
- Environ consumers go through global `environ.Client()` in ~20 handler spots (`handlers/common/chat.go:186,195`, `session.go:86`, `filesys.go`, `info.go:18`, `handlers/api/filesys.go`) and 11 call sites under `pkg/agent/tools/` (filesystem and exec tools). Replacing every global call in one PR is unnecessary; changing **how** `LE` is initialized is enough to unify the connection first.

### 3.2 Target: one core Dagger client shared by `env` and `agent`

Core owns Dagger as a shared service:

- Add a dedicated `daggerMu sync.Mutex` (never the embedded `sync.Mutex`) and unexported fields for the Dagger client connection (`dagClient`) plus close state, alongside existing `DAG *dagger.Query` so `pkg/env/cmd` callers keep compiling unchanged.
- `R.DaggerInit()` becomes **idempotent** per core `Runtime`:
  1. Lock `daggerMu`; return nil if `R.DAG != nil`.
  2. Resolve the runner host **only** from `VEG_DAGGER_ENGINE_ENV_VAR` (`VEG_EXPERIMENTAL_DAGGER_RUNNER_HOST`), defaulting to `container://veg-dagger-engine`. Deliberately ignore a pre-existing external `_EXPERIMENTAL_DAGGER_RUNNER_HOST` so Dagger and veg can run side-by-side against separate engines. Set `_EXPERIMENTAL_DAGGER_RUNNER_HOST` from that resolved veg value and dial with `dagclient.Connect(R.Ctx, dagclient.WithRunnerHost(host))` so `R.DaggerInit` no longer depends on importing `incept`.
  3. Dial once, store both the closable client handle and `R.DAG = dagger.NewQuery(conn)`.
- Infra ensuring is decomposed into peer `Needs` flags (`ContainerClient`, `Registry`, `DaggerEngine`) alongside `Dagger` and `Database` (`Dagger` does not implicitly enable them); `EnsureInfra()` (`pkg/infra`, re-exported/delegated in `pkg/runtime/infra.go`) remains an aggregate helper and is idempotent (`container.InitClient()` guarded by `sync.Once`, mutex-serialized checks, registry skipped when `RegistryManaged` is false).
- Environ stops dialing on its own:
  - Introduce `environ.New(ctx context.Context, db *gorm.DB, dag *dagger.Query) (*localEnviron, error)` (or an exported `Service` interface/type; keeping `localEnviron` internally and exporting the interface or accessor methods avoids renaming every method) that runs `AutoMigrate`, stores `ctx`/`db`/`dag`, and never calls `dagclient.Connect` or `os.Setenv`.
  - Keep a transitional `environ.Initialize(ctx, db, dag *dagger.Query)` or package-level registration `environ.SetDefault(le)` with `sync.Once`/mutex protection so existing global `environ.Client()` call sites (handlers and the 11 tool call sites) resolve to the **single instance built over `R.DAG`**. Do not allow a second `Initialize` to silently overwrite `LE` and dial again; either return the existing instance or error.
  - Longer term (incremental, not blocking): pass the environ service through `common.Runtime`/`ChatRuntime` and tool-build dependencies (`agents.BuildAgentWithSystemPrompt` already takes dependencies; thread an environ interface there) and shrink `environ.Client()` to zero callers before deleting the global. This is Track E/later cleanup, not a prerequisite for sharing the Dagger connection.

### 3.3 What `env` and `agent` actually share

- The runtime resource they share immediately is the **Dagger connection/query and engine/registry infra**, plus `R.DB` for persistence.
- Agent environ specs come from `@agentic(environ)` decode into `agentconfig.Environ` (`Spec` and `SpecValue cue.Value`, `pkg/agent/config/types.go:215-216`), converted to `environ.EnvironCreateOptions.EnvValue` in `ensureEnviron` (`handlers/common/chat.go:168-176`), and evaluated by `dag.NewClient(le.ctx, le.dag).Container(opts.EnvValue, false)` (`pkg/agent/services/environ/dagger_env_create.go:45-56`). That path uses `le.dag` — so pointing `le.dag` at `R.DAG` makes `agent` use the exact same Dagger session and engine query builder as `env`.
- `ar.Envs` is dead (never populated non-nil, never read); dropping it stays correct. Env CUE enrichment (`R.Envs`, currently just `*env.Env` wrappers with no extra decode, `pkg/runtime/env.go`) is still enriched for `R.Enrich()` completeness and future TUI env modules, not copied into `AR`.

### 3.4 Other core-owned services and `Needs`

- Database stays on `R.DB` via idempotent, closeable `InitServices` (`dbMu sync.Mutex`, reuse `R.DB` if non-nil, retain the `gorm.log` file handle or use GORM's underlying `sql.DB` close on `R.Close()`, keep the silent/file logger so TUI stdout is never corrupted).
- Core `Echo` (`R.API`) is **not** created for `veg agent` or `veg tui`. When `veg server` exists (or if a caller explicitly asks for HTTP routes), core can create `R.API = echo.New()` and mount agent REST routes via an exported helper on `AR` (for example `ar.MountRoutes(e *echo.Echo) error` wrapping `api.Setup(r.AppName, e, r.S, r.Agentic)`), passing the already-decoded `r.Agentic` pointer so the `ApiRuntime.Agentic` back-patch disappears.
- Session service: create once over `R.DB` (`NewSessionServiceGorm` + `AutoMigrate` + `PromptQueue` assertion), shared between `AR.S` and any TUI/REST consumer. Keep it owned by core or `AR` — simplest is `AR` constructing/caching it once from `Params.DB` (or core passing one instance in `Params`) and `AR` never rebuilding it per route. Either way there is exactly one session service and one `localSession` cache per process runtime.

---

## 4. Reconsidered subsystem contracts

### 4.1 `AR` construction: no hidden server, Dagger, or queue side effects

`pkg/agent/runtime` defines a `Params` struct of plain config values and shared service handles — never `*vegruntime.Runtime`:

```go
type Params struct {
	Ctx         context.Context          // derived with WithCancel; stored on AR.Ctx
	AppName     string                   // default "veg"
	DB          *gorm.DB                 // core-owned R.DB (session tables/migration)
	Config      *agentconfig.Config      // decoded + templates prepared before construction
	Agentics    []*agent.Agentic         // temporary only if still needed; remove once models read Config.Models
	Dagger      *dagger.Query            // core-owned R.DAG; nil allowed only for Dagger-free tests/read-only modes
	Environ     EnvironService           // optional prebuilt environ over Dagger+DB; otherwise built from Dagger when non-nil
	SessionSvc  session.Service          // optional injected; otherwise NewSessionServiceGorm(DB) once
	PromptQueue vegsession.PromptQueue   // optional injected; otherwise from SessionSvc
}
```

`NewRuntime(p Params) (*Runtime, error)` does only:

1. Context derivation (`ctx, cancel := context.WithCancel(p.Ctx)`), map/channel initialization, `r.Agentic = p.Config` (never an empty `NewConfig()` placeholder patched later).
2. Session service + `PromptQueue` wiring and migrations from `DB` (or injected `SessionSvc`).
3. If `p.Environ != nil` use it; else if `p.Dagger != nil` build environ over `p.Dagger` and `p.DB` and register it for legacy `environ.Client()` callers. If neither is present, leave environ uninitialized and make environ-dependent operations return a descriptive error instead of panicking where feasible (at minimum never construct it behind the caller's back).

Explicitly **not** in `NewRuntime`:

- No `initServer()` / `api.Setup` / `r.e` creation by default. Keep Echo/WS construction in an opt-in `InitServer(e *echo.Echo)` or server-only setup used solely by server composition (and minimal legacy `Run` support if `pkg/extension` still compiles against it).
- No `environ.Initialize` dialing Dagger itself.
- No `RecoverPrompts`.
- No `ResumeQueuedPrompts`.
- No background model-info HTTP fetch (moved to `StartModelInfoFetch`, explicitly invoked).

Then `ws.SetupHandlers(ar *aruntime.Runtime)` (after A1 signature cleanup) is called **only** by server wiring — not unconditionally by core `R.Agent()` construction for TUI use. Removing `ws.SetupHandlers` from core agent construction also means `pkg/runtime` does not need to import `handlers/ws`.

### 4.2 `Needs` on core `Runtime`

`Needs` declares **shared services and subsystem runtimes**, never per-entrypoint `Enrich` subsets:

```go
type Needs struct {
	ContainerClient bool // container runtime client initialization
	Registry        bool // managed registry container running
	DaggerEngine    bool // Dagger engine container running
	Dagger          bool // shared Dagger client R.DAG (does not imply the infra flags above)
	Database bool // sqlite R.DB via idempotent InitServices
	Agent    bool // construct AR with Config, DB, session service, and (when Dagger) environ; implies Database
	Env      bool // populate R.Envs (already part of unfiltered Enrich; reserved for env-runtime helpers)
}
```

- Infra prerequisites are decomposed into independent peer flags rather than a `Needs.Infra` bundle; for full interactive `veg agent`/`veg tui` sessions set `ContainerClient: true, Registry: true, DaggerEngine: true`.
- Keep `runtime.New(entrypoints, rflags)` working for existing call sites. Add `runtime.NewWithNeeds(entrypoints, rflags, needs)` (or `R.Init(needs)` on an `R` from `New`) executing infra prerequisites per their flags (`EnsureContainerClient`/`EnsureRegistry`/`EnsureDaggerEngine`) before shared services (`InitServices` when `Database` or `Agent`; `DaggerInit` when `Dagger` or `Agent`-with-environ) → `Load` → unfiltered `Enrich` → `AR` construction via `aruntime.NewRuntime(Params{...})`.
- Store `agentRT *aruntime.Runtime` privately plus `agentMu sync.Mutex` if lazy construction is ever added; with eager `Needs.Agent` construction, `func (R *Runtime) Agent() *aruntime.Runtime` is a plain lock-free read and repeated calls return the identical pointer.
- Store the decoded `*agentconfig.Config` on core as **config** (it is enriched configuration, not runtime/executor state — parallel to `R.Value` and `config.Veg.Tui`), unexported with an accessor or returned by enrichment, and pass that exact pointer into `Params.Config`. This resolves plan A's open decision #4 without putting runtime state on core and without an awkward result-struct handoff.
- Add `R.Close() error` cancelling owned context, closing `AR` (`AR.Close()` cancels `AR.Ctx` and stops background loops/goroutines), closing the Dagger client connection, and closing `R.DB`'s underlying `sql.DB`. `pkg/tui.Run` defers `R.Close()` after `p.Run()`.
- Never use `echo.Logger.Fatal` inside `AR` server helpers: `run.go:33` currently calls `r.e.Logger.Fatal(r.e.Start(...))` (process exit via `os.Exit(1)`). Change server start to return `r.e.Start(port)` errors and handle `http.ErrServerClosed` cleanly. `runRegistrar` (`run.go:37-55`) must select on `r.Ctx.Done()`. Neither runs in `veg agent` or `veg tui` anyway.

### 4.3 Prompt queue: stop processing the queue after failure

Verified failure mechanics in `pkg/agent/runtime/prompt.go` and `prompt_execution.go`:

1. `SessionChat` (`handlers/common/chat.go:34-48`) enqueues a durable `queued` row via `EnqueuePrompt` and calls `cr.NotifyPrompt(p.Sid)`.
2. `NotifyPrompt` (`prompt.go:35-53`) sets `s.PromptRunning = true` (or `s.PromptPending = true` if already running) and spawns `go r.runPrompts(r.Ctx, sessionID)`.
3. `runPrompts` (`prompt.go:55-88`) loops:
   - `ClaimNextPrompts` (`prompt_queue.go:145-182`) claims **all** currently queued rows for that session in one transaction, flipping them to `running`.
   - `r.executePrompt(ctx, prompts)` returns **no error** (`void`). Inside `executePrompt` (`prompt_execution.go:30-108`), any payload unmarshal error, `PreparePrompt` failure (including environ creation failure), `BuildAgentWithSystemPrompt` failure, or ADK run error marks prompts `PromptFailed` via `FailPrompt` and `return`s — **invisibly to `runPrompts`**.
   - `runPrompts` then loops straight back to `ClaimNextPrompts`, claiming and executing **more queued prompts for the session after a failure**.
   - Separately, if `ClaimNextPrompts` itself errors, `runPrompts` calls `finishPrompts` and returns; `finishPrompts` (`prompt.go:90-103`) sees `PromptPending` and calls `r.NotifyPrompt(sessionID)` again — restarting the queue drain immediately after a queue/claim failure.
4. At startup, `NewRuntime` called `RecoverPrompts` (marks all `running` rows `failed` with `"server restarted while prompt was running"`, `prompt_queue.go:225-258`), and `BackfillAgentic` then called `ResumeQueuedPrompts` (`prompt.go:176-183`), which lists every session with `queued` rows and calls `NotifyPrompt` — immediately starting execution after an unclean shutdown/failure, in whichever process happened to construct `AR` (including `agent list` via `commonStart`, and potentially `veg tui` against the shared sqlite DB).

New queue semantics:

- **`executePrompt` returns `error` (or an outcome struct with `err`)** instead of swallowing failure after marking rows failed. Keep the existing per-prompt `FailPrompt` persistence and `PromptUpdate{Err: ...}` publication.
- **`runPrompts` breaks and stops draining on failure**: if `executePrompt` returns an error (or if finalization of interrupted work fails), call a failure path that clears `PromptRunning` **and** `PromptPending` (or marks a per-session `QueueHalted` flag with the last error) and returns without claiming again. Queued rows not yet claimed remain `status = queued` in sqlite — do not fail them silently and do not run them automatically.
- **`finishPrompts` never auto-restarts on failure or cancellation**: pass a `restartPending bool` (or split `finishPromptsSuccess` vs `haltSessionQueue`) so `PromptPending` is consumed only after a clean batch completion, never after `runErr != nil`, `ctx.Err() != nil`, or a `ClaimNextPrompts` error. A subsequent user action can explicitly resume the session's queue (§4.3 resume trigger below).
- **No automatic `ResumeQueuedPrompts` at startup, anywhere** — not in `veg tui`, not in `veg agent`, not in `AR` construction. Delete `ResumeQueuedPrompts` (or retain an explicit user-invoked `ResumeSessionQueue(ctx, sid)` method that clears the halted state for one session and calls `NotifyPrompt(sid)`). Explicitly enqueuing a brand-new prompt from `SessionChat` for an idle, halted session is an explicit user action and may wake that session's drain; whether it should run previously stranded queued rows first or require an explicit "resume queued" action is a small product choice (default: an explicit new user prompt wakes `NotifyPrompt` for that session, so the user is never stuck with a dead session).
- **Recovery is server-owned and non-cross-process by default:** remove `RecoverPrompts` from `AR` construction. Only the future single-owner `veg server` executor should run recovery of orphaned `running` rows, and it must **not** follow recovery with automatic queue resumption. `veg tui` and `veg agent` (in-process interactive prompt execution via `NotifyPrompt` from that process's own `SessionChat`) never mark another process's running prompts failed at startup.
- `InterruptPrompt` vs failure: interruption today intentionally leaves durable queued prompts runnable after cancellation (`prompt.go:105-106` comment and `runPrompts` `ctx.Err()` branch). Keep intentional per-prompt cancellation distinct from **failure**; only failure/crash/claim-error halts queue progression. `runPrompts` checks `runCtx.Err()` via the existing `ctx.Err()` check — verify in tests that `InterruptPrompt` does not get reclassified as a queue-halting failure unless owner prefers otherwise.
- Also record (no drive-by rewrite needed in the first PR) that `ClaimNextPrompts` claims the whole batch while `executePrompt` uses `prompts[0]` metadata and concatenated texts and completes/fails all together (`prompt_execution.go:38-57,88-105`); halting on `executePrompt` error applies cleanly to this batch behavior because `executePrompt` already fails the claimed batch together.

Tests to add for this (pure temp-sqlite `PromptQueue` + stubbed/failing prepare or model, no Dagger): (a) two prompts enqueued for one session where the first fails execution → second stays `queued`, `FailPrompt` recorded only for failed batch, no goroutine still draining; (b) `ClaimNextPrompts` error with `PromptPending == true` → no `NotifyPrompt` re-spawn; (c) startup/`Needs{Agent:true}` with pre-existing `running` and `queued` rows → rows untouched, zero prompts claimed.

### 4.4 `BackfillAgentic` removal and model startup

Once `DecodeAgentics` and `PrepareTemplates` move to enrichment, `BackfillAgentic` (`pkg/agent/runtime/runtime.go:349-381`) reduces to model/tokenizer/metadata/queue pieces. Split explicitly:

- `SetupModels() error` on `AR`: iterate `r.Agentic.Models` (already keyed with name fallback from decode) and call `agents.ResolveModel(r.Agentic.Defaults, r.Agentic.Providers, m)` before `models.OpenAI`, avoiding double CUE decode of `r.Agentics` in both `initModels` (`runtime.go:261-290`) and `fetchModelInfos` (`runtime.go:150-180`). This also fixes the mismatch where `initModels` indexed `R.Models[m.Name]` with a potentially empty decoded `m.Name` while decode keyed `cfg.Models` by fallback name. Constructing `openaimodel.NewModel` does no network I/O; only `"openai"` and `""` providers are accepted — preserve and surface those errors.
- Tokenizer setup: `policy.ConfigureTokenizer` (`runtime.go:361-364`) mutates process-global tokenizer state. Call it once per process/config initialization (idempotent guard or documented single startup owner), returning its error.
- `StartModelInfoFetch()`: starts the existing background `/v1/models` fetch once per `AR` (guard with `sync.Once`) and preserves the mutex-guarded **immutable map swap** so `GetModelInfos()` readers never race with map writes.
- Queue startup is covered by §4.3: nothing auto-resumes; interactive sends resume through `NotifyPrompt`.
- Entrypoint callers (`pkg/agent/cmd/runtime.go:61` and mechanical compile sites) check the returned errors from `SetupModels()` instead of dropping `BackfillAgentic()`'s error. Model-info fetch failures remain non-fatal background results, as today.

### 4.5 Watch/reload disabled; `Enrich` no longer contorts around `gen`

Verified `Reload` / watch usage:

- `Reload(fast)` (`pkg/gen/cmd/load.go:7-29`) takes the embedded `R.Lock()`, calls `R.Clear()` (resets `R.Datamodels` and `R.Generators`, `pkg/gen/cmd/runtime.go:64-67`) and, when `!fast`, `R.Load()`, then `localLoad()` (datamodel enrich with `FillPath` back into `R.Value`, then generator decode).
- Call sites: initial load in `pkg/gen/cmd/runtime.go:47` (`Reload(false)`), watch loop closures in `pkg/gen/cmd/gen.go:69-87` (`Reload(fast)` on file events), and `pkg/create/create.go:196` (`Reload(false)`) plus `:351` (`Reload(true)`) to re-decode after filling create inputs into `R.Value`.
- Watch mode triggers only via `shouldWatch(R.GenFlags)` (`pkg/gen/cmd/watch.go:17-19`: `--watch`, `--watch-full`, `--watch-fast` flags). When enabled, `runGen` (`gen.go:55-95`) blocks forever on an empty `WaitGroup`.

Plan:

1. **Disable watch now.** In `pkg/gen/cmd/gen.go`, short-circuit `doWatch` after `genOnce()` (or reject watch flags with a clear error such as `gen --watch is temporarily disabled during runtime cleanup`; running once and printing a deprecation notice is friendlier for existing scripts — pick run-once + warning, or error if silent ignoring is considered dangerous; state the choice in the PR). Comment out / remove the `watch.Watch` goroutines and the empty `wg.Wait()` block so `gen` never blocks on a watcher and no watch path invokes `Reload`.
2. **Shrink `Reload` to a temporary non-watch compatibility shim.** Do not design `Enrich`, `Needs`, or mutex ownership around `Reload`. Keep single-pass non-watch reload behavior only for the three non-watch callers above (`gen/cmd/runtime.go:47`, `create.go:196,351`); `Reload(true)` for `create.go:351` is not watch-specific — it is in-memory value re-decode after `FillPath`, so `create` keeps working unchanged until its turn. Once `gen` and `create` migrate to plain fresh `Load`+`Enrich` (or pure generator decode over an explicit `cue.Value`), delete `Reload`, `Clear`, and the `Reload` mutex coupling. Never call `Clear()`/`Reload` on a shared long-lived core runtime while agent prompts or TUI modules are reading it.
3. **`R.Enrich()` covers all features without importing `pkg/gen/cmd`.** `pkg/enrich` must not import `pkg/gen/cmd` (that would create a cycle once `pkg/runtime` imports `pkg/enrich`: `pkg/runtime → pkg/enrich → pkg/gen/cmd → pkg/runtime`). Instead:
   - Define plain option structs in `pkg/enrich` (or `pkg/gen` where generator types already live), e.g. `GenOptions{Diff3 bool, Diff3FlagSet bool, NoFormat bool, Verbosity int, GeneratorFilters []string}` and directory/module fields (`CueModuleRoot`, `CueExtractDir`, `WorkingDir`, `CwdToRoot`, `DepMapping`, `RootModuleName`) filled by `pkg/runtime` from `R.Flags` plus defaults (matching `runGen`'s diff3 default rule where applicable, or explicit options supplied by `gen` command).
   - `Enrich` runs deterministically in feature dependency order: agentic, env, flow, datamodel (`LoadHistory`+`CalcDiffs` and, where configured, `EnrichValue`+`FillPath` into `R.Value` once at initial load), then generator decode over that value. Since watch is disabled and `Reload` is not part of the target loop, `Enrich` performs this one ordered pass without `Clear`/`Reload`.
   - Agent/TUI progress does **not** wait for `gen` pure-option extraction: land `pkg/enrich` with agentic + env + flow node collection first (all needed or trivial for `R.Enrich()` callers in agent/TUI), keep legacy `EnrichX` methods as thin wrappers/adapters for `datamodel`/`cuecmd`/`gen` until their pure options are extracted, and close the loop on all-features `R.Enrich()` in a follow-up slice on the same branch or next small PR. The target contract — one eager, unfiltered pass, filtering afterwards in commands — is not diluted by entrypoint.
   - Preserve root node selection semantics: agentic/env collect `Root` nodes; datamodel preserves its `Root` + `Parent == nil` structural rule (`pkg/runtime/datamodel.go:24-26`) while dropping user regexp filtering. Filtering by `-A`/`-G`/expressions moves to command post-filters (`commonStart` already filters `R.Agentics` after enrichment).

### 4.6 `agentic` config decode and templates (unchanged facts, cleaner wiring)

- Move `decodeAgentics` (`pkg/agent/runtime/backfill.go:16-121`) → `pkg/agent/config.DecodeAgentics(cfg *Config, nodes []*agent.Agentic) error`, preserving all 10 active kinds, strict unknown-kind and retired-kind (`limits`, `guidance`, `permissions`) errors, embed `StructKind` check, and name fallbacks. Move `backfill_test.go` decode cases and `backfill_holes_test.go`; keep `extractMeta` (`pkg/agent/runtime/utils.go`) and its test in `pkg/agent/runtime` (or move `extractMeta` too if nothing else uses it — grep before deciding).
- Move `prepareTemplates` (`runtime.go:385-418`) → `pkg/agent/config.PrepareTemplates(cfg *Config, cwd string) error` using explicit `cwd` rather than `os.Getwd()`. Verified `ImportFromFolder` (`pkg/templates/templatemap.go:31-38`) returns `nil` when glob matches are empty, so a missing `.veg/embed` directory is **not** an error; therefore `PrepareTemplates` errors can now be propagated properly instead of ignored at `runtime.go:355`, without breaking non-embed projects. Still add a unit test for missing `.veg/embed` to lock that behavior.
- `R.Enrich()` populates `R.Agentics` (preserving `commonStart` filtering and old TUI `$preset` lookup), builds `cfg` once, and stores it before any `AR` construction. When Echo routes are mounted for a server, `api.Setup` receives this already-populated `r.Agentic` pointer, eliminating `r.ApiRuntime.Agentic = cfg`.

---

## 5. Entrypoints: old TUI, new TUI, extension, and future `veg server`

### 5.1 `veg agent` and old TUI (real consumer)

- `commonStart` keeps its exact signature and return tuple `(R, AR, matches, err)`. `pkg/agent/cmd/main.go` and `chat.go` continue passing `(R, AR)` into `tui.InitialModel`.
- `prepRuntime` delegates to core startup (`Needs{ContainerClient: true, Registry: true, DaggerEngine: true, Dagger: true, Database: true, Agent: true}` for full interactive paths — note `veg agent` already calls `EnsureInfra()` in `PersistentPreRun` at `cmd/veg/cmd/agent.go:31`, so making `EnsureInfra` idempotent lets core safely re-ensure or skip duplicate container work) and returns `(R, R.Agent(), nil)`. `ws.SetupHandlers` is **not** needed for old TUI chat because old TUI calls `common.SessionChat` and `SubscribeSession` directly in-process; if some old TUI path depends on `AR.Handlers` map entries, verify with grep before omitting — old TUI handlers are invoked through `common.*` functions and `AR` subscription methods, not the WS handler map.
- Narrow eager `AR` construction in `commonStart` **after** `Needs` exists: `list`, `serve` (currently prints the same table as `List`, `pkg/agent/cmd/serve.go:12`), `bulk`, `eval`, and `chat_info`/`chat_delete` discard `AR` and should not dial Dagger, migrate environ tables, or start model-info fetches unnecessarily. Keep full `AR` for `main`, `chat`, and session-chat paths that use `AR` (`ChatList` uses `AR` for `SessionList`, verify `chat_subops.go:36`).
- Preserve old TUI `AR` methods and immutable-swap `ModelInfos` and `SubscribeSession` channel contract (`Updates` is never closed; listeners select on `Done()` too). Old TUI call site `views/root.go:986` changes mechanically to `common.SessionChat(m.R.Ctx, m.AR, p)` in the handler-signature slice.

### 5.2 `veg tui` and the new TUI (primary focus)

- Core startup in `pkg/tui` `prepRuntime` (`pkg/tui/app.go:54-74`) becomes `runtime.NewWithNeeds(..., Needs{ContainerClient: true, Registry: true, DaggerEngine: true, Dagger: true, Database: true, Agent: true, Env: true})` (infra flags trimmed only if startup latency proves problematic). `veg tui` has no Cobra `EnsureInfra` pre-run today (`cmd/veg/cmd/tui.go`), so doing infra inside core `Needs` avoids editing generated Cobra code.
- `pkg/tui` composition root hands modules the core `R` (per Report §1). `agent.Module(R *runtime.Runtime)` resolves its real `session.Service` adapter from `R.Agent()` (and core config via `R`) instead of `Module(R, NewMockStore())` on production paths. Modules that later need `env` access it from `R` (`R.Envs`, env services, or core Dagger-backed env helpers). This removes the extra `svc` parameter eventually; during adapter bring-up a `ModuleWithService` helper or closure keeps tests simple without making production pass mock stores.
- TUI `session.Service` adapter (in `pkg/tui/modules/agent/session`, allowed by `pkg/tui/deps_test.go` which restricts only `core`/`components` from importing `pkg/agent` and forbids cross-module imports) maps to `common.SessionListSummaries`, `SessionGet`, `SessionCreate`, `SessionChat(ctx, ar, ...)`, `SessionDel`, `ar.InterruptPrompt`, and `ar.SubscribeSession` using `consts.VEG_DEFAULT_USER`. Note `SessionDel` (`handlers/common/session.go:82-88`) and first-prompt `PreparePrompt` environ creation use `environ.Client()` — which now resolves to the instance built on the shared `R.DAG` rather than a second Dagger connection.
- Page lifecycle and streaming stay as plan A D3 specified (that analysis remains valid and verified): extend `session.Service` + `MockStore` with create/send/interrupt/subscribe; wire dialog selection state (`agent.go:42-67`) into session creation; `chatPage` listens on `sub.Updates` and `sub.Done()`; add optional `Dispose()`/`Close()` called by `pkg/tui/runtime` `navigate` (`pkg/tui/runtime/runtime.go:277-302`) before replacing `r.page` and after `p.Run()` in `pkg/tui/app.go`. Running prompts and subscriptions belong to `AR`, never to page instances, so navigating `chat ↔ list` neither cancels in-flight prompts nor leaks subscription goroutines. Consider the old TUI's proven `program.Send` + ticker batching pattern (`pkg/agent/cmd/tui/views/root.go:1105-1140`) over re-issuing a `tea.Cmd` per token.
- Test composition: keep `compose(nil)` or an explicit `composeWithStore(nil, agent.NewMockStore())` helper used by `newApp` in `compose_test.go:10-17` (and golden/headless/picker tests that expect `agent.SeedSessionIDs[0]`) so production `compose(R)` never silently falls back to mocks.

### 5.3 `pkg/extension` and `veg server` (future)

- `pkg/extension/cmd.go` is updated **only** with mechanical compile fixes required by signature changes (`NewRuntime` params, `ws.SetupHandlers(ar)`, `SessionChat` context) so `go build ./...` / `veg env sync veg-cli-local` stays green. Do not prioritize migrating its sequence to `Needs`, do not keep `ApiRuntime` stubs or `AR.Run` behavior as design constraints, and do not run `extension` smoke tests as a gate.
- `AR.Run()` and `runRegistrar` can be left in place (compile-only) or isolated behind server-only helpers. When no non-extension caller uses `AR.Run()`, mark it deprecated for removal once `veg server` lands. Change `Logger.Fatal` to returning an error so nothing in shared code can `os.Exit` a host process.
- Future `veg server` (separate design + `design/` CUE change when scheduled, not part of this cleanup): owns listener address/port config, one `*echo.Echo` (core service), `api.Setup` + `ws.SetupHandlers(ar)` registration, graceful `http.Server` shutdown via `R.Close()`, single-executor ownership of orphaned `running` prompt finalization (never followed by auto-resume of queues), and eventual config hot-reload via **new `Load` + `Enrich` into a fresh config snapshot swapped atomically** (with old subsystem handles drained/retired cleanly), never `Reload`/`Clear` mutating live runtime state. `pkg/extension` will later be pointed at or replaced by that server separately.

---

## 6. Revised small-first work plan (non-strict order, explicit dependencies)

Each slice is independently mergeable, keeps the old TUI working at the UI level, and keeps `go build ./...` green (including mechanical-only touch-ups in `pkg/extension` when signatures change). Validation per PR: `veg env sync veg-cli-local` plus focused `go test` runs noted below.

### PR-1 — Hygiene, vet fixes, and `hr` → `vr` cleanup (DONE)
- Fix vet failures: `pkg/runtime/load.go:207` literal `%` → `%%`; `:302` `got none`, `l` → `got %d` (or drop unused arg; prefer `got %d`, `l` so the count is reported).
- Delete fully commented-out `pkg/runtime/chat.go` and unused `daggerInceptFlags`/`daggerInceptOpts` in `pkg/agent/cmd/runtime.go:218-244` (and its now-unused `pkg/env/incept` import — verify `env` package's own `incept` import in `pkg/env/cmd` is untouched). Fix `RuntimeStats.String()` (`pkg/runtime/stats.go`) to include recorded `files/load`, `enrich/agent`, `enrich/env`, `enrich/flow` keys if straightforward.
- Rename `hr` → `vr` anywhere a core runtime variable remains during transition (if PR-3 immediately removes the parameter entirely, this rename naturally lands there — whichever lands first avoids leaving `hr` behind). Update stale doc comments touched in these files only.
- Done when: plain `go test ./pkg/runtime` passes with vet enabled.

### PR-2 — Disable gen watch/reload loop (DONE)
- `pkg/gen/cmd/gen.go`: make watch mode run once (or return explicit disabled error — recommended: run once and print a clear `watch is temporarily disabled` notice) and comment out/disable `watch.Watch` startup and the indefinite `wg.Wait()`. Remove the watch-closure `Reload(fast)` loop from active execution.
- Leave `Reload` as a non-watch helper for `gen/cmd/runtime.go:47` and `create.go:196,351` only; document on `Reload` that it is deprecated and must not be used for hot-reload of a live runtime. Do not touch the embedded `sync.Mutex` contract in this PR.
- Done when: `veg gen` with default flags still runs once; watch flags do not spawn file watchers or hang. Verify manually or with a focused command test that `gen` returns after `genOnce`.

### PR-3 — Handlers drop `pkg/runtime` (DONE)
- `handlers/common/chat.go:34`: `SessionChat(ctx context.Context, cr ChatRuntime, p *ChatPayload)` using `ctx` in `EnqueuePrompt`.
- `handlers/ws/chat.go`, `handlers/ws/index.go`: `SetupHandlers(ar *aruntime.Runtime)` and `makeChatUserMessageHandler()` calling `common.SessionChat(ar.Ctx, ar, &p)`. (If WS handlers are only wired for server use, old callers still compile and pass `ar`.)
- Mechanical call-site updates: `pkg/agent/cmd/runtime.go:63` → `ws.SetupHandlers(ar)` (or remove from non-server path once verified unused), `pkg/extension/cmd.go:47` (compile-only), `pkg/agent/cmd/tui/views/root.go:986` → `common.SessionChat(m.R.Ctx, m.AR, p)`.
- Done when: `go list -deps ./pkg/agent/runtime/handlers/...` shows no `pkg/runtime`, and `go test ./pkg/agent/runtime/... ./pkg/tui/...` passes.

### PR-4 — Decomposed infra `Needs` + core-owned shared Dagger slice (independent; helps `env` and `agent`) — DONE
- Infra ensuring (`pkg/infra`, with `pkg/runtime/infra.go` delegating): `container.InitClient()` guarded by `sync.Once`, checks serialized by a package mutex, registry skipped when `RegistryManaged` is false; exported `EnsureContainerClient`, `EnsureRegistry`, `EnsureDaggerEngine`, and aggregate `EnsureInfra`.
- `pkg/runtime/runtime.go` + `services.go`: dedicated `daggerMu sync.Mutex`; `R.DaggerInit()` idempotent, storing the closable client handle alongside `R.DAG`, resolving host **only** from `VEG_EXPERIMENTAL_DAGGER_RUNNER_HOST` (default `container://veg-dagger-engine`, deliberately ignoring any external `_EXPERIMENTAL_DAGGER_RUNNER_HOST`), setting `_EXPERIMENTAL_DAGGER_RUNNER_HOST` from that veg value, and dialing with `dagclient.WithRunnerHost(host)`. User overrides via `VEG_EXPERIMENTAL_DAGGER_RUNNER_HOST` still work.
- `Needs` has peer `ContainerClient`, `Registry`, `DaggerEngine`, `Dagger`, and `Database` fields initially (`Agent` added later) + `runtime.NewWithNeeds` / `R.Init(needs)`. `InitServices` is idempotent under `dbMu`; `R.Close()` closes the Dagger client, sqlite `sql.DB`, and gorm log file and is safe to call repeatedly.
- Keep `veg env` `DaggerInit()` call sites working unchanged; they now share the idempotent path and can later drop redundant pre-run/manual duplication without behavior change.
- Done when: a test with two `InitServices` calls returns the same `*gorm.DB`; unit test for `DaggerInit` env var name checks (avoid live Dagger dial in unit tests by factoring env resolution into a tiny helper, or run integration only where engine exists); `go test ./pkg/runtime` green.

### PR-5 — Move agentic decode + template prep to `pkg/agent/config` (independent pure move) — DONE
- Move `decodeAgentics` → `config.DecodeAgentics` and `prepareTemplates` → `config.PrepareTemplates(cfg, cwd)`; move tests and keep `extractMeta` test with its function. - Add missing-`.veg/embed` test (`PrepareTemplates` skips a missing embed dir cleanly and initializes an empty template map). `extractMeta` stays in `pkg/agent/runtime` with its test (it is also duplicated in `pkg/agent/cmd` and `pkg/env/cmd`).
- No behavior change yet in `AR`; old `BackfillAgentic` temporarily calls the moved exported functions until PR-6 deletes it.
- Done when: `go test ./pkg/agent/config ./pkg/agent/runtime` passes.

### PR-6 — `AR` plain-params construction, shared Dagger environ, queue failure halt, and `BackfillAgentic` deletion — DONE
- Split `AR.initServices` into session service setup and environ setup. Replace `NewRuntime(hr *vegruntime.Runtime)` with `NewRuntime(p Params)` per §4.1; remove `vegruntime` import, `VegRuntime` field, and dead `Envs` field. Constructor no longer auto-runs `initServer`, `RecoverPrompts`, or Dagger dialing.
- `environ`: add `environ.New(ctx, db, dag *dagger.Query)` using caller-supplied `*dagger.Query` (no `dagclient.Connect` inside), guarded once-only default registration for transitional `environ.Client()` callers (mutex-protected, no silent `LE` overwrite/re-dial). `AR` gets environ from `Params.Environ` or builds it from `Params.Dagger` (`R.DAG` from core).
- Move `r.Agentic = cfg` into construction from `Params.Config` (passed by core from enriched config); move Echo route setup to opt-in `MountRoutes`/`InitServer` receiving `r.Agentic` directly. Update `pkg/agent/cmd/runtime.go` and mechanical-only `pkg/extension/cmd.go`.
- Implement §4.3 queue failure semantics: `executePrompt` returns error; `runPrompts` stops on failure/claim error; `finishPrompts` does not auto-restart on failure; remove auto-`ResumeQueuedPrompts` (and `ResumeQueuedPrompts` itself or reduce to explicit single-session resume); remove `RecoverPrompts` from `NewRuntime`.
- Extract `SetupModels() error`, tokenizer setup (once), and `StartModelInfoFetch()` (`sync.Once`, immutable map swap) from `BackfillAgentic`, iterate `r.Agentic.Models` with `agents.ResolveModel`, and **delete `BackfillAgentic`**. Propagate setup errors in `pkg/agent/cmd` (and compile-only error check in `pkg/extension`).
- Done when: `grep -rn BackfillAgentic pkg/` returns nothing; `go list -deps ./pkg/agent/runtime` has no `github.com/verdverm/veg/pkg/runtime`; failure-halt queue tests pass on temp sqlite; `go test ./pkg/agent/runtime ./pkg/agent/config` green. Old TUI manual smoke: presets load, send streams, cancel works.

### PR-7 — `pkg/enrich`, eager unfiltered `R.Enrich()`, and core `R.Agent()`
- Stand up `pkg/enrich` (no `pkg/runtime`, no `pkg/gen/cmd` imports) starting with agentic (collect + `DecodeAgentics` + `PrepareTemplates`), env, and flow node collection; add datamodel/gen pure decode via explicit options so `R.Enrich()` covers all features without watch/`Reload` (§4.5). Keep legacy `EnrichX` signatures as adapters for unmigrated command packages until each moves over.
- Add `Agent`/`Env` to `Needs` on core: eager ordered pipeline infra prerequisites (per `Needs.ContainerClient`/`Registry`/`DaggerEngine`) → `Load` → `Enrich()` (populates `R.Agentics`, decoded `agenticConfig`, `R.Envs`, etc.) → shared services (`DB`, shared `Dagger` when requested) → single `AR` built from `Params` (with `Dagger: R.DAG` so environ shares it). Private `agentRT` + plain accessor `R.Agent()`. Do **not** call `ws.SetupHandlers` or `api.Setup` in this path.
- Migrate `pkg/agent/cmd/runtime.go` `prepRuntime` to core `NewWithNeeds` and return `(R, R.Agent(), nil)` from `prepRuntime`/`commonStart` keeping old TUI contract and `R.Agentics`. Narrow `commonStart` so non-`AR` subcommands skip `Needs.Agent` (keep `Needs{Database:...}` minimal as needed by their code).
- Leave `pkg/extension/cmd.go` on minimal compile fixes (already adjusted in PR-3/PR-6) — it is not migrated as a showcase.
- Add DAG test in `pkg/runtime/deps_test.go`: loop `yagu.TransitiveDeps("./pkg/agent/runtime/...")` (and `./pkg/enrich`) rejecting `github.com/verdverm/veg/pkg/runtime` and `cmd/veg` packages other than `cmd/veg/flags` (check the `flags` exemption before prefix matching so `HasAnyPrefix` does not accidentally allow all of `cmd/veg`).
- Done when: `Needs{}` leaves `R.Agent()` nil; `Needs{Database:true, Agent:true}` (with temp `DB` injected/configured) returns non-nil, identical `AR` across repeated `R.Agent()` calls and populated `R.Agentics`; `veg agent list` unchanged; old TUI works.

### PR-8 — New TUI real read adapter and production composition
- Implement real `session.Service` read-side adapter over `AR`/`common.*` with temp-sqlite tests (`ListSessions` mapping `title`/`agent`/`model`/`envName`/`PromptCount`/`EventCount` and timestamps/cost from existing helpers; `GetSession` mapping events using existing message helpers; `Agents`/`Models` skipping `Hidden` per old TUI rule in `views/root.go:1264-1290`; `Environs` from `cfg.Environs`).
- Update `pkg/tui/app.go` `prepRuntime` to `Needs{ContainerClient:true, Registry:true, DaggerEngine:true, Dagger:true, Database:true, Agent:true, Env:true}` and `defer R.Close()` in `Run` after `p.Run()`. Split production module composition from test fixture composition so `compose(R)` uses the real adapter from `R.Agent()` while `newApp`/`compose_test.go` pass `NewMockStore()` explicitly. Clean up unused `moduleDef.Path` (`app.go:26,35-38`) and stale `(human)` comment about nonexistent exported `New` (`app.go` only exports `Run` today — verify with grep before touching exported API).
- Done when: `go test ./pkg/tui/...` passes including `deps_test.go`; `veg tui` lists real sessions and renders them (Dagger engine ensured via `Needs.DaggerEngine`).

### PR-9 — New TUI prompt submit, streaming, and page disposal
- Extend TUI `session.Service` + `MockStore` with `CreateSession`, `SendPrompt` (calling `common.SessionChat(ctx, ar, ...)` so `NotifyPrompt` runs prompts locally on `AR.Ctx`), `InterruptPrompt`, and subscription handle; wire dialog `selection` fields (`pkg/tui/modules/agent/agent.go:42-67`) into session creation.
- `chatPage` replaces `alt+enter` mock notice (`pages/chat/page.go:143-150`) with real send `tea.Cmd`; subscribes on init/attach, selects on `Updates` and `Done()`, reloads or folds session events on update; add interrupt key binding.
- Add optional page `Dispose()`/`Close()` called from `pkg/tui/runtime` `navigate` before replacing `r.page` and for the final page after `p.Run()` in `pkg/tui/app.go`. Never cancel `AR.Ctx` on navigation.
- Done when: subscription lifecycle test (navigate chat → list → chat closes old `sub.Done()` and keeps prompts running on `AR`), `go test ./pkg/tui/...` green, manual smoke of streaming + navigate-away-and-back without duplicate execution.

### Later, opportunistic tracks (after agent + TUI patterns settle)

- **Track E — Standard service wrappers:** formalize core-owned Dagger and sqlite (and later session service / model clients) behind the thin-wrapper convention `pkg/runtime/services/<name>.go` over `pkg/services/<kind>/<impl>` per Report §1, building on PR-4/PR-6 rather than inventing a parallel registry first. Then migrate remaining `environ.Client()` call sites in `handlers/common` and `pkg/agent/tools` onto injected environ handles and delete global `LE`. Add core Echo service wrapper only when `veg server` is scheduled. Defer formatter global-map (`pkg/fmt`), typesense (no config field/non-test callers), and searxng wrappers until a real consumer needs them. Never register flow task backends.
- **Remaining `EnrichX` retirement:** once `gen`/`create` pure options and datamodel helpers live in `pkg/enrich`, migrate `gen`, `create`, `datamodel`, `cuecmd`, `flow` one by one to `Load` + `Enrich` + post-filter, then delete legacy `EnrichX` filter args, closures, and `Reload`/`Clear`. Fix `DaggerInit` duplication in `pkg/env` only by reusing core `R.DAG` (keep `veg env`'s unconditional Dagger behavior and leave `incept` alone until separately scoped).
- **Track F — Flags:** keep `commonStart` and `tui.Run` signatures stable; pass resolved flag values into `Enrich`/service options rather than embedding `pkg/gen/cmd` into `pkg/runtime`. Keep `Runtime.Flags` as root pflagpole.
- **Future `veg server` + extension update:** separate design covering HTTP/WS serving without `Logger.Fatal`, server-owned prompt finalization without queue auto-resume, config hot-reload via atomic snapshot swap (no watch `Reload`), and later extension client update.

---

## 7. Dependency overview

```text
PR-1 hygiene/vet ────────────────────────────────────────────────┐
PR-2 disable gen watch/reload ──► later all-feature Enrich (PR-7) │
PR-3 handlers drop pkg/runtime ─► PR-6 AR Params ────────────────┤
PR-4 infra Needs + core Dagger + idempotent DB ─► PR-6, PR-8    │
PR-5 DecodeAgentics/PrepareTemplates move ──────► PR-6          │
PR-6 AR Params + shared Dagger environ + queue halt + no Backfill ─► PR-7 (R.Agent + Enrich)
PR-7 core Enrich + R.Agent ─► PR-8 TUI read adapter ─► PR-9 TUI chat send/stream/Dispose
```

PR-1, PR-2, PR-3, PR-4, and PR-5 have little or no overlap in files and can land in small parallel branches (rebase order on `pkg/agent/runtime/runtime.go` only matters between PR-3 and PR-6).

---

## 8. Old vs. new chat coexistence checklist (updated)

1. `R.Agentics` stays populated on `veg agent` and `veg tui` paths by `Enrich`; old TUI `$preset` (`views/chat.go:503-508`) and `commonStart` post-filtering rely on it.
2. `commonStart` still returns `(R, AR, matches, err)` and `main`/`chat` pass `(R, AR)` to `tui.InitialModel`. Old TUI `AR` methods/fields (`GetAgenticConfig`, `GetModelInfos`, `SubscribeSession`, `GetPromptQueue`, `InterruptPrompt`, `AppName`) and `common.Session*` calls keep working.
3. `AR.Ctx` is non-nil at construction, derived from core context with cancel, and cancelled only on `AR.Close()`/`R.Close()` — never on page navigation. Subscriptions select on `sub.Done()` as well as `sub.Updates`; `sub.Updates` is not closed by `Close()`.
4. Exactly one `AR` and one session service instance per core runtime; `R.Agent()` returns the same pointer every time. Do not construct `AR` per TUI module or route.
5. Exactly one Dagger client dial per core runtime when `Needs.Dagger` is set: `veg` env uses `R.DAG` and agent environ uses the same `R.DAG` via `environ.New`. No `dagclient.Connect` in `environ`, no `os.Setenv` side effect on `Initialize` other than core's idempotent host default.
6. `environ.Client()` (until fully retired) must never panic in a TUI chat path that touches environ-backed operations — either core guarantees it is initialized when `Needs.Agent`+`Needs.Dagger` are set, or the specific handler path returns an explicit capability error. Unit tests that run without Dagger use `Params` with temp DB and no environ and avoid environ-backed operations.
7. Global side effects are documented and bounded: `policy.ConfigureTokenizer` (process-global tokenizer, guarded once/configured at startup), `environ` default registration (once per process/runtime handle, not overwritten on each `AR` construction). Tests that mutate `config.Veg.DatabaseConn` or globals save/restore via `t.Cleanup` and never call `t.Parallel`; inject temp sqlite or temp file paths so tests never touch the developer's `UserDataDir/veg.db`.
8. Queue invariants: a failed prompt halts further automatic queue draining for its session; startup never auto-resumes persisted queued prompts; non-server processes never mark other processes' `running` rows failed on startup.
9. `pkg/extension` is **not** a compatibility gate beyond compiling (unless trivial smoke is free); it is deliberately excluded from migration milestones.

---

## 9. Validation commands and test matrix

- Primary repo validation: `veg env sync veg-cli-local` (shared Dagger build cache; validates build + CUE/generator state). Avoid `design/` and generated `cmd/veg/cmd`/`flags` edits in PR-1..PR-7. Format Go with `gofmt`.
- Focused Go tests:
  - `go test ./pkg/runtime` (plain, vet on — fixed in PR-1).
  - `go test ./pkg/agent/runtime ./pkg/agent/config ./pkg/agent/policy ./pkg/agent/models`.
  - `go test ./pkg/tui/...` (including `deps_test.go` and `TestModulesDoNotDependOnEachOther`).
- Import DAG checks: `go list -deps ./pkg/agent/runtime ./pkg/agent/runtime/handlers/...` omits `github.com/verdverm/veg/pkg/runtime` from PR-3 onward; enforce permanently via `yagu.TransitiveDeps` deny-loop in `pkg/runtime/deps_test.go` from PR-7 (can be added as soon as PR-6 removes `runtime.go`'s import).
- Specific new unit/integration tests:
  - PR-4: `InitServices` twice returns same DB handle (landed); `DaggerInit` resolves host from `VEG_EXPERIMENTAL_DAGGER_RUNNER_HOST` or `container://veg-dagger-engine` default and never adopts a pre-set external `_EXPERIMENTAL_DAGGER_RUNNER_HOST`.
  - PR-6: failure during prompt N prevents claim/execution of prompt N+1 in the same session; claim error with `PromptPending` does not re-spawn `NotifyPrompt`; `NewRuntime` with pre-existing `queued`/`running` sqlite rows performs no recovery mutation and claims nothing; `SetupModels` name-fallback model keys match `cfg.Models`.
  - PR-7: `Needs{}` vs `Needs{Agent:true}` construction and `R.Agent()` identity; `Enrich()` populates `R.Agentics` without caller filter; strict decode error tests pass from `pkg/agent/config`.
  - PR-8: real session adapter create/list/get/delete against temp sqlite (for delete test of env-backed session, provide environ or use sessions without `currEnv` so `environ.Client()` isn't required, per `handlers/common/session.go:82-88`).
  - PR-9: navigate chat → list → chat closes prior subscription and preserves active prompt execution; send failure surfaces error notice without blocking later explicit user sends.
- Manual smoke (per milestone, not every PR):
  - `veg gen` (default flags) runs once and exits; `veg create` interactive flow still completes its two `Reload` passes (PR-2/PR-5).
  - `veg agent list` prints unchanged table without starting prompt execution; `veg agent` / `veg agent chat` old TUI loads presets/models, sends, streams, interrupts.
  - `veg env ls` (or a light `veg env` command) still dials and uses Dagger normally after core Dagger changes.
  - `veg tui` lists real sessions, sends a prompt, streams tokens, interrupts, navigates away and back while a prompt continues.

---

## 10. Small policy choices left to implementation (non-blocking for PR-1..PR-5)

1. **Gen `--watch` flag behavior during disablement:** run once and print `watch is temporarily disabled` (recommended default so existing muscle memory/scripts exit cleanly) vs. returning a non-zero "disabled" error (safer against a user expecting watch to stay attached and believing files will keep regenerating). Either removes `watch.Watch` and `Reload` loops immediately.
2. **Explicit wake after queue halt:** after a failure halts a session's drain, whether submitting a *new* prompt from `SessionChat` automatically drains previously stranded `queued` rows too (current `ClaimNextPrompts` sequence order naturally picks them up together) or requires a dedicated `ResumeSessionQueue(sid)` action. Default keeps `SessionChat` → `NotifyPrompt` working (so users are never stuck) while removing all *automatic* startup/retry-after-error restarts.
3. **Interrupt vs. failure:** current code intentionally leaves durable queued prompts for after interruption cleanup (`prompt.go:105-106`). Plan B halts only on failure/claim error and preserves interrupt semantics unless owner wants interruption to halt the remaining queue as well.
