#!/usr/bin/env bash
# Mechanical copy: .extern/gmd -> veg (port 01-gmd).
# Copies the explicit manifest, applies this phase's directory renames and the
# port-owned overlay. Content rewrites and hand edits belong to rewrite.sh.
# Idempotent: re-runnable after fixing the scripts; a reset never touches files
# outside the outputs listed below.
set -euo pipefail

DST=$(cd "$(dirname "$0")/../.." && pwd)
SRC="$DST/.extern/gmd"

cd "$DST"

[ -d "$SRC/pkg/ts" ] || { echo "missing source: $SRC (clone .extern/gmd @ 98d8c3be14c01820fe299c131958e35b09b25587)" >&2; exit 1; }

# ---------- outputs this script owns (wiped on each run) ----------
rm -rf pkg/testutil pkg/chunking pkg/ts pkg/actx pkg/web

# stale patch-reject debris from previous runs is cleared up front, so any
# rejects found after this point belong to the current run.
# (patches/orig/*.orig are permanent patch-generation baselines - never delete them)
find "$DST" \( -name '*.rej' -o -name '*.orig' \) -not -path "$DST/port/*" -delete

# ---------- copy: explicit manifest, nothing else ----------
mkdir -p pkg/testutil pkg/chunking pkg/ts/testserver pkg/ts/testdata
mkdir -p pkg/actx/agents pkg/actx/agentsmd/embeds pkg/actx/skills/embeds
# web slice (plan §4.2): agent.go, prompts.go, web/embeds/, and pkg/web/exa are
# NOT copied (LLM agent surface and duplicate legacy client). The narrowed
# fusion.go is port-owned and comes from the overlay.
mkdir -p pkg/web/providers/exa pkg/web/providers/tavily pkg/web/providers/searxng \
         pkg/web/providers/cloudflare pkg/web/builders pkg/web/persist \
         pkg/web/fusion/testdata

cp "$SRC/pkg/testutil/tape.go"                            pkg/testutil/
cp "$SRC/pkg/testutil/tape_test.go"                       pkg/testutil/

cp "$SRC/pkg/chunking/markdown.go"                        pkg/chunking/
cp "$SRC/pkg/chunking/markdown_test.go"                   pkg/chunking/

cp "$SRC/pkg/ts/client.go"                                pkg/ts/
cp "$SRC/pkg/ts/schema.go"                                pkg/ts/
cp "$SRC/pkg/ts/client_test.go"                           pkg/ts/
cp "$SRC/pkg/ts/client_replay_test.go"                    pkg/ts/
cp "$SRC/pkg/ts/client_integration_test.go"               pkg/ts/
cp "$SRC/pkg/ts/testserver/testserver.go"                 pkg/ts/testserver/
cp "$SRC/pkg/ts/testdata/"*.json                          pkg/ts/testdata/

cp "$SRC/pkg/context/agents/agents.go"                    pkg/actx/agents/
cp "$SRC/pkg/context/agents/agents_test.go"               pkg/actx/agents/
cp "$SRC/pkg/context/agentsmd/agents.go"                  pkg/actx/agentsmd/
cp "$SRC/pkg/context/agentsmd/agents_test.go"             pkg/actx/agentsmd/
cp "$SRC/pkg/context/agentsmd/embeds/"*.md                pkg/actx/agentsmd/embeds/
cp "$SRC/pkg/context/skills/skills.go"                    pkg/actx/skills/
cp "$SRC/pkg/context/skills/skills_test.go"               pkg/actx/skills/
cp "$SRC/pkg/context/skills/skills_integration_test.go"   pkg/actx/skills/
cp -r "$SRC/pkg/context/skills/embeds/."                  pkg/actx/skills/embeds/

cp "$SRC/pkg/web/config.go"     pkg/web/
cp "$SRC/pkg/web/provider.go"   pkg/web/
cp "$SRC/pkg/web/registry.go"   pkg/web/
cp "$SRC/pkg/web/errors.go"      pkg/web/
cp "$SRC/pkg/web/errors_test.go" pkg/web/
cp "$SRC/pkg/web/registry_test.go" pkg/web/
cp "$SRC/pkg/web/slug.go"       pkg/web/

cp "$SRC/pkg/web/builders/builders.go" pkg/web/builders/

cp "$SRC/pkg/web/persist/persist.go"       pkg/web/persist/
cp "$SRC/pkg/web/persist/persist_test.go" pkg/web/persist/

cp "$SRC/pkg/web/fusion/fusion_test.go"         pkg/web/fusion/
cp "$SRC/pkg/web/fusion/fusion_replay_test.go"  pkg/web/fusion/
cp "$SRC/pkg/web/fusion/fusion_integration_test.go" pkg/web/fusion/

# path mapping: the fusion replay tests expect the Fusion_* names the
# integration recorder writes (upstream fixture filenames are lowercase).
cp "$SRC/pkg/web/fusion/testdata/fusion_exa.json"    pkg/web/fusion/testdata/Fusion_Exa.json
cp "$SRC/pkg/web/fusion/testdata/fusion_tavily.json" pkg/web/fusion/testdata/Fusion_Tavily.json

for p in exa tavily searxng cloudflare; do
  cp "$SRC/pkg/web/providers/$p/"*.go "pkg/web/providers/$p/"
  if [ -d "$SRC/pkg/web/providers/$p/testdata" ]; then
    mkdir -p "pkg/web/providers/$p/testdata"
    cp "$SRC/pkg/web/providers/$p/testdata/"*.json "pkg/web/providers/$p/testdata/"
  fi
done

# ---------- path mapping: directory renames (content rewrites are in rewrite.sh) ----------
# skill asset dir: gmd-wiki -> veg-wiki (the overlay owns its content)
mv pkg/actx/skills/embeds/gmd-wiki pkg/actx/skills/embeds/veg-wiki

# ---------- overlay: hand-written files owned by the port ----------
# Embedded assets (agentsmd/embeds/*.md, skills/embeds/veg-wiki/SKILL.md) replace the
# upstream copies: they are rewritten for the veg surface, not sed-swept, because they
# carry claims about commands and config shape. 00-initial's overlay convention.
cp -r "$DST/port/01-gmd/overlay/." "$DST/"

echo "01-gmd copy done"
