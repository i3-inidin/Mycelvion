#!/usr/bin/env bash
# Prints the commit that CI compares a change with (guideline 5.6).
# GitHub checks a pull request merged into the main of now, but goes on naming the main of an earlier
# time as its base. Compared with that one, everything merged in between would count as a change of
# the pull request. So the base is the main that was merged: the first parent of the merge commit.
# On main it is the commit before the push.
# Usage: tools/ci/base.sh <event name> <commit before the push>
# Licence: AGPL-3.0-only
set -euo pipefail

if [ "$1" != pull_request ]; then
  echo "$2"
elif git rev-parse --quiet --verify 'HEAD^2^{commit}' > /dev/null; then
  git rev-parse --verify 'HEAD^1^{commit}'
else
  echo "HEAD is not the merge commit of a pull request" >&2
  exit 1
fi
