# Lake

Sources: `.extern/lean-reference-manual/Manual/BuildTools/Lake.lean`,
`Lake/Config.lean`, `Lake/CLI.lean`, `Lake/Drivers.lean`, `Lake/Cache.lean`,
`Lake/Scripts.lean`. Verified with Lake 5.0.0-src+8ace68f (Lean 4.37.0).

## Terms

- **Package**: a directory containing a package configuration file and source
  code. A package may define multiple libraries and executables.
- **Workspace**: the directory holding the root package, its non-local
  transitive dependencies, and build artifacts. The root package is the one
  whose configuration file is in the workspace directory.
- **Library** (`lean_lib`): a collection of modules under one or more **module
  roots**. Roots are module names relative to `srcDir`.
- **Executable** (`lean_exe`): a program with one root module.
- **Glob**: a pattern over module names, used to include modules in a library
  without listing them.
- **Facet**: a named kind of build artifact for a target (e.g. `leanArts`,
  `olean`, `c`, `exe`).

## Workspace layout

```text
lean-toolchain          # toolchain file, e.g. `leanprover/lean4:v4.37.0`
lakefile.lean           # or lakefile.toml: root package configuration
lake-manifest.json      # dependency manifest
.lake/                  # Lake-managed state
  lakefile.olean        # cached configuration
  config/               # per-configuration cached data
  packages/             # non-local dependency sources (default packagesDir)
  build/bin             # executables
  build/lib             # .olean, .ilean, static and shared libraries
  build/ir              # generated C
  package-overrides.json  # optional package overrides
```

The configuration file is at the root of the package directory. `lake new`
and `lake init` create this layout.

## Configuration file

Two formats, both processed into the same internal structures:

- `lakefile.lean` — Lean DSL (`import Lake`, `open Lake DSL`); supports
  custom targets, facets, and scripts, plus the Lake API.
- `lakefile.toml` — declarative subset; no custom targets, facets, or
  scripts.

`lake translate-config` converts between them. The resulting configuration is
cached to `.lake/lakefile.olean` when the package is configured.

### Package fields

Metadata: `name` (mandatory), `version`, `versionTags`, `description`,
`keywords`, `homepage`, `license`, `licenseFiles`, `readmeFile`, `reservoir`.

Layout: `packagesDir` (default `.lake/packages`), `srcDir` (default `.`),
`buildDir` (default `.lake/build`), `leanLibDir`, `nativeLibDir`, `binDir`,
`irDir`.

Building: `defaultTargets`, `platformIndependent`, `precompileModules`,
`precompileImports`, `moreServerOptions`, `moreGlobalServerArgs`, `buildType`,
`leanOptions`, `moreLeanArgs`, `weakLeanArgs`, `moreLeancArgs`,
`weakLeancArgs`, `moreLinkArgs`, `weakLinkArgs`, `extraDepTargets`.

Testing and linting: `testDriver`, `testDriverArgs`, `lintDriver`,
`lintDriverArgs`, `builtinLint`, `checks`.

Cloud releases: `releaseRepo`, `buildArchive`, `preferReleaseBuild`.

Path fields are relative to the package directory. `roots` and `globs` are
relative to `srcDir`.

### `lakefile.lean` declarations

```lean
import Lake
open Lake DSL

package «my-package» where
  version := v!"0.1.0"

@[default_target]
lean_lib «MyLib» where
  roots := #[`MyLib]
  globs := #[.submodules `MyLib]

lean_exe mytool where
  root := `Main
```

- `package «name» where` declares the package. Guillemets are needed for
  names that are Lean keywords or contain characters outside identifiers.
- `@[default_target]` makes a target part of a bare `lake build`.
- `require <name> from git "url" @ "rev"` declares a dependency;
  `require <name> from path "dir"` declares a local path dependency.
- `lean_lib`, `lean_exe` declare targets; both have short (`lean_lib Foo`) and
  `where`/block forms.
- `script` / `@[test_driver]` / `@[lint_driver]` declare Lake scripts and
  drivers.
- Target blocks accept the corresponding config structure's fields
  (`LeanLibConfig`, `LeanExeConfig`).

### `lean_lib` fields

`name`, `srcDir`, `roots`, `globs`, `libName`, `libPrefixOnWindows`, `needs`,
`extraDepTargets`, `precompileModules`, `precompileLibrary`, `allowImportAll`,
`defaultFacets`, `nativeFacets`, and the `LeanConfig` fields (`leanOptions`,
`moreLeanArgs`, `weakLeanArgs`, `moreLeancArgs`, `weakLeancArgs`,
`moreLinkArgs`, `weakLinkArgs`, `buildType`, `platformIndependent`,
`precompileImports`, `moreServerOptions`, `dynlibs`, `plugins`).

Defaults: `srcDir := "."`, `roots := #[<lib name>]`, `globs := #[.one <lib
name>]`, `precompileModules := false`, `buildType := release`.

## Globs

| Pattern | Matches |
|---|---|
| `N` | the module `N` only |
| `N.*` | `N` or any submodule (`Lake.Glob.andSubmodules`) |
| `N.+` | strict submodules of `N`, not `N` (`Lake.Glob.submodules`) |

