# veg runtime patterns, inconsistencies, and cleanup

A research report on how the core `pkg/runtime.Runtime` is created, loaded, enriched, and handed to
subsystems, and how the CLI commands and the new TUI currently diverge from that story. This is a
record of the current code and of the decisions the owner has stated; it is not a design or a plan.

---

## 1. Scope

The core runtime is intended to become the single owner of the CUE load, `#veg` node discovery,
enrichment, service startup, and the subsystem runtimes. Four things are being worked toward, as
stated by the owner:

1. **One runtime lifecycle.** `pkg/runtime.Runtime` owns the load, node discovery, enrichment,
   services, and subsystem runtimes (currently only the agent runtime).
2. **Enrichment is cheap and complete.** Enrichment is part of config loading. It should run
   eagerly and completely at one point during startup, for all features, instead of being a
   per-subsystem lazy step that each entrypoint selects. Enrichment lives in an independent package
   per subsystem (`./pkg/enrich` is the natural location); the core runtime runs all of it.
3. **Services are standardized.** Dialable services and shared client handles get thin wrappers
   under `pkg/runtime/services/<name>.go` over a common interface and registry the runtime operates
   on, paired with `pkg/services/<kind>/<implementation>`. The set is not only databases and
   containers: it also includes formatters, model-provider clients, the search backend (typesense),
   web search (searxng), and the core Echo server. Creation verbs beyond create/status/close will be
   needed. These services come up once and stay up for the lifetime of the application (chat keeps
   sessions and events running while the user moves around the TUI).
4. **One TUI composition root.** `pkg/tui` composes modules over the runtime the way commands do,
   and will eventually wrap every subsystem, starting with agent chat. Modules should receive the
   runtime and nothing else; there are no mock implementations in a real path, and configuration is
   resolved before module construction.

Requirements are declared by the entrypoint (a `Needs`-style value passed to `runtime.New`) and the
runtime builds exactly that subset. The subsystem runtimes stay fields/accessors of the one runtime;
subsystem-specific state does not spread onto the core `Runtime` struct.

---

## 2. Owner decisions recorded from review

These were stated directly against an earlier draft of this report and are binding for the work:

- **Import direction.** `pkg/agent/runtime` must not import `pkg/runtime`. This is the wrong
  direction, not an "import cycle" to be worked around. There is no interface/factory indirection:
  the agent runtime is constructed by `pkg/runtime` over plain values. The core runtime may import
  the agent runtime.
- **`BackfillAgentic` goes away as a function.** It is not to be maintained; it must be broken up.
  Its config decode belongs with enrichment; its network and runtime setup belongs with service
  startup.
- **`Enrich()` runs all features.** No assumptions about which enrichment is computationally
  expensive or desirable at a given entrypoint.
- **Do not encode subsystem specifics on the core runtime.** Agent (and other subsystem) fields are
  kept out of the core struct; access is through accessors.
- **`veg env` dialing Dagger unconditionally is intentional.** `veg env` is close to a Dagger-CUE
  SDK. Dagger engine ensure + dial was developed in isolation; the duplication between `env` and
  `agent` is only an oversight in the sense that both need the same thing.
- **Flow tasks are unrelated.** Flow task backends are per-run task machinery and are not part of
  the service inventory.
- **The old agent TUI receiving `(R, AR)` is not a problem.** Existing working code is not to be
  changed as part of this work; the new TUI is built out alongside it.
- **`pkg/tui` is still being built out.** What is there now is a partial slice; the mock store is
  the current placeholder, and the real resolution comes from configuration and the runtime.
- **No recommendations, options, or proposals in this report.** The one that was previously written
  (`Option B`, interface + factory) was rejected outright.
- **Filter arguments on `Enrich*` are intentional.** Enrichment runs unfiltered first; commands and
  the TUI filter afterwards by args/flags.
- **Flags need a consistent story with the runtimes.** How subsystem and command flags are carried
  alongside the runtime(s) is part of the work (`Runtime.Flags` is the root pflagpole today; see
  §3.2 and §6.8).

---

## 3. Background: how the core runtime works today

### 3.1 `#veg` metadata and nodes

veg is driven by CUE values annotated with `#veg` metadata and `@<feature>(...)` shorthand
attributes, parsed into `pkg/veg` structs. `pkg/veg/veg.go` defines one `Veg` struct with a section
per feature: `Datamodel`, `Gen`, `Flow`, `Env`, `Agentic`, plus shared `ID`, `Path`, `Label`,
`Metadata`, `AtMade`.

