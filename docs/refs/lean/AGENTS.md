# Lean 4 reference — `docs/refs/lean/`

Reference set for Lean 4 and Lake. Verified against Lean 4.37.0 and Lake
5.0.0, and the shallow clone of the official manual at
`.extern/lean-reference-manual/`. The manual's pages are Lean source files, so
API and configuration questions are answered by reading them directly.

## Documents

| Doc | Contents |
|---|---|
| [resources.md](resources.md) | Where the documentation is (local and online), which pages cover what |
| [lake.md](lake.md) | Lake packages and workspaces, `lakefile.lean` fields, module globs, CLI commands, linters, test and lint drivers, artifact caches |
| [language.md](language.md) | Module and import naming, modeling style, proof patterns, `#eval`/`#guard`/`#guard_msgs`, proof validation |

## Local sources

| Path | Contents |
|---|---|
| `.extern/lean/lean4/` | The Language Source from GitHub |
| `.extern/lean/manual/` | The Language Reference from GitHub |
| `/opt/lean/lean-4.37.0/src/lean/Init`, `Std` | The standard library |
| `/opt/lean/lean-4.37.0/src/lean/Lake` | Lake's own source |
| `/opt/lean/lean-4.37.0/bin/` | `lean`, `lake`, `leanchecker`, `leanc`, `clang`, `comparator`, `leanexport` |
