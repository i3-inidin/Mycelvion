#!/usr/bin/env bash
# Saves what formatters and lock file tools changed in the units of a job as a patch for the author
# to apply: download the artifact and run `git apply fixes.patch`.
# Usage: tools/ci/collect-fixes.sh <unit directory>...
# Licence: AGPL-3.0-only
set -euo pipefail

target="${RUNNER_TEMP:?}/fixes"
git add --intent-to-add -- "$@"
if git diff --quiet -- "$@"; then
  echo "nothing to correct automatically in $*"
  exit 0
fi
mkdir -p "$target"
git diff --binary -- "$@" > "$target/fixes.patch"
echo "patch with $(wc -l < "$target/fixes.patch") lines saved for:"
git diff --name-only -- "$@"