`veg.FindVegsOrig(R.Value)` (`pkg/runtime/load.go:63`) walks the loaded CUE value and returns a
forest of `*veg.Node[any]`. `ParseVeg` reads `#veg` and each attribute; shorthand such as
`@env(name)`, `@gen(name)`, `@flow(name)`, `@agentic(kind)` is upgraded into the matching `Veg`
section by `upgradeAttrs`. Each feature's `Root` bool marks the top of a discoverable item (every
`@agentic(...)` node sets `Agentic.Root = true`). The forest is stored on the runtime as `R.Nodes`
and is raw until a feature's `Enrich*` pass upgrades the nodes of that feature into typed structs.

`Load()` also decodes global configuration: `config.Decode(R.Value)` (`pkg/runtime/load.go:68`)
reads the CUE `tui` and `web` fields into `config.Veg` (`pkg/config/decode.go:12`). Every entrypoint
that calls `Load` therefore gets `config.Veg.Tui` and `config.Veg.Web`.

### 3.2 The core runtime struct

`pkg/runtime/runtime.go:34`:

```go
type Runtime struct {
	sync.Mutex
	Ctx context.Context

	// internal service handlers
	DB  *gorm.DB
	API *echo.Echo
	DAG *dagger.Query

	// original flags used to load the CUE
	Flags flags.RootPflagpole

	// TODO, can we embed all the command flags here?
	// depending on which command was run
	// is there a dependency injection method (like google/wire)
	// or something like how we dealt with $veg & DHof

	WorkingDir, CueModuleRoot, CueExtractDir string
	RootToCwd, CwdToRoot, OriginalWkdir      string
	DepMapping                               map[string]string

	Entrypoints    []string
	CueContext     *cue.Context
	CueConfig      *load.Config
	BuildInstances []*build.Instance
	FieldOpts      []cue.Option

	Value cue.Value
	Nodes []*veg.Node[any]

	// Chats      []*chat.Chat
	Envs       []*env.Env
	Agentics   []*agent.Agentic
	Datamodels []*datamodel.Datamodel
	Generators []*gen.Generator
	Workflows  []*flow.Flow

	Stats RuntimeStats
}
```

Notes that matter:

- The per-feature slices are populated **only** by their `Enrich*` call. `Load()` fills `Value`,
  `Nodes`, and the global config; it discovers no feature. A command that calls `Load()` but not
  `EnrichAgentic()` has `R.Agentics == nil` even though the module declares agentics.
- The embedded `sync.Mutex` is taken by `pkg/gen/cmd` `Reload` (`pkg/gen/cmd/load.go:9-11`). Any lazy
  accessor must use its own mutex, not the embedded one, or it deadlocks with `Reload`.
- `New` is cheap: it builds a `load.Config` (tag vars for registry, git, CI, `@tag` injection),
  computes CUE dirs, and returns. All I/O is in `Load`, `InitServices`, and the enrichers.
- `R.API` is declared and never assigned anywhere in the tree.
- Flags: `Runtime` carries only `flags.RootPflagpole`. Subsystem flags are not on the runtime: the
gen runtime adds `GenFlags`, the flow runtime adds `FlowFlags` (`pkg/gen/cmd/runtime.go:17-22`,
`pkg/flow/cmd/runtime.go:15-25`), while `env` and `agent` pass their pflagpoles down as function
arguments (`pkg/env/cmd/runtime.go:181`, `pkg/agent/cmd/runtime.go:72`). All flagpole structs are
generated in `cmd/veg/flags` from `design/`.

### 3.3 The lifecycle as it exists today

```text
runtime.New(args, rflags)     build load.Config, dirs; no I/O
        |
        v
R.Load()                      CUE load, Value, Nodes, config.Decode (tui, web)
        |
        v
R.EnrichX(..., enricher)      for each feature the command cares about: scan R.Nodes for Root,
        |                     build typed slice, call the caller-supplied closure per item
        v
R.InitServices()              open sqlite via gorm into R.DB (agent / extension / tui only)
        |
        v  (agent-related entrypoints only)
aruntime.NewRuntime(R)        copies R.DB, R.Envs, R.Agentics; initServices (environ.Initialize,
        |                     session gorm service + AutoMigrate); initServer (echo + api.Setup);
        |                     RecoverPrompts
        v
ar.BackfillAgentic()          decode @agentic nodes into agentconfig.Config, init LLM models,
        |                     configure tokenizer, fetch model infos (goroutine),
        |                     ApiRuntime.Agentic = cfg, ResumeQueuedPrompts
        v
ws.SetupHandlers(R, ar)       register WS handlers on ar.Handlers
        |
        v
ar.Run()                      echo server on :2257 (extension only today)
```

Separately from the chain above, the generated Cobra `PersistentPreRun` for `veg agent`,
`veg env`, and `veg extension` calls `runtime.EnsureInfra()`
(`cmd/veg/cmd/agent.go:31`, `cmd/veg/cmd/env.go:74`, `cmd/veg/cmd/extension.go:21`): container
client init, then the managed registry container, then the dagger engine container. `veg tui` and
`veg web` do not call it.

