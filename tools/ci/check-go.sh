#!/usr/bin/env bash
# Runs every Go check of guideline 5.4 on one module and reports all failures together.
# Files that the contract generator, `go mod tidy` or the formatter would change are changed in
# place, so that the other checks run with them and CI can offer the difference as a patch; the
# check itself still fails.
# Usage: tools/ci/check-go.sh <module directory>
# Licence: AGPL-3.0-only
set -euo pipefail

root="$(cd "$(dirname "$0")/../.." && pwd)"
module="$1"
cd "$module"
failed=()

run() {
  local name="$1"
  shift
  echo "::group::$name"
  if "$@"; then
    echo "::endgroup::"
  else
    echo "::endgroup::"
    echo "::error::$module: $name failed"
    failed+=("$name")
  fi
}

tidy() {
  go mod tidy -diff && return 0
  go mod tidy
  return 1
}

# A service speaks only post-quantum TLS; Go itself enforces it for the process (guideline 7.6).
policy() {
  case "$module" in services/*) ;; *) return 0 ;; esac
  local setting
  for setting in tlsauth=pq tlskex=pq; do
    if ! grep -Eq "^(godebug|[[:space:]])[[:space:]]*$setting\$" go.mod; then
      echo "go.mod does not set godebug $setting"
      return 1
    fi
  done
}

formatted() {
  golangci-lint fmt --diff && return 0
  golangci-lint fmt
  return 1
}

run "generated files are current" "$root/tools/ci/check-generated.sh" "$module"
run "module files are tidy" tidy
run "TLS policy" policy
run "formatting" formatted
run "vet" go vet ./...
run "lint" golangci-lint run ./...
run "unit and contract tests" go test -race -shuffle=on -count=1 -timeout 5m ./...
run "known vulnerabilities" govulncheck ./...

if [ "${#failed[@]}" -gt 0 ]; then
  printf 'failed in %s: %s\n' "$module" "$(IFS=,; echo "${failed[*]}")"
  exit 1
fi
echo "all Go checks passed: $module"