No whitespace between the name and `.*` or `.+`. In `lakefile.lean` the
postfix forms work directly (`` `N.+ ``); the constructors are `Lake.Glob.one`,
`Lake.Glob.submodules`, `Lake.Glob.andSubmodules`.

## `lake` CLI

| Command | Purpose |
|---|---|
| `lake new <name> [template]["."lang]` | Create a package in a new directory |
| `lake init <name> [template]["."lang]` | Create a package in the current directory |
| `lake build [targets]` | Build default targets, or named modules/targets. `+Module` builds a single module; `@target/facet` selects a facet |
| `lake query [targets]` | Build targets and print their results |
| `lake clean [packages]` | Remove build outputs |
| `lake update [packages]` | Resolve dependencies, write `lake-manifest.json`, update `lean-toolchain` when needed |
| `lake exe <target> [args]` | Build and run an executable (alias `exec`) |
| `lake lean <file> [-- args]` | Build the file's imports, then run `lean` on it in Lake's environment |
| `lake lint [options] [module...]` | Run built-in linters and/or the lint driver |
| `lake test [-- args]` | Build and run the configured test driver |
| `lake shake [module...]` | Remove unused imports, analyzing `.olean` files |
| `lake serve` | Run the language server |
| `lake script list` / `lake script run <script> [args]` / `lake script doc` | Lake scripts |
| `lake cache get` / `put` / `clean` / `services` | Artifact cache operations |
| `lake translate-config` | Convert between `lakefile.lean` and `lakefile.toml` |
| `lake pack` / `lake unpack` | Package and unpack build artifacts |

`lake new`/`lake init` templates: `std` (library and executable), `exe`,
`lib`, `math` (library with Mathlib), `math-lax`. A `.lean` or `.toml` suffix
selects the configuration format (default TOML).

`lake shake` options: `--force`, `--keep-implied`, `--keep-prefix`,
`--keep-public`, `--add-public`, `--add-downstream <Module>`,
`--add-public-downstream <Module>`.

## Linters

Two contexts (`Manual/Linters.lean`):

- **Interactive linters** run in the elaborator while checking a file.
  - *command linters*: once per top-level command;
  - *module linters*: at the end of the module;
  - *stateful linters*: command linters that carry state between commands
    (for non-local invariants such as file structure).
  Warnings are stored in `.olean` files for replay.
- **Environment linters** run after a collection of modules is built, over the
  resulting environment; invoked only by `lake lint`. Defined in two modules:
  the module declaring the linter's *option* is imported by every module to be
  checked; the module defining the linter is imported publicly by the root
  module linting starts from. Only modules sharing a prefix with the root
  module are linted.

Option scopes: command (`set_option linter.x ... in ...`), section
(`set_option linter.x ...`), package (`leanOptions` in the configuration).

Precedence: an explicit linter option, then `linter.all`, then linter-set
membership, then the option's default. Linter sets can only enable linters; a
set option set to `false` has no effect. `linter.all` overrides sets and
option defaults.

Built-in options referenced by the manual: `linter.all`, `linter.extra`,
`linter.coreInternal`. Warnings name the option that disables them in their
final line.

`lake lint` options:

- `--builtin-lint` / `--builtin-only` — run Lean's built-in linters
  (`builtinLint := true` in the config enables them by default).
- `--linters a,b,-c` — set linter options for this run.
- `--lint-only a,b` — also disable all other linters. A leading `.` abbreviates
  `linter.` (`.unusedVariables`). Later entries win.
- `--record-exceptions` — add `set_option` commands to files to suppress
  warnings.
- `--code-quality` — print code-quality metrics as JSON lines.

Positional module arguments restrict built-in linting; without them, linting
starts at the default targets' module roots.

## Code-quality metrics

Every linter is implicitly a metric named by its option, valued at the number
of warnings emitted for a module. Custom metrics are associated with a module
or a declaration; values are `Float` or `String → Float`. `lake lint
--code-quality` emits the entries as JSON.

## Test and lint drivers

- **Test driver**: an executable target, a Lake script, or a library, named by
  `testDriver` in the config or marked `@[test_driver]`. `lake test` builds and
  runs it; a nonzero exit code is failure. A library driver is exercised by
  elaboration, and any elaboration error (including a failed `#guard`) counts
  as a test failure. Assertions and reporting are implemented in the driver.
- **Lint driver**: an executable target or script, run by `lake lint`.

A driver in a dependency is named `"PKG/TGT"`.

## Lake scripts

Scripts run in `ScriptM`, which extends `IO` with workspace access
(`MonadWorkspace`: current package, workspace, toolchain). Declared with
`script <name> <body>` or the block form; run with `lake script run <name>
[args]`, listed with `lake script list`, documented with `lake script doc`.

## Artifact caches

- **Local artifact cache** (experimental, off by default): enabled by
  `LAKE_ARTIFACT_CACHE=true` or `enableArtifactCache := true`. Keyed per
  toolchain; shared across local workspaces using that toolchain.
- **Remote artifact caches**: `lake cache get` downloads artifacts by
  mappings; services include `reservoir` (always available) and services
  declared in the system or package configuration (`cache_service` declaration,
  `downloadService`, `downloadArtsService`, `reservoirService`).
- **GitHub release builds**: configured through `releaseRepo`, `buildArchive`,
  `preferReleaseBuild`; `lake upload <tag>` and `lake pack`/`unpack` support
  them.

`lake build -o` writes a JSON-lines mappings file of the build inputs and
products per package; `lake cache put` uploads artifacts from a mappings file;
`lake cache get` downloads them.
