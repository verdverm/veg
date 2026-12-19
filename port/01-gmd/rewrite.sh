#!/usr/bin/env bash
# Mechanical rewrites for the 01-gmd slice: module/package paths, the deterministic
# rename-shaped brandings, and the one intentional go.mod pin.
# All substitutions are idempotent. Hand edits are NOT here - they are ordered
# patches, applied at the END, then module state is derived by the single tidy.
set -euo pipefail

DST=$(cd "$(dirname "$0")/../.." && pwd)
cd "$DST"

TARGETS=$(find pkg/testutil pkg/chunking pkg/database/ts pkg/actx pkg/web -type f -name '*.go')

# ---------- Go import paths: module + package dir rename (specific -> generic) ----------
for f in $TARGETS; do
  sed -i \
    -e 's|github\.com/verdverm/gmd/pkg/context/|github.com/verdverm/veg/pkg/actx/|g' \
    -e 's|github\.com/verdverm/gmd/pkg/|github.com/verdverm/veg/pkg/|g' \
    -e 's|github\.com/verdverm/gmd|github.com/verdverm/veg|g' \
    "$f"
done

# ---------- test-owned env var and container name (veg-owned surfaces) ----------
sed -i 's|GMD_NORECORD|VEG_NORECORD|g' pkg/database/ts/client_integration_test.go
sed -i 's|gmd-ts-integration|veg-ts-integration|g' pkg/database/ts/testserver/testserver.go

# ---------- client doc comment ----------
sed -i 's|Client wraps the Typesense client for GMD operations\.|Client wraps the Typesense client for veg wiki/index operations.|' pkg/database/ts/client.go

# ---------- pkg/database/ts: drop the GMD pkg/config import (local type added by patch 0001) ----------
sed -i -e '\|"github.com/verdverm/veg/pkg/config"|d' pkg/database/ts/schema.go
sed -i 's|config\.FrontmatterField|FrontmatterField|g' pkg/database/ts/schema.go

# ---------- upstream test defect: fixture is lowercase ----------
sed -i 's|testdata/Replay_Demo\.json|testdata/replay_demo.json|g' pkg/database/ts/client_replay_test.go

# ---------- skill asset dir: test expectations follow the rename in copy.sh ----------
sed -i 's|gmd-wiki|veg-wiki|g' pkg/actx/skills/skills_test.go pkg/actx/skills/skills_integration_test.go

# ---------- web slice (plan §4.2) ----------
# error identity: gmd/web -> veg/web (API surface, not a path)
sed -i 's|gmd/web:|veg/web:|g' pkg/web/errors.go pkg/web/errors_test.go
sed -i 's|gmd/web: cloudflare:|veg/web: cloudflare:|' pkg/web/providers/cloudflare/client.go
sed -i 's|gmd/web: searxng:|veg/web: searxng:|' pkg/web/providers/searxng/client.go
# searxng user agent
sed -i 's|gmd/1\.0|veg/1.0|' pkg/web/providers/searxng/client.go
# test-owned env var (veg-owned switch, same as pkg/database/ts)
sed -i 's|GMD_NORECORD|VEG_NORECORD|g' pkg/web/providers/exa/search_integration_test.go \
  pkg/web/providers/searxng/client_integration_test.go pkg/web/providers/tavily/client_integration_test.go \
  pkg/web/fusion/fusion_integration_test.go
# persist test attribution strings
sed -i 's|gmd-agent|veg-agent|g' pkg/web/persist/persist_test.go

# ---------- intentional go.mod pin ----------
# Required, direct: Typesense client for pkg/database/ts (docs/working/gmd-port-plan-2.md §5).
# doublestar/v4 and yaml.v3 are already direct at the needed versions; goldmark is
# promoted from indirect by the tidy at the end of this script.
# This phase does not reset go.mod from the sources (00-initial does), so the pin is
# inserted rather than sed'd onto an existing line. tidy places/normalizes it.
grep -q 'typesense/typesense-go/v4 ' go.mod ||
  sed -i '0,/^require (/s|^require (|require (\n\tgithub.com/typesense/typesense-go/v4 v4.0.0-rc.1|' go.mod

# ---------- patches: post-rewrite hand edits, applied in order ----------
# Generated against the POST-REWRITE tree (diff -u with a/ b/ labels);
# regeneration baselines live in patches/orig/.
# Every previously-applied hunk may be skipped on a re-run; genuine hunk failures
# or patch statuses > 1 are fatal (00-initial's applier and failure policy).
shopt -s nullglob
for p in "$DST"/port/01-gmd/patches/*.patch; do
  echo "patching $(basename "$p")"
  rm -f "$DST/port/01-gmd/patches/.rejects"
  set +e
  output=$(patch -s -p1 --forward -r "$DST/port/01-gmd/patches/.rejects" -d "$DST" < "$p" 2>&1)
  status=$?
  set -e
  if [ -n "$output" ]; then
    printf '%s\n' "$output"
  fi
  if [ "$status" -ne 0 ]; then
    if [ "$status" -gt 1 ] || ! grep -q 'Ignoring previously applied (or reversed) patch' <<< "$output" || grep -Eiq 'hunks? failed|malformed patch|can.t find file' <<< "$output"; then
      echo "patch failed: $p" >&2
      if [ -s "$DST/port/01-gmd/patches/.rejects" ]; then
        cat "$DST/port/01-gmd/patches/.rejects" >&2
      fi
      exit 1
    fi
  fi
done
rm -f "$DST/port/01-gmd/patches/.rejects"

# ---------- derive module state: go.sum and transitive indirects ----------
# go.sum is a generated file. The pin above is the only intentional go.mod change;
# tidy settles everything else deterministically (00-initial's single tidy).
go mod tidy

echo "01-gmd rewrite done"
