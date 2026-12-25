# veg runtime patterns and cleanup plan

Companion to [`veg-runtime-patterns-and-cleanup.md`](./veg-runtime-patterns-and-cleanup.md) (the current-state research report). Citations below were checked directly against the working tree (commit `fa66bc6`) and, where useful, against the local ADK replacement source in `.extern/adk`. Section numbers prefixed with **Report §** refer to the report.

---

## 1. Purpose, priorities, and non-negotiables

This is a long-term cleanup spread across branches and TUI work. It is **not** a big-bang rewrite and does not require a fixed phase ordering. Each slice below is designed to be independently mergeable and to leave the existing commands and the old TUI working.

### Priorities

1. **Agent subsystem + new chat TUI first.** Complete the runtime ownership, import-direction, `Enrich`, and service pattern for the agent system before pushing `gen`/`datamodel`/`flow` through it. If the full cleanup only lands for agent, that is a good outcome until proven otherwise.
2. **Low-hanging, cross-cutting cleanup early.** Import-direction fixes, removal of dead runtime plumbing, extracting agentic config decode out of `BackfillAgentic`, and idempotent sqlite initialization have small blast radii and make later core-owned construction straightforward.
3. **Low priority:** `gen`, `datamodel`, `flow`, `cuecmd`, and `create`. Keep their current `Enrich*` paths compiling as adapters until their turn; do not let their quirks dictate the agent design.

### Binding rules (from Report §1–2 and owner review)

- **Import direction:** `pkg/agent/runtime` must not import `pkg/runtime`; `pkg/runtime` may import `pkg/agent/runtime`. Construct the agent runtime from `pkg/runtime` over **plain values**. Do not introduce an interface/factory abstraction around `*runtime.Runtime` to paper over the dependency.
- **`BackfillAgentic` is deleted as a function**, not maintained or renamed wholesale. Its config/template decode belongs to enrichment; its model clients, tokenizer, model-info fetch, and queue resumption belong to service/subsystem startup (Report §2, §3.6).
- **`Enrich` runs all features, unfiltered, eagerly at one point during config loading.** Filtering by args/flags/expressions happens afterwards in commands and the TUI (Report §2). Filter arguments on existing `Enrich*` methods are part of the old contract to retire for the new path, not a feature to replicate in the new one.
- **Subsystem state stays off the core `Runtime` struct.** Access subsystem runtimes through accessors on `pkg/runtime.Runtime` (Report §2). Any lazy/cached accessor uses its **own** mutex — never the embedded `sync.Mutex` that `pkg/gen/cmd.Runtime.Reload` takes (`pkg/gen/cmd/load.go:9-11`).
- **Old TUI keeps working unchanged at the UI level.** `pkg/agent/cmd/tui` continues to receive `(R, AR)` from `commonStart` (`pkg/agent/cmd/main.go:13,28`, `pkg/agent/cmd/chat.go:19,41`; `pkg/agent/cmd/tui/views/root.go:191`). Internal helpers it calls may be refactored with compatible call sites updated mechanically, but its behavior and `AR` interface contract must not regress.
- **`veg env` dialing Dagger unconditionally is intentional** (Report §2). Flow task backends are per-run machinery, **not** services in the runtime registry (Report §2).
- **One TUI composition root in `pkg/tui`:** modules are handed the runtime (not mock stores on the real path) and configuration is resolved before module construction (Report §1).
- **Standard services:** thin wrappers under `pkg/runtime/services/<name>.go` over a common registry/lifecycle, with implementations in `pkg/services/<kind>/<impl>`, living for the application lifetime (Report §1).

---

## 2. Verified findings that shape the plan

These were checked in code and either refine the report or surface traps that would break a naive implementation.

### 2.1 Exact `pkg/runtime` dependency edges inside the agent tree

Direct imports of `github.com/verdverm/veg/pkg/runtime` under `pkg/agent/runtime/...` are exactly four files (verified with `go list` and `grep`):

| File | Uses of `*runtime.Runtime` | What it actually needs |
| --- | --- | --- |
| `pkg/agent/runtime/runtime.go:30,60,84-95` | `NewRuntime(hr *vegruntime.Runtime)`; field `VegRuntime *vegruntime.Runtime` | `hr.DB`, `hr.Envs`, `hr.Agentics`, plus stores `VegRuntime` |
| `pkg/agent/runtime/handlers/common/chat.go:19,34` | `SessionChat(r *runtime.Runtime, cr ChatRuntime, p *ChatPayload)` | Only `r.Ctx`, passed to `EnqueuePrompt` (`chat.go:35-37`) |
| `pkg/agent/runtime/handlers/ws/index.go:10,14,29-30` | `SetupHandlers(r *runtime.Runtime, ar *aruntime.Runtime)` | Passes `r` only into `makeChatUserMessageHandler(r)` |
| `pkg/agent/runtime/handlers/ws/chat.go:8,14,22` | `makeChatUserMessageHandler(r *runtime.Runtime)` | Passes `r` only into `common.SessionChat(r, ar, &p)` |

**Corrections/additions to Report §3.6:**

- `VegRuntime` is write-only: assigned at `runtime.go:95` and never read anywhere else in the tree.
- `NewRuntime` also copies `hr.Envs` into `AR.Envs` (`runtime.go:64,93`), and `Envs` on `AR` is never read anywhere. `hr.Envs` is always nil in agent/extension callers because neither calls `EnrichEnv` (Report §6.3).
- The old TUI **does** read `R.Agentics`, contrary to a narrow reading of Report §6.6: `pkg/agent/cmd/tui/views/chat.go:503-508` iterates `m.root.R.Agentics` looking for `Kind == "preset"` (and ignores `v.Decode` errors at `:514`). Any plan that stops populating `R.Agentics` on the `veg agent` path breaks `$preset` in the old TUI.
- The old TUI calls `common.SessionChat(m.R, m.AR, p)` directly at `pkg/agent/cmd/tui/views/root.go:986`. Changing `SessionChat`'s signature requires a one-line mechanical update there (passing `m.R.Ctx`), which preserves old TUI behavior without restructuring the UI. Other `m.R` reads in old TUI are `m.R.Ctx` (`views/root.go:880,893,928,959,992,1011,1152` and `views/stream.go:64`).

### 2.2 Package graph constraints (verified via `go list`)

- `pkg/agent/runtime/handlers/ws` imports `pkg/agent/runtime` (for `aruntime.Runtime`, `Handler`, `Message`, etc.), `handlers/common`, `pkg/cuetils`, and `pkg/runtime`. `pkg/agent/runtime` imports `handlers/api` and `handlers/common`, **not** `handlers/ws`.
- Therefore:
  - Moving `ws.SetupHandlers` into a method on `pkg/agent/runtime.Runtime` would create a Go import cycle (`pkg/agent/runtime` → `handlers/ws` → `pkg/agent/runtime`). Do not do that.
  - Once `SetupHandlers` no longer takes `*vegruntime.Runtime`, the clean DAG is: `pkg/runtime` (or entrypoint composition code during transition) calls `ws.SetupHandlers(ar)` after building `AR`. `ws` stays a top-level wiring package above `pkg/agent/runtime`.
- `handlers/common` must not import `pkg/agent/runtime` either (`pkg/agent/runtime` imports `handlers/common`). `ChatRuntime` (`pkg/agent/runtime/handlers/common/runtime.go:14-28`) is the existing seam that avoids that cycle; keep it.
- `pkg/agent` (holding `type Agentic struct { *veg.Node[any] ... }`, `pkg/agent/veg-node.go:1-14`) imports only `pkg/veg` — no cycle risk for enrichment helpers.
- `pkg/agent/config` imports `cuelang.org/go/cue`, `encoding/json`, `fmt`, `sort`, and `pkg/templates` (checked via `go list`). `pkg/templates` imports neither `pkg/agent` nor `pkg/runtime`. Therefore moving `decodeAgentics` and `prepareTemplates` into `pkg/agent/config` (or a subpackage of it) is cycle-free and reachable from both `pkg/runtime` enrichment and `pkg/agent/runtime` during transition.

### 2.3 What `NewRuntime` and `BackfillAgentic` actually do today (and hidden couplings)

Verified sequence in `pkg/agent/runtime/runtime.go`:

