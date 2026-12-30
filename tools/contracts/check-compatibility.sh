#!/usr/bin/env bash
# Compares the contracts of the working tree with those of another commit and fails when a version
# does not say what a change breaks (guideline 5.5, interface catalogue 2).
# Usage: tools/contracts/check-compatibility.sh <commit>   Needs Python with pyyaml, oasdiff and buf.
# Licence: AGPL-3.0-only
set -euo pipefail

cd "$(git rev-parse --show-toplevel)"
base="$(mktemp -d)"
trap 'rm -rf "$base"' EXIT
git archive "$1" contracts | tar -x -C "$base"
echo "compared with $(git log -1 --format='%h %s' "$1")"
python3 tools/contracts/compatibility.py "$base/contracts" contracts
