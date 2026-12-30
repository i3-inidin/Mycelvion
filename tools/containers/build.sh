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

# The compiler in an image and the one of the checks are the same (guideline 5.4).
same_compiler() {
  local file="tools/containers/$1" compiler="$2"
  if ! grep -q "^FROM $compiler-" "$file"; then
    echo "::error::$file does not use $compiler"
    exit 1
  fi
}
same_compiler go.Dockerfile "golang:$(cat .go-version)"
same_compiler rust.Dockerfile "rust:$(sed -n 's/^channel = "\(.*\)"$/\1/p' rust-toolchain.toml)"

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
  elif [ -f "$unit/Cargo.toml" ]; then
    file=tools/containers/rust.Dockerfile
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
