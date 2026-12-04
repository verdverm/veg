# Environ Config Loss: `veg env run` vs the Chat Session Environment

## Summary

`veg env sync agent` and `veg env run agent` produce a container that retains every
declared layer — plain env vars, secret env vars, cache mounts, temp mounts, host
directory mounts, unix sockets, bound services, exposed ports.

A chat session created from the same named environ does not. Plain env vars survive.
Everything that Dagger applies at *execution time* does not.

This is not a bug in the build step. The recipe runs correctly in both paths. The
loss is introduced by how the session path turns the built container into something
addressable and resumable: it publishes an image, then re-derives the container from
the resulting image string for every subsequent operation. An image can carry a
filesystem and a small amount of config. It cannot carry execution-time layers, and
secret values in particular must never be baked into one.

## Evidence gathered from inside a live session

Observations below were made from within an agent session whose environment is
`ctr.agent` (`.veg/envs.cue`), built `from: ctr.dev`.

| Layer | Declared | Present in session |
| --- | --- | --- |
| `envVars` — `PATH`, `GOBIN`, `GOCACHE`, `GOPATH` | `catalogs/env/packs/lang/go.cue` | Yes |
| `secretVars` — `GITHUB_TOKEN` (from `secrets.github`) | `.veg/envs.cue`, `ctr.agent` steps | **No** |
| Cache mounts — `/cache/go`, `/go` | `catalogs/env/packs/lang/go.cue` (`mounts.goBuild`, `mounts.goMods`) | **No**, at session start |
| Unix sockets, host dirs, bound services | commented out for `ctr.agent` | Correctly absent |

Additional observations:

- Image-borne tooling and content from the recipe is present and working: `gh`, `git`,
  `go`, `cue`, `staticcheck`, `golangci-lint`, `gopls`, the `.extern` source trees.
  The recipe definitely ran; creation is not broken.
- The first `go build` in the session downloaded the entire module graph —
  `dagger.io/dagger`, `cuelang.org/go`, cobra, bubbletea, gorm, and the rest. The
  `GOPATH`/`GOMODCACHE` directories did not exist at session start.
- Because the cache mounts were absent, downloaded modules landed at `/go` **inside
  the container filesystem** rather than in a shared cache volume. That content
  becomes part of the filesystem and is therefore committed into every subsequent
  environment snapshot.

The missing cache mount is therefore not only a cold-start penalty. It is snapshot
bloat: unmounted caches write into the layer that gets published.

## Mechanism

### Why plain env vars survive and secrets do not

Plain env vars are appended to the container's image config. Image config is
serialized when an image is committed, so plain vars travel with the published
snapshot and reappear after a plain `From(image)`.

Secret env vars are recorded on the container as a *secret* association: name plus a
secret reference. Dagger resolves and injects that value when a `withExec` runs.
Secrets are deliberately never written to image config — writing a secret into image
config would expose it in every layer and anyone who can pull the image. That
intentional behavior is exactly what makes them unrecoverable from a published image.

### The two paths

**`veg env sync` / `veg env run`** — `pkg/env/cmd/{sync,run}.go` →
`pkg/env/dag` (`Container` → `HashContainer`, step handlers in
`pkg/env/dag/envshh.go`, `volume.go`, `host.go`, `service.go`). The CUE value is
resolved into a live Dagger container and either `Sync`'d or handed straight to
`Terminal()` in the same process. Nothing is flattened, so every layer stays
attached and the executor sees secrets and mounts.

**Chat session** — `pkg/agent/cmd/tui/root.go` (`createSession`) →
`pkg/agent/runtime/handlers/common/create.go` (`SessionCreate`, stores only
`PendingEnv`) → lazily on first prompt:
`pkg/agent/runtime/handlers/common/chat.go` (`ensureEnviron`) →
`pkg/agent/services/environ/dagger_env_create.go` (`localEnviron.Create`).

Inside `Create`:

1. The recipe is applied correctly via the DAG engine
   (`d.Container(opts.EnvValue, false)`) — same code as `sync`/`run`.
2. The result is then **published**:
   `le.persistEnviron(envUri, tEnv, c)` → `c.Publish(...)` → a URI of the form
   `host.docker.internal:5000/<uuid>:0`.
3. That URI string is stored on the session as `origEnv` / `currEnv`.

