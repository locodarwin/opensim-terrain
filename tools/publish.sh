#!/usr/bin/env bash
# Builds the container image for 64-bit Intel/AMD and ARM machines from the last
# commit, and publishes it under its version and as "latest".
#
#   tools/publish.sh registry.example/owner/opensim-terrain
#   tools/publish.sh --check        builds both and runs this machine's, no more
#
# It needs Podman, and "podman login" for the registry first.
set -euo pipefail
name=${1:?say where to publish, such as registry.example/owner/opensim-terrain, or --check}
cd "$(dirname "$0")/.."
version=$(sed -n 's/^const version = "\(.*\)"$/\1/p' main.go)
commit=$(git rev-parse HEAD)
if [ "$name" != --check ] && [ -n "$(git status --porcelain)" ]; then
  echo "commit your changes first: the image is made from the last commit" >&2
  exit 1
fi
work=$(mktemp -d "${TMPDIR:-/tmp}/opensim-terrain.XXXXXX")
trap 'rm -rf "$work"' EXIT
git archive HEAD | tar -x -C "$work" # so that the app knows its commit
list=localhost/opensim-terrain:$version-$$
podman manifest create "$list" > /dev/null
trap 'rm -rf "$work"; podman manifest rm "$list" > /dev/null' EXIT
for arch in amd64 arm64; do
  podman build -q --platform "linux/$arch" --manifest "$list" \
    --label "org.opencontainers.image.version=$version" --label "org.opencontainers.image.revision=$commit" "$work" > /dev/null
  echo "built linux/$arch"
done
if [ "$name" = --check ]; then
  podman run --rm --network none "$list" -version
  exit
fi
for tag in "$version" latest; do
  podman manifest push --all "$list" "docker://$name:$tag"
  echo "published $name:$tag"
done