Every arrow in the chain is a separate exported call each entrypoint makes for itself. There is no
single `Ready` and no ownership; the ordering rules (enrich before constructing the agent runtime,
services before constructing it, backfill after) exist only as call order in two copies.

### 3.4 Enrichment: the `Enrich*` family

All five methods (`pkg/runtime/agentic.go`, `env.go`, `datamodel.go`, `flow.go`, `generator.go`)
share one shape:

```go
type AgenticEnricher func(*Runtime, *agent.Agentic) error

func (R *Runtime) EnrichAgentic(agents []string, enrich AgenticEnricher) error {
	start := time.Now()
	defer func() {
		end := time.Now()
		R.Stats.Add("enrich/agent", end.Sub(start))
	}()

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

- The `agents []string` filter is unused in `EnrichAgentic` and `EnrichEnv`; `EnrichDatamodels`
  filters by regexp and `EnrichFlows`/`EnrichGenerators` use `keepFilter` (glob, regexp, or prefix;
  `pkg/runtime/common.go:13`). Same signature, different contract. Filtering after an unfiltered
  enrichment pass is intentional (commands and the TUI filter by args/flags later).
- The enricher is a caller closure, so the real enrichment logic lives in `cmd` packages, not in the
  runtime:
  - datamodel history + diff loading is duplicated in `pkg/datamodel/cmd/run.go:55` and
    `pkg/cuecmd/common.go:39`, with a third variant in `pkg/gen/cmd/enrich.go:14-36` that also
    calls `EnrichValue` and writes the value back into `R.Value` via `FillPath`;
  - generator decoding lives in `pkg/gen/cmd/enrich.go:38`;
  - agentic and env enrichers are strict no-ops defined twice with identical bodies:
    `pkg/agent/cmd/runtime.go:67` and `pkg/extension/cmd.go:52`;
  - flow uses `NoOp` (`pkg/flow/cmd/runtime.go:86`).
- A no-op enricher still has to be passed, which is how the feature list in every command became a
  manual checklist.
- `pkg/runtime/chat.go` is an entirely commented-out `EnrichChats` for a `pkg/chat` package that no
  longer exists.

### 3.5 Services and infra today

`pkg/runtime/services.go:16` has one method, `InitServices`: it opens sqlite over
`config.Veg.DatabaseConn` and stores the `*gorm.DB` in `R.DB`. The gorm logger is written to a file
(`config.Veg.UserDataDir/gorm.log`) because the default logger writes to stdout and corrupts the
TUI. It is not idempotent: two calls open two handles.

`pkg/runtime/infra.go` holds the container-level infra: `EnsureInfra()` (`:14`) =
`container.InitClient()` + `ensureRegistry()` (`:33`) + `ensureDagger()` (`:81`). It starts the veg
OCI registry container (port derived from `config.Veg.RegistryHost`, data under
`config.Veg.RegistryData`, skipped when `RegistryManaged` is false) and the dagger engine container
(`container://veg-dagger-engine`, config at `config.Veg.DaggerEngineConfig`). It is called from the
three `PersistentPreRun` hooks listed in §3.3 and nowhere else. `R.DaggerInit()`
(`pkg/runtime/runtime.go:248`) is separate: it dials dagger and fills `R.DAG`; every `veg env`
subcommand calls it after `EnsureInfra`.

The runtime's dagger dial is also not the only one: `pkg/env/incept/engine.go:45-47` sets
`_EXPERIMENTAL_DAGGER_RUNNER_HOST` to `container://veg-dagger-engine` in a package `init()`, so any
binary importing `pkg/env/incept` has that environment set before any code runs.

#### 3.5.1 Service inventory

Everything in the system that creates a connection, dial, container, or shared handle:

