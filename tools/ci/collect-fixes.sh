#!/usr/bin/env bash
# Saves what formatters and lock file tools changed in a unit as a patch for the author to apply:
# download the artifact and run `git apply fixes.patch`.
# Usage: tools/ci/collect-fixes.sh <unit directory>
# Licence: AGPL-3.0-only
set -euo pipefail

unit="$1"
target="${RUNNER_TEMP:?}/fixes"
git add --intent-to-add -- "$unit"
if git diff --quiet -- "$unit"; then
  echo "nothing to correct automatically in $unit"
  exit 0
fi
mkdir -p "$target"
git diff --binary -- "$unit" > "$target/fixes.patch"
echo "patch with $(wc -l < "$target/fixes.patch") lines saved for $unit"
