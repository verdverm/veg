# Lean for veg contracts and architecture

An evaluation of Lean 4 as a way to state and check parts of veg's TUI
architecture and contracts. Prototype code is in the tree (`lakefile.lean`,
`lean/all.lean`, `pkg/tui/core/*.lean`) and builds with the pinned toolchain
(Lean 4.37.0, Lake 5.0.0). Reference notes are in `docs/refs/lean/`.

Lean proves statements about Lean terms. It does not prove statements about
Go source. The approach is therefore: write Lean models that state the rules
the architecture depends on, prove each transition preserves them, and
generate the model's facts from the Go and CUE source so the model and the
code cannot drift apart.

## What the prototype established

- `lake build` from the repository root builds Lean files located anywhere in
  the tree. Build time is seconds.
- A Lean file next to its Go counterpart imports with no renaming:
  `pkg/tui/core/keymap.lean` is `pkg.tui.core.keymap`. It models the shell's
  scoped key dispatch order (`pkg/tui/shell/app.go` `updateKey`);
  `pkg/tui/core/router.lean` models router history and proves the cursor-bounds
  invariant, including the empty-history case that panicked in Go.
- Lowercase file and directory names work.
- Key routing rules and router bounds are provable: modal consumption,
  `ctrl+space` reachability, editor-owned keys, cursor bounds, forward-history
  truncation.
- A theorem about the model holds for the model. The connection to the Go is
  the generator described below.

## Organization

Three locations:

1. **Shared model code — `lean/`**
   - `lean/all.lean`: the root module Lake builds; imports the shared code.
   - Shared definitions and tactics used by more than one package.
   - `lean/gen/`: the generator.
2. **Package-local models and proofs — `pkg/<pkg>/<file>.lean`**, beside the Go
   file of the same name. The model is code about that file, moves in the same
   commit, and its import path needs no special casing. Current files:
   `pkg/tui/core/keymap.lean`, `pkg/tui/core/router.lean`.
3. **Docs — `docs/refs/lean/`** (references, `docs/refs/lean/AGENTS.md` is the
   index) and this file.

Lake configuration: one package `veg` at the repository root, standard
workspace files (`lakefile.lean`, `lean-toolchain`, `lake-manifest.json`,
`.lake/`). `srcDir` is the default `.`; module names are paths from the
repository root. `roots := #[`lean.all]`; `globs := #[.submodules
`pkg.tui.core]` — one entry per Go package that has Lean. Adding a Lean file
beside Go needs no lakefile edit.

A `lean/` subdirectory inside a Go package is not used: a Go package and its
Lean files share one directory, distinguished by extension.

## Generation

Generation supplies the facts that connect the model to the code.

### From Go

Go is the source of truth for behavior. Facts extracted from the Go AST are
emitted as Lean definitions the proofs reduce over. `go/parser`, `go/ast`,
`go/format` are standard library. veg's generator runs from `veg gen`
(`pkg/gen`, `catalogs/gen`), so the Lean generator is a `veg gen` generator
writing `.lean` files.

Candidates for generation:

- **Key bindings and dispatch order** — the `key.Binding` declarations in
  `pkg/tui/{core,components,modules}` and the order in `shell/app.go`
  `updateKey`. Emitted as the model's `inductive`/`def` values; a new binding
  or reordered rule changes the generated Lean and the proofs fail to compile
  until the model is updated.
- **`IsUserInput` case set** — the type switch in `core/input.go` as a predicate
  over a message-kind inductive; the modal-routing theorems quantify over it.
- **Route patterns** — `modules/*/AddPage` patterns as a `List String`;
  properties: no two patterns ambiguous, params declared per pattern.
- **Module registrations** — dialog IDs, command IDs, page patterns;
  uniqueness and coverage as decidable `Bool` checks.
- **DTO shapes** — structs in `modules/agent/types.go` as Lean structures;
  used for the phase-2 keyed store rule.

