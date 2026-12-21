# veg runtime patterns, inconsistencies, and cleanup

A research report on how the core `pkg/runtime.Runtime` is created, loaded, enriched, and handed to
subsystems — and how the CLI commands and the new TUI currently diverge from that story. The goal is
to settle on one composition/lifecycle pattern before the new TUI grows past the agent chat module.

---

## 1. Scope and goal

Three things are being worked toward:

1. **One runtime lifecycle.** `pkg/runtime.Runtime` is the single owner of the CUE load, `#veg` node
discovery, subsystem enrichment, service startup, and the subsystem runtimes (currently only the agent
runtime).
2. **Declarative subsystem requirements.** Laziness is a new property — today every setup is eager
(see §2.7). After the lifecycle is centralized, an entrypoint still has to say what it needs. The
mechanism is a requirements value the entrypoint passes once:

```go
// pkg/runtime (target)
type Needs struct {
    Database bool      // sqlite/gorm
    Dagger   bool      // engine container + client
    Registry bool      // OCI registry container
    Agent    bool      // agent runtime (implies Database)
    Enrich   []Feature // datamodel | env | flow | agent | gen
}

func New(args []string, rflags flags.RootPflagpole, needs Needs) (*Runtime, error)
func (R *Runtime) Ready() error       // idempotent: builds exactly what Needs asks for, once
func (R *Runtime) AgentRuntime() (*aruntime.Runtime, error)
func (R *Runtime) DAG() *dagger.Query // errors unless Needs.Dagger
```

3. **Standardized services/infra.** Every dialable service (§2.5.1) becomes a thin wrapper under
`./pkg/runtime/services/*.go`, each owning three verbs: create, status, and close, plus the accessor
the runtime exposes. The container-side pieces (`pkg/runtime/infra.go`, `pkg/container`) sit beneath
those wrappers as the creation backends for dagger and the registry.

```text
pkg/runtime/services/
├── database.go   gorm handle over config.Veg.DatabaseConn
├── dagger.go     engine container (EnsureInfra path) + client dial (DaggerInit path)
├── registry.go   OCI registry container
├── session.go    session.Service + PromptQueue over database
├── environ.go    environ service over session db + its own dagger client
├── artifact.go   filesystem blob store (stub today)
└── status.go     shared status/liveness surface for the table in §2.5.1
```

4. **One TUI composition root.** `pkg/tui` composes all modules over the core and agent runtimes
the way commands compose over the core runtime, and will eventually wrap every subsystem (starting with
agent chat). `pkg/tui/app.go` should be to the TUI what `prepRuntime`/`commonStart` are to a command:
the single place where runtimes are prepared, then handed down.

This report documents the current mechanics so the plan is anchored in real code, lists the concrete
inconsistencies (one of which — an import cycle between the core and agent runtimes — blocks the
naive centralization, see §5.1), and proposes an incremental sequence.

---

## 2. Background: how the core runtime works today

### 2.1 `#veg` metadata and nodes

Almost everything in veg is driven by CUE values annotated with `#veg` config and `@<feature>(...)`
shorthand attributes, parsed into `pkg/veg` structs. `pkg/veg/veg.go` defines one `Veg` struct with a
section per feature: `Datamodel`, `Gen`, `Flow`, `Env`, `Agentic`, plus shared `ID`, `Path`, `Label`,
`Metadata`, `AtMade`.

```go
type Veg struct {
    ID, Label, Path string
    Metadata        Metadata
    AtMade          bool
    Z               int

    Datamodel Datamodel
    Gen       Gen
    Flow      Flow
    Env       Env
    Agentic   Agentic
}

type Agentic struct {
    Root  bool
    Name  string
    Kind  string   // agent | model | provider | tool | environ | defaults | preset | policy | tokenizer | embed
    Extra string
}
```

`veg.FindVegsOrig(R.Value)` (`pkg/veg/find-orig.go:10`, called from `pkg/runtime/load.go:63`) walks the
loaded CUE value and returns a forest of `*veg.Node[any]`. `ParseVeg` looks at `#veg` and each attribute; shorthand like `@env(name)`,
`@gen(name)`, `@flow(name)`, `@agentic(kind)` is upgraded into the matching `Veg` section by
`upgradeAttrs`. Each feature's `Root` bool marks the top of a discoverable item (e.g. every
`@agentic(...)` node sets `Agentic.Root = true`). The node forest is stored on the runtime as
`R.Nodes`, and it is considered *raw* until a feature's `Enrich*` pass upgrades the nodes of that
feature into typed Go structs.

### 2.2 The core runtime struct

`pkg/runtime/runtime.go`:

```go
type Runtime struct {
    sync.Mutex                   // only used by pkg/gen/cmd Reload today
    Ctx context.Context

    // internal service handlers
    DB  *gorm.DB
    API *echo.Echo
    DAG *dagger.Query

    Flags flags.RootPflagpole    // original CLI flags used for the load

    WorkingDir, CueModuleRoot, CueExtractDir string
    RootToCwd, CwdToRoot, OriginalWkdir      string
    DepMapping                                map[string]string

    Entrypoints    []string
    CueContext     *cue.Context
    CueConfig      *load.Config
    BuildInstances []*build.Instance
    FieldOpts      []cue.Option

    Value cue.Value              // the loaded CUE after all loading
    Nodes []*veg.Node[any]       // the #veg forest

    Envs       []*env.Env
    Agentics   []*agent.Agentic
    Datamodels []*datamodel.Datamodel
    Generators []*gen.Generator
    Workflows  []*flow.Flow

    Stats RuntimeStats
}
```

Notes that matter for the cleanup:

- The per-feature typed slices are **only populated by their Enrich\(*\) call**. `Load()` fills `Value`,
  `Nodes`, and CUE config; it does not discover any feature. So a command that calls `Load()` but not
  `EnrichAgentic()` has `R.Agentics == nil` even though the module declares agentics.
- The embedded `sync.Mutex` is used by the generator runtime's `Reload`; any lazy accessor must use its
  own mutex/once, not the embedded one, or it deadlocks with `Reload`.
- `New` is cheap: it only builds a `load.Config` (tag vars for registry, git, CI), computes CUE dirs,
  and returns. All I/O is in `Load`, `InitServices`, and the enrichers.

### 2.3 The lifecycle as it exists today

