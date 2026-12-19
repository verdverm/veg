#!/usr/bin/env bash
# Test runner for the 01-gmd slice. Iterates without resetting the tree.
#
# Usage:
#   bash port/01-gmd/tests.sh              - the slice's runnable tests
#   bash port/01-gmd/tests.sh <pkg>...     - specific packages, e.g. ./pkg/actx/...
#
# Integration tests (//go:build integration: docker Typesense, live dirs) are
# excluded from this script and from validate.sh.
set -uo pipefail

cd "$(cd "$(dirname "$0")/../.." && pwd)"

SLICE=(
  ./pkg/testutil/...
  ./pkg/chunking/...
  ./pkg/database/ts/...
  ./pkg/actx/...
  ./pkg/web/...
)

# integration-tagged files are excluded by default (no -tags integration)
TARGETS="$*"
[ -n "$TARGETS" ] || TARGETS="${SLICE[*]}"

FAILS=0
for p in $TARGETS; do
  echo "== go test $p"
  if ! go test "$p"; then
    FAILS=$((FAILS+1))
  fi
done

echo
if [ "$FAILS" -gt 0 ]; then
  echo "$FAILS check(s) FAILED"
  exit 1
fi
echo "ALL TESTS PASSED"