1. `NewRuntime(hr)` sets `Ctx: context.Background()` (ignoring `hr.Ctx` — `runtime.go:86,90`), `AppName: "veg"`, empty maps, then `R.init()` and `R.RecoverPrompts(ctx)` (`runtime.go:104-114`).
2. `R.init()` sets `R.Agentic = agentconfig.NewConfig()` (empty defaults!) and runs:
   - `initServices()` (`runtime.go:292-319`): `environ.Initialize(R.Ctx, R.db)` (sets `_EXPERIMENTAL_DAGGER_RUNNER_HOST` and **dials Dagger** via `dagclient.Connect`, `pkg/agent/services/environ/dagger_client.go:29-47`), then `NewSessionServiceGorm`, `AutoMigrate`, and a type assertion to `PromptQueue`.
   - `initServer()` (`runtime.go:321-347`): creates a private Echo `e`, registers `/` (`serveWs`) and `/alive`, and calls `api.Setup(r.AppName, e, r.S, r.Agentic)`. Crucially, `api.Setup` receives the **pointer** `r.Agentic` (currently the empty `NewConfig()`), stores it in `api.Runtime.Agentic` (`handlers/api/runtime.go:14-17,48-53`), and registers `/fs/*`, `/env/list`, `/prompt/render`, `/session/*` routes on `e`. That is why `BackfillAgentic` later overwrites `r.ApiRuntime.Agentic = cfg` (`runtime.go:376`).
   - `init()` also stores `r.e = e`, and `AR` methods outside `Run` do not otherwise use `r.e`.
3. `RecoverPrompts(ctx)` (`prompt.go:161-174`, called at `runtime.go:110`) is **not passive recovery**: `PromptQueue.RecoverRunningPrompts` marks all `status = running` rows for `AppName` as `failed` with `"server restarted while prompt was running"` (`pkg/agent/services/session/prompt_queue.go:215-251`). Because `pkg/tui` and `veg extension` share the same default sqlite DB (`pkg/config/init.go:48-50`) and `AppName == "veg"`, **starting a second runtime against the same database mutates live prompts owned by another process**. Report §3.6 noted recovery as a side effect; its cross-process destructive effect is a hard constraint on TUI construction.
4. `BackfillAgentic()` (`runtime.go:349-381`):
   - `decodeAgentics` (`backfill.go:16-121`) decodes all 10 active kinds (`agent`, `provider`, `model`, `tool`, `environ`, `defaults`, `preset`, `policy`, `tokenizer`, `embed`) and **errors on unknown kinds and retired kinds** (`limits`, `guidance`, `permissions` — covered by `backfill_test.go:26-176` and `backfill_holes_test.go`). Moving this to enrichment must preserve these strict errors.
   - `prepareTemplates(cfg)` (`runtime.go:385-418`) returns an error, but `BackfillAgentic` **ignores it** at line 355 (`prepareTemplates(cfg)` without assignment). It reads `.veg/embed` relative to `os.Getwd()` (`EmbedDir` default at `pkg/agent/config/types.go:16`).
   - `initModels()` (`runtime.go:261-290`) loops over `R.Agentics` with `Kind == "model"`, resolves defaults/providers, calls `models.OpenAI`. **Verified from `.extern/adk/model/openaimodel/openaimodel.go:79-107`:** `openaimodel.NewModel` only constructs an HTTP client/struct — its `ctx` parameter is explicitly unused and no network request is made at construction. `initModels` fails only on CUE decode errors or unknown `Provider` values (only `"openai"` and `""` accepted at `runtime.go:269-281`).
   - `policy.ConfigureTokenizer` (`pkg/agent/policy/tokenizer.go:30-59`) mutates a **process-global** tokenizer (`tokenizerState` guarded by RWMutex). Local tokenizer construction can error; `http` tokenizer validates model name existence in resolved models.
   - `fetchModelInfos()` (`runtime.go:150-180`) spawns a goroutine doing HTTP `/v1/models` calls (`models.FetchModelInfos`) and swaps `r.ModelInfos` under `r.mu` when finished. `GetModelInfos()` returns the map under lock (`runtime.go:140-143`); the goroutine assigns a fresh map rather than mutating the shared map, so readers indexing the returned map do not race with map writes as long as the immutable-swap pattern is preserved.
   - `ResumeQueuedPrompts()` (`prompt.go:176-183`) lists sessions with queued prompts for `AppName` and calls `NotifyPrompt` for each — starting `go r.runPrompts(...)` (`prompt.go:35-53`), which claims DB prompts and executes agents using `r.Models` (`prompt_execution.go:112-116`). Calling this from a TUI process that shares the DB will start executing queued prompts in the TUI process.

**Consequence for startup design:** "build the agent runtime" is not one indivisible blob. There is a difference between **local in-process session access** (read/list sessions, config, models for dialogs) and **queue ownership / execution / background recovery** (which assumes a single active server/executor for `AppName`). `Needs` and service construction must distinguish these, and `NewRuntime`/`initServer` must not be required just to get a usable `AR.S`/`AR.Agentic` or Echo routes.

### 2.4 `api.Runtime` / Echo coupling details

- `AR.initServer` calls `api.Setup` before `AR.Agentic` is decoded, so `ApiRuntime.Agentic` starts as the empty config pointer and is patched at `runtime.go:376`. If agent config is computed before server setup (or `api.Runtime` is given the config pointer once decoded), that patch disappears.
- `api.Runtime` (`handlers/api/runtime.go:14-46`) implements `common.Runtime` with stubs: `GetModels()` returns `nil`, `GetSession` returns `nil, false`, `SetSession` is a no-op, `ReadEnvConfig` returns an error. REST handlers only use it for session CRUD/state, filesys, and prompt render via `handlers/common` (`handlers/api/session.go:37-282`), which mostly use `GetSessionService()` and context, not `GetSession`. So Echo route registration (`api.Setup`) and WS serving (`r.e`, `serveWs`, `Run`) are separable if desired, but neither binds a port until `Run()` (`run.go:13-29`).
- `Run()` (`run.go:13-33`) prints routes, starts `go r.runRegistrar()`, and calls `r.e.Logger.Fatal(r.e.Start(":2257"))` — note `Logger.Fatal` calls `os.Exit(1)` on server error and is unsuitable for an in-process TUI-hosted server. Only `pkg/extension/cmd.go:49` calls `ar.Run()` today. Also `runRegistrar` (`run.go:31-49`) loops forever on `r.register`/`r.unregister` with no context cancellation.

### 2.5 Entry points, `EnsureInfra`, and Dagger environment variables

- `cmd/veg/cmd/agent.go:28-33,60-75` calls `EnsureInfra()` in `PersistentPreRun` for all `veg agent ...` subcommands (including `list`, `serve`, `bulk`, `eval`, and chat subops). `cmd/veg/cmd/tui.go` has **no** `PersistentPreRun` — `veg tui` never runs `EnsureInfra`.
- Consequently, `AR.initServices` → `environ.Initialize` (`dagger_client.go:29-47`) calls `dagclient.Connect(ctx)` inside `veg tui` if `AR` is constructed there **without** ensuring `veg-dagger-engine` exists. `Initialize` sets `_EXPERIMENTAL_DAGGER_RUNNER_HOST=container://veg-dagger-engine` before `dagclient.Connect`, forcing connection to that named container. So constructing `AR` inside `veg tui` as written today can fail to connect if `veg-dagger-engine` is not running, or attach to stale state — `veg tui` never ensured the engine container. Handle this explicitly before wiring `AR` into `pkg/tui`.
- `VEG_EXPERIMENTAL_DAGGER_RUNNER_HOST` vs `_EXPERIMENTAL_DAGGER_RUNNER_HOST` mismatch confirmed: `Runtime.DaggerInit` (`pkg/runtime/runtime.go:244-258`) sets `VEG_EXPERIMENTAL_DAGGER_RUNNER_HOST` and `R.DAG = dagger.NewQuery(conn)`, whereas `environ.Initialize` and `pkg/env/incept` set `_EXPERIMENTAL_DAGGER_RUNNER_HOST`. Fix or unify `DaggerInit`'s env var only after checking `veg env` callers (Report §6.7); do not change `incept` as part of agent cleanup.

### 2.6 `Enrich*` contracts and mutex facts (verified)