| Resource | Created by | Backing | Fields / accessors | Config |
| --- | --- | --- | --- | --- |
| database (sqlite) | `Runtime.InitServices` (`pkg/runtime/services.go:16`) | gorm + `gorm.io/driver/sqlite` over `config.Veg.DatabaseConn` | `R.DB` | `VEG_DATABASE_CONN`, default `UserDataDir/veg.db` (`pkg/config/init.go:48`) |
| dagger engine container | `ensureDagger` (`pkg/runtime/infra.go:81`) | docker/nerdctl/podman via `pkg/container` | side effect only | `config.Veg.DaggerEngineConfig` |
| dagger client (env) | `Runtime.DaggerInit` (`pkg/runtime/runtime.go:248`) | `dagger.io/dagger` Connect | `R.DAG` | engine host set by `pkg/env/incept` `init()` |
| dagger client (agent environ) | `environ.Initialize` (`pkg/agent/services/environ/dagger_client.go:29`) | its own `Connect`, sets `_EXPERIMENTAL_DAGGER_RUNNER_HOST` | package global `environ.LE`; `environ.Client()` panics if uninitialized | none |
| OCI registry container | `ensureRegistry` (`pkg/runtime/infra.go:33`) | `registry:3` container | side effect only | `config.Veg.Registry{Managed,Host,DaggerHost,Data,Insecure}` |
| session service | `ar.initServices` (`pkg/agent/runtime/runtime.go:290-317`) | gorm over `R.DB`; `NewSessionServiceGorm` + `AutoMigrate` | `ar.S`, `ar.PromptQueue` | none (uses `R.DB`) |
| environ service tables | `ar.initServices` → `environ.Initialize` | gorm tables `environs`, `environ_stats` on `R.DB` + its own dagger dial | `environ.Client()` | none |
| artifact service | none; `pkg/agent/services/artifact/filesys.go` is an empty package stub; `A artifact.Service` appears in `pkg/agent/runtime/AGENTS.md` | filesystem | — | — |
| agent LLM clients | `ar.initModels` (`pkg/agent/runtime/runtime.go:259`) | OpenAI-compatible HTTP per `@agentic(model)`; resolved through `agents.ResolveModel` | `ar.Models`, `ar.ModelInfos` (background fetch) | decoded from CUE agentics |
| formatters | `pkg/fmt` `init()` (`pkg/fmt/fmtrs.go:36`, `:82` calls `container.InitClient()`); `UpdateFormatterStatus()` (`pkg/fmt/status.go:11`) | formatter containers `veg-fmt-*`; package-level `formatters` map (`fmtrs.go:60`) | `FormatSource` (`fmtrs.go:280`) | `VEG_FMT_*` env vars |
| typesense client | `ts.New(cfg)` (`pkg/database/ts/client.go:106`) | `typesense-go/v4` HTTP client | none wired; no non-test callers yet | `pkg/config` has no typesense field yet (commented block in `.veg/global-gmd.cue`) |
| searxng provider | `searxng.NewSearchClient(cfg)` via `pkg/web/builders/builders.go:20` | HTTP | constructed per `veg web` invocation from `webcli.LoadSettings()` | `config.Veg.Web.Searxng` (`pkg/config/web.go`, decoded from CUE `web`) |
| model providers (gomodel et al.) | not in veg; agent models are `pkg/agent/models.OpenAI` over the configured base URL | user-run OpenAI-compatible gateway | `ar.Models` | `@agentic(provider/model)` |
| core echo server | planned; `R.API` exists but is never set | echo | — | — |
| agent HTTP/WS server | `ar.initServer` (`pkg/agent/runtime/runtime.go:319`) | echo + `api.Setup` | `ar.e`, `ar.ApiRuntime` | port hardcoded `:2257` (`pkg/agent/runtime/run.go:15`) |

`veg extension` is the only entrypoint that calls `ar.Run()` (`pkg/extension/cmd.go:49`). `veg agent`
comments it out (`pkg/agent/cmd/main.go:24`). `veg tui` never builds the agent runtime at all
today.

### 3.6 The agent runtime

`pkg/agent/runtime/runtime.go:84`:

```go
func NewRuntime(hr *vegruntime.Runtime) (*Runtime, error) {
	ctx := context.Background()

	R := &Runtime{
		AppName:    "veg",
		Ctx:        ctx,
		db:         hr.DB,
		Envs:       hr.Envs,
		Agentics:   hr.Agentics,
		VegRuntime: hr,
		Models:     make(map[string]model.LLM),
		Handlers:   make(map[string]Handler),
		// channels, maps ...
	}
	err := R.init()                             // initServices + initServer
	if err != nil {
		return R, err
	}
	if err := R.RecoverPrompts(ctx); err != nil {
		return R, fmt.Errorf("recover prompt queue: %w", err)
	}
	return R, nil
}
```

Properties:

- **Construction copies `Envs`/`Agentics`**, so enrichment must have happened before `NewRuntime`.
  `NewRuntime` reads only `hr.DB`, `hr.Envs`, `hr.Agentics` (plus it stores `VegRuntime`, which is
  written once and read nowhere else in the tree).
- **Construction has side effects**: `environ.Initialize` (its own dagger dial + AutoMigrate),
  session service + AutoMigrate, echo routes with `api.Setup`, and prompt recovery.
- `BackfillAgentic` (`runtime.go:347`) is the config-and-network bundle: `decodeAgentics`,
  `prepareTemplates`, `initModels`, tokenizer configuration, background `fetchModelInfos`, assignment
  of `ApiRuntime.Agentic`, and `ResumeQueuedPrompts`. It dereferences `r.ApiRuntime` unconditionally,
  which depends on `initServer` having run in `init()`. Per §2, this function is being removed and
  split.