```text
runtime.New(args, rflags)     build config, dirs; no I/O
        |
        v
R.Load()                      CUE load, Value, Nodes, config.Decode; no feature discovery
        |
        v
R.EnrichX(..., enricher)      for each feature the command cares about:
        |                        scan R.Nodes for Root, upgrade to typed slice,
        |                        call the caller-supplied enricher per item
        v
R.InitServices()              open sqlite via gorm into R.DB (agent/tui/extension only)
        |
        v  (agent-related commands only)
aruntime.NewRuntime(R)        copies R.DB, R.Envs, R.Agentics; initServices (environ,
        |                        sessions gorm service, AutoMigrate); initServer (echo routes)
        |                        RecoverPrompts
        v
ar.BackfillAgentic()          decode @agentic nodes into agentconfig.Config, init LLM models,
        |                        configure tokenizer, fetch model infos (goroutine),
        |                        ApiRuntime.Agentic = cfg, ResumeQueuedPrompts
        v
ws.SetupHandlers(R, ar)       register WS handlers on ar.Handlers
        |
        v
ar.Run()                      echo server on :2257 (extension only today)
```

Every arrow above is a separate exported call that each command makes for itself. There is no single
`Ready` and no ownership: the ordering rules (enrich before constructing the agent runtime, services
before constructing it, backfill after) exist only as comments and copy-paste.

### 2.4 Enrichment: the `Enrich*` family

All five `Enrich*` methods (`pkg/runtime/{agentic,env,datamodel,flow,generator}.go`) share one shape:

```go
type AgenticEnricher func(*Runtime, *agent.Agentic) error

func (R *Runtime) EnrichAgentic(agents []string, enrich AgenticEnricher) error {
    start := time.Now()
    defer func() { R.Stats.Add("enrich/agent", time.Since(start)) }()

    // find Root nodes, upgrade to *agent.Agentic
    cs := []*agent.Agentic{}
    for _, node := range R.Nodes {
        if node.Veg.Agentic.Root {
            cs = append(cs, &agent.Agentic{Node: node})
        }
    }
    R.Agentics = cs

    for _, c := range R.Agentics {
        if err := enrich(R, c); err != nil {
            return err
        }
    }
    return nil
}
```

Observations:

- The `agents []string` filter argument is unused in `EnrichAgentic` and `EnrichEnv`;
  `EnrichDatamodels` uses its own regexp filter and `EnrichFlows`/`EnrichGenerators` use
  `keepFilter` (glob or regexp or prefix).
- The enricher is a caller closure. So the real enrichment logic lives in `cmd` packages, not in the
  runtime: e.g. `datamodel` history/diff loading is duplicated in `pkg/datamodel/cmd/run.go`,
  `pkg/cuecmd/common.go`, and a variant in `pkg/gen/cmd/enrich.go`; generator decoding lives in
  `pkg/gen/cmd/enrich.go`. The agentic and env enrichers are strict no-ops, defined **twice** with
  identical bodies: `pkg/agent/cmd/runtime.go:67` and `pkg/extension/cmd.go:52`.
- A no-op enricher still has to be passed, which is how the feature list in every command became a
  manual checklist.

### 2.5 Services and infra

`pkg/runtime/services.go` has one method: `InitServices` opens the sqlite database and stores it in `R.DB`.
It is not idempotent and not called by most commands.

```go
func (R *Runtime) InitServices() error {
    dia := sqlite.Open(config.Veg.DatabaseConn)
    dbLogger := ... // to file, Silent stream: stdout corrupts the TUI
    db, err := gorm.Open(dia, &gorm.Config{Logger: dbLogger})
    if err != nil { return fmt.Errorf("error creating database session service: %w", err) }
    R.DB = db
    return nil
}
```

`pkg/runtime/infra.go` has the container-level infra: `EnsureInfra` = `container.InitClient` +
`ensureRegistry` + `ensureDagger`. It starts the veg OCI registry container (port from
`config.Veg.RegistryHost`, data under `config.Veg.RegistryData`) and the dagger engine container
(`container://veg-dagger-engine`, config at `config.Veg.DaggerEngineConfig`). It is not called anywhere.
`R.DaggerInit()` (`pkg/runtime/runtime.go:248`) is separate: it dials dagger and fills `R.DAG`.

#### 2.5.1 Full service inventory

Everything in the system that creates a connection, dial, or handle a caller must wait on:

| Service | Created by | Backing | Fields / accessors | Config |
| --- | --- | --- | --- | --- |
| database (sqlite) | `Runtime.InitServices` (`pkg/runtime/services.go`) | gorm + `gorm.io/driver/sqlite`, file at `config.Veg.DatabaseConn` | `R.DB` | `config.Veg.DatabaseConn`, `VEG_DATABASE_CONN`, default under `config.Veg.UserDataDir` (`pkg/config/init.go`) |
| dagger engine container | `ensureDagger` (`pkg/runtime/infra.go:81`) | docker/nerdctl/podman via `pkg/container` | none — side effect only | `config.Veg.DaggerEngineConfig` |
| dagger client | `Runtime.DaggerInit` (`pkg/runtime/runtime.go:248`), `environ.Initialize` (`pkg/agent/services/environ/dagger_client.go:29`) | `dagger.io/dagger` Connect, sets `VEG_EXPERIMENTAL_DAGGER_RUNNER_HOST` | `R.DAG` | `DAGGER_SESSION_TOKEN` for in-process detection |
| OCI registry container | `ensureRegistry` (`pkg/runtime/infra.go:33`) | docker registry image | none — side effect only | `config.Veg.Registry{Host,DaggerHost,Data,Managed,Insecure}` |
| session service | `ar.initServices` (`pkg/agent/runtime/runtime.go:290`) | gorm over `R.DB`; `NewSessionServiceGorm` + `AutoMigrate` (`pkg/agent/services/session/service.go`) | `ar.S` (session.Service), `ar.PromptQueue` (PromptQueue, from the same service) | none (uses `R.DB`) |
| environ service | `ar.initServices` → `environ.Initialize` | own dagger connection + own gorm tables (`environs`, `environ_stats`) | `environ.Client()` — a package global, panics if uninitialized | none (uses `R.DB` + its own dagger dial) |
| artifact service | nothing — `pkg/agent/services/artifact/filesys.go` is an empty package stub; `ar.A` exists in the planned struct in `pkg/agent/runtime/AGENTS.md` | filesystem | — | — |
| agent LLM clients | `ar.initModels` (`pkg/agent/runtime/runtime.go:259`) | OpenAI-compatible HTTP per `@agentic(model)` | `ar.Models`, `ar.ModelInfos` (background fetch) | decoded from CUE agentics |
| session/prompt HTTP+WS server | `ar.initServer` (echo, `:2257` via `ar.Run`), `pkg/flow/tasks/api/serve.go` (echo + prometheus per flow task) | echo | `ar.e`, `ar.ApiRuntime` | hardcoded `:2257` (`pkg/agent/runtime/run.go:15`) |
| flow task services | task runners in `pkg/flow/tasks/{db,kv,msg,st,csp}` | database/sql (sqlite, postgres), API/echo, K/V, message backends | created per task run | CUE task config |