- `EnrichAgentic` and `EnrichEnv` ignore their filter slice and collect `node.Veg.<Feature>.Root` nodes into `&agent.Agentic{Node: node}` / `&env.Env{Node: node}` (`pkg/runtime/agentic.go:11-47`, `env.go:11-47`). Note `pkg/runtime/agentic.go:18-23` and `env.go:18-23` print `node.Print()` to stdout when `Verbosity > 1` — be aware of this stdout write in TUI paths.
- `EnrichDatamodels` has an extra filter not mentioned in Report §3.4: `if hn.Parent != nil { return false }` (`pkg/runtime/datamodel.go:24-26`) in addition to regexp name matching. `EnrichFlows` and `EnrichGenerators` use `keepFilter` (`common.go:12-58`). `EnrichGenerators` reads `R.BuildInstances[0].Module` (`generator.go:36`).
- Core `Runtime` embeds `sync.Mutex` (`pkg/runtime/runtime.go:35`). `pkg/gen/cmd.Runtime.Reload` locks `R.Lock()` then calls `R.Clear()`, `R.Load()`, and `R.localLoad()` (`pkg/gen/cmd/load.go:7-29`), where `Clear()` resets `R.Datamodels` and `R.Generators` (`pkg/gen/cmd/runtime.go:64-67`). Keep `Reload` and `Clear` untouched in agent-focused work.
- `pkg/config/decode.go` writes into **global** `config.Veg.Tui` and `config.Veg.Web` (`decode.go:12-38`), not per-runtime fields, and `config.Veg` is initialized in `pkg/config/init.go:init()`. `config.Decode` only decodes `tui` and `web` — it does not decode `@agentic` or any `#veg` feature.

### 2.7 New TUI seams — narrower than "just wire a real store"

Verified in `pkg/tui`:

- `session.Service` (`pkg/tui/modules/agent/session/session.go:54-65`) currently has **read/list/delete + dialog lists only**: `ListSessions`, `GetSession`, `DeleteSession`, `Agents`, `Models`, `Environs`. It has **no** `SendPrompt`, `CreateSession`, `InterruptPrompt`, or subscription/stream method.
- The chat page explicitly does not submit prompts yet: `pkg/tui/modules/agent/pages/chat/page.go:31-33` ("There is no prompt submission in this phase") and `:143-150` (`alt+enter` sets a mock notice). `chat.New` only calls `p.svc.GetSession(sid)` in `Init()` (`:75-80`) and only updates on `chatLoadedMsg` (`:128-134`). There is no `tea.Cmd` subscription loop or event message handler in `chatPage` yet.
- `list` page loads once in `Init` (`pages/list/page.go:64,75-89`) and deletes via `p.svc.DeleteSession(sid)` (`:183`).
- `agent.Module(_ *runtime.Runtime, svc session.Service)` (`pkg/tui/modules/agent/agent.go:39`) ignores `R` today. Its dialog selection state is a closure-local struct (`agent.go:42-48`) that is set on dialog select (`:57-67`) but **never used** by `handle` or chat session creation (`:82-93`). Wiring real chat will need both new methods on `session.Service` and passing selected `Agent`/`Model`/`EnvName` (and `Sid`) into session creation/submission.
- TUI routing builds a **fresh page instance on every navigation** (`pkg/tui/runtime/runtime.go:277-302`: calls `m.Route(...)` which calls `handle` → `chat.New`/`list.New`), and calls `page.Init()` on navigation (asserted by `TestNavigateRunsTheNewPageInit`, `pkg/tui/runtime/runtime_test.go:484`). Therefore long-lived streams, session state, and prompt execution **must** live on `AR`/services (application lifetime), with pages subscribing/unsubscribing (via `PromptSubscription.Close()`, `pkg/agent/runtime/prompt.go:29-30`) in page lifecycle — otherwise navigating away leaks subscriptions/goroutines. `core.Page` has no disposal method today (checked `pkg/tui/core/module.go` and `chatPage` methods), so subscription cleanup needs an explicit optional lifecycle interface checked by `pkg/tui/runtime`.
- **`PromptSubscription` channel behavior (`pkg/agent/runtime/prompt.go:122-140`):** `SubscribeSession` creates `Updates` and `done`; `Close()` closes `done` via `once`, and a background goroutine removes `sub` from `r.promptSubs` when `done` closes. Neither `Close()` nor cleanup closes `sub.Updates` (and `publishPrompt` sends to `Updates` with a non-blocking select at `:144-154`). Any Bubble Tea listener loop must select on `sub.Done()` as well as `sub.Updates` and must not assume `Updates` is closed.
- **Import-direction guardrail in `pkg/tui`:** `pkg/tui/deps_test.go:14-62` asserts that `pkg/tui/core` and `pkg/tui/components/...` do **not** transitively import `github.com/verdverm/veg/pkg/agent`, `gorm.io`, `dagger.io`, `cuelang.org`, or `adk`. That test does not restrict `pkg/tui/modules/agent` or `pkg/tui` root — so the real adapter can live in `pkg/tui/modules/agent/...` (or a `pkg/tui` wiring package) importing `pkg/agent/...`, while `pkg/tui/core` and `components` stay clean. Also `TestModulesDoNotDependOnEachOther` (`deps_test.go:67-110`) forbids cross-module imports.
- **Headless tests rely on `compose(nil)` with mock fixtures:** `pkg/tui/compose_test.go:10-17` passes `Runtime: nil` via `newApp`, and `app_test.go:37-47` navigates to `agent/list` and `agent/chat` expecting `agent.SeedSessionIDs[0]` fixtures. Verified `newApp` callers: `app_test.go`, `golden_test.go`, `headless_test.go`, `picker_test.go` (plus `compose_test.go` itself; `click_flex_test.go` does not call `newApp` directly — check how it builds its app before changing `compose`). Removing `NewMockStore()` from default composition without giving tests an explicit mock-composition path will break them all at once.

### 2.8 Other verified landmines

- **`yagu.CheckDependencyDirection` has allow-by-default-off semantics** (`pkg/yagu/deptest.go:37-70`): if `Allow` is non-exhaustive for a transitive closure, tests fail on every unlisted package. Forbid-by-deny checks are simpler as a small loop over `yagu.TransitiveDeps` (the pattern in `pkg/runtime/deps_test.go:21-33`), checking `HasAnyPrefix(dep, denyPrefixes)`.
- **`go test` vet failure in `pkg/runtime` pre-exists on `fa66bc6`:** `go test ./pkg/runtime` fails vet on `pkg/runtime/load.go:207` (`fmt.Errorf("-U/--user-files only supports one % to trim prefix")` — literal `%` followed by space) and `:302` (`fmt.Errorf("expected at least one build instance, got none", l)` with unused arg `l`). `go test -vet=off ./pkg/runtime` passes (`ok ... 0.136s`), as do `go test ./pkg/agent/runtime` and `go test ./pkg/tui`. Fixing those two format strings (`%%` and `%d`) is a tiny low-hanging PR that makes plain `go test ./pkg/runtime` green without `-vet=off`.

---

## 3. Target shape for the agent system (concrete contracts)

### 3.1 Package DAG

```text
pkg/veg
  └─ pkg/agent (Agentic node wrapper) ── pkg/agent/config (+ templates)
pkg/agent/services/{session,environ} ── pkg/agent/models, pkg/agent/policy
pkg/agent/runtime (AR: session/dispatcher/executor state, WS hub state, Echo routes via api.Setup)
  ├─ handlers/common (no import of AR or pkg/runtime; context + ChatRuntime interface)
  ├─ handlers/api   (no import of pkg/runtime)
  └─ (handlers/ws sits ABOVE pkg/agent/runtime; imports AR, not pkg/runtime)
pkg/enrich (imports pkg/veg, pkg/agent, pkg/agent/config, feature pkgs; NO import of pkg/runtime)
pkg/runtime (imports pkg/enrich, pkg/agent/runtime, handlers/ws, pkg/runtime/services)
pkg/tui / pkg/agent/cmd / pkg/extension (entrypoint composition above pkg/runtime)
```

Enrichment helpers in `pkg/enrich` take plain inputs (`nodes []*veg.Node[any]` or `[]*agent.Agentic`, plus explicit options such as module root/working dir where needed) and return typed slices/config values — **not** `*runtime.Runtime`. That keeps `pkg/enrich` importable from `pkg/runtime` and testable without CUE module loads.

### 3.2 Plain-value construction of the agent runtime

`pkg/agent/runtime` exposes construction from values it owns via a params struct (no `*vegruntime.Runtime`, no interface wrapping core):