- `pkg/agent/runtime` imports `pkg/runtime` at:
  - `runtime.go:30` (`vegruntime`) for the constructor parameter and the `VegRuntime` field;
  - `handlers/ws/index.go:14` and `handlers/ws/chat.go:14`, where `SetupHandlers(r, ar)` and
    `makeChatUserMessageHandler(r)` take the core runtime and forward it to `common.SessionChat`;
  - `handlers/common/chat.go:34`, where `SessionChat(r *runtime.Runtime, ...)` reads only `r.Ctx`.
  The `*runtime.Runtime` parameters in `handlers/ws/sessions.go` and `handlers/ws/info.go` are the
  **agent** runtime (that package is also named `runtime`).

  This import is the wrong direction (§2). `pkg/runtime/deps_test.go:36-50` only asserts that these
  packages do not import `cmd/veg`; it does not express the core/sub-system direction.

### 3.7 Setup is eager today

Nothing in the tree defers subsystem or service construction; each entrypoint builds the full stack
it shares with its siblings whether or not that entrypoint uses it:

- `pkg/agent/cmd/runtime.go:commonStart` is shared by `list`, `serve`, `bulk`, `eval`, `chat`,
  `chat_subops`, and `main`, and every one of them goes through `prepRuntime`, which constructs and
  backfills the agent runtime: models, background `fetchModelInfos`, prompt recovery, queued prompt
  goroutines. Only `main.go:13`, `chat.go:18`, and `chat_subops.go:31` use the returned `AR`;
  `list.go:15`, `bulk.go:12`, `eval.go:12`, `serve.go:12`, `chat_subops.go:20` and `:90` discard it
  with `_`. That was a local simplification for convenience, and it is the clearest practical case
  for the runtime deciding what to build.
- Every `veg env` subcommand dials dagger unconditionally after `prepRuntime`
  (`env.go:27`, `up.go:46`, `sync.go:91`, `run.go:80`, `run.go:145`, `export.go:53`). This is
  intentional: `veg env` treats Dagger as its execution substrate.
- `pkg/agent/cmd/runtime.go:218-244` defines `daggerInceptFlags`/`daggerInceptOpts` (re-exec into a
dagger container when `DAGGER_SESSION_TOKEN` is unset). Nothing in `pkg/agent/cmd`, `pkg/extension`,
  or `pkg/tui` calls them; they are dead code there, and the `eflags` parameter is unused. The `env`
  copies (`pkg/env/cmd/runtime.go:208-231`) are called from `env.go:21`, `up.go:40`, `sync.go:81`,
  `run.go:75` and `:139`, `export.go:43`. Inception for `env` and for `agent` are different
  mechanisms (see §6.7).
- `InitServices` (sqlite) is called by exactly three entrypoints: `pkg/agent/cmd/runtime.go:46`,
  `pkg/extension/cmd.go:28`, `pkg/tui/app.go:65`. These are different veg entrypoints reaching the
  same default database.
- `EnsureInfra` is called by three `PersistentPreRun` hooks (`agent`, `env`, `extension`); `tui`
  and `web` do not call it, and neither do they dial dagger.
- `veg agent`'s `prepRuntime` calls `ar.BackfillAgentic()` and drops the error
  (`pkg/agent/cmd/runtime.go:61`), as does `pkg/extension/cmd.go:44`.

---

## 4. How each entry point wires things today

All of them call `runtime.New` (16 call sites in the tree) and `Load`; almost nothing else agrees.

| Entry point | `New` | `Load` | `Enrich*` | `InitServices` | `EnsureInfra` | dagger dial | agent runtime | starts server |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| `veg agent` (`pkg/agent/cmd/runtime.go` `prepRuntime`) | yes | yes | `EnrichAgentic(nil, AgenticEnricher)` (no-op) | yes | `PersistentPreRun` | none | yes: `NewRuntime` → `BackfillAgentic` (err ignored) → `ws.SetupHandlers` | no (`AR.Run` commented out in `main.go`) |
| `veg agent` `list`/`serve`/`bulk`/`eval`/`chat_subops` via `commonStart` | same | | | | | | same, and discarded | no |
| `veg extension` (`pkg/extension/cmd.go:14`) | yes | yes | `EnrichAgentic(nil, AgenticEnricher)` (second copy) | yes | `PersistentPreRun` | none | yes, `BackfillAgentic` err ignored, `ws.SetupHandlers` | yes: `ar.Run()` on `:2257` |
| `veg tui` (`pkg/tui/app.go:54` `prepRuntime`) | yes | yes | none | yes | none | none | none | no |
| `veg env ...` (`pkg/env/cmd/runtime.go:181`) | yes | yes | `EnrichEnv(nil, EnrichEnv)` (no-op) | no | `PersistentPreRun` | `DaggerInit` after incept | n/a | no |
| `veg flow ...` (`pkg/flow/cmd/runtime.go:29`) | yes | yes | `EnrichFlows(cflags.Flow, NoOp)` | no | none | none | n/a | per flow task only |
| `veg datamodel ...` (`pkg/datamodel/cmd/run.go:14`) | yes | yes | `EnrichDatamodels(dflags.Datamodels, EnrichDatamodel)` (history + diffs) | no | none | none | n/a | no |
| `veg gen ...` (`pkg/gen/cmd/runtime.go:31`) | yes | `Reload(false)` | `localLoad`: datamodels then generators | no | none | none | n/a | no |
| `veg create` (`pkg/create/create.go:184`) | yes (nil entrypoints) | `Reload(false)` | same gen path | no | none | none | n/a | no |
| `veg web ...` (`pkg/web/cmd/cmd.go:23`) | yes (`./.veg`) | yes, `Load` only | none | no | none | none | n/a | no |
| embedded `cue` (`pkg/cuecmd/common.go:21`) | yes | yes | `EnrichDatamodels(nil, EnrichDatamodel)` | no | none | none | n/a | no |
| old TUI (`pkg/agent/cmd/tui`, `views.InitialModel(R, AR, ...)`) | via agent cmd | | | | | | receives both `R` and `AR` from `commonStart` | no |