Not services yet, but planned per `.veg/global-gmd.cue`: typesense (search backend), searxng
(web search), gomodel (OpenAI-compatible provider for embedding/rerank/expansion). These land as
entries in the same table and accessors on the runtime when wired.

### 2.6 The agent runtime

`pkg/agent/runtime/runtime.go`:

```go
type Runtime struct {
    AppName string
    Ctx     context.Context
    db      *gorm.DB
    e       *echo.Echo

    S           session.Service
    PromptQueue vegsession.PromptQueue
    Models      map[string]model.LLM
    Agentic     *agentconfig.Config
    ModelInfos  map[string]map[string]*models.ModelInfo

    VegRuntime *vegruntime.Runtime      // held, never read elsewhere
    Envs       []*env.Env               // copied at construction
    Agentics   []*agent.Agentic         // copied at construction

    ApiRuntime *api.Runtime
    Handlers   map[string]Handler
    // clients, sessions, promptSubs ...
}

func NewRuntime(hr *vegruntime.Runtime) (*Runtime, error) {
    R := &Runtime{
        AppName: "veg", Ctx: context.Background(),
        db: hr.DB, Envs: hr.Envs, Agentics: hr.Agentics, VegRuntime: hr,
        // channels, maps, handlers ...
    }
    if err := R.init(); err != nil { return R, err }      // initServices + initServer(echo)
    if err := R.RecoverPrompts(ctx); err != nil { ... }
    return R, nil
}

func (r *Runtime) BackfillAgentic() error {
    cfg := agentconfig.NewConfig()
    decodeAgentics(cfg, r.Agentics)       // error dropped in current callers!
    prepareTemplates(cfg)
    r.Agentic = cfg
    r.initModels()                        // opens OpenAI-compatible clients
    policy.ConfigureTokenizer(...)
    r.fetchModelInfos()                   // background HTTP to each upstream
    r.ApiRuntime.Agentic = cfg
    r.ResumeQueuedPrompts()               // starts prompt goroutines for queued work
    return nil
}
```

Key properties:

- **Construction copies `Envs`/`Agentics`**, so enrichment must have happened before `NewRuntime`.
- **Construction has side effects**: session/environ services, AutoMigrate, echo routes, prompt
  recovery; `BackfillAgentic` starts model clients, a background network fetch, and resumes queued
  prompts. This is not a cheap thing to build at process start for commands that do not need it.
- `init()` calls `initServer()`, which calls `api.Setup(...)` and sets `r.ApiRuntime` — yet `BackfillAgentic`
  dereferences `r.ApiRuntime.Agentic` unconditionally. Any refactor that changes the construction order
  must keep this in mind (or make the backfill nil-safe).
- `pkg/agent/runtime` imports `pkg/runtime` (`vegruntime` in `pkg/agent/runtime/runtime.go:30`; `*runtime.Runtime` in
  `pkg/agent/runtime/handlers/ws/*` and `pkg/agent/runtime/handlers/common/chat.go` for its `Ctx`). That import direction is why the naive
  "core holds `*aruntime.Runtime`" idea does not compile as-is — see §5.1.

### 2.7 Setup is eager today

Nothing in the current tree defers subsystem or service construction. Each entrypoint builds the full
stack it happens to share with its siblings, whether or not the specific command uses it:

- `pkg/agent/cmd/commonStart` (`pkg/agent/cmd/runtime.go:72`) → `prepRuntime` builds the agent
  runtime — model clients, background `fetchModelInfos`, prompt recovery, queued prompt goroutines —
  for `list`, `serve`, `bulk`, `eval`, and `chat_subops`, of which only `main`, `chat`, and one
  `chat_subops` call site consume the returned `AR` (`pkg/agent/cmd/{list,bulk,eval,serve}.go` discard
  it with `_`).
- Every `veg env` subcommand dials dagger unconditionally after `prepRuntime`:
  `pkg/env/cmd/env.go:27`, `up.go:46`, `sync.go:91`, `run.go:80` and `:145`, `export.go:53`.
- `pkg/agent/cmd` and `pkg/env/cmd` both inline `daggerInceptFlags` → `incept.Incept` re-exec into a
  dagger container when `DAGGER_SESSION_TOKEN` is unset — `pkg/agent/cmd/runtime.go:218-244` (with a
  dead `eflags` parameter) and `pkg/env/cmd/runtime.go:208-230`. This is a process-level concern each
  command remembers on its own.
- `InitServices` (sqlite) is called by exactly three entrypoints: `pkg/agent/cmd/runtime.go:46`,
  `pkg/extension/cmd.go:28`, `pkg/tui/app.go:65`.

Under the target model these become `Needs{...}` declarations; `Ready()` builds the declared subset
once, and undeclared accessors fail.

## 3. How each entry point wires things today

The whole point of the cleanup is that these paths all disagree. They all call `runtime.New` and
`Load`; almost nothing else agrees.

