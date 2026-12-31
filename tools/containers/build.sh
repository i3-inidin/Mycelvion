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

# A service with a Dockerfile of its own (guideline 1.2) has the bases of all others of its language, and
# builds the files of a web application with the tools of the checks. It takes nothing from any other image.
same_tools() {
  local file="$1" shared="$2" node bases stages image stage manager
  node="node:$(cat .nvmrc)-"
  bases=$(sed -n 's/^FROM \([^ ]*\).*/\1/p' "$shared")
  while read -r image; do
    if ! grep -qF "FROM $image" "$file"; then
      echo "::error::$file does not use $image, as $shared does"
      exit 1
    fi
  done <<<"$bases"
  while read -r _ image _; do
    if ! [[ "$image" =~ ^[^@]+@sha256:[0-9a-f]{64}$ ]]; then
      echo "::error::$file names $image without a digest"
      exit 1
    fi
    if [[ "$image" != "$node"* ]] && ! grep -qxF "$image" <<<"$bases"; then
      echo "::error::$file uses $image, which is neither in $shared nor the Node.js of .nvmrc"
      exit 1
    fi
  done < <(grep -iE '^[[:space:]]*FROM[[:space:]]' "$file")
  stages=$(sed -nE 's/^[[:space:]]*FROM[[:space:]].*[[:space:]]AS[[:space:]]+([^[:space:]]+).*/\1/Ip' "$file")
  while read -r stage; do
    if ! grep -qxF "$stage" <<<"$stages"; then
      echo "::error::$file takes files from $stage, which is none of its stages"
      exit 1
    fi
  done < <(grep -v '^[[:space:]]*#' "$file" | grep -oE '\bfrom=[^ ,]+' | cut -d = -f 2)
  manager=$(sed -n 's/^  PNPM_VERSION: //p' .github/workflows/units.yml)
  if grep -q '/pnpm/releases/' "$file" && ! grep -qF "/pnpm/releases/download/v$manager/" "$file"; then
    echo "::error::$file does not use pnpm $manager, as units.yml does"
    exit 1
  fi
}

metadata=()
if [ -n "${BUILD_METADATA:-}" ]; then
  mkdir -p "$BUILD_METADATA"
  export BUILDX_METADATA_PROVENANCE=max
fi

for unit in "$@"; do
  name="mycelvion/$(basename "$unit"):$tag"
  if [ -f "$unit/go.mod" ]; then
    file=tools/containers/go.Dockerfile
  elif [ -f "$unit/Cargo.toml" ]; then
    file=tools/containers/rust.Dockerfile
  else
    echo "::error::$unit is in a language that has no shared Dockerfile"
    exit 1
  fi
  if [ -f "$unit/Dockerfile" ]; then
    same_tools "$unit/Dockerfile" "$file"
    file="$unit/Dockerfile"
  fi
  [ -z "${BUILD_METADATA:-}" ] || metadata=(--metadata-file "$BUILD_METADATA/$(basename "$unit").json")
  echo "::group::build $name"
  docker build "${metadata[@]}" \
    --file "$file" --build-arg "UNIT=$unit" --build-arg "VERSION=$tag" --tag "$name" .
  echo "::endgroup::"
done