The agent command, verbatim (`pkg/agent/cmd/runtime.go:33-70`):

```go
func prepRuntime(args []string, rflags flags.RootPflagpole) (*runtime.Runtime, *aruntime.Runtime, error) {

	// create our core runtime
	r, err := runtime.New(args, rflags)
	if err != nil {
		return nil, nil, err
	}

	err = r.Load()
	if err != nil {
		return nil, nil, cuetils.ExpandCueError(err)
	}

	err = r.InitServices()
	if err != nil {
		return nil, nil, fmt.Errorf("failed to init services: %v", err)
	}

	err = r.EnrichAgentic(nil, AgenticEnricher)
	if err != nil {
		return nil, nil, err
	}

	ar, err := aruntime.NewRuntime(r)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to create agent runtime: %v", err)
	}

	ar.BackfillAgentic()

	ws.SetupHandlers(r, ar)
	return r, ar, nil
}

func AgenticEnricher(R *runtime.Runtime, e *agent.Agentic) error {
	// no-op for now
	return nil
}
```

`pkg/extension/cmd.go:14-55` is the same sequence inlined, with its own `AgenticEnricher`, ending in
`return ar.Run()`.

The TUI composition root, verbatim (`pkg/tui/app.go`):

```go
// (human): what even is this interface? This does not lend itself to being used from the outside
// why do we even have a public New if Run calls it every time and would require rewriting Run
// on the outisde if ever needed

type moduleDef struct {
	Path string
	New  func(R *runtime.Runtime) core.Module
}

// modules is the registry: adding a feature area is one line here and one
// directory. Every module is handed the core runtime at construction, the same
// way the CLI commands receive it.
var modules = []moduleDef{
	{Path: "/home", New: home.Module},
	{Path: "/agent", New: func(R *runtime.Runtime) core.Module { return agent.Module(R, agent.NewMockStore()) }},
	{Path: "/search", New: search.Module},
	{Path: "/info", New: info.Module},
}

// compose builds a fresh module list for one program over the core runtime.
func compose(R *runtime.Runtime) []core.Module {
	mods := make([]core.Module, 0, len(modules))
	for _, m := range modules {
		mods = append(mods, m.New(R))
	}
	return mods
}

// prepRuntime constructs and initializes the core runtime the way the agent
// command does: create it, load the CUE, open services. The TUI does not need
// the agent runtime or a common start.
func prepRuntime(args []string, rflags flags.RootPflagpole) (*runtime.Runtime, error) {
	R, err := runtime.New(args, rflags)
	if err != nil {
		return nil, err
	}

	err = R.Load()
	if err != nil {
		return nil, cuetils.ExpandCueError(err)
	}

	err = R.InitServices()
	if err != nil {
		return nil, err
	}

	return R, nil
}
```

Module constructors today:

```go
func Module(_ *runtime.Runtime) core.Module            // pkg/tui/modules/home/home.go:22
func Module(_ *runtime.Runtime) core.Module            // pkg/tui/modules/info/info.go:20
func Module(_ *runtime.Runtime) core.Module            // pkg/tui/modules/search/search.go:24
func Module(_ *runtime.Runtime, svc session.Service) core.Module  // pkg/tui/modules/agent/agent.go:37
```

Notes on the TUI as it stands:

- `pkg/tui/app.go` never calls `EnrichAgentic`, so `R.Agentics` is nil in the TUI today. If the agent
  runtime were constructed there unchanged, `BackfillAgentic` would decode nothing.