```go
type Params struct {
	Ctx           context.Context
	AppName       string                 // "veg" for compatibility
	DB            *gorm.DB
	Agentics      []*agent.Agentic       // keep during transition for R.Agentics consumers; remove once initModels/fetchModelInfos read Config
	Agentic       *agentconfig.Config    // decoded + templates prepared by enrichment
	Models        map[string]model.LLM   // optional: prebuilt, or filled by SetupModels()
	SessionSvc    session.Service        // optional: injected, or built from DB
	PromptQueue   vegsession.PromptQueue
}
```

Keep three lifecycle steps separate:

1. **Construction (`NewRuntime(Params)`):** sets `Ctx` (derived with `context.WithCancel` so `Close` can cancel background work), maps/channels, `Agentic` config, session service/prompt queue (injected or built + migrated from `DB`). Does not implicitly run `RecoverPrompts`.
2. **Subsystem/server wiring and model startup (invoked by core runtime per `Needs`):** `initServer`/Echo route setup (`api.Setup` with the already-decoded `cfg` so no `ApiRuntime.Agentic` back-patch), environ initialization (`environ.Initialize`) when required by `Needs`, `ws.SetupHandlers(ar)` from `pkg/runtime` (never as a method on `AR` — §2.2), `SetupModels` (models + tokenizer), background `StartModelInfoFetch`.
3. **Queue execution lifecycle (`RecoverPrompts` and `ResumeQueuedPrompts` invoked explicitly):** enabled for `veg extension` (and matching legacy behavior where intended for `veg agent` — noting legacy `commonStart` currently runs `RecoverPrompts` even in `list`/`serve`/`bulk`, a pre-existing cross-process hazard to flag to the owner before silently changing CLI behavior).

For `veg tui`: default to **not** calling `RecoverPrompts` (which marks running rows failed across the shared DB) and **not** auto-calling `ResumeQueuedPrompts` (which claims and executes all queued sessions for `AppName`). Interactive prompts sent in that TUI still run locally: `SessionChat` calls `cr.NotifyPrompt(p.Sid)` (`handlers/common/chat.go:45`), which starts `go r.runPrompts(r.Ctx, sessionID)` (`prompt.go:52`). Confirm this ownership policy with the owner when C4 lands.

### 3.3 `Needs` and accessors on `pkg/runtime`

- Feature enrichment is **not** subsetted by `Needs` once eager `Enrich()` lands: all features enrich during startup (owner rule: "`Enrich()` runs all features"). `Needs` controls **services and subsystem runtimes** (the side-effecting pieces), per Report §1 ("Requirements are declared by the entrypoint ... and the runtime builds exactly that subset").
- First cut of `Needs`:
  ```go
  type Needs struct {
      Database    bool // open/init sqlite (idempotent)
      Agent       bool // construct AR (session service, models, config); implies Database
      AgentServer bool // prepare HTTP/WS handler registration and serving state; implies Agent
      Infra       bool // run EnsureInfra (registry + dagger containers) before environ/agent services
  }
  ```
- Store the agent runtime privately on core `Runtime` (e.g., `agentRT *aruntime.Runtime` built eagerly during initialization when `Needs.Agent` is set — avoids lazy-error caching and guarantees resolved configuration before module construction). Accessor `func (R *Runtime) Agent() *aruntime.Runtime` is a plain getter; no new agent maps or model state placed directly on `Runtime`. If lazy construction is ever added, guard with a dedicated `agentMu sync.Mutex`, never the embedded `sync.Mutex`.
- Keep `runtime.New(entrypoints, rflags)` source-compatible for the ~15–16 existing `runtime.New` call sites so low-priority commands (`create`, `cuecmd`, `gen`) are untouched. Add `runtime.NewWithNeeds(entrypoints, rflags, needs)` (or `R.Init(needs)` invoked after `New`) that performs the ordered pipeline (`EnsureInfra` if needed → `Load` → `Enrich` → `InitServices` → construct/wire `AR` per `Needs`); `runtime.New` delegates to the base path. Migrate agent/extension/tui entrypoints one at a time rather than editing all 16 call sites in one PR.

### 3.4 Enrichment of agentics (with decode location)

Move `decodeAgentics` and `prepareTemplates` out of `pkg/agent/runtime` into `pkg/agent/config`:

- `config.DecodeAgentics(cfg *Config, nodes []*agent.Agentic) error` (exact logic of `backfill.go:16-121`, keeping strict unknown/retired-kind errors and embed StructKind/template checks). Its test helper `agenticNode` and name fallback tests move with it (`backfill_test.go:11-163`); the `extractMeta` test at `backfill_test.go:165-176` belongs with `extractMeta` — note `extractMeta` in `pkg/agent/runtime` is defined in `pkg/agent/runtime/utils.go:5`, so either keep that one test in `pkg/agent/runtime` or drop only the moved `decodeAgentics` tests carefully.
- `config.PrepareTemplates(cfg *Config, cwd string) error` (`runtime.go:385-418` logic, passing `cwd` explicitly for hermetic tests; `cfg.EmbedDir` default is `.veg/embed` from `types.go:16`).

In agentic enrichment (`pkg/enrich` or `pkg/runtime/agentic.go` initially, then moved to `pkg/enrich` which cannot import `pkg/runtime`):

1. Collect root agentic nodes into `[]*agent.Agentic` (exact logic from `pkg/runtime/agentic.go:25-33`, no filter arg). Keep populating `R.Agentics` because `commonStart` (`pkg/agent/cmd/runtime.go:94`) and old TUI preset lookup (`views/chat.go:503`) read it.
2. Build `cfg := agentconfig.NewConfig()` → `DecodeAgentics(cfg, agentics)` → `PrepareTemplates(cfg, R.WorkingDir)`. Verify `PrepareTemplates` behavior when `<cwd>/.veg/embed` does not exist (`ImportFromFolder` behavior on missing dir was not verified here) before deciding to propagate its error where it was previously ignored (`runtime.go:355`); do not break startup for projects without an `.veg/embed` directory.
3. Make `cfg` available to `AR` construction **before** `initServer()` runs. Options that respect "no agent runtime state on core struct": pass `cfg` via an `Enrich()` return/result struct or `runtime` constructor helper into `aruntime.NewRuntime(Params{Agentic: cfg, ...})`, and have `initServer` pass that `r.Agentic` to `api.Setup` so `ApiRuntime.Agentic` and `AR.Agentic` are the same non-empty pointer from the start (eliminating the `runtime.go:376` patch). A config-only field (`AgenticConfig *agentconfig.Config`) on `Runtime` is also consistent with `config.Decode` populating config at load time — pick one when implementing PR-6 rather than maintaining both.

---

## 4. Workstreams and concrete task breakdown

Each item lists scope/files, dependencies, and done-when criteria.

### Track A — Import direction and boundary hygiene (do first; unlocks core ownership)

**A1. Remove `pkg/runtime` from `handlers/common` and `handlers/ws`**
- Files: `pkg/agent/runtime/handlers/common/chat.go`, `handlers/ws/chat.go`, `handlers/ws/index.go`; callers to update:
  - `handlers/common/chat.go:34`: `SessionChat(ctx context.Context, cr ChatRuntime, p *ChatPayload)` using `ctx` at `EnqueuePrompt` (`:36`).
  - `handlers/ws/chat.go:14,22`: `makeChatUserMessageHandler()` (no args) and `common.SessionChat(ar.Ctx, ar, &p)` (uses `AR.Ctx`, matching current background-context behavior).
  - `handlers/ws/index.go:14,29-30`: `SetupHandlers(ar *aruntime.Runtime)` and `makeChatUserMessageHandler()`.
  - `pkg/agent/cmd/runtime.go:63` and `pkg/extension/cmd.go:47`: `ws.SetupHandlers(ar)`.
  - `pkg/agent/cmd/tui/views/root.go:986`: `common.SessionChat(m.R.Ctx, m.AR, p)` — one-line mechanical change; old TUI behavior identical.
- Dependencies: none.
- Done when: no file under `pkg/agent/runtime/handlers/` imports `github.com/verdverm/veg/pkg/runtime`.

