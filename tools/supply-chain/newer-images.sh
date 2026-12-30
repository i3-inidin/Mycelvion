#!/usr/bin/env bash
# Lists the pinned images whose tag names a newer build by now. A pin never changes by itself, so a
# weekly build takes over the corrections of a base only when somebody has raised its digest
# (guideline 6.4). Prints Markdown.
# Usage: tools/supply-chain/newer-images.sh
# Licence: AGPL-3.0-only
set -euo pipefail

cd "$(dirname "$0")/../.."
pinned='[a-z0-9][a-z0-9./_-]*:[A-Za-z0-9._-]+@sha256:[0-9a-f]{64}'

echo "### Newer builds of pinned images"
echo
git grep -hoE "$pinned" -- services libs tools/containers tools/stand | sort -u | grep -v '^example\.org/' |
  while IFS= read -r image; do
    now=$(docker buildx imagetools inspect "${image%@*}" --format '{{.Manifest.Digest}}')
    if [ "$now" = "${image#*@}" ]; then
      echo "- \`${image%@*}\`: current"
    else
      echo "- \`${image%@*}\`: **newer build** \`$now\`"
    fi
  done
