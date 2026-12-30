#!/usr/bin/env bash
# Checks the images that build.sh made: they run without rights, know their health check, and the
# program inside starts and names the settings it misses. A program that people start themselves has no
# settings (contract k18.unit.v1).
# Usage: tools/containers/check.sh services/<kNN>-<unit>...
# Licence: AGPL-3.0-only
set -euo pipefail

root="$(cd "$(dirname "$0")/../.." && pwd)"
tag="${IMAGE_TAG:-$(git -C "$root" rev-parse --short=12 HEAD)}"
failed=0

problem() {
  echo "::error::$image: $1"
  failed=1
}

for unit in "$@"; do
  image="mycelvion/$(basename "$unit"):$tag"
  user=$(docker image inspect --format '{{.Config.User}}' "$image")
  [ "$user" = "65532:65532" ] || problem "runs as \"$user\" and not as 65532:65532"
  if [ "$(jq '.standalone == true' "$root/$unit/unit.json")" = true ]; then
    # People start this program themselves; without anything to do it says how, and does not succeed.
    if output=$(docker run --rm --network none --read-only "$image" 2>&1) || [ -z "$output" ]; then
      problem "does not say what it needs: $output"
    fi
    echo "checked $image, $(docker image inspect --format '{{.Size}}' "$image") bytes"
    continue
  fi
  health=$(docker image inspect --format '{{json .Config.Healthcheck.Test}}' "$image")
  [ "$health" = '["CMD","/unit","-health"]' ] || problem "has another health check: $health"
  if output=$(docker run --rm --network none --read-only --cap-drop ALL \
    --security-opt no-new-privileges "$image" 2>&1); then
    problem "starts without any setting"
  elif ! grep -Eq "MYCELVION_K[0-9]{2}_[A-Z0-9_]+ is not set" <<<"$output"; then
    problem "does not say which settings it misses: $output"
  fi
  echo "checked $image, $(docker image inspect --format '{{.Size}}' "$image") bytes"
done
exit "$failed"