**A2. Replace `NewRuntime(hr *vegruntime.Runtime)` with plain-value `Params` and drop `VegRuntime` / dead `Envs`**
- Files: `pkg/agent/runtime/runtime.go`; only two callers exist: `pkg/agent/cmd/runtime.go:56` and `pkg/extension/cmd.go:38` (verified via grep).
- Remove `vegruntime` import, `VegRuntime` field (`runtime.go:60,95`), and `Envs` field/copy (`:64,93` — verified unread). Constructor takes `Params` (§3.2) with `DB`, `Agentics` (until B2 removes need for raw nodes in `initModels`/`fetchModelInfos`), `Agentic` config once B1 lands. Update the two callers to pass `hr.DB`, `hr.Agentics` directly.
- At this step keep `init()`, `initServices()`, `initServer()`, and `RecoverPrompts` behavior unchanged so both entrypoints behave identically; lifecycle separation comes in B2/C2–C4.
- Dependencies: A1 recommended first (one clean boundary change).
- Done when: `go list -deps ./pkg/agent/runtime/...` contains zero `github.com/verdverm/veg/pkg/runtime` packages.

<!-- side note, hr -> vr (hof->veg that was missed) -->

**A3. Guard the import boundary and fix pre-existing vet failures**
- In `pkg/runtime/deps_test.go` add a deny-loop check (using `yagu.TransitiveDeps("./pkg/agent/runtime/...")` and `yagu.HasAnyPrefix` with prefixes `github.com/verdverm/veg/pkg/runtime` and `github.com/verdverm/veg/cmd/veg` excluding `cmd/veg/flags`) so the upward edge cannot return. Also assert `pkg/enrich` does not depend on `pkg/runtime` once that package exists.
- Fix `pkg/runtime/load.go:207` (`%%`) and `load.go:302` (`%d`, `l`).
- Dependencies: A1, A2.
- Done when: plain `go test ./pkg/runtime` (vet enabled) passes.

### Track B — Agentic `Enrich` and `BackfillAgentic` elimination

**B1. Move decode + template prep to `pkg/agent/config` and run config decode in enrichment**
- Move `decodeAgentics` (`pkg/agent/runtime/backfill.go`) → `pkg/agent/config.DecodeAgentics`; move `prepareTemplates` (`runtime.go:385-418`) → `pkg/agent/config.PrepareTemplates`. Move/adapt tests from `backfill_test.go` and `backfill_holes_test.go` (keep `extractMeta` test with `utils.go`).
- Run decode during agentic enrichment (on core `Runtime`), store decoded `cfg` for constructor injection, pass to `initServer`/`api.Setup`, and set `r.Agentic = cfg` in construction instead of overwriting in a backfill step (`runtime.go:194,357`). Remove `r.ApiRuntime.Agentic = cfg` (`:376`).
- Handle `PrepareTemplates` error explicitly (test missing `.veg/embed` directory behavior first so non-embed projects keep working). Remove the two duplicate no-op `AgenticEnricher` closures (`pkg/agent/cmd/runtime.go:67-70`, `pkg/extension/cmd.go:52-55`) once `EnrichAgentic` no longer needs a caller no-op (keep legacy `EnrichAgentic` signature until its last caller migrates, or simplify signature at that point since only 2 callers exist).
- Dependencies: none for moving functions to `pkg/agent/config` (parallel with Track A); wiring with A2 avoids merge friction.

**B2. Split model/tokenizer/metadata/queue startup and delete `BackfillAgentic`**
- Once B1 owns decode and templates, `BackfillAgentic` only contains: `initModels()` (`runtime.go:358`), `policy.ConfigureTokenizer` (`:361-364`), `fetchModelInfos()` (`:374`), and `ResumeQueuedPrompts()` (`:377`) plus the `ApiRuntime.Agentic` line removed in B1.
- Extract on `AR` (or agent model service): `SetupModels() error` (models + resolved map + tokenizer), `StartModelInfoFetch()` (existing non-fatal background fetch), and explicit queue startup (`RecoverPrompts(ctx)` and `ResumeQueuedPrompts()` called by orchestrator rather than hidden inside constructor/backfill).
- Simplify `initModels` and `fetchModelInfos` to iterate `r.Agentic.Models` with `agents.ResolveModel(r.Agentic.Defaults, r.Agentic.Providers, m)` instead of re-decoding `r.Agentics` CUE nodes twice (`runtime.go:153-158` and `:262-267`). Check name-fallback nuance first: `decodeAgentics` keys `cfg.Models` with fallback `a.Veg.Agentic.Name` when `m.Name == ""` (`backfill.go:39-42`), whereas `initModels` writes `R.Models[m.Name]` from decoded value (`runtime.go:271`) — iterating resolved `cfg.Models` avoids empty-key models and makes both functions consistent; verify no existing test expects empty `m.Name`.
- Call `SetupModels()` and `StartModelInfoFetch()` from both `pkg/agent/cmd/runtime.go` and `pkg/extension/cmd.go` with **errors returned** (fixing the dropped `ar.BackfillAgentic()` error at `cmd/runtime.go:61` and `extension/cmd.go:44`). Call `RecoverPrompts` and `ResumeQueuedPrompts` explicitly for these entrypoints to preserve their existing behavior until C4 moves orchestration into `pkg/runtime`.
- Dependencies: B1 (and A2 for clean constructor).
- Done when: `grep -rn BackfillAgentic pkg/` finds nothing and `go test ./pkg/agent/runtime ./pkg/agent/config` passes.

**B3. Stand up `pkg/enrich` and eager unfiltered `R.Enrich()`**
- Create `pkg/enrich` with pure enrichment functions taking plain inputs (nodes, module root, cwd) and no `pkg/runtime` import. Start with `agentic` (node collect + `DecodeAgentics` + `PrepareTemplates`), `env` (node collect), and `flow` (node collect + `flow.NewFlow` upgrade without `keepFilter`). Consolidate datamodel `LoadHistory` + `CalcDiffs` (`pkg/datamodel/cmd/run.go:53-60`, `pkg/cuecmd/common.go:38-48`) into `pkg/enrich` as shared helper, noting `EnrichDatamodels`'s `Parent == nil` filter (`pkg/runtime/datamodel.go:24-26`) — decide explicitly whether unfiltered `Enrich` keeps only `Root` nodes (current `EnrichDatamodels` filters `Parent == nil` alongside `Datamodel.Root` at `:44`; preserve root-only node selection for datamodels, dropping only the user name-regexp filter).
- **Gen caveat:** `gen` enrichment today (`pkg/gen/cmd/enrich.go:38-129`) requires `pkg/gen/cmd.Runtime` flags (`GenFlags.Diff3`, `NoFormat`, `Diff3FlagSet`, etc. at `:41-48`) and the datamodel `FillPath` step (`:14-36`) mutates `R.Value`. Do not wire `gen`'s decode into `R.Enrich()` blindly for TUI/agent processes. Separate pure generator CUE decode from `pkg/gen/cmd` flag/shadow binding (pass explicit options struct into `pkg/enrich`), or keep `gen` on its legacy `localLoad`/`Reload` path (`pkg/gen/cmd/load.go:29-71`) while `R.Enrich()` covers declarative feature config/nodes until `gen`'s migration. Flag this boundary to the owner when B3 is picked up rather than silently weakening "Enrich runs all features."
- Keep legacy `EnrichX` methods working for `gen`/`datamodel`/`flow`/`cuecmd`/`env` until migrated individually. Delete dead `pkg/runtime/chat.go` (entirely commented-out `EnrichChats`) in an early cleanup PR. Fix `RuntimeStats.String()` (`pkg/runtime/stats.go:12-21`) to include `files/load`, `enrich/agent`, `enrich/env`, `enrich/flow` if desired — tiny independent PR.

### Track C — Core runtime lifecycle, `Needs`, and service ownership (agent slice)

**C1. Make sqlite `InitServices` idempotent and closeable**
- Files: `pkg/runtime/services.go:16-43`. Add a private `dbMu sync.Mutex` field (not embedded `sync.Mutex`); if `R.DB != nil` return nil; retain gorm log file handle (or use `t.Cleanup`/close in runtime `Close()`) rather than leaking `os.OpenFile` result at `services.go:25`.
- Dependencies: none. Test with temp `config.Veg.DatabaseConn` (save/restore global via `t.Cleanup`, never `t.Parallel` with this global) verifying two `InitServices` calls return same `*gorm.DB` handle and both succeed.

**C2. Decouple session service setup from environ Dagger initialization**
- Split `AR.initServices` (`pkg/agent/runtime/runtime.go:292-319`) into session service creation (`NewSessionServiceGorm` + `AutoMigrate` + `PromptQueue` assertion — can also live on core/owned session service passed via `Params`) and `initEnviron` (`environ.Initialize`).
- `NewSessionServiceGorm(db)` caches `localSession` pointers per instance (`pkg/agent/services/session/service.go:31-35,61-67`); share one session service instance across REST/WS handlers and the TUI adapter by creating it once (either core passes via `Params` or `AR` owns it and TUI uses `AR.GetSessionService()`).
- Dependencies: A2.

