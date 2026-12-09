# 01-gmd: gmd → veg port phase

Phase scripts for the `gmd → veg` port. This directory is temporary: when the port
completes, the final run's output (scripts + patches + overlay) is the tree and
`port/` is deleted.

Plan: `docs/working/gmd-port-plan-2.md` (owner-commentary-applied revision; its decisions
supersede `gmd-port-plan.md`).

## Pipeline

Reproduce from the recorded clean baseline, in order:

```sh
bash port/01-gmd/copy.sh       # wipe slice-owned dirs -> copy manifest -> dir renames -> overlay
bash port/01-gmd/rewrite.sh    # content rewrites -> patches -> go.mod pin -> go mod tidy
bash port/01-gmd/validate.sh   # gate: builds, veg version, gofmt, branding/dep sweeps
bash port/01-gmd/tests.sh      # focused tests, no tree reset
```

| Script | Owns |
|---|---|
| `copy.sh` | the reset boundary, the copy manifest, directory renames, the overlay |
| `rewrite.sh` | content rewrites, ordered `patches/`, the go.mod pin, and the single `go mod tidy` at the END |
| `validate.sh` | the gate. Never edits the tree |
| `tests.sh` | focused tests, iterate-without-reset |

Ordering rule inherited from 00-initial: patches are generated against the **post-rewrite**
tree and applied at the end of `rewrite.sh`. Never apply them before the renames — their
context would not match.

Nothing in the pipeline is a manual step.

## Layout

| Path | Purpose |
|---|---|
| `copy.sh`, `rewrite.sh`, `validate.sh`, `tests.sh` | the pipeline above |
| `overlay/` | files whose content the port owns (rewritten embedded assets), applied over the copies |
| `patches/` | hand edits, applied in order by `rewrite.sh`; `patches/orig/*.orig` are the pre-patch baselines for regenerating them (`diff -u ... --label a/... --label b/...`) |
| `phase.md` | baselines, manifest, reset boundary, results, phase status |

## Rules

- `copy.sh` wipes **only** the slice-owned output dirs recorded in `phase.md`. Never widen
  that boundary without recording it there.
- Copy, path renames, and the overlay in `copy.sh`; content rewrites in `rewrite.sh`;
  judgment edits as patches. A fixup that turns out to be a mechanical rename moves into
  `rewrite.sh` and its patch is dropped.
- The go.mod pin + `go mod tidy` are the last steps of `rewrite.sh` (00-initial's single tidy).
  This phase does not reset `go.mod` from the sources the way 00-initial does, so the pin is
  inserted only when absent — an idempotent, reviewable diff.
- Patch application may skip an already-applied patch on a re-run; genuine hunk failures are
  fatal.
- No global `gmd` string sweep. Provider names, third-party env vars, filenames, and
  historical docs need deliberate treatment (see the plan §6.4).
- Embedded assets are port-owned, not upstream copies (see `phase.md`). They document the
  target surface — no port/phase/status prose in them.

## Environment notes

- `patch` and `rsync` are installed in the dev/agent container (see `.veg/containers.cue`);
  `rewrite.sh` uses the same `patch -s -p1 --forward` applier as 00-initial.
- Scripts are authored as files and invoked plainly (`bash port/01-gmd/copy.sh`). Writing
  them through heredocs/loops from an exec tool has silently stripped `$VAR` expansions.
- The scripts are bash, not POSIX sh (arrays and `shopt`), and resolve the repo root from
  their own path rather than a hardcoded `~/verdverm/veg`.