| Entry point | `New` | `Load` | `Enrich*` | `InitServices` | dagger | agent runtime | starts server |
| --- | --- | --- | --- | --- | --- | --- | --- |
| `veg agent` (`pkg/agent/cmd/runtime.go` `prepRuntime`) | yes | yes | `EnrichAgentic(nil, AgenticEnricher)` (no-op) | yes | incept only | yes: `NewRuntime` + `BackfillAgentic` (err dropped) + `ws.SetupHandlers` | no (AR.Run is commented out in `main.go`/`chat.go`) |
| `veg agent serve` via `commonStart` | same as above | | | | incept only | also built for `serve`/`list`/`bulk`/`eval` | no |
| `veg extension` (`pkg/extension/cmd.go`) | yes | yes | `EnrichAgentic(nil, AgenticEnricher)` (duplicate no-op) | yes | incept only | yes, full sequence, then `ar.Run()` on `:2257` | yes |
| `veg tui` (`pkg/tui/app.go` `prepRuntime`) | yes | yes | **none** | yes | none | **none** | no |
| `veg env ...` (`pkg/env/cmd/runtime.go`) | yes | yes | `EnrichEnv(nil, EnrichEnv)` (no-op) | no | incept + `DaggerInit` | n/a | no |
| `veg flow ...` (`pkg/flow/cmd/runtime.go`) | yes | yes | `EnrichFlows(cflags.Flow, NoOp)` (no-op) | no | none | n/a | no |
| `veg datamodel ...` (`pkg/datamodel/cmd/run.go`) | yes | yes | `EnrichDatamodels(dflags.Datamodels, EnrichDatamodel)` (loads history+diffs) | no | none | n/a | no |
| `veg gen ...` (`pkg/gen/cmd`) | yes | `Reload` | via `gen.Runtime.localLoad`: datamodels then generators | no | none | n/a | no |
| `veg create` (`pkg/create/create.go`) | yes | `Reload` | same gen path | no | none | n/a | no |
| embedded `cue` (`pkg/cuecmd`) | yes | yes | `EnrichDatamodels(nil, EnrichDatamodel)` | no | none | n/a | no |
| old TUI (`pkg/agent/cmd/tui`, `views.InitialModel(R, AR, ...)`) | via agent cmd | | | | incept only | receives both `R` and `AR` from `commonStart` | |

The concrete code in the agent command (`pkg/agent/cmd/runtime.go:33-67`):

```go
func prepRuntime(args []string, rflags flags.RootPflagpole) (*runtime.Runtime, *aruntime.Runtime, error) {
    r, err := runtime.New(args, rflags)
    if err != nil { return nil, nil, err }

    err = r.Load()
    if err != nil { return nil, nil, cuetils.ExpandCueError(err) }

    err = r.InitServices()
    if err != nil { return nil, nil, fmt.Errorf("failed to init services: %v", err) }

    err = r.EnrichAgentic(nil, AgenticEnricher)   // no-op enricher
    if err != nil { return nil, nil, err }

    ar, err := aruntime.NewRuntime(r)
    if err != nil { return nil, nil, fmt.Errorf("failed to create agent runtime: %v", err) }

    ar.BackfillAgentic()                            // error ignored

    ws.SetupHandlers(r, ar)
    return r, ar, nil
}

func AgenticEnricher(R *runtime.Runtime, e *agent.Agentic) error { return nil }
```

`pkg/extension/cmd.go:16-49` is the same eight steps, just inlined, with its own `AgenticEnricher`, and
finally `return ar.Run()`.

The new TUI composition root (`pkg/tui/app.go:54-71`):

```go
func prepRuntime(args []string, rflags flags.RootPflagpole) (*runtime.Runtime, error) {
    R, err := runtime.New(args, rflags)
    if err != nil { return nil, err }
    err = R.Load()
    if err != nil { return nil, cuetils.ExpandCueError(err) }
    err = R.InitServices()
    if err != nil { return nil, err }
    return R, nil
}
```

and the TUI runtime and module construction (`pkg/tui/runtime/runtime.go`, `pkg/tui/app.go`):

```go
type Options struct {
    Runtime     *runtime.Runtime   // core only; nil allowed in tests
    Modules     []core.Module
    InitialPath string
    InitialArgs map[string]string
}

type Runtime struct {
    R *runtime.Runtime             // stored, returned by Runtime(), nothing else reads it
    byPrefix map[string]core.Module
    // ...
}

type moduleDef struct {
    Path string                                                // unused
    New  func(R *runtime.Runtime) core.Module                  // every module gets R; nobody uses it
}

var modules = []moduleDef{
    {Path: "/home", New: home.Module},
    {Path: "/agent", New: func(R *runtime.Runtime) core.Module { return agent.Module(R, agent.NewMockStore()) }},
    {Path: "/search", New: search.Module},
    {Path: "/info", New: info.Module},
}
```

`pkg/tui/modules/agent/agent.go`:

```go
// Module builds the agent module over the core runtime and a session service.
// The runtime is held for the later real-service phase; the mock store needs
// nothing from it.
func Module(_ *runtime.Runtime, svc session.Service) core.Module { ... }
```

So the shape is right (composition root constructs the core runtime; modules receive it) but the
ownership does not exist yet. Note also that `pkg/tui/app.go` never calls `EnrichAgentic`, so in the
TUI today `R.Agentics` is nil. If the agent runtime were constructed there unchanged,
`BackfillAgentic` would decode nothing and every model/agent lookup would be empty — the exact
ordering hazard the enrichment pass exists to prevent.

---

## 4. Subsystem survey: who is and should be tied into the core runtime

| Subsystem | CUE feature (`pkg/veg`) | Core fields | Enrichment today | Enrichment should be | Runtime object | Services |
| --- | --- | --- | --- | --- | --- | --- |
| datamodel | `Datamodel` | `Datamodels` | history+diffs loaded by caller closure, duplicated in 3 places | core: load history/diffs; no caller closure | none (core methods only) | filesystem under `.veg/dm` (`pkg/datamodel/history.go`) |
| gen | `Gen` | `Generators` | decode from CUE in `pkg/gen/cmd` closure | move decode into `pkg/gen` or a core-owned enricher builder; runtime wrapper `gencmd.Runtime` stays for flags/stats | `pkg/gen/cmd.Runtime` embeds core, adds flags/Reload/WriteOutput | none |
| flow | `Flow` | `Workflows` | `NoOp` | core: node -> `*flow.Flow` upgrade (already in `EnrichFlows`) | embedded in `pkg/flow/cmd.Runtime` | per-task services (db, kv, msg, st, csp, api) |
| env | `Env` | `Envs` | `NoOp` | core, no closure needed | embedded in `pkg/env/cmd` (none; uses core directly) | dagger engine + client (`DaggerInit`, every subcommand) |
| agentic (config) | `Agentic` | `Agentics` | `NoOp`, duplicated closure | core: node -> `*agent.Agentic`; `BackfillAgentic` is agent-runtime config decode, stays in agent runtime | `pkg/agent/runtime.Runtime` | sqlite via core DB, session + prompt queue, environ (own dagger dial), LLM clients, echo server |
| cuecmd | none | none | datamodel closure (dup) | should use the core-owned datamodel enrichment | core only | none |
| create | (gen) | (gen) | via gen runtime | same | `gencmd.Runtime` | none |
| tui | all (eventually) | all | currently none | call the one core `Ready` path | `pkg/tui/runtime.Runtime` holds core + agent pointers, modules get both | whatever modules need |
| extension | all | — | duplicated agent sequence | use the same core-owned agent runtime | should wrap `pkg/tui` eventually, not its own sequence | echo server :2257, `ar.Run()` |