From then on, **every** tool call re-derives the container from that string via
`LookupEnviron` (`pkg/agent/services/environ/dagger_database.go`), which for our
registry does a bare `Container().From(cleanUri)`:

- `pkg/agent/services/environ/dagger_exec.go` — `ExecBatch`
- `pkg/agent/services/environ/dagger_fs_batch.go` — `WriteFiles`, `EditFiles`, `DeleteFiles`, `publishBatch`
- `pkg/agent/services/environ/dagger_fs_mutate.go` — `WriteFile`, `CreateDirectory`, `EditFile`
- `pkg/agent/services/environ/dagger_fs_query.go` — `Stat`, listing, diffing

At that point the container is an image reference and nothing more. Every
execution-time layer declared in the recipe is gone and cannot be recovered from the
URI. This is the whole failure.

### Precisely what is lost across the publish/`From` boundary

Retained (image config or filesystem):

- filesystem contents
- plain env vars (`Config.Env`)
- workdir, entrypoint, default args, user
- labels/annotations

Lost:

- `secretVars` — secret env vars
- secret file mounts (`Mount` with a `#secret` source)
- cache mounts (`Mount` with a `#cache` source) and `temp`/tmpfs mounts
- host directory, host file, dir, file, and git-repo mounts
- unix sockets (`env.UnixSocket` / `#HostSocket`)
- bound services (`BindService`) and exposed ports

The mount handlers are in `pkg/env/dag/volume.go` and `pkg/env/dag/host.go`; step
declarations are in `schemas/env/{envshh,volume,host,service,exec,filesys}.cue`.

### A note on `hashSecret`

`pkg/env/dag/envshh.go` resolves a secret whose source is an all-uppercase string via
`os.Getenv` on the machine running the builder. If that variable is unset, the secret
resolves to an empty value with **no error**. A missing credential therefore
materializes as an empty env var rather than a failure.

Related naming inconsistency worth confirming as intentional:

- `.veg/shh.cue` — `secrets.github.source: "VERMBOT_GITHUB_TOKEN"`
- `pkg/agent/tools/mcp/github.go` — reads `os.Getenv("GITHUB_PAT")` for the GitHub MCP toolset

## Secondary defects found while tracing

These are separate from the core defect but produce the same class of confusing
result.

1. **Named environ can silently degrade to a bare image.**
   `ensureEnviron` only consults configured environs when `pe.FromUri == ""` **and**
   `pe.Name != ""`. If the name lookup misses, or the configured entry has neither
   `SpecValue` nor `Spec.From`, creation falls through to the bare `FromUri` branch:
   no steps, no env, no secrets, and no error. This is indistinguishable from an
   environ that legitimately has none. A configured name that does not resolve should
   be a hard failure.
2. **`EnvironSpec` is mostly dead.** `pkg/agent/config/types.go` declares
   `Env`, `Workdir`, `Entrypoint`, `Ports`, and `User`, but only `Spec.From` is ever
   read. Any of the other fields written in an `@agentic(environ)` are silently
   ignored, so `@agentic` environs declared via `spec:` (rather than `specValue:`)
   receive none of their customization.
3. **`envAll` has no effect on the session path.** `env.EnvAll` reads `os.Environ()`
   on the builder machine and sets plain vars, so a session started from a TUI
   inherits the TUI process environment at creation time — while an already-running
   container is expected to stay put. Anything an agent exec needs from the host is
   silently missing from the running environment.
4. **Two secret resolution sites disagree.** Secret env vars are resolved per-exec by
   Dagger from the container's secret list; anything baked via the image path is
   frozen at creation. Because the session path has no secret list after `From`, an
   expired or rotated token cannot take effect without recreating the environment.
5. **The persisted row records nothing actionable.**
   `pkg/agent/services/environ/dagger_database.go` — `persistEnviron` writes
   `Eid`, `Tag`, `Uri`, and the src/from/dst paths. `publishBatch` passes `nil`
   metadata entirely. The DB therefore has no record of what an environment is
   composed of, so nothing downstream can re-derive execution-time layers.

## Correct framing of the problem

The issue is not "publish loses config" in general — plain env vars demonstrably
survive. The precise statement is:

> Anything Dagger applies at execution time is unrecoverable from a published image,
> and the session path publishes and then treats the image string as the source of
> truth for the container.

