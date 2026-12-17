-- Entrypoint for the shared Lean model code under ./lean. Package-local
-- models and proofs live beside the Go they describe (pkg/.../*.lean) and are
-- separate, independently buildable modules; lakefile.lean globs them.
--
-- This file is the root Lake builds by default, so anything requiring the
-- shared definitions goes here.
import pkg.tui.core.keymap
import pkg.tui.core.router