The target is visible in that table: each feature's `Enrich*` becomes a core method with **no caller
enricher parameter**, run together from one core entry point; subsystem runtimes (only agent exists
now) become fields of the core runtime built lazily on first accessor call; commands and the TUI
declare `Needs` and run `Ready`.

---

## 5. Inconsistencies found (detailed)

### 5.1 An import cycle blocks centralizing the agent runtime into the core

The obvious fix — a `pkg/runtime` field of type `*aruntime.Runtime` with a lazy accessor — does not
compile today, because `pkg/agent/runtime` already imports `pkg/runtime`:

- `pkg/agent/runtime/runtime.go:30` (`vegruntime`), used for the constructor parameter and the
  `VegRuntime` field;
- `pkg/agent/runtime/handlers/ws/chat.go:11`, `pkg/agent/runtime/handlers/ws/index.go:11`, and
  `pkg/agent/runtime/handlers/common/chat.go:17` import the core `pkg/runtime` (aliased `runtime` there).
  The only field read is `r.Ctx` (`pkg/agent/runtime/handlers/common/chat.go:35`); the others forward the
  pointer (`ws.SetupHandlers(r, ar)` -> `makeChatUserMessageHandler(r)` -> `common.SessionChat(r, ar, p)`).
  The handler params in `pkg/agent/runtime/handlers/ws/sessions.go` and `pkg/agent/runtime/handlers/ws/info.go`
  named `*runtime.Runtime` are the *agent* runtime; that package is also called `runtime`.

(The `deps_test.go` DAG test, `pkg/runtime/deps_test.go:36-50`, only denies `veg/cmd/veg` for both
runtimes; it says nothing about one importing the other, so the cycle is invisible to it.)

So adding `aruntime "github.com/verdverm/veg/pkg/agent/runtime"` to `pkg/runtime` produces an illegal
import cycle. The fix therefore has to choose one of:

**Option A — break the cycle first (removes the dependency, not just the cycle).** Change
`pkg/agent/runtime` to stop importing `pkg/runtime`:

- `NewRuntime(hr *vegruntime.Runtime)` only reads `hr.DB`, `hr.Envs`, `hr.Agentics`. Replace with a
  small `Config`/`Deps` struct or individual args (`NewRuntime(db, envs, agentics, ctx)`).
- Handlers that take `*runtime.Runtime` only use `Ctx`; pass `context.Context` (or a tiny
  `CtxProvider` interface). `ws.SetupHandlers(r, ar)` already receives `ar`; the only extra thing it
  needs from `r` is `Ctx`, obtainable from `ar.Ctx`.
- `VegRuntime` is written once and never read anywhere else in the tree (verified with grep) — drop it.

Then `pkg/runtime` can import `pkg/agent/runtime` directly and the lazy accessor is straightforward:

```go
// pkg/runtime/agent.go
func (R *Runtime) AgentRuntime() (*aruntime.Runtime, error) {
    R.agentMu.Lock()
    defer R.agentMu.Unlock()

    if R.agentBuilt {
        return R.agent, R.agentErr
    }
    R.agentBuilt = true

    if !R.needs.Agent {
        R.agentErr = fmt.Errorf("agent runtime not declared in Needs")
        return nil, R.agentErr
    }
    if R.DB == nil {                                     // services not built
        R.agentErr = fmt.Errorf("agent runtime requires the database service")
        return nil, R.agentErr
    }
    if !R.enriched.Has(Agent) {                          // enrichment not run
        R.agentErr = fmt.Errorf("agent runtime requires agentic enrichment")
        return nil, R.agentErr
    }

    ar, err := aruntime.NewRuntime(...)
    if err != nil { R.agentErr = err; return nil, err }
    if err := ar.BackfillAgentic(); err != nil { R.agentErr = err; return nil, err }
    ws.SetupHandlers(...)                                // or inside NewRuntime
    R.agent = ar
    return ar, nil
}
```

(Do not use `sync.Once` here if the error is meant to be returned repeatedly; a plain
`built bool + err` under a dedicated mutex gives repeatable errors. Never touch the embedded
`Runtime.Mutex`.)

**Option B — keep the cycle, invert with an interface and a factory.** Core declares a narrow
`AgentRuntime` interface (session service, prompt queue, config, models, model infos, subscription —
the methods `pkg/agent/cmd/tui/views/root.go` actually calls) and a `SetAgentRuntimeFactory(func(*Runtime) (AgentRuntime, error))`
that the composition root (`pkg/tui/app.go`, `pkg/agent/cmd/runtime.go`, `pkg/extension/cmd.go`)
installs. The pointer, mutex, lazy build and error semantics still live in `pkg/runtime`; only construction
knowledge is injected. Smaller diff now, but every command must remember to install the factory — i.e.
it reintroduces the manual-init problem one level down, so Option A is preferred for the final state.

Either way, whichever component builds the runtime currently calls `ws.SetupHandlers` manually. That
belongs in the same lazy build (it is pure map population on `ar.Handlers`, no I/O), so no caller can
forget it.

### 5.2 Two full copies of the agent setup sequence

`pkg/agent/cmd/runtime.go:33-67` and `pkg/extension/cmd.go:16-49` contain the same eight steps in the
same order, each with its own `func AgenticEnricher(...) error { return nil }`. Both ignore the error
returned by `ar.BackfillAgentic()` — which is the one call that decodes config, so a schema mismatch
in `.veg/*.cue` would silently produce an empty config in both `veg agent` and `veg extension`.

The TUI's `prepRuntime` is a third variant missing the agent half. Three copies, three agreements.

### 5.3 Commands pay for the agent runtime they don't use