Mechanism: generated Lean defines the data (`def`/`inductive`), the model's
proofs step over it with `decide`/`rfl`, so a Go change that alters the data
breaks the build. Generated files are marked as generated (header comment,
`gen` in the path) and checked by the same `veg gen` diff mechanism as other
veg generated files.

### From CUE

CUE declares the CLI and design structure (`design/`, `catalogs/`). Lean
models of the route and command tree can be emitted from the unified CUE value
the way `catalogs/gen/cli` emits Go.

## Contracts and proof status

| Contract | Go location | Lean statement | Status |
|---|---|---|---|
| An open dialog consumes every key | `shell/app.go updateKey`, `core/input.go` | `route true _ _ k = .dialog` | proved |
| `ctrl+space` reachable in every non-dialog scope | `core/keymap.go` | `route false _ _ .ctrlSpace = .global` | proved |
| Editor-owned keys (`q`, `ctrl+d`, `ctrl+k`) gated on focus | `core/keymap.go EditorClaimed`, `shell/app.go` | `route false true _ .q = .focusedEditor`, etc. | proved |
| Page-declared binding precedes shell alias | `shell/app.go pageMatchesBinding` | `route false false true k = .pageDeclared` | proved |
| Router cursor bounds preserved by navigate/back/forward | `core/router.go` | `Valid r → Valid (navigate r p)`, etc. | proved |
| Forward history truncated on branch | `core/router.go Navigate` | cursor equals last index after navigate | proved |
| Route table unambiguous; params consistent | `core/route.go` | decidable check over generated patterns | needs generator |
| `IsUserInput` covers paste start/end, mouse, layer hit | `core/input.go` | membership in generated set | needs generator |
| Dialog IDs unique across modules | `core/dialog.go SpecForID` | `List.Nodup` over generated IDs | needs generator |
| `core`/`components` import only Charm and stdlib | `pkg/tui/deps_test.go` | generated import graph as a decidable predicate | needs generator (currently a Go test) |
| Page area equals window minus measured chrome | `shell/app.go pageArea` | arithmetic over generated chrome heights | string measurement, weak fit |
| Transcript rendering | `modules/agent/*` | layout output | belongs in golden tests |

The import-direction rule is enforced by `pkg/tui/deps_test.go` in Go. Moving
it to Lean would only add value if other Lean proofs consume the import graph.

## Open questions

1. **Drift detection.** Generator emits Lean data; proofs depend on it; `lake
   build` fails when the Go changes. A `veg` task builds both and runs `lake
   build`.
2. **Location of generated files.** `lean/gen/out/` or beside the source with a
   `gen` marker. Beside the source keeps locality; a separate directory keeps
   them out of review.
3. **CI.** `lake build` in the Dagger build. The Lean language pack exists
   (`catalogs/env/packs/lang/lean.cue`). Cache `.lake/` in CI; `.lake/` is
   git-ignored.
4. **Scope.** Start with `pkg/tui/core` and `pkg/tui/shell`. Extend models to
   `components`/`modules` after the generator exists.
5. **Dependencies.** `Init` and `Std` cover the current proofs (`omega`, `simp`,
   `decide`). No mathlib.
6. **`lean4checker` in CI.** Replays `.olean` files through the kernel.
   `leanchecker` is in the toolchain prefix.

## Prototype inventory

| File | State |
|---|---|
| `lakefile.lean` | Package `veg`; `roots := #[`lean.all]`; globs over `pkg.tui.core`. Builds. |
| `lean-toolchain` | `leanprover/lean4:v4.37.0` |
| `lake-manifest.json` | Lockfile, no dependencies |
| `lean/all.lean` | Shared root; imports the package-local modules |
| `pkg/tui/core/keymap.lean` | Key dispatch order, 5 theorems |
| `pkg/tui/core/router.lean` | Router state machine, 6 theorems |
| `docs/refs/lean/AGENTS.md`, `resources.md`, `lake.md`, `language.md` | Reference set |
| `hack/lean/hello.lean` | Pre-existing scratch file |

Build: `lake build` from the repository root.

Planned: `lean/gen/` generator, CI job, generated facts from Go.
