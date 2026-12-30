#!/usr/bin/env bash
# Builds the desktop apps from the files as they are now: an AppImage for Linux, and
# an installer and a zip for Windows, all for 64-bit Intel/AMD.
#
#   tools/desktop.sh <folder for them> [linux|windows]
#
# It needs Go, and Podman or Docker. The first time takes a while and 8 GB in
# desktop/.build. For Windows it downloads Microsoft's C runtime and SDK, under
# Microsoft's licence for them.
set -euo pipefail
mkdir -p "${1:?say which folder to put them in}"
out=$(realpath "$1")
cd "$(dirname "$0")/.."
systems=${2:-linux windows}
version=$(sed -n 's/^const version = "\(.*\)"$/\1/p' main.go)
container=$(command -v podman || command -v docker)

build() {
  local system=$1 arch ending='' work=$PWD/desktop/.build/$1
  arch=x86_64-unknown-linux-gnu
  [ "$system" = linux ] || { arch=x86_64-pc-windows-msvc; ending=.exe; }
  mkdir -p "$work/cache" "$work/app/binaries"
  # A copy, so that both can be built at once.
  (cd desktop && cp -a build.rs build.sh Cargo.* icons package*.json rust-toolchain.toml src tauri.conf.json "$work/app/")
  CGO_ENABLED=0 GOOS=$system GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o "$work/app/binaries/opensim-terrain-$arch$ending" .
  "$container" build -q -t "localhost/opensim-terrain-desktop-$system" --target "$system" -f desktop/Containerfile desktop/icons > /dev/null
  "$container" run --rm --security-opt label=disable -v "$work/app:/app" -v "$work/cache:/cache" -v "$out:/out" \
    "localhost/opensim-terrain-desktop-$system" bash build.sh "$system" "$version" > "$work/log.txt" 2>&1 ||
    { tail -40 "$work/log.txt" >&2; echo "the $system app wasn't built; all of the log is $work/log.txt" >&2; return 1; }
  echo "built the $system app"
}

bad=0 jobs=()
for system in $systems; do build "$system" & jobs+=($!); done
for job in "${jobs[@]}"; do wait "$job" || bad=1; done
exit $bad