`pkg/agent/cmd/runtime.go:commonStart` is shared by `list`, `serve`, `bulk`, `eval`, `chat_subops` — all of
which call `prepRuntime` and therefore construct and backfill the agent runtime (model clients, a
background `fetchModelInfos` HTTP goroutine, `ResumeQueuedPrompts` spawning prompt goroutines).
Only `pkg/agent/cmd/main.go:13`, `pkg/agent/cmd/chat.go:18`, and `pkg/agent/cmd/chat_subops.go:31` use
the returned `AR`; `pkg/agent/cmd/list.go:15`, `pkg/agent/cmd/bulk.go:12`, `pkg/agent/cmd/eval.go:12`,
`pkg/agent/cmd/serve.go:12`, and `pkg/agent/cmd/chat_subops.go:20` and `:90` discard it with `_`.
That is the clearest motivation for lazy core ownership: those commands should never build it.

### 5.4 Enrichment coverage differs per command and the gaps are silent

- `EnrichAgentic` is never called by `pkg/tui/app.go`, so the TUI cannot act on agentics today.
- `EnrichEnv` is never called by the agent command, so the agent runtime copies `hr.Envs` from a nil
  source (`pkg/agent/runtime/runtime.go:92-94`) and `ar.Envs` is always nil there. Nothing currently
  reads `ar.Envs` (grep-verified), which is itself the gap: environ lookups go through the
  `environ.Client()` global and the CUE-declared `@env(...)` data never reaches the agent runtime.
- `EnrichDatamodels` (history+diffs) is implemented three times with near-identical bodies.
- `RuntimeStats.String()` (`pkg/runtime/stats.go`) only prints `enrich/data` and `enrich/gen`, so
  `enrich/agent`/`enrich/env`/`enrich/flow` timings that `Add` records are invisible.
- The `agents []string` filter parameter of `EnrichAgentic`/`EnrichEnv` is dead;
  `EnrichDatamodels` (regexp) and `EnrichFlows`/`EnrichGenerators` (`keepFilter`) honor their filters.
  Same signature, different contract.

### 5.5 `InitServices` is ad hoc

Only `agent/cmd`, `extension/cmd`, and `tui/app.go` call `InitServices` (sqlite is what those need
for the session service). Everything else skips it, so "services" and "runtime" have drifted:
`InitServices` is safe for anyone (a sqlite handle and a gorm log file), yet a manual step only three
callers remember. It is also not idempotent: two calls would open two `*gorm.DB` handles and leak one.
Under the target model it becomes the `database.go` wrapper, built by `Ready()` when
`Needs.Database` is declared.

### 5.6 The TUI holds runtimes it does not use, and modules get only half the story

- `pkg/tui/runtime.Runtime.R` is stored and exposed via its `Runtime()` accessor, which nothing calls (verified by
grep: the accessor at `pkg/tui/runtime/runtime.go:305` is the only read of `R`). `Options.Runtime` is passed `nil` in tests through `compose(nil)`.
- `moduleDef.New` passes `*runtime.Runtime` to every module; `home`, `info`, `search` ignore it
  (`_ *runtime.Runtime`), and `agent.Module(_ *runtime.Runtime, svc)` ignores it too.
- `moduleDef.Path` is unused (module prefixes come from `m.Prefix()`).
- The agent module is wired with `agent.NewMockStore()` unconditionally; there is no seam mapping
  `*aruntime.Runtime` to `session.Service` yet, which is expected at this stage — but the pointer must
  be in place before that adapter lands, and the mock must not leak into a real build path.
- `pkg/tui/runtime.Options` has no place for the agent runtime, and `core.PageCtx` only carries
  `Theme`, so a module that wants the agent runtime would have to close over it at construction. That
  is a fine place for it (construction-time capture), but the module constructor signature has to say so.

### 5.7 The old agent TUI still receives `(R, AR)` as two free pointers

`pkg/agent/cmd/tui/root.go:19` and `pkg/agent/cmd/tui/views/root.go:191` take `R *runtime.Runtime, AR *aruntime.Runtime`
straight from `commonStart`; `pkg/agent/cmd/main.go:27` and `pkg/agent/cmd/chat.go:41` pass them. This is the shape
the new TUI should not reproduce by hand, but it does confirm the set of things the agent UI reads
from `AR` (`GetAgenticConfig`, `GetModelInfos`, `SubscribeSession`, `GetPromptQueue`, `InterruptPrompt`,
`AppName`) and from `R` (`Ctx`). Those calls are the candidate interface if Option B is chosen.

### 5.8 Service and infra inconsistencies

- `environ.Initialize` (`pkg/agent/services/environ/dagger_client.go:29`) dials its **own** dagger
  connection and sets `_EXPERIMENTAL_DAGGER_RUNNER_HOST` itself, independent of `R.DaggerInit`, so an
  agent process holds two dagger clients; the service is also a package global (`environ.Client()`
  panics when uninitialized) instead of a runtime field.
- `EnsureInfra` (`pkg/runtime/infra.go`) is the only thing that guarantees the engine and registry
  containers exist, and nothing calls it. `DaggerInit` dials the engine without guaranteeing it is
  running, so the two halves of the same dependency are disconnected.
- `ar.BackfillAgentic` ignores the `decodeAgentics` error in its callers
  (`pkg/agent/cmd/runtime.go:60`, `pkg/extension/cmd.go:47`) — the decode is where a CUE schema
  mismatch would surface; both entrypoints then run with an empty config.
- LLM clients (`ar.initModels`), the background `fetchModelInfos` goroutine, and the tokenizer are
  all created as a bundle inside `BackfillAgentic` with no way to split config decode from network
  setup — a command that only needs the config still opens every upstream client.
- Flow tasks (`pkg/flow/tasks/db`, `kv`, `msg`, `st`, `csp`) open their own connections per task run
  with no status surface; they are invisible to any service inventory the runtime keeps.

### 5.9 Legacy packaging details worth noting

- `pkg/gen/cmd.Runtime` and `pkg/flow/cmd.Runtime` embed `*runtime.Runtime` and add only flags/helpers;
  that pattern (embedding, not wrapping with an owned core) is the one to keep for subsystem extensions.
- `pkg/create/create.go:184` calls `runtime.New(nil, rootflags)` then upgrades to a gen runtime and
  calls `Reload(false)` — a fourth way to start the runtime (Deliberate: it ignores the current module).
  It declares an empty `Needs` and uses `Reload` instead of `Ready`.
- `cmd/veg/cmd/tui.go` passes `flags.RootPflags` directly (`tui.Run(args, flags.RootPflags)`), so the
  TUI already parses route args vs CUE entrypoints with `cuetils.PercentSplitArgs`, matching
  `commonStart`'s `args, cueargs := cuetils.PercentSplitArgs(args)`.

---

## 6. Target design

### 6.1 Core runtime owns subsystems, lazily

