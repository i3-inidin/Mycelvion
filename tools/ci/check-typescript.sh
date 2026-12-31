#!/usr/bin/env bash
# Runs every TypeScript check of guideline 5.3 on one unit and reports all failures together.
# Generated files, the lock file and the formatting are corrected in place, so that the other checks
# run with them and CI can offer the difference as a patch; the check itself still fails.
# Compiler, linter and formatter come from tools/typescript and are the same for every unit.
# Usage: tools/ci/check-typescript.sh <unit directory>
# Licence: AGPL-3.0-only
set -euo pipefail

root="$(cd "$(dirname "$0")/../.." && pwd)"
tools="$root/tools/typescript"
unit="$1"
cd "$unit"
failed=()

run() {
  local name="$1"
  shift
  echo "::group::$name"
  if "$@"; then
    echo "::endgroup::"
  else
    echo "::endgroup::"
    echo "::error::$unit: $name failed"
    failed+=("$name")
  fi
}

# pnpm runs no script of a dependency that pnpm-workspace.yaml does not allow, and fails instead.
installed() {
  [ -f "$1/pnpm-lock.yaml" ] && pnpm --dir "$1" install --frozen-lockfile && return 0
  pnpm --dir "$1" install --no-frozen-lockfile
  return 1
}

# pnpm only makes links to our own libraries. What they need themselves has to be there as well.
with_libraries() {
  local library result=0
  installed "$1" || result=1
  while read -r library; do
    with_libraries "$1/$library" || result=1
  done < <(jq -r '.dependencies // {} | .[] | select(startswith("link:")) | .[5:]' "$1/package.json")
  return "$result"
}

formatted() {
  local files=('**/*.{ts,tsx,js,json,css,html}' '!**/generated/**')
  "$tools/node_modules/.bin/prettier" --check "${files[@]}" && return 0
  "$tools/node_modules/.bin/prettier" --write --log-level warn "${files[@]}"
  return 1
}

linted() {
  "$tools/node_modules/.bin/eslint" --config "$tools/eslint.config.js" --max-warnings 0 .
}

# A directory whose code runs somewhere else, such as the tests of code for browsers, has a
# tsconfig.json of its own.
typed() {
  local configs config result=0
  mapfile -t configs < <(git ls-files --cached --others --exclude-standard '*tsconfig.json')
  if [ "${#configs[@]}" -eq 0 ]; then
    echo "there is no tsconfig.json"
    return 1
  fi
  for config in "${configs[@]}"; do
    "$tools/node_modules/.bin/tsc" --project "$config" || result=1
  done
  return "$result"
}

run "generated files are current" "$root/tools/ci/check-generated.sh" "$unit"
run "lock file of the tools is current" installed "$tools"
run "lock file is current" with_libraries .
run "formatting" formatted
run "types" typed
run "lint" linted
run "unit and contract tests" node --test
run "known vulnerabilities" pnpm audit --audit-level high

if [ "${#failed[@]}" -gt 0 ]; then
  printf 'failed in %s: %s\n' "$unit" "$(IFS=,; echo "${failed[*]}")"
  exit 1
fi
echo "all TypeScript checks passed: $unit"
