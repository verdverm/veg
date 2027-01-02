import Lake
open Lake DSL

-- veg is a mixed Go/Lean repository: this Lake package lives at the repo root
-- so the standard workspace layout applies (lakefile.lean, lean-toolchain,
-- lake-manifest.json, .lake/ beside go.mod). srcDir is the default ".", and
-- module names are paths from the repo root.
--
-- Lean sources are spread across the tree:
--   lean/...                shared model code; `lean.all` is the entrypoint
--   pkg/.../<file>.lean     models and proofs beside the Go they describe
--
-- Per-package roots are globbed, so adding a Lean file beside Go needs no
-- lakefile edit. The ./lean root is a single explicit root rather than a glob
-- because it also contains this file, which Lake must not build as a module.
package «veg» where
  version := v!"0.1.0"

@[default_target]
lean_lib «veg» where
  roots := #[`lean.all]
  globs := #[.submodules `pkg.tui.core]
