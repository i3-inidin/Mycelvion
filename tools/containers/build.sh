#!/usr/bin/env bash
# Builds the container images of services with the shared Dockerfile of their language
# (guideline 1.2). An image is called mycelvion/<service>:<tag>; the tag is the commit unless
# IMAGE_TAG names another one. With BUILD_METADATA=<directory>, every build writes its digest and
# what it was made from to <directory>/<service>.json.
# Usage: tools/containers/build.sh services/<kNN>-<unit>...
# Licence: AGPL-3.0-only
set -euo pipefail

root="$(cd "$(dirname "$0")/../.." && pwd)"
cd "$root"
tag="${IMAGE_TAG:-$(git rev-parse --short=12 HEAD)}"

# The compiler in the image and the one of the checks are the same (guideline 5.4).
if ! grep -q "^FROM golang:$(cat .go-version)-" tools/containers/go.Dockerfile; then
  echo "::error::go.Dockerfile does not use Go $(cat .go-version)"
  exit 1
fi

metadata=()
if [ -n "${BUILD_METADATA:-}" ]; then
  mkdir -p "$BUILD_METADATA"
  export BUILDX_METADATA_PROVENANCE=max
fi

for unit in "$@"; do
  name="mycelvion/$(basename "$unit"):$tag"
  if [ -f "$unit/Dockerfile" ]; then
    file="$unit/Dockerfile"
  elif [ -f "$unit/go.mod" ]; then
    file=tools/containers/go.Dockerfile
  else
    echo "::error::$unit has no Dockerfile and its language has no shared one"
    exit 1
  fi
  [ -z "${BUILD_METADATA:-}" ] || metadata=(--metadata-file "$BUILD_METADATA/$(basename "$unit").json")
  echo "::group::build $name"
  docker build "${metadata[@]}" \
    --file "$file" --build-arg "UNIT=$unit" --build-arg "VERSION=$tag" --tag "$name" .
  echo "::endgroup::"
done
