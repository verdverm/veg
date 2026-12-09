#!/usr/bin/env bash
# Phase 01-gmd slice-1 gate: build, focused tests, forbidden-dependency sweep.
# Integration tests (docker Typesense) are NOT run here.
set -euo pipefail

DST=$(cd "$(dirname "$0")/../.." && pwd)
cd "$DST"

fail() { echo "FAIL: $1" >&2; exit 1; }

echo "== build slice"
go build ./pkg/testutil/... ./pkg/chunking/... ./pkg/ts/... ./pkg/actx/... || fail "slice build"

echo "== build whole repo"
go build ./... || fail "go build ./..."

echo "== focused tests"
go test ./pkg/testutil/... ./pkg/chunking/... ./pkg/ts/... ./pkg/actx/... || fail "focused tests"

echo "== veg install + version"
go install ./cmd/veg || fail "go install"
veg version || fail "veg version"

echo "== gofmt"
GOFMT=$(gofmt -l pkg/testutil pkg/chunking pkg/ts pkg/actx)
[ -z "$GOFMT" ] || { echo "$GOFMT"; fail "gofmt"; }

echo "== branding sweep: no gmd references in ported packages"
# Allowed exception: `.veg/gmd.cue` is the interim project config path the owner
# named in the port plan. Everything else must read as veg.
GMD_LEFT=$(grep -rin 'gmd' pkg/testutil pkg/chunking pkg/ts pkg/actx 2>/dev/null \
  | grep -v '\.veg/gmd\.cue' \
  | grep -v 'integrity sha' || true)
[ -z "$GMD_LEFT" ] || { echo "$GMD_LEFT"; fail "gmd references remain"; }
# typesense is allowed only inside pkg/ts (the client it wraps)
TS_LEAK=$(grep -rln 'typesense-go' pkg/testutil pkg/chunking pkg/actx --include='*.go' || true)
[ -z "$TS_LEAK" ] || { echo "$TS_LEAK"; fail "typesense imported outside pkg/ts"; }
# no GMD config/llm/agent/runtime dependencies
BAD_IMP=$(grep -rn 'pkg/agent\|pkg/llm\|pkg/mcp\|pkg/runtime\|pkg/config' pkg/testutil pkg/chunking pkg/ts pkg/actx --include='*.go' || true)
[ -z "$BAD_IMP" ] || { echo "$BAD_IMP"; fail "agent/llm/mcp/runtime/config imports present"; }
# pkg/actx must not write outside its resolved dirs except via install/uninstall callers
GMD_PATH=$(grep -rn '"\.gmd"' pkg/actx --include='*.go' || true)
[ -z "$GMD_PATH" ] || { echo "$GMD_PATH"; fail ".gmd paths remain in pkg/actx"; }

echo "== module check: typesense is a direct requirement"
grep -q 'typesense/typesense-go/v4 v4.0.0-alpha2' go.mod || fail "typesense direct dep missing"

echo
echo "SLICE-1 CHECKS PASSED"
