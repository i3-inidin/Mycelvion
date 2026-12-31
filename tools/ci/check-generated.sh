#!/usr/bin/env bash
# Generates the contract files of a unit again and fails when they differ from the committed ones.
# The new files stay in place, so the checks that follow run with the current contracts and CI can
# offer the difference as a patch.
# Usage: tools/ci/check-generated.sh <unit directory>
# Licence: AGPL-3.0-only
set -euo pipefail

root="$(cd "$(dirname "$0")/../.." && pwd)"
unit="$1"
cd "$root/$unit"
[ -f contracts.txt ] || exit 0
python3 "$root/tools/contracts/generate.py" "$unit"
git add --intent-to-add .
git diff --exit-code --stat -- .
