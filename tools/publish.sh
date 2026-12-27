#!/usr/bin/env bash
# Builds the container image for 64-bit Intel/AMD and ARM machines from the last
# commit, and publishes it under its version and as "latest".
#
#   tools/publish.sh ghcr.io/locodarwin/opensim-terrain
#   tools/publish.sh --save folder  puts a file for each in a folder, for "docker load"
#   tools/publish.sh --check        builds both and runs this machine's, no more
#
# It needs Podman, and "podman login" for a registry first.
set -euo pipefail
name=${1:?say where to publish, such as registry.example/owner/opensim-terrain, or --save folder, or --check}
if [ "$name" = --save ]; then
  folder=$(realpath -e "${2:?say which folder}")
fi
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
  image=localhost/opensim-terrain:$version-$arch
  podman build -q --platform "linux/$arch" -t "$image" \
    --label "org.opencontainers.image.version=$version" --label "org.opencontainers.image.revision=$commit" "$work" > /dev/null
  podman manifest add "$list" "containers-storage:$image" > /dev/null
  echo "built linux/$arch"
done
if [ "$name" = --check ]; then
  podman run --rm --network none "$list" -version
  exit
fi
if [ "$name" = --save ]; then
  for arch in amd64 arm64; do
    file=$folder/opensim-terrain-$version-$arch.tar
    podman tag "localhost/opensim-terrain:$version-$arch" "docker.io/library/opensim-terrain:$version" # "opensim-terrain" to Docker
    podman save -q --format docker-archive -o "$work/image.tar" "docker.io/library/opensim-terrain:$version"
    mv "$work/image.tar" "$file"
    podman untag "docker.io/library/opensim-terrain:$version" "docker.io/library/opensim-terrain:$version"
    echo "saved $file"
  done
  exit
fi
# GitHub shows the image with the repository that this names.
podman manifest annotate --index --annotation "org.opencontainers.image.source=https://github.com/locodarwin/opensim-terrain" \
  --annotation "org.opencontainers.image.version=$version" --annotation "org.opencontainers.image.revision=$commit" "$list" > /dev/null
for tag in "$version" latest; do
  podman manifest push --all "$list" "docker://$name:$tag"
  echo "published $name:$tag"
done
