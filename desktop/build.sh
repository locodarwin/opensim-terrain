#!/bin/bash
# Builds one system's app inside desktop/Containerfile, for tools/desktop.sh.
set -euo pipefail
system=${1:?linux or windows} version=${2:?the version}
number="{\"version\":\"$version\"}"
command -v cargo > /dev/null || rustup-init -y -q --profile minimal --default-toolchain none --no-modify-path > /dev/null
rustup -q toolchain install > /dev/null
npm ci --silent --no-audit --no-fund
rm -rf /cache/target/release/bundle /cache/target/*/release/bundle

if [ "$system" = linux ]; then
  cargo test -q --locked
  # linuxdeploy's own strip is too old for some libraries.
  APPIMAGE_EXTRACT_AND_RUN=1 NO_STRIP=1 npx tauri build --bundles appimage --config "$number" -- --locked
  mv /cache/target/release/bundle/appimage/*.AppImage "/out/opensim-terrain-$version-x86_64.AppImage"
  exit
fi

target=x86_64-pc-windows-msvc
rustup -q target add "$target"
XWIN_ACCEPT_LICENSE=1 npx tauri build --runner cargo-xwin --target "$target" --bundles nsis --config "$number" -- --locked
built=/cache/target/$target/release
[[ $(file -b "$built/opensim-terrain-desktop.exe") == PE32+*GUI*x86-64* ]] # a window, not a console
mv "$built"/bundle/nsis/*-setup.exe "/out/opensim-terrain-$version-windows-setup.exe"
# The same two programs, to run without installing.
folder=$(mktemp -d)
mkdir "$folder/OpenSim Terrain"
cp "$built/opensim-terrain-desktop.exe" "$folder/OpenSim Terrain/OpenSim Terrain.exe"
cp "$built/opensim-terrain.exe" "$folder/OpenSim Terrain/"
rm -f "/out/opensim-terrain-$version-windows-portable.zip"
(cd "$folder" && zip -qr "/out/opensim-terrain-$version-windows-portable.zip" .)
