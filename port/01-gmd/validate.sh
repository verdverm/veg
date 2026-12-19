#!/usr/bin/env bash
# Validation gate for the 01-gmd slice: build, CLI smoke, gofmt, branding and
# forbidden-dependency sweeps. Fails on the first failure.
# Focused tests live in tests.sh; integration tests (docker Typesense) run there
# only with an explicit -tags integration.
set -euo pipefail

cd "$(cd "$(dirname "$0")/../.." && pwd)"

fail() { echo "FAIL: $1" >&2; exit 1; }

echo "== gofmt"
GOFMT=$(gofmt -l pkg/testutil pkg/chunking pkg/database/ts pkg/actx pkg/web)
[ -z "$GOFMT" ] || { echo "$GOFMT"; fail "gofmt"; }

echo "== build slice"
go build ./pkg/testutil/... ./pkg/chunking/... ./pkg/database/ts/... ./pkg/actx/... ./pkg/web/... || fail "slice build"

echo "== build whole repo"
go build ./... || fail "go build ./..."

echo "== veg install + version"
go install ./cmd/veg || fail "go install"
veg version || fail "veg version"

echo "== go vet (slice, report only)"
go vet ./pkg/testutil/... ./pkg/chunking/... ./pkg/database/ts/... ./pkg/actx/... ./pkg/web/... || true

echo "== branding sweep: no gmd references in ported packages"
# Allowed exception: `.veg/gmd.cue` is the interim project config path the owner
# named in the port plan. Everything else must read as veg.
GMD_LEFT=$(grep -rin 'gmd' pkg/testutil pkg/chunking pkg/database/ts pkg/actx pkg/web 2>/dev/null \
  | grep -v '\.veg/gmd\.cue' \
  | grep -v 'integrity sha' || true)
[ -z "$GMD_LEFT" ] || { echo "$GMD_LEFT"; fail "gmd references remain"; }

echo "== dependency sweep"
# typesense is allowed only inside pkg/database/ts (the client it wraps)
TS_LEAK=$(grep -rln 'typesense-go' pkg/testutil pkg/chunking pkg/actx --include='*.go' || true)
[ -z "$TS_LEAK" ] || { echo "$TS_LEAK"; fail "typesense imported outside pkg/database/ts"; }
# no GMD config/llm/agent/runtime dependencies
BAD_IMP=$(grep -rn 'pkg/agent\|pkg/llm\|pkg/mcp\|pkg/runtime\|pkg/config' pkg/testutil pkg/chunking pkg/database/ts pkg/actx --include='*.go' || true)
[ -z "$BAD_IMP" ] || { echo "$BAD_IMP"; fail "agent/llm/mcp/runtime/config imports present"; }
# pkg/actx must not resolve to GMD's config dirs
GMD_PATH=$(grep -rn '"\.gmd"' pkg/actx --include='*.go' || true)
[ -z "$GMD_PATH" ] || { echo "$GMD_PATH"; fail ".gmd paths remain in pkg/actx"; }
# web: no LLM/agent imports (deterministic mechanical surface only)
WEB_LLM=$(grep -rn 'pkg/llm\|pkg/agent\|AgentResult\|Summarizer' pkg/web --include='*.go' || true)
[ -z "$WEB_LLM" ] || { echo "$WEB_LLM"; fail "LLM/agent surface present in pkg/web"; }

echo "== module check: typesense is a direct requirement"
grep -q 'typesense/typesense-go/v4 v4.0.0-rc.1' go.mod || fail "typesense direct dep missing"

echo
echo "SLICE CHECKS PASSED"
