#!/usr/bin/env bash
# Lints the OpenAPI and AsyncAPI contracts with Spectral and the repository ruleset (guideline 5.5).
# OpenAPI files are bundled first, because some keep path items in separate files.
# Usage: tools/lint-contracts.sh   Needs Node.js (npx). Exit code 1 on any error.
# Licence: AGPL-3.0-only
set -euo pipefail

cd "$(git rev-parse --show-toplevel)"
readonly redocly="@redocly/cli@2.94.0"
readonly spectral="@stoplight/spectral-cli@6.17.1"
export REDOCLY_TELEMETRY=off REDOCLY_SUPPRESS_UPDATE_NOTICE=true

bundle=$(mktemp -d)
trap 'rm -rf "$bundle"' EXIT
for file in contracts/*.openapi.yaml; do
  npx --yes "$redocly" bundle "$file" --output "$bundle/$(basename "$file")" >/dev/null
done

npx --yes "$spectral" lint --ruleset .spectral.yaml --fail-severity error --format text \
  "$bundle"/*.openapi.yaml contracts/*.asyncapi.yaml
