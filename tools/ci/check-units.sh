#!/usr/bin/env bash
# Runs all checks of one language on several units, one after the other. A unit that fails does not
# keep the next ones from being checked; the end of the output names every unit with its result.
# Usage: tools/ci/check-units.sh go|rust|typescript <unit directory>...
# Licence: AGPL-3.0-only
set -euo pipefail

root="$(cd "$(dirname "$0")/../.." && pwd)"
language="$1"
shift
results=()
failed=()

for unit in "$@"; do
  echo "=== $unit"
  started=$SECONDS
  result=passed
  if ! "$root/tools/ci/check-$language.sh" "$unit"; then
    result=FAILED
    failed+=("$unit")
  fi
  results+=("$result|$unit|$((SECONDS - started)) s")
done

echo "=== $# units"
printf '%s\n' "${results[@]}" | column -t -s '|'
if [ "${#failed[@]}" -gt 0 ]; then
  echo "::error::failed: ${failed[*]}"
  exit 1
fi