**C3. Environ/Dagger init policy for `veg tui` and handler dependencies**
- `environ.Client()` panics if `LE == nil` (`pkg/agent/services/environ/dagger_client.go:49-54`) and is called from ~20 places across `handlers/common` (`chat.go:187,195`, `session.go:86`, `filesys.go:79-273`, `info.go:18`) and `handlers/api/filesys.go:31`. Consequences:
  - `DeleteSession` in the TUI adapter calls `common.SessionDel`, which calls `environ.Client().DeleteEnvironRepository` for sessions with `origEnv`/`currEnv` state (`handlers/common/session.go:82-88`). So real session deletion of environment-backed sessions requires environ initialized (or a nil-safe/capability-aware cleanup path).
  - Sending prompts with a pending environment calls `environ.Client().Create` in `PreparePrompt` (`handlers/common/chat.go:186-190`, only when `!hasEnv && s.PendingEnv != nil` at `:108` — sessions created via `SessionCreate` set `PendingEnv: pe` at `create.go:102`, so first prompt normally triggers `ensureEnviron` and Dagger).
- Therefore `veg tui` running real chat needs Dagger engine + environ service working, even though listing existing sessions might not. Options to implement cleanly:
  - Core `Needs{Agent: true}` path ensures `Environ` service initialized before returning a full chat-capable `AR`, which requires `EnsureInfra` for `veg tui` (either in `tui` prepRuntime or core runtime when `Needs.Infra` — `cmd/veg/cmd/tui.go` is generated from `design/`, so doing `EnsureInfra` inside runtime prep rather than editing generated Cobra `PersistentPreRun` avoids touching generated code). Keep `environ.Initialize` idempotent per process (today `Initialize` overwrites global `LE` each call at `dagger_client.go:31-42` and reconnects Dagger; guard or route through core service registry so only one `LE` exists per process).
- Dependencies: C1, C2, A2.

**C4. Core `Needs` startup, `Agent()` accessor, and consolidating entrypoint setup**
- Implement `Needs` + `NewWithNeeds`/`Init` + eager `Enrich` + private `agentRT` + `R.Agent()` accessor on core runtime (§3.3). `pkg/runtime` calls `ws.SetupHandlers(ar)` (valid per §2.2 once `SetupHandlers` only takes `ar`).
- Migrate in order:
  1. `pkg/extension/cmd.go:14-50` — delete inline sequence and duplicate `AgenticEnricher`, run core runtime with `Needs{Infra: false (already in PersistentPreRun at cmd/veg/cmd/extension.go:21 — or make EnsureInfra idempotent, which it largely is via container-running checks in infra.go:41-56,96-113), Database: true, Agent: true, AgentServer: true}`, then `ar.Run()`. Check errors (no more ignored `BackfillAgentic` error).
  2. `pkg/agent/cmd/runtime.go:33-65` `prepRuntime` — delegate to core runtime startup and return `(R, R.Agent(), nil)` keeping `commonStart` signature and old TUI call chain untouched. Preserve `R.Agentics` population for filtering and presets.
  3. Narrow `commonStart` eager `AR` construction only after `Needs` works: `List` (`list.go:15` uses only `R` and `matches`), `Serve` (`serve.go:12` — currently prints a table identical to `List`, not a server!), `Bulk`, `Eval` (verify files before changing), `ChatInfo`/`ChatDelete` (`chat_subops.go:20,90` discard `AR`), whereas `ChatList` (`chat_subops.go:36,44`) uses `AR` for `SessionList` and needs session service. Keep `main`, `chat` on full agent runtime.
- Remove dead `daggerInceptFlags`/`daggerInceptOpts` (`pkg/agent/cmd/runtime.go:218-244`) and unused `pkg/env/incept` import in that file (early independent PR).

**C5. Clean shutdown on `AR` and core runtime**
- Give `AR` `Close()` (cancel derived context, stop `runRegistrar` loop by selecting on `r.Ctx.Done()` in `run.go:31-49`, close subscriptions or cancel executor goroutines) and stop calling `Logger.Fatal` in server startup for non-extension paths (`run.go:26` — `veg extension` can retain its existing serve behavior or get graceful `http.ErrServerClosed` handling). Core `Runtime.Close()` closes owned DB handle and `AR.Close()`. Wire `defer R.Close()` in `pkg/tui.Run` (`pkg/tui/app.go:85-96`). Do not change old TUI model structure.

### Track D — New chat TUI wiring over real runtime

**D1. Explicit test composition so production default can drop `NewMockStore()`**
- `pkg/tui/compose_test.go:10-17` `newApp` currently calls `compose(nil)` → global `modules` (`app.go:33-38`) with `NewMockStore()`, and `app_test.go:43` plus golden/click/headless/picker tests navigate to `agent.SeedSessionIDs[0]`.
- Change `compose` to build the real agent store from `R` (and fail or surface an explicit error state in module rather than silently falling back to mock), while `newApp` in `compose_test.go` composes modules with `agent.NewMockStore()` explicitly. Keep `agent.Module` taking `session.Service` during bring-up; only transition to `Module(R)` alone (resolving store from `R` or via registered TUI service accessor) at the end of D3 if desired — note `agent.Module` is a `func` literal in `moduleDef.New`, so a small adapter closure is trivial.
- Remove unused `moduleDef.Path` (`app.go:26,35-38`) or verify callers don't reference it; check `app.go` `New` comment (`app.go:20-23`) — `app.go` currently defines `Run`, unexported `run`, `prepRuntime`, `compose`, `joinRoute`, and **no exported `New`**, so the `(human)` comment refers to stale or anticipated API; confirm via `grep -rn "func New" pkg/tui` before touching exported API.

**D2. Real read-side adapter for `session.Service` (independently buildable and testable)**
- Place in `pkg/tui/modules/agent/session` (allowed by `pkg/tui/deps_test.go` since only `core`/`components` have the strict `pkg/agent` ban and cross-module imports are the restriction).
- Mapping from `AR` (implements `common.Runtime` / `ChatRuntime` via `handlers/common/runtime.go:14-28`):
  - `ListSessions()`: `common.SessionListSummaries(ctx, ar, consts.VEG_DEFAULT_USER)` (`handlers/common/session.go:34-45`; `consts.VEG_DEFAULT_USER = "tony"` at `pkg/consts/veg.go:62` — use `VEG_DEFAULT_USER` to match old TUI session ownership in `views/root.go:880,893`). `vegsession.SessionSummary` (`service.go:380-390`) embeds `Session session.Session`, `EventCount`, `PromptCount`; map state `"title"` → `Title` (same key written by `SessionCreate` at `create.go:50-52`), `"agent"`, `"model"`, `"envName"` (`create.go:43-47`), `PromptCount` → `Turns`, `EventCount` → `Events`, `Session.LastUpdateTime()` → `UpdatedAt` formatted consistently (note `SessionSummary` has `UpdatedAt string` and `CostUSD` — compute cost only if old TUI has a shared helper; check old TUI `views/costs.go` rather than inventing a cost model).
  - `GetSession(id)`: `common.SessionGet(ctx, ar, user, string(id))` (`session.go:14-25`); map `Session.Events().All()` into `[]session.Message{Role, Text, At, Tool, Thinking}`. Check existing message-to-text helpers in `pkg/agent/cmd/tui/components/messages` or `pkg/tui/components/chat/messages` before writing a parallel converter. Map ADK `session.ErrNotFound` to `session.ErrNotFound` (consider renaming `ErrNotFound` message from `"mock session not found"` to `"session not found"` in `session.go:51` — tiny cosmetic improvement safe for tests unless golden asserts the string; check golden fixtures).
  - `DeleteSession(id)`: `common.SessionDel(ctx, ar, user, string(id))` (`session.go:47-94`) for environment cleanup; depends on environ policy (C3) when sessions have `origEnv`/`currEnv`.
  - `Agents()` / `Models()` / `Environs()`: sorted keys of `cfg.Agents`, `cfg.Models` (skip `m.Hidden` — field exists at `pkg/agent/config/types.go:145`, check old TUI model list at `views/root.go:1264-1290` for its exact hidden-model rule), `cfg.Environs`.
