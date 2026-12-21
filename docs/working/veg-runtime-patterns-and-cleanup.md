# veg runtime patterns, inconsistencies, and cleanup

A research report on how the core `pkg/runtime.Runtime` is created, loaded, enriched, and handed to
subsystems — and how the CLI commands and the new TUI currently diverge from that story. The goal is
to settle on one composition/lifecycle pattern (core runtime owns subsystems, lazily initialized and
enriched through the core runtime) before the new TUI grows past the agent chat module.

---

## 1. Scope and goal

Two things are being worked toward:

1. **One runtime lifecycle.** `pkg/runtime.Runtime` is the single owner of the CUE load, `#veg` node
discovery, subsystem enrichment, service startup, and the subsystem runtimes (currently only the agent
runtime). Subsystem runtimes are created lazily by the core runtime on first use, not by each command's
hand-rolled `prepRuntime`.
2. **One TUI composition root.** `pkg/tui` composes all modules over both the core and agent runtimes
the way commands compose over the core runtime, and will eventually wrap every subsystem (starting with
agent chat). `pkg/tui/app.go` should be to the TUI what `prepRuntime`/`commonStart` are to a command:
the single place where runtimes are prepared, then handed down.

This report documents the current mechanics so the plan is anchored in real code, lists the concrete
inconsistencies, corrects one wrong claim in the earlier partial plan (there is an import cycle that
blocks the naive fix), and proposes an incremental sequence.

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
`Init` and no ownership: the ordering rules (enrich before constructing the agent runtime, services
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

- The `agents []string` filter argument is unused in `EnrichAgentic` and `EnrichEnv`; the others use it
  via `keepFilter`/regexp.
- The enricher is a caller closure. So the real enrichment logic lives in `cmd` packages, not in the
  runtime: e.g. `datamodel` history/diff loading is duplicated in `pkg/datamodel/cmd/run.go`,
  `pkg/cuecmd/common.go`, and a variant in `pkg/gen/cmd/enrich.go`; generator decoding lives in
  `pkg/gen/cmd/enrich.go`. The agentic and env enrichers are strict no-ops, defined **twice** with
  identical bodies: `pkg/agent/cmd/runtime.go:67` and `pkg/extension/cmd.go:52`.
- A no-op enricher still has to be passed, which is how the feature list in every command became a
  manual checklist.

### 2.5 Services

`pkg/runtime/services.go` is small: `InitServices` opens the sqlite database and stores it in `R.DB`.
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

Imports of the general shape: the subsystem runtimes add their own services on top (agent runtime adds
environ + session services from `R.DB`).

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

---

## 3. How each entry point wires things today

The whole point of the cleanup is that these paths all disagree. They all call `runtime.New` and
`Load`; almost nothing else agrees.

| Entry point | `New` | `Load` | `Enrich*` | `InitServices` | agent runtime | starts server |
| --- | --- | --- | --- | --- | --- | --- |
| `veg agent` (`pkg/agent/cmd/runtime.go` `prepRuntime`) | yes | yes | `EnrichAgentic(nil, AgenticEnricher)` (no-op) | yes | yes: `NewRuntime` + `BackfillAgentic` (err dropped) + `ws.SetupHandlers` | no (AR.Run is commented out in `main.go`/`chat.go`) |
| `veg agent serve` via `commonStart` | same as above | | | | also built for `serve`/`list`/`bulk`/`eval` | no |
| `veg extension` (`pkg/extension/cmd.go`) | yes | yes | `EnrichAgentic(nil, AgenticEnricher)` (duplicate no-op) | yes | yes, full sequence, then `ar.Run()` on `:2257` | yes |
| `veg tui` (`pkg/tui/app.go` `prepRuntime`) | yes | yes | **none** | yes | **none** | no |
| `veg env ...` (`pkg/env/cmd/runtime.go`) | yes | yes | `EnrichEnv(nil, EnrichEnv)` (no-op) | no | n/a | no |
| `veg flow ...` (`pkg/flow/cmd/runtime.go`) | yes | yes | `EnrichFlows(cflags.Flow, NoOp)` (no-op) | no | n/a | no |
| `veg datamodel ...` (`pkg/datamodel/cmd/run.go`) | yes | yes | `EnrichDatamodels(dflags.Datamodels, EnrichDatamodel)` (loads history+diffs) | no | n/a | no |
| `veg gen ...` (`pkg/gen/cmd`) | yes | `Reload` | via `gen.Runtime.localLoad`: datamodels then generators | no | n/a | no |
| `veg create` (`pkg/create/create.go`) | yes | `Reload` | same gen path | no | n/a | no |
| embedded `cue` (`pkg/cuecmd`) | yes | yes | `EnrichDatamodels(nil, EnrichDatamodel)` | no | n/a | no |
| old TUI (`pkg/agent/cmd/tui`, `views.InitialModel(R, AR, ...)`) | via agent cmd | | | | receives both `R` and `AR` from `commonStart` | |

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

So the earlier partial commit got the *shape* right (composition root constructs the core runtime;
modules receive it) but stopped before the runtime ownership existed. Note also that `pkg/tui/app.go`
never calls `EnrichAgentic`, so in the TUI today `R.Agentics` is nil. If the agent runtime were
constructed there unchanged, `BackfillAgentic` would decode nothing and every model/agent lookup would
be empty — the exact ordering hazard the enrichment pass exists to prevent.

---

## 4. Subsystem survey: who is and should be tied into the core runtime

| Subsystem | CUE feature (`pkg/veg`) | Core fields | Enrichment today | Enrichment should be | Runtime object | Services |
| --- | --- | --- | --- | --- | --- | --- |
| datamodel | `Datamodel` | `Datamodels` | history+diffs loaded by caller closure, duplicated in 3 places | core: load history/diffs; no caller closure | none (core methods only) | none (filesystem under `.veg/dm`) |
| gen | `Gen` | `Generators` | decode from CUE in `pkg/gen/cmd` closure | move decode into `pkg/gen` or a core-owned enricher builder; runtime wrapper `gencmd.Runtime` stays for flags/stats | `pkg/gen/cmd.Runtime` embeds core, adds flags/Reload/WriteOutput | none |
| flow | `Flow` | `Workflows` | `NoOp` | core: node -> `*flow.Flow` upgrade (already in `EnrichFlows`) | embedded in `pkg/flow/cmd.Runtime` | flow tasks bring their own |
| env | `Env` | `Envs` | `NoOp` | core, no closure needed | embedded in `pkg/env/cmd` (none; uses core directly) | dagger on demand (`EnsureInfra`) |
| agentic (config) | `Agentic` | `Agentics` | `NoOp`, duplicated closure | core: node -> `*agent.Agentic`; `BackfillAgentic` is agent-runtime config decode, stays in agent runtime | `pkg/agent/runtime.Runtime` | sqlite via core DB, environ, session, prompt queue, HTTP server |
| cuecmd | none | none | datamodel closure (dup) | should use the core-owned datamodel enrichment | core only | none |
| create | (gen) | (gen) | via gen runtime | same | `gencmd.Runtime` | none |
| tui | all (eventually) | all | currently none | call the one core `Enrich`/`Init` path | `pkg/tui/runtime.Runtime` holds core + agent pointers, modules get both | whatever modules need |
| extension | all | — | duplicated agent sequence | use the same core-owned agent runtime | should wrap `pkg/tui` eventually, not its own sequence | echo server :2257, `ar.Run()` |

The target is visible in that table: each feature's `Enrich*` becomes a core method with **no caller
enricher parameter**, run together from one core entry point; subsystem runtimes (only agent exists
now) become fields of the core runtime built lazily on first accessor call; commands and the TUI
only decide which flags to pass and which commands to run.

---

## 5. Inconsistencies found (detailed)

### 5.1 The claimed "sanctioned import direction" is wrong — there is an import cycle

The earlier partial plan said: *“pkg/runtime/deps_test.go already lists ./pkg/agent/runtime as an allowed
dep, so the import direction is sanctioned.”* Both halves are incorrect:

- `pkg/runtime/deps_test.go:36-50` is one rule, `TestRuntimesDoNotDependOnTheCLI`. It lists
  `./pkg/runtime` and `./pkg/agent/runtime` under `Packages`, with `Allow: veg/pkg + cmd/veg/flags,
  Deny: veg/cmd/veg`. It asserts nothing about one package in that list importing another.
- More importantly, `pkg/agent/runtime` **already imports** `pkg/runtime`:
  - `pkg/agent/runtime/runtime.go:30` (`vegruntime`), used for the constructor parameter and the
    `VegRuntime` field;
  - `pkg/agent/runtime/handlers/ws/chat.go:11`, `pkg/agent/runtime/handlers/ws/index.go:11`, and
    `pkg/agent/runtime/handlers/common/chat.go:17` import the core `pkg/runtime` (aliased `runtime` there).
    The only field read is `r.Ctx` (`pkg/agent/runtime/handlers/common/chat.go:35`); the others forward the
    pointer (`ws.SetupHandlers(r, ar)` -> `makeChatUserMessageHandler(r)` -> `common.SessionChat(r, ar, p)`).
    Note the handler params in `pkg/agent/runtime/handlers/ws/sessions.go` and `pkg/agent/runtime/handlers/ws/info.go` named
    `*runtime.Runtime` are the *agent* runtime; that package is also called `runtime`.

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

    if R.DB == nil {                                     // InitServices not run
        R.agentErr = fmt.Errorf("agent runtime requires initialized services")
        return nil, R.agentErr
    }
    if R.agenticsEnriched == false {                     // enrichment not run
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
- `EnrichEnv` is never called by the agent command, so even though the agent runtime copies `hr.Envs`
  at construction (`pkg/agent/runtime/runtime.go:92-94`), `ar.Envs` is always nil there. Env-aware agent
  features (environ selection, workspace stats) silently see zero envs.
- `EnrichDatamodels` (history+diffs) is implemented three times with near-identical bodies.
- `RuntimeStats.String()` (`pkg/runtime/stats.go`) only prints `enrich/data` and `enrich/gen`, so
  `enrich/agent`/`enrich/env`/`enrich/flow` timings that `Add` records are invisible.
- The `agents []string` filter parameter of `EnrichAgentic`/`EnrichEnv` is dead (they ignore `keepFilter`);
  `EnrichDatamodels`/`EnrichFlows`/`EnrichGenerators` honor it. Same signature, different contract.

### 5.5 `InitServices` is ad hoc

Only `agent/cmd`, `extension/cmd`, and `tui/app.go` call `InitServices` (it opens sqlite, which those
need for the session service). Everything else skips it, which is fine today but is why "services" and
"runtime" have drifted: `InitServices` is safe to call for anyone (it only creates a sqlite handle and
writes a gorm log file), yet it is a manual step only three callers remember. It is also not
idempotent: two calls would open two `*gorm.DB` handles and leak one. Once the core runtime owns lazy
subsystem initialization, `InitServices` should be called by the shared core `Init`, guarded by the
same built flag style.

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

### 5.8 Legacy packaging details worth noting

- `pkg/gen/cmd.Runtime` and `pkg/flow/cmd.Runtime` embed `*runtime.Runtime` and add only flags/helpers;
  that pattern (embedding, not wrapping with an owned core) is the one to keep for subsystem extensions.
- `pkg/create/create.go:184` calls `runtime.New(nil, rootflags)` then upgrades to a gen runtime and
  calls `Reload(false)` — a fourth way to start the runtime (Deliberate: it ignores the current module).
  It should not be forced into the shared Init path but is useful evidence that `New` itself must stay
  I/O-free.
- `cmd/veg/cmd/tui.go` passes `flags.RootPflags` directly (`tui.Run(args, flags.RootPflags)`), so the
  TUI already parses route args vs CUE entrypoints with `cuetils.PercentSplitArgs`, matching
  `commonStart`'s `args, cueargs := cuetils.PercentSplitArgs(args)`.

---

## 6. Target design

### 6.1 Core runtime owns subsystems, lazily

```go
type Runtime struct {
    // ... existing fields ...

    // servicesBuilt bool            // InitServices idempotence

    agentMu    sync.Mutex             // NOT the embedded Mutex
    agentBuilt bool
    agent      *aruntime.Runtime
    agentErr   error

    // per-feature enrichment state, if the accessors need to enforce ordering
    enriched enrichedSet
}

// Enrichment: no caller closures, one entry point that runs all subsystems.
func (R *Runtime) Enrich() error          // runs EnrichAgentic/Env/Datamodels/Flows/Generators as appropriate

// Lazy subsystem accessor, the only way a command/TUI obtains the agent runtime.
func (R *Runtime) AgentRuntime() (*aruntime.Runtime, error)

// Optional convenience for callers that only need services.
func (R *Runtime) Services() error        // idempotent InitServices
```

Ordering enforcement lives in the accessor (requirement 2 of the earlier plan), not in comments:
`AgentRuntime()` errors clearly when `R.DB == nil` or agentics were never enriched. `Enrich()` is cheap
(only walks `R.Nodes`), so calling it from every `prepRuntime` equivalent is fine; the accessor does
not need to invoke it, it only checks it happened. (Alternatively `AgentRuntime()` could call
`Enrich()` itself if not done — then callers cannot get it wrong at all. Given `Enrich` is pure and
fast, that is the more robust choice; the error condition collapses to "`Load`/`InitServices` not
run". The plan below recommends the accessor invoking enrichment lazily too, since the user goal is
"enrichment happens through the core Runtime rather than being part of manual init".)

Subsystem runtimes other than agent (none exist yet as separate packages) follow the same shape when
they appear.

### 6.2 One command setup helper

Everything that currently copies the sequence should call one core helper, e.g.:

```go
func (R *Runtime) Init() error {
    if err := R.InitServices(); err != nil { return err }
    return R.Enrich()
}
```

Then `pkg/agent/cmd/runtime.go`, `pkg/extension/cmd.go`, and `pkg/tui/app.go` become:

```go
R, err := runtime.New(args, rflags)
if err != nil { return err }
err = R.Load()
if err != nil { return cuetils.ExpandCueError(err) }
err = R.Init()
if err != nil { return err }

// only where the agent runtime is actually needed:
AR, err := R.AgentRuntime()
```

`commonStart` can simply return `R` and let `main.go`/`chat.go` call `R.AgentRuntime()`. The no-op
`AgenticEnricher` definitions in both command packages are deleted. `ws.SetupHandlers` disappears as a
caller step (moves into the lazy build). `pkg/extension/cmd.go` keeps its `ar.Run()` — the only place
the server actually starts.

### 6.3 TUI: app.go is the composition root, modules receive both runtimes

```go
// pkg/tui/app.go
func prepRuntime(args []string, rflags flags.RootPflagpole) (*runtime.Runtime, error) {
    R, err := runtime.New(args, rflags)
    if err != nil { return nil, err }
    if err := R.Load(); err != nil { return nil, cuetils.ExpandCueError(err) }
    if err := R.Init(); err != nil { return nil, err }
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
| 3 | Core owns the agent runtime lazily: add `agentMu/agentBuilt/agent/agentErr`, `AgentRuntime()` accessor that enforces `Load`+`InitServices`+enrichment and runs `NewRuntime → BackfillAgentic` (check the error this time); add `Init()` convenience; make `InitServices` idempotent | `pkg/runtime/*.go` | New unit test: accessor without `Load`/services errors; after `Load+Init`, returns same pointer twice; concurrent calls race-clean (`go test -race`) |
| 4 | Collapse the three command setup copies onto `Init()`/`AgentRuntime()`; make `commonStart` not build the agent runtime unless asked (list/serve/bulk/eval stop paying); fix extension to call `AgentRuntime()` and `ar.Run()` | `pkg/agent/cmd/runtime.go`, `pkg/extension/cmd.go` | `veg agent list` no longer creates models/prompt queue; `veg extension` still serves |
| 5 | TUI: `app.go` uses the shared `Init()`, gets `AR` via `R.AgentRuntime()`, threads `ModuleDeps{R, AR}` through `moduleDef.New`/`compose`; `tuiruntime.Options`/`Runtime` carry the agent runtime with an accessor; drop the unused `moduleDef.Path`; keep mocks in tests | `pkg/tui/app.go`, `pkg/tui/compose_test.go`, `pkg/tui/runtime/runtime.go`, `pkg/tui/modules/{home,info,search,agent}/*.go` | `go test ./pkg/tui/...` green (goldens unchanged since runtimes stay nil in model tests); smoke test with real `veg tui` opens `agent/list` |
| 6 | (Follow-on) real `session.Service` adapter over `AR`, replacing `agent.NewMockStore()` at composition; old `pkg/agent/cmd/tui` retired | `pkg/tui/modules/agent/session/`, `pkg/tui/app.go` | Chat reads real sessions |

Steps 1–2 are prerequisites and independently valuable; step 3 is the requirement the user stated
(core owns the pointer and lifecycle, lazily, enrichment through core); step 5 is the requirement that
`pkg/tui/app.go` sets up like commands and passes the runtime pointers to modules.

### Validation commands

```sh
go build ./...
go test ./pkg/runtime/... ./pkg/tui/... ./pkg/agent/...
go test -race ./pkg/runtime/...     # lazy accessor
grep -rn 'EnrichAgentic([^)]*, AgenticEnricher)' pkg || true   # expect none once step 4 lands
veg env sync veg-cli-local                                     # repo standard
```

---

## 8. Open questions

1. **Should `AgentRuntime()` call `Enrich()` itself, or require callers to have called `Init()`?** Calling
   it inside the accessor makes ordering impossible to get wrong and matches "enrichment happens through
   the core Runtime"; the alternative gives explicit control to commands that want to enrich specific
   subsets (e.g. `EnrichDatamodels` with a name filter). Suggest: accessor enriches if not yet done;
   keep the filtered variants only for commands that need the filter argument (`gen`, `datamodel`).
2. **Who owns `ws.SetupHandlers` in the final state?** If `pkg/tui` replaces `veg extension`'s server,
   the handler registration should move into `pkg/agent/runtime` (it only mutates `ar.Handlers`) or be
   called for both by the lazy build. Until then, keep the behavior identical in `extension`.
3. **Does `veg tui` need `ar.Run()` (the HTTP/WS server) while the TUI is open?** `pkg/agent/cmd/main.go`
   comments it out and the old TUI uses in-process calls to `AR` only. Worth deciding before moving
   `SetupHandlers`, since if no server is ever started the WS handlers are dead code in the new path.
4. **Should subsystem runtimes beyond agent exist as fields with the same lazy accessor pattern?**
   Today only agent has a separate runtime object; flow/env/gen are package-level helpers plus embedded
   `cmd.Runtime` wrappers. The `ModuleDeps` struct in `pkg/tui` is the natural place for future
   pointers when modules need them.
5. **Where does the `moduleDef.Path` (unused) and the existing `(human):` comment in `pkg/tui/app.go`
   land?** The comment questions whether `tui.Run` should be callable from outside without rerunning
   `Run`. That is orthogonal to this cleanup; either delete the dead field/comment in step 5 or leave it
   for the TUI ownership review.