```go
type Runtime struct {
    // ... existing fields ...

    needs   Needs                 // declared at New
    built   map[string]bool       // per-service built flag
    errs    map[string]error      // per-service sticky error

    agentMu    sync.Mutex             // NOT the embedded Mutex
    agent      *aruntime.Runtime
    agentErr   error

    // per-feature enrichment state, if the accessors need to enforce ordering
    enriched enrichedSet
}

func (R *Runtime) Ready() error       // builds exactly R.needs, once, idempotently
func (R *Runtime) Enrich() error      // runs EnrichAgentic/Env/Datamodels/Flows/Generators as appropriate
func (R *Runtime) AgentRuntime() (*aruntime.Runtime, error)
```

Ordering enforcement lives in the accessors, not in comments: `AgentRuntime()` errors clearly when
the database was not declared/built or agentics were never enriched. `Enrich()` is cheap (only walks
`R.Nodes`), so `Ready()` runs it for every declared feature; the accessor also enforces it happened.

Subsystem runtimes other than agent (none exist yet as separate packages) follow the same shape when
they appear.

### 6.2 One command setup helper

Everything that currently copies the sequence calls one core helper. Each entrypoint swaps its
copy-paste for a declaration of what it uses:

| Entry point | `Needs` |
| --- | --- |
| `veg agent list` / `serve` / `bulk` / `eval` | `Database, Enrich: [agent]` |
| `veg agent` / `chat` / `chat_subops` | `Database, Agent, Enrich: [agent]` |
| `veg extension` | `Database, Agent, Enrich: [agent]` + `ar.Run()` |
| `veg tui` | `Database, Agent, Enrich: [agent]` |
| `veg env *` | `Dagger, Enrich: [env]` (+ `Registry` when pushing) |
| `veg flow *` | `Enrich: [flow]` |
| `veg datamodel *` | `Enrich: [datamodel]` |
| `veg gen` / `veg create` | `Enrich: [gen, datamodel]` |
| embedded `cue` | `Enrich: [datamodel]` |

```go
R, err := runtime.New(args, rflags, needs)
if err != nil { return err }
err = R.Load()
if err != nil { return cuetils.ExpandCueError(err) }
err = R.Ready()
if err != nil { return err }

// only where the agent runtime is actually needed:
AR, err := R.AgentRuntime()
```

The no-op `AgenticEnricher` definitions in both command packages are deleted. `ws.SetupHandlers`
disappears as a caller step (moves into the lazy build). `pkg/extension/cmd.go` keeps its `ar.Run()` —
the only place the server actually starts.

`incept.Incept` re-exec moves out of the per-command packages into the core `New` path, driven by the
same `DAGGER_SESSION_TOKEN` check that `daggerInceptOpts` performs today (`pkg/env/cmd/runtime.go:220`).

### 6.3 TUI: app.go is the composition root, modules receive both runtimes

```go
// pkg/tui/app.go
func prepRuntime(args []string, rflags flags.RootPflagpole) (*runtime.Runtime, error) {
    R, err := runtime.New(args, rflags, runtime.Needs{Database: true, Agent: true, Enrich: []Feature{Agent}})
    if err != nil { return nil, err }
    if err := R.Load(); err != nil { return nil, cuetils.ExpandCueError(err) }
    if err := R.Ready(); err != nil { return nil, err }
    return R, nil
}

func run(R *runtime.Runtime, initialPath string, initialArgs map[string]string) error {
    // create the agent runtime lazily through the core accessor only when the
    // composition needs it; today that is always, because the agent module is
    // registered. Later, when modules are created on demand, it can wait.
    AR, err := R.AgentRuntime()
    if err != nil { return err }

    app, err := tuiruntime.NewRuntime(tuiruntime.Options{
        Runtime:      R,
        AgentRuntime: AR,
        InitialPath:  initialPath,
        InitialArgs:  initialArgs,
        Modules:      compose(R, AR),
    })
    ...
}
```

Module constructor signature: replace `func(R *runtime.Runtime) core.Module` with one that takes a
small deps value (keeps future subsystem pointers additive):

```go
type ModuleDeps struct {
    R  *runtime.Runtime
    AR *aruntime.Runtime   // nil in pure model tests
}

type moduleDef struct {
    New func(ModuleDeps) core.Module
}
```

`home`, `info`, `search` keep `func(ModuleDeps) core.Module { ... }` ignoring the value; `agent.Module
deps` keeps its `session.Service` param (or resolves it from `deps.AR` once the real adapter lands). In
`pkg/tui/compose_test.go`, `newApp` builds `ModuleDeps{}` with nil runtimes so goldens stay pure-model.
`pkg/tui/runtime` gains an `AgentRuntime` field on `Options` and `Runtime` plus an accessor, alongside
`R`.

One caveat to state explicitly in the plan: constructing `AR` in `run()` means the lazy accessor's
laziness is not exercised by `veg tui` yet — that is acceptable because `veg tui` currently always
registers the agent module; the lazy semantics pay off for commands (`agent list`, `serve`, etc.) and
for tests. If the TUI later starts on non-agent routes without the agent module, `app.go` can defer
the `R.AgentRuntime()` call into the agent module's creation.

### 6.4 Cycle removal (prerequisite for Option A)

Concretely, before `pkg/runtime` can import `pkg/agent/runtime`:

1. `pkg/agent/runtime/runtime.go`:
   - change `NewRuntime(hr *vegruntime.Runtime)` to take the three values it actually reads, e.g.
     `NewRuntime(ctx context.Context, db *gorm.DB, envs []*env.Env, agentics []*agent.Agentic)`
     (or a small `Deps` struct owned by `pkg/agent/runtime`);
   - delete the `VegRuntime` field;
   - drop the `vegruntime` import.
2. `pkg/agent/runtime/handlers/ws/*.go` and `handlers/common/chat.go`: signatures that accept
   `*runtime.Runtime` only use `Ctx`; change to `context.Context` or read `ar.Ctx`. The
   `SetupHandlers(r, ar)` function can shrink to `SetupHandlers(ar)`, which is another reason to move
   it into the lazy build.
3. Verification: `go list -deps ./pkg/agent/runtime | grep 'veg/pkg/runtime'` should print nothing;
   `grep -rn 'veg/pkg/runtime' pkg/agent/runtime` should return only test files if any.