- Write table tests against a temp-sqlite session service + `AR` configured with a small `agentconfig.Config` (constructed directly in-package or via a helper constructor from C2 that does not require Dagger).

**D3. Real prompt submit, streaming updates, and page lifecycle in `pkg/tui`**
- Extend `pkg/tui/modules/agent/session/session.go` `Service` (and `MockStore` accordingly so existing tests keep compiling) with:
  - `CreateSession(opts SessionOptions) (SessionID, error)` → `common.SessionCreate(ctx, ar, common.CreatePayload{User: consts.VEG_DEFAULT_USER, Title, Agent, Model, EnvName})` (`handlers/common/create.go:20-26`). Use `opts` resolved from dialog selections (`agent.Module` currently stores `selection.Agent/Model/EnvName` in closure variables that are never read — `pkg/tui/modules/agent/agent.go:42-67`; wire them into chat route args or a shared selection struct passed to chat page/session creation).
  - `SendPrompt(opts PromptOptions) error` → `common.SessionChat(ctx, ar, &common.ChatPayload{User: consts.VEG_DEFAULT_USER, Text, Sid, Agent, Model, Environ})` (`handlers/common/chat.go:34-49`). Pass `OnActivity` only if UI handles activity events; durable events and prompt statuses already flow via `SubscribeSession` (`prompt.go:142-157` publishes activity and prompt updates).
  - `InterruptPrompt(sid)` → `ar.InterruptPrompt(sid)` (`prompt.go:107-119`) and `SubscribeSession(sid)` wrapper (or adapter returning channel + cancel func so `session` package can expose a TUI-friendly handle without leaking WS types).
- Chat page changes (`pages/chat/page.go`):
  - Replace mock `alt+enter` notice (`:143-150`) with a `tea.Cmd` calling `svc.SendPrompt(...)`, returning a result message; clear textarea on success.
  - In `Init()` (or after session load), issue `listenCmd(sub)` alongside `load()`: read `select { case u, ok := <-sub.Updates: ...; case <-sub.Done(): return subscriptionClosedMsg{} }`, and on each received update return `listenCmd(sub)` again from `Update` (one-message-per-Cmd Bubble Tea subscription pattern).
  - On prompt/event updates, reload snapshot via `p.svc.GetSession(p.sid)` (or apply event delta incrementally) so streaming partials and tool events match persisted session state; render errors from `PromptUpdate.Err` in `p.notice`/history. Also add `InterruptPrompt` key binding or command if in scope of TUI chat parity.
- Page disposal in `pkg/tui/runtime`:
  - Add optional interface check in `navigate` (`pkg/tui/runtime/runtime.go:277-302`) before replacing `r.page`: if old page implements `Dispose()` (or `Close()`), call it. Also dispose `r.page` (and `AR.Close()` via `R.Close()`) after `p.Run()` returns in `pkg/tui/app.go:101-103`: `tea.Quit` is emitted from key handlers in `pkg/tui/runtime/keys.go:29,50,66` with no page-cleanup hook, so `app.go` post-`p.Run()` cleanup is the reliable single exit point.
  - `chatPage` implements `Dispose()` calling `sub.Close()` on its active subscription. Combined with listener selecting on `sub.Done()`, no goroutine or subscription leaks across `agent/chat` ↔ `agent/list` navigation.
  - A listener pattern is already proven in-repo by the old TUI: `pkg/agent/cmd/tui/views/root.go:1105-1140` runs a loop doing `select { case <-sub.Done(): return; case update := <-sub.Updates: ...; case <-ticker.C: flush() }`, batching events into `m.program.Send(sessionUpdatesMsg{...})`. The new TUI can either mirror this `m.program.Send` pattern (passing a `func(tea.Msg)` send function into pages after `tea.NewProgram` in `pkg/tui/app.go:101`, via an optional interface setter) or use the `tea.Cmd` one-update-at-a-time pattern; `program.Send` + ticker batching avoids re-issuing a `tea.Cmd` per streamed token and has direct precedent at `views/root.go:1105-1140`.
- Wire production `compose(R)` in `pkg/tui/app.go` to build the adapter from `R.Agent()` (built once in `prepRuntime` via core `Needs`), never from `NewMockStore()`. `veg tui` never calls `ar.Run()` (matching old TUI `pkg/agent/cmd/main.go:18-25` which comments out `AR.Run()`). Sessions and subscriptions to prompt execution live on `AR` (`r.sessions`, `r.promptSubs`, `runPrompts` goroutines), so navigating pages detaches/reattaches UI views without losing running prompts.

### Track E — Standard service registry wrappers (incremental, after agent boundaries)

Do not build a large abstraction before concrete consumers exist. `pkg/services/` does not exist yet (verified via glob — zero files under `pkg/services/**/*.go`).

1. Define a minimal lifecycle contract for owned services (start/create, status, close, and context-driven lifetime) and keep wrappers in `pkg/runtime/services/<name>.go` thin over implementations in `pkg/services/<kind>/<impl>` (per Report §1).
2. First candidates once C1/C2 land: sqlite/gorm database wrapper and session+prompt-queue service wrapper. Then Dagger client / environ service handle (wrapping `environ.Initialize` once per process instead of re-running global `LE` overwrite). Then LLM model clients/tokenizer/model-info cache if desired.
3. Core Echo service: make `AR` accept an optional `*echo.Echo` in `Params` (default creating its own in `initServer` so `veg extension` is unchanged); a core Echo wrapper can then mount routes without forcing TUI to bind `:2257`. Do not try to share `R.API` (currently nil everywhere) before an actual entrypoint needs it.
4. Defer formatter (`pkg/fmt` global map + `init()` container client init), typesense (no config field or non-test callers yet), searxng wrappers until a TUI module or agent service consumes them. Never register flow task backends as services.

### Track F — Flags alongside runtime (lightweight, late)

- `Runtime.Flags` is `flags.RootPflagpole` (`pkg/runtime/runtime.go:44`) and `pkg/runtime` already imports `cmd/veg/flags` cleanly. `gen`/`flow` cmd runtimes embed core and add `GenFlags`/`FlowFlags`; `env`/`agent` pass pflagpoles to `prepRuntime`.
- Keep `commonStart(args, rflags, aflags, ...)` and `veg tui` `Run(args, rflags)` signatures unchanged during cleanup. When `Needs` needs flag-derived options (e.g. model/provider overrides), pass resolved plain options into `aruntime.Params` or set typed flagpole fields on core runtime at construction rather than embedding `pkg/gen/cmd`/`pkg/flow/cmd` into `pkg/runtime`. Apply any chosen convention to `agent` first.

---

## 5. Dependency graph and small-first ordering (non-strict)

```text
PR-1 vet fmt fixes + dead daggerIncept removal + dead pkg/runtime/chat.go cleanup   [independent]
PR-2 A1: handlers/ws & common drop pkg/runtime (ctx param)                         [independent]
PR-3 A2 + A3: AR NewRuntime(Params) plain values; drop VegRuntime/Envs; DAG test   [after A1]
PR-4 C1: idempotent InitServices                                                   [independent]
PR-5 B1a: move DecodeAgentics + PrepareTemplates to pkg/agent/config (pure move)   [independent]
PR-6 B1b: config decode in enrichment; api.Setup gets real cfg up front            [after PR-5, best after PR-3]
PR-7 B2: SetupModels / StartModelInfoFetch / explicit queue start; delete Backfill [after PR-6, PR-3]
PR-8 D2: real read-side session adapter + temp-sqlite tests (not yet default wired) [after PR-3 (or standalone against AR)]
C2 + C3: split session/environ init; idempotent environ; Dagger infra policy for tui [after PR-3, C1; needed before full TUI chat]
C4 + C5: core Needs + Agent() accessor + Close; migrate extension & agent cmd       [after A3, B2, C1–C3]
D1 + D3: real session submit/subscribe/Dispose + production TUI wiring              [after D2, C4, C3]
B3 (pkg/enrich all-feature Enrich)                                                  [can proceed piecemeal after B1; gen isolated]
Track E service wrappers / Track F flags                                            [opportunistic after C1/C2]
```

`gen`, `datamodel`, `flow`, `cuecmd`, `create` migrations happen last, individually, only after agent runtime/TUI patterns have settled in real use.

---

## 6. Old vs. new chat coexistence checklist (verify on every agent PR)