- `pkg/tui/runtime.Runtime.R` (`pkg/tui/runtime/runtime.go:39`) is stored and exposed only by
  `Runtime()` (`:305`); nothing calls the accessor. `Options.Runtime` (`:78`) is nil in tests via
  `compose(nil)` (`pkg/tui/compose_test.go:15`).
- `moduleDef.Path` is unused; module prefixes come from `m.Prefix()`.
- `pkg/tui/core.PageCtx` carries only `Theme` (`pkg/tui/core/page.go:21`); a module that needs the
  runtime closes over what it was given at construction.
- The agent module is wired with `agent.NewMockStore()` unconditionally from `modules` in
  `app.go:37`. Per §2 this is a placeholder for the current slice, not the target shape.
- `pkg/tui` accepts route args vs CUE entrypoints the same way `commonStart` does, via
  `cuetils.PercentSplitArgs(args)` (`pkg/tui/app.go:77`, `pkg/agent/cmd/runtime.go:83`).

---

## 5. Subsystem survey

| Subsystem | CUE feature (`pkg/veg`) | Core fields | Enrichment today | Runtime object | Resources |
| --- | --- | --- | --- | --- | --- |
| datamodel | `Datamodel` | `Datamodels` | history + diffs via caller closure, three copies (`pkg/datamodel/cmd/run.go:55`, `pkg/cuecmd/common.go:39`, `pkg/gen/cmd/enrich.go:14`) | none; core methods only | filesystem under `.veg/dm` (`pkg/datamodel/history.go`) |
| gen | `Gen` | `Generators` | CUE decode in `pkg/gen/cmd/enrich.go:38`, needs the enriched datamodel value filled back into `R.Value` | `pkg/gen/cmd.Runtime` embeds core; adds `GenFlags`, `Reload`, output writing | formatters via `pkg/fmt` (`pkg/gen/format.go:31`) |
| flow | `Flow` | `Workflows` | `NoOp`; node → `*flow.Flow` in `EnrichFlows` | `pkg/flow/cmd.Runtime` embeds core; adds `FlowFlags` | per-task backends (out of scope per §2) |
| env | `Env` | `Envs` | `NoOp` | core directly (`pkg/env/cmd`) | dagger engine + client; registry |
| agentic | `Agentic` | `Agentics` | `NoOp`, duplicated closure | `pkg/agent/runtime.Runtime`; `BackfillAgentic` decodes config | sqlite via `R.DB`, session + prompt queue, environ (own dagger dial), LLM clients, echo/WS |
| cuecmd | none | none | datamodel closure (duplicate) | core directly | none |
| create | (gen) | (gen) | via gen runtime | `pkg/gen/cmd.Runtime` | formatters |
| web | none (CUE `web` field → `config.Veg.Web`) | `config.Veg.Web` decoded in `Load` | none | core directly (`pkg/web/cmd`) | searxng and other HTTP providers per invocation |
| tui | none today | all | none | `pkg/tui/runtime.Runtime` holds `R`; modules get `R` | not yet |
| extension | all | — | duplicated agent sequence | `pkg/agent/runtime` | echo server `:2257`, `ar.Run()` |

---

## 6. Inconsistencies found

### 6.1 Two full copies of the agent setup sequence

`pkg/agent/cmd/runtime.go:33-70` and `pkg/extension/cmd.go:14-55` contain the same steps in the same
order, each with its own no-op `AgenticEnricher`. Both drop the error returned by
`ar.BackfillAgentic()`, which is the call that decodes `@agentic` config. The TUI's `prepRuntime` is a
third variant with no agent half.

### 6.2 Commands construct the agent runtime whether or not they use it

`commonStart` is built on `prepRuntime`, so `agent list`, `bulk`, `eval`, `serve`, and two
`chat_subops` paths construct and backfill the agent runtime — model clients, background
`fetchModelInfos`, prompt recovery, queued prompt goroutines — and then discard the pointer. Only
`main`, `chat`, and `chat_subops.go:31` use `AR`.

### 6.3 Enrichment coverage differs per entrypoint and the gaps are silent

- `EnrichAgentic` is never called by `pkg/tui/app.go`.
- `EnrichEnv` is never called by the agent command, so `pkg/agent/runtime/runtime.go:93` copies
  `hr.Envs` from a nil source and `ar.Envs` is always nil. Nothing reads `ar.Envs` anywhere; environ
  data is reached through the `environ.Client()` global instead.
- `EnrichDatamodels` (history + diffs) is implemented three times.
- The third copy (`pkg/gen/cmd/enrich.go:14`) adds `EnrichValue` and `R.Value.FillPath`, so the
  datamodel enrichment has two different effects depending on the caller.
- `RuntimeStats.String()` (`pkg/runtime/stats.go:14`) prints only `cue/load`, `data/load`,
  `gen/load`, `gen/run`, `enrich/data`, `enrich/gen`. `files/load`, `enrich/agent`, `enrich/env`, and
  `enrich/flow` are recorded via `Stats.Add` and never printed.