If that refactor is judged too large for the first step, land Option B (interface + factory) now,
with the interface method set taken from what `pkg/agent/cmd/tui/views/root.go` uses, and still make the accessor lazy
and erroring. Plan below lists Option A phases but marks the Option B fallback.

---

## 7. Recommended sequence

| # | Change | Files | Exit condition |
| --- | --- | --- | --- |
| 1 | Core-owned enrichment: drop enricher params from `EnrichAgentic`/`EnrichEnv` (and move the datamodel/gen closures into core, dedupe the 3 copies); add `Runtime.Enrich()`; mark which features were enriched; fix `RuntimeStats.String()` ordering list | `pkg/runtime/*.go`, `pkg/datamodel/cmd/run.go`, `pkg/cuecmd/common.go`, `pkg/gen/cmd/enrich.go`, `pkg/env/cmd/runtime.go`, `pkg/agent/cmd/runtime.go`, `pkg/extension/cmd.go`, `pkg/tui/app.go` | `go build ./... && go test ./pkg/runtime/... ./pkg/tui/...`; no `AgenticEnricher` symbols left |
| 2 | Remove the import cycle (Option A): narrow `aruntime.NewRuntime` args, drop `VegRuntime`, replace `*runtime.Runtime` with `context.Context` in agent handlers, fold `ws.SetupHandlers` into agent runtime init or call from the lazy build | `pkg/agent/runtime/**` | `pkg/agent/runtime` does not import `pkg/runtime`; agent cmd/extension still build and behave |
| 3 | Services under `pkg/runtime/services/`: extract database/dagger/registry wrappers from `services.go`+`infra.go` with create/status/close verbs; add `Needs` to `runtime.New` and `Ready()` | `pkg/runtime/services/**`, `pkg/runtime/{runtime,services,infra}.go` | `InitServices`/`DaggerInit` callers route through the wrappers; `Ready()` twice is one build (`go test -race`) |
| 4 | Core owns the agent runtime lazily: `AgentRuntime()` accessor enforces `Load`+`Ready`+enrichment and runs `NewRuntime → BackfillAgentic` (check the error this time); `Needs.Agent` implies `Needs.Database` | `pkg/runtime/*.go` | accessor without declared needs errors; after `Load+Ready`, returns same pointer twice; concurrent calls race-clean |
| 5 | Collapse the command setup copies onto `Needs`/`Ready()`/`AgentRuntime()` (see §6.2 table); `veg agent list`/`serve`/`bulk`/`eval` stop building the agent runtime; env commands stop dialing dagger beyond declaration; incept moves into `New` | `pkg/agent/cmd/runtime.go`, `pkg/extension/cmd.go`, `pkg/env/cmd/*`, `pkg/agent/cmd/runtime.go:218-244` | `veg agent list` no longer creates models/prompt queue; `veg extension` still serves |
| 6 | TUI: `app.go` declares `Needs{Database, Agent}`, gets `AR` via `R.AgentRuntime()`, threads `ModuleDeps{R, AR}` through `moduleDef.New`/`compose`; `tuiruntime.Options`/`Runtime` carry the agent runtime with an accessor; drop the unused `moduleDef.Path`; keep mocks in tests | `pkg/tui/app.go`, `pkg/tui/compose_test.go`, `pkg/tui/runtime/runtime.go`, `pkg/tui/modules/{home,info,search,agent}/*.go` | `go test ./pkg/tui/...` green (goldens unchanged since runtimes stay nil in model tests); smoke test with real `veg tui` opens `agent/list` |
| 7 | (Follow-on) real `session.Service` adapter over `AR`, replacing `agent.NewMockStore()` at composition; old `pkg/agent/cmd/tui` retired | `pkg/tui/modules/agent/session/`, `pkg/tui/app.go` | Chat reads real sessions |

Steps 1–2 are prerequisites and independently valuable; step 4 delivers the core-owned, lazily-built
agent runtime with enrichment through the core; step 6 makes `pkg/tui/app.go` set up like commands and
pass the runtime pointers to modules.

### Validation commands

```sh
go build ./...
go test ./pkg/runtime/... ./pkg/tui/... ./pkg/agent/...
go test -race ./pkg/runtime/...     # lazy accessor and Ready idempotence
grep -rn 'EnrichAgentic([^)]*, AgenticEnricher)' pkg || true   # expect none once step 5 lands
veg env sync veg-cli-local                                     # repo standard
```

---

## 8. Open questions

1. **Should `AgentRuntime()` build enrichment itself, or require `Ready()` first?** Calling enrichment
   inside the accessor makes ordering impossible to get wrong and matches "enrichment happens through
   the core Runtime"; the alternative gives explicit control to commands that want to enrich specific
   subsets (e.g. `EnrichDatamodels` with a name filter). Suggest: accessor enriches if not yet done;
   keep the filtered variants only for commands that need the filter argument (`gen`, `datamodel`).
2. **Who owns `ws.SetupHandlers` in the final state?** If `pkg/tui` replaces `veg extension`'s server,
   the handler registration should move into `pkg/agent/runtime` (it only mutates `ar.Handlers`) or be
   called for both by the lazy build. Until then, keep the behavior identical in `extension`.
3. **Does `veg tui` need `ar.Run()` (the HTTP/WS server) while the TUI is open?** `pkg/agent/cmd/main.go`
   comments it out and the old TUI uses in-process calls to `AR` only. Worth deciding before moving
   `SetupHandlers`, since if no server is ever started the WS handlers are dead code in the new path.
4. **Should the environment service's second dagger dial be consolidated?** `environ.Initialize`
   (`pkg/agent/services/environ/dagger_client.go:29`) opens its own connection; under the
   `pkg/runtime/services` model it should accept the runtime's dagger client (or the wrapper) instead.
5. **Which pieces of `config.Veg` belong on `Needs` vs. derived?** `Needs.Agent` implies `Database`;
   `Needs.Dagger` may imply `Registry` for env push flows. The dependency graph between services
   should live in one place (`Ready()`), not in each entrypoint's flag reading.
6. **Where do flow-task services (db, kv, msg, st, csp, api) land in the inventory?** They are
   per-task-run today; a stable registry would let the runtime's `status` surface report them too.
7. **Where does the `moduleDef.Path` (unused) and the existing `(human):` comment in `pkg/tui/app.go`
   land?** The comment questions whether `tui.Run` should be callable from outside without rerunning
   `Run`. That is orthogonal to this cleanup; either delete the dead field/comment in step 6 or leave it
   for the TUI ownership review.