Publishing itself is correct and should be kept. A session environment must be
resumable, diffable, branchable, and addressable by the TUI, websocket clients, and
the API. That requires a persisted filesystem, which is exactly what the tag chain
provides.

The mistake is the second thing publishing is asked to do: standing in for the
container as a whole.

## Proposed design: two handles, no new persisted state

Keep two distinct handles per environment, both held by the agent runtime process —
which is already long-lived and already owns the Dagger client and the loaded CUE.

**1. The graph, kept unflattened.** The container built from the named environ's CUE,
retained as a live Dagger value. Never published, never serialized, never
reconstructed from a string. This is the execution handle, and it is exactly what
`run` has. This is where secrets, cache mounts, sockets, services, and exposed ports
remain visible to the executor.

**2. The published tag.** A filesystem record only. Used for diff, tag, branch,
checkpoint, and UI. Never used to re-derive a container.

Execution then becomes:

```text
exec(snapshot, graph, script) =
    re-root graph on snapshot rootfs   # #rootfs / WithRootfs
    withExec(graph, script)            # secrets and mounts injected here
    publish new tag                    # filesystem only
```

Publishing becomes a snapshot rather than a round trip. Nothing new needs to be
stored to make it work, because the discarded half was never actually discarded — it
was just being thrown away on purpose.

Feasibility: the re-rooting path already exists in the DAG engine. `#rootfs` is a
declared ref kind, `RootFS` is a declared step, `hashRootFS` is implemented in
`pkg/env/dag/filesys.go`, and `#container.from` already accepts a `#rootfs`. The
engine can build a container from a rootfs; the session path simply does not use it.

## Returning later, or from another machine

No new state is stored, and none is needed.

On a fresh process, the runtime rebuilds the graph from the named environ in the
local agentic config — the same path `sync` uses — and re-roots it on the pulled
snapshot. Environment configuration is not restored from storage. It is regenerated
from a definition that is already on the machine, versioned in the repo.

This is the only coherent answer for secrets. A secret value is a fact about the
machine holding it. Any machine that supplies a different value *should* produce a
different result. Persisting a resolved value — or a resolved reference — would
freeze one machine's state and leak it across machines, which is both wrong and the
security problem it appears to solve.

Restore therefore splits into two independent halves:

| Half | Source of truth | Cross-machine status |
| --- | --- | --- |
| Filesystem | published snapshot, pulled by tag | **Blocked today** — the registry is local to the machine |
| Configuration | named environ in local CUE, rebuilt at use | Works, by construction |

The filesystem half is a real, unsolved blocker for cross-machine session resume. It
is independent of this defect and should not be conflated with it.

Required behavior change: a named environ that does not resolve locally must fail
loudly. Silent degradation to a bare base image is what makes missing configuration
look arbitrary.

## Scope of change

- `pkg/agent/services/environ/` — hold the graph per environment; stop deriving the
  working container from `From(uri)`; re-root on snapshot rootfs for exec and fs ops.
- `pkg/agent/services/environ/dagger_database.go` — narrow the row's role to
  filesystem identity and lineage only.
- `pkg/agent/runtime/handlers/common/chat.go` — make a configured environ name that
  fails to resolve a hard error.
- `pkg/agent/config/types.go` + `ensureEnviron` — either honor the remaining
  `EnvironSpec` fields or delete them.
- `pkg/env/dag/filesys.go` — reuse `hashRootFS` for re-rooting.

No schema changes. No new tables. No new persisted fields.

## Open questions

1. **Registry locality.** Cross-machine resume requires a shared or remote registry.
   Out of scope here, but it gates the resume story.
2. **Graph lifetime and memory.** Retaining live container values per session needs a
   bound and an eviction policy, plus defined behavior when a session outlives the
   runtime that built it.
3. **`EnvAll` semantics.** Under a persistent graph, an `envAll` step becomes live host
   environment reads rather than a creation-time snapshot. Decide whether that is
   desired or whether it should become an explicit allowlist.
4. **Secret name consistency.** Confirm whether `VERMBOT_GITHUB_TOKEN` (container
   secret source) and `GITHUB_PAT` (MCP toolset) are intentionally different.
5. **Mount loss during exec.** If a cache mount is missing, downloads are committed
   into the published filesystem. Consider making cache mounts mandatory for declared
   build caches, or verify the re-rooted graph prevents this.
