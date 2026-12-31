#!/usr/bin/env bash
# Runs every Rust check of guideline 5.1 on one crate and reports all failures together.
# Outdated generated files, a missing lock file and unformatted code are fixed in place, so that CI
# can offer the difference as a patch; the check still fails.
# Usage: tools/ci/check-rust.sh <crate directory>
# Licence: AGPL-3.0-only
set -euo pipefail

root="$(cd "$(dirname "$0")/../.." && pwd)"
crate="$1"
cd "$crate"
failed=()

run() {
  local name="$1"
  shift
  echo "::group::$name"
  if "$@"; then
    echo "::endgroup::"
  else
    echo "::endgroup::"
    echo "::error::$crate: $name failed"
    failed+=("$name")
  fi
}

locked() {
  cargo metadata --locked --format-version 1 > /dev/null && return 0
  cargo generate-lockfile
  return 1
}

formatted() {
  cargo fmt --check && return 0
  cargo fmt
  return 1
}

run "generated files are current" "$root/tools/ci/check-generated.sh" "$crate"
run "lock file is current" locked
run "formatting" formatted
run "lint" cargo clippy --all-targets --all-features -- -D warnings -W clippy::pedantic
run "unit and contract tests" cargo test --all-features
run "licences, bans, sources and advisories" cargo deny --config "$root/tools/rust/deny.toml" check

if [ "${#failed[@]}" -gt 0 ]; then
  printf 'failed in %s: %s\n' "$crate" "$(IFS=,; echo "${failed[*]}")"
  exit 1
fi
echo "all Rust checks passed: $crate"
