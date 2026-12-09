#!/usr/bin/env bash
# Phase 01-gmd: gmd -> veg mechanical copy.
# Idempotent: wipes ONLY the phase-owned output dirs, re-copies, rewrites.
# Never touches go.mod/go.sum or any other veg tree.
# Hand edits are NOT here - they are patches, applied at the end (see patches/).
set -euo pipefail

DST=$(cd "$(dirname "$0")/../.." && pwd)
SRC="$DST/.extern/gmd"

cd "$DST"

[ -d "$SRC/pkg/ts" ] || { echo "missing source: $SRC (clone .extern/gmd @ 98d8c3be14c01820fe299c131958e35b09b25587)" >&2; exit 1; }

# stale patch-reject debris from previous runs is cleared up front, so any
# rejects found after this point belong to the current run
find "$DST" \( -name '*.rej' -o -name '*.orig' \) -not -path "$DST/port/*" -delete

# =====================================================================
# slice 1: leaf foundations - testutil, chunking, ts
# =====================================================================

# ---------- outputs this slice owns ----------
rm -rf pkg/testutil pkg/chunking pkg/ts

# ---------- copy: explicit manifest, nothing else ----------
mkdir -p pkg/testutil pkg/chunking pkg/ts/testserver pkg/ts/testdata

cp "$SRC/pkg/testutil/tape.go"             pkg/testutil/
cp "$SRC/pkg/testutil/tape_test.go"        pkg/testutil/

cp "$SRC/pkg/chunking/markdown.go"         pkg/chunking/
cp "$SRC/pkg/chunking/markdown_test.go"    pkg/chunking/

cp "$SRC/pkg/ts/client.go"                            pkg/ts/
cp "$SRC/pkg/ts/schema.go"                            pkg/ts/
cp "$SRC/pkg/ts/client_test.go"                       pkg/ts/
cp "$SRC/pkg/ts/client_replay_test.go"                pkg/ts/
cp "$SRC/pkg/ts/client_integration_test.go"           pkg/ts/
cp "$SRC/pkg/ts/testserver/testserver.go"             pkg/ts/testserver/
cp "$SRC/pkg/ts/testdata/"*.json                      pkg/ts/testdata/

# ---------- deliberate rewrites (no global 'gmd' string sweep) ----------
# 1. module import path
for f in $(find pkg/testutil pkg/chunking pkg/ts -type f -name '*.go'); do
  sed -i 's|github\.com/verdverm/gmd/pkg/|github.com/verdverm/veg/pkg/|g' "$f"
done

# 2. GMD_NORECORD -> VEG_NORECORD (veg-owned test switch)
sed -i 's|GMD_NORECORD|VEG_NORECORD|g' pkg/ts/client_integration_test.go

# 3. testserver container name
sed -i 's|gmd-ts-integration|veg-ts-integration|' pkg/ts/testserver/testserver.go

# 4. client doc comment
sed -i 's|Client wraps the Typesense client for GMD operations\.|Client wraps the Typesense client for veg wiki/index operations.|' pkg/ts/client.go

# 5. schema.go: decouple DiffSchemaFields from GMD pkg/config.
#    Delete the import, rename the reference; the local FrontmatterField type
#    is added by patches/0001 (it is a new type definition, not a rewrite).
sed -i -e '\|"github.com/verdverm/gmd/pkg/config"|d' -e '\|"github.com/verdverm/veg/pkg/config"|d' pkg/ts/schema.go
sed -i 's|config\.FrontmatterField|FrontmatterField|g' pkg/ts/schema.go

# 6. replay demo tape filename casing (upstream defect: fixture is lowercase)
sed -i 's|testdata/Replay_Demo\.json|testdata/replay_demo.json|' pkg/ts/client_replay_test.go

# =====================================================================
# slice 2: pkg/context -> pkg/actx (agents, agentsmd, skills + assets)
# =====================================================================

# ---------- outputs this slice owns ----------
rm -rf pkg/actx

# ---------- copy: explicit manifest, nothing else ----------
mkdir -p pkg/actx/agents pkg/actx/agentsmd/embeds pkg/actx/skills/embeds

cp "$SRC/pkg/context/agents/agents.go"                  pkg/actx/agents/
cp "$SRC/pkg/context/agents/agents_test.go"             pkg/actx/agents/
cp "$SRC/pkg/context/agentsmd/agents.go"                pkg/actx/agentsmd/
cp "$SRC/pkg/context/agentsmd/agents_test.go"           pkg/actx/agentsmd/
cp "$SRC/pkg/context/agentsmd/embeds/"*.md              pkg/actx/agentsmd/embeds/
cp "$SRC/pkg/context/skills/skills.go"                  pkg/actx/skills/
cp "$SRC/pkg/context/skills/skills_test.go"             pkg/actx/skills/
cp "$SRC/pkg/context/skills/skills_integration_test.go" pkg/actx/skills/
cp -r "$SRC/pkg/context/skills/embeds/."                pkg/actx/skills/embeds/

# embedded assets (agentsmd/*.md, skills/*/SKILL.md) are PORT-OWNED: the
# upstream copies are dropped and the overlay versions (written for the veg
# surface) are the ones shipped. See port/01-gmd/overlay/.

# ---------- deliberate rewrites ----------
# module import path + package dir rename (context -> actx)
for f in $(find pkg/actx -type f -name '*.go'); do
  sed -i 's|github\.com/verdverm/gmd/pkg/context/|github.com/verdverm/veg/pkg/actx/|g' "$f"
done

# skill asset dir: gmd-wiki -> veg-wiki (the overlay owns its content)
mv pkg/actx/skills/embeds/gmd-wiki pkg/actx/skills/embeds/veg-wiki
sed -i 's|gmd-wiki|veg-wiki|g' pkg/actx/skills/skills_test.go pkg/actx/skills/skills_integration_test.go

# ---------- overlay: port-owned files (replace upstream assets) ----------
cp -r "$DST/port/01-gmd/overlay/." "$DST/"

# ---------- patches: post-copy hand edits, applied in order ----------
# Generated against the POST-COPY tree (diff -u with a/ b/ labels).
# This container has no `patch`, so git apply is the applier.
# Previously-applied patches are skipped on re-runs; genuine apply failures are fatal.
shopt -s nullglob
for p in "$DST"/port/01-gmd/patches/*.patch; do
  echo "patching $(basename "$p")"
  set +e
  if git -C "$DST" apply --check -p1 "$p" 2>/dev/null; then
    git -C "$DST" apply -p1 "$p"
    status=$?
  elif git -C "$DST" apply --reverse --check -p1 "$p" 2>/dev/null; then
    echo "  (already applied, skipping)"
    status=0
  else
    echo "patch failed: $p" >&2
    git -C "$DST" apply --check -p1 "$p" >&2 || true
    status=1
  fi
  set -e
  [ "$status" -eq 0 ] || exit 1
done

echo "01-gmd copy done"