1. **`R.Agentics` stays populated on `veg agent` paths:** old TUI preset handler loops `m.root.R.Agentics` (`pkg/agent/cmd/tui/views/chat.go:503-510`) and `commonStart` filters `R.Agentics` (`pkg/agent/cmd/runtime.go:94`).
2. **Old TUI `(R, AR)` construction preserved:** `commonStart` still returns `(R, AR, matches, err)`; `Main` and `Chat` pass them to `tui.InitialModel` (`pkg/agent/cmd/main.go:13,28`, `chat.go:19,41`).
3. **Old TUI `AR` methods/fields used (verified grep in `pkg/agent/cmd/tui`) stay intact:**
   - `GetAgenticConfig()` (`views/root.go:246,300,1228,1246,1264`, `views/costs.go:61`)
   - `GetModelInfos()` (`views/root.go:317,340,1268`, `views/costs.go:168`) — keep immutable-map-swap pattern from `fetchModelInfos` (`runtime.go:173-176`) and lock-guarded reads (`:140-143`)
   - `SubscribeSession(sid)` (`views/root.go:1098`) — old TUI reader loop at `views/root.go:1115-1118` selects on both `sub.Done()` and `sub.Updates`, confirming neither channel should be closed unexpectedly (`Updates` is never closed today and `publishPrompt` can still send to it); preserve that contract
   - `GetPromptQueue()` (`views/root.go:1152`), `InterruptPrompt(sid)` (`views/chat.go:366`), `AppName` field (`views/root.go:1152`)
   - `common.SessionListSummaries`, `SessionCreate`, `SessionGet`, `SessionChat` (call-site context update in PR-2 only), `SessionDel`, `SessionStatePut` (`views/root.go:880-1011`, `views/stream.go:64`).
4. **`AR.Ctx` non-nil and cancelled only on shutdown:** prompt execution goroutines run on `r.Ctx` (`pkg/agent/runtime/prompt.go:52`, `prompt_execution.go` via `runPrompts`). Never cancel `AR.Ctx` on page navigation — cancel on process/runtime close so old and new TUIs keep sessions running while navigating.
5. **Single `AR` per process/runtime:** core accessor returns the one constructed instance; do not construct fresh `AR`s per TUI route or module reload, which would double-register prompt runners on `NotifyPrompt`, duplicate background model-info fetches, and compete over prompt-queue claims.
6. **Global side effects documented and not amplified silently:** `policy.ConfigureTokenizer` sets process-global tokenizer (`pkg/agent/policy/tokenizer.go:53-56`); `environ.Initialize` overwrites global `environ.LE` and re-dials Dagger (`dagger_client.go:29-47`); `RecoverPrompts` fails running DB rows for `AppName` (`prompt_queue.go:238-244`). Core-owned single startup prevents multiplying these.
7. **Tests never touch the developer's real database:** `config.Veg.DatabaseConn` defaults to `UserDataDir/veg.db` (`pkg/config/init.go:48-50`). Tests override `config.Veg.DatabaseConn` to `filepath.Join(t.TempDir(), "veg.db")` with `t.Cleanup` restore (no `t.Parallel`) or inject temp `*gorm.DB` via `Params.DB`.

---

## 7. Validation commands and test plan

- **Repo build/validation:** `veg env sync veg-cli-local` (primary command per project instructions; avoids slow cold builds and validates CLI generation/CUE). Avoid touching `design/` or generated `cmd/veg/cmd`/`cmd/veg/flags` in the early tracks.
- **Focused Go tests (verified baseline at `fa66bc6`):**
  - `go test -vet=off ./pkg/runtime` passes today; plain `go test ./pkg/runtime` fails vet on `load.go:207,302` until PR-1 fixes them — after PR-1 run plain `go test ./pkg/runtime`.
  - `go test ./pkg/agent/runtime ./pkg/agent/config ./pkg/agent/policy ./pkg/agent/models` (baseline `pkg/agent/runtime` ok).
  - `go test ./pkg/tui/...` (baseline ok — keep green through D1–D3; core/components `deps_test.go` must continue passing).
- **Import DAG checks:** `go list -deps ./pkg/agent/runtime/...` must omit `github.com/verdverm/veg/pkg/runtime` after PR-3; enforce in `pkg/runtime/deps_test.go` via `yagu.TransitiveDeps` deny loop.
- **Tests to add with slices:**
  - `InitServices` idempotency (same DB pointer, two calls, no second handle leak, closes cleanly) — PR-4.
  - `DecodeAgentics` strict-kind/embed/preset tests moved to `pkg/agent/config` (all existing test cases in `backfill_test.go` and `backfill_holes_test.go` preserved) — PR-5.
  - `Needs{}` vs `Needs{Agent: true}` construction test with temp DB: `Needs{}` leaves `R.Agent() == nil`; `Needs{Agent: true}` returns non-nil identical `AR` from repeated `R.Agent()` calls and sets `R.Agentics` — C4.
  - Real session adapter tests with temp sqlite: create via `SessionCreate`, list via `ListSessions` (assert title/agent/model/env/turns/events fields), load `GetSession`, delete via `DeleteSession` — D2.
  - TUI subscription lifecycle test: navigate chat → list → chat and assert prior subscription `Done()` is closed and new page receives subsequent prompt updates (extend `pkg/tui/runtime` test harness style used in `runtime_test.go:484`) — D3.
- **Manual smoke checks when migrating entrypoints:**
  - `veg agent list` — table output unchanged.
  - `veg agent` and `veg agent chat` — old TUI loads presets/models/environs, sends prompt, streams response, cancel works.
  - `veg extension` — still serves `:2257` and prints routes; extension chat works.
  - `veg tui agent/list` and `veg tui agent/chat` — real sessions listed/rendered; sending a prompt streams reply; navigating to `/home` and back keeps session state consistent without duplicate prompt execution.

---

## 8. Decisions to confirm with owner when those branches are reached (non-blocking for PR-1..PR-8)

1. **Cross-process prompt recovery/resume defaults:** `RecoverPrompts` fails `running` prompts in the shared sqlite DB and `ResumeQueuedPrompts` starts claiming queued prompts (`prompt.go:161-183`, `prompt_queue.go:215-251`). Confirm `veg tui` should start without auto-recover/auto-resume (running only prompts initiated in that TUI process via `NotifyPrompt`), while `veg extension` (and legacy `veg agent` paths as needed) retain recovery/resume.

<!--
1. we do not care at all about the extension, eventually we will (a) have a `veg server` command (b) update the extension - neither the api or the extension are currently being used
2. There is something going on wrong here, if a failure happens, we should not start processing the queue afterwards. 
-->

2. **`veg tui` Dagger/infra policy:** ensure Dagger + registry containers during TUI runtime prep (via `Needs.Infra`) so environ Dagger dial and environment-backed session operations work reliably vs. deferring Dagger connect until first environment action. Impacts C3; either way `environ.Initialize` must become once-per-process and not panic the TUI on startup.

<!-- yes, I generally think the Needs.Infra is something that should fit into the isolated changes that help the bigger tasks -->

3. **`Enrich()` and `gen` decoding:** how to reconcile eager unfiltered `Enrich()` over all features with `gen` enrichment's dependence on `pkg/gen/cmd` flag fields and `R.Value.FillPath` (`pkg/gen/cmd/enrich.go:14-48`). Keep `gen` on `Reload` until `gen` is migrated, or extract pure decode with explicit options into `pkg/enrich`.

<!--
The only reason we do Reload in gen is because of the watch feature.
Another piece of possible future work is redoing the config system loading
(Enrich helps prepare us for that).
For example, `veg server` ought to be able to hot-reload config,
which is basically the same as watch.

It is probably best to disable or comment out any watch/reload for the time being,
to simplify things into new shapes before reconsidering how to bring that back
properly under the new architecture(s)

-->

4. **Storing decoded `agentconfig.Config` pre-`AR`:** enrichment result struct passed to core constructor vs. config-only field on core `Runtime` (`AgenticConfig`). Both avoid agent runtime state on core; choose one in PR-6.

<!--

do we possibly have this all backwards?
- shared services across subsystems live on the core runtime
- each subsystem should have access to the core runtime
- each subsystem, when the entrypoint through the CLI, may need other subsystem runtimes
- ./pkg/agent is just a little tangled because of the old TUI
- the new TUI will need every subsystem eventually, but for now primarily `env` and `agent` (which also needs `env` - two subsystems sharing the same dagger client from the core runtime)

 -->