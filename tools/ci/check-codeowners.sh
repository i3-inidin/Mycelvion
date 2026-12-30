#!/usr/bin/env bash
# Checks that GitHub understands every line of .github/CODEOWNERS in a commit. GitHub skips a line
# with a fault or an unknown owner without a word, and its paths lose their reviewer (guideline 6.6).
# Usage: tools/ci/check-codeowners.sh <commit>   Needs gh and GH_TOKEN.
# Licence: AGPL-3.0-only
set -euo pipefail

commit="$1"
faults="$(gh api "repos/${GITHUB_REPOSITORY:?}/codeowners/errors?ref=$commit" \
  --jq '.errors[] | "\(.path):\(.line): \(.kind): \(.source | rtrimstr("\n"))"')"
if [ -n "$faults" ]; then
  echo "$faults"
  exit 1
fi
echo "code owners: ok"
