#!/usr/bin/env bash
# Lists the pinned images whose tag names a newer build by now. A pin never changes by itself, so a
# weekly build takes over the corrections of a base only when somebody has raised its digest
# (guideline 6.4). Prints Markdown.
# Usage: tools/supply-chain/newer-images.sh
# Licence: AGPL-3.0-only
set -euo pipefail

cd "$(dirname "$0")/../.."
images=$(tools/supply-chain/targets.py --pinned)

echo "### Newer builds of pinned images"
echo
for image in $images; do
  now=$(docker buildx imagetools inspect "${image%@*}" --format '{{.Manifest.Digest}}')
  if [ "$now" = "${image#*@}" ]; then
    echo "- \`${image%@*}\`: current"
  else
    echo "- \`${image%@*}\`: **newer build** \`$now\`"
  fi
done
