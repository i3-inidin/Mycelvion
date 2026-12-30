#!/usr/bin/env bash
# Checks the commit messages of a branch against guideline 9.2: Conventional Commits, a summary of at
# most 72 characters, and a Co-Authored-By trailer on commits authored by an agent.
# Usage: tools/ci/check-commits.sh <base commit> [<last commit>]
# Licence: AGPL-3.0-only
set -euo pipefail

base="$1"
last="${2:-HEAD}"
pattern='^(feat|fix|docs|refactor|test|perf|build|ci|chore|security)(\([a-z0-9-]+\))?!?: [a-z0-9]'
failed=0
# Read before the loop, so that an unknown commit ends the check instead of leaving nothing to check.
commits="$(git rev-list --no-merges "$base..$last")"

while IFS= read -r commit; do
  [ -n "$commit" ] || continue
  subject="$(git log -1 --format=%s "$commit")"
  author="$(git log -1 --format=%an "$commit")"
  short="$(git rev-parse --short "$commit")"
  if ! grep -qE "$pattern" <<< "$subject"; then
    echo "$short: not a Conventional Commit with a lower-case imperative summary: $subject"
    failed=1
  fi
  if [ "${#subject}" -gt 72 ]; then
    echo "$short: summary has ${#subject} characters, at most 72 are allowed"
    failed=1
  fi
  if [[ "$author" =~ ^(Claude|Codex|Copilot|Cursor|Gemini) ]] \
    && ! git log -1 --format='%(trailers:key=Co-Authored-By)' "$commit" | grep -q .; then
    echo "$short: commit by an agent without a Co-Authored-By trailer"
    failed=1
  fi
done <<< "$commits"

if [ "$failed" -ne 0 ]; then
  exit 1
fi
echo "commit messages: ok"