- `EnrichAgentic`/`EnrichEnv` ignore their `[]string` filter argument; `EnrichDatamodels` and
  `EnrichFlows`/`EnrichGenerators` honor theirs.

### 6.4 `InitServices` is an opt-in step

Only `pkg/agent/cmd/runtime.go:46`, `pkg/extension/cmd.go:28`, and `pkg/tui/app.go:65` call
`InitServices`. It is not idempotent, and `R.DB` is a plain exported field with no "was it opened"
state. These are different entrypoints that end up on the same database.

### 6.5 The TUI holds the core runtime but no module uses it

`pkg/tui/runtime.Runtime.R` / `Options.Runtime` are stored and threaded to every module
constructor; `home`, `info`, `search`, and `agent` all discard the parameter. `moduleDef.Path` is
unused. `pkg/tui/app.go` also carries the `(human):` comment questioning the public `New`/`Run`
interface.

### 6.6 The old agent TUI takes `(R, AR)` as two free pointers

`pkg/agent/cmd/tui/root.go:19` and `pkg/agent/cmd/tui/views/root.go:191` take
`R *runtime.Runtime, AR *aruntime.Runtime` from `commonStart`; `pkg/agent/cmd/main.go:27` and
`pkg/agent/cmd/chat.go:41` pass them. The set of things the old UI reads from `AR` is
`GetAgenticConfig`, `GetModelInfos`, `SubscribeSession`, `GetPromptQueue`, `InterruptPrompt`,
`AppName`; from `R` it reads only `Ctx` (`views/root.go:880`, `:893`, `:928`). This works and is not being changed
per §2.

### 6.7 Service and infra inconsistencies

- `environ.Initialize` (`pkg/agent/services/environ/dagger_client.go:29`) dials its own dagger
  connection and sets `_EXPERIMENTAL_DAGGER_RUNNER_HOST` itself, independent of `Runtime.DaggerInit`.
  The service is a package global; `environ.Client()` panics when uninitialized and has ~10 call
  sites in `pkg/agent/runtime/handlers/common`.
- `pkg/env/incept/engine.go:45-47` sets `_EXPERIMENTAL_DAGGER_RUNNER_HOST` in a package `init()`, so
  the engine host is decided at import time for anything importing `incept`.
  `Runtime.DaggerInit` in contrast sets `VEG_EXPERIMENTAL_DAGGER_RUNNER_HOST`
  (`pkg/runtime/runtime.go:245`), a variable nothing reads.
- Inception itself is different between `env` and `agent`: `veg env` re-execs into a dagger container
  from `pkg/env/cmd` (`daggerInceptFlags`, 6 call sites), while the `agent` copy of the same helpers
  is dead (§3.7).
- `EnsureInfra` is called from three Cobra `PersistentPreRun` hooks and nowhere else; `veg tui` and
  `veg web` never ensure the engine/registry exists, and `veg tui` never dials dagger.
- `R.API` is declared on the core runtime and never assigned; the echo server is built inside the
  agent runtime (`ar.initServer`) and stored on `ar.e` / `ar.ApiRuntime`.
- Formatters are package-level global state (`pkg/fmt.formatters`, built in `init()` which calls
  `container.InitClient()`), refreshed by `UpdateFormatterStatus()` from `pkg/gen/cmd/run.go:41`,
  `pkg/create/create.go:115`, and `pkg/fmt/cmd.go` (4 call sites). They are used lazily by
  `pkg/gen/format.go:31,45` via `FormatSource`. Both `gen` and `agent` need them; neither owns them.
- Typesense has a client package (`pkg/database/ts`) with no production callers and no config field
  in `pkg/config`; the planned settings exist only as a commented block in `.veg/global-gmd.cue`.
  searxng is wired through `pkg/web` per invocation and has no shared handle.

### 6.8 Packaging details

- `pkg/gen/cmd.Runtime` and `pkg/flow/cmd.Runtime` embed `*runtime.Runtime` and add flags/helpers.
  It is unresolved whether embedding matches the import direction that is being established (§2);
  embedding puts the subsystem type in the position of a superset of the core runtime.
- `pkg/create/create.go:184` calls `runtime.New(nil, rootflags)` and then `Reload(false)`. It
deliberately ignores the current CUE module context: everything is rendered from a temp dir to the
  cwd.
- `pkg/cuecmd` wraps the core runtime for the embedded `cue` commands and only needs the datamodel
  enrichment; it duplicates the datamodel enricher body.
- `veg datamodel` and `veg flow` use their flags to filter after enrichment; `veg gen` filters via
  `keepFilter` plus its ad-hoc `-T`/`-G` handling (`pkg/gen/cmd/load.go:44-55`).
