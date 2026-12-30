#!/bin/bash
# Draws the app's icons from icon.svg. Run it after changing that, and commit them.
set -euo pipefail
cd "$(dirname "$0")"
container=$(command -v podman || command -v docker)
"$container" build -q -t localhost/opensim-terrain-desktop-linux --target linux -f Containerfile icons > /dev/null
"$container" run --rm -i --security-opt label=disable -v "$PWD:/app" localhost/opensim-terrain-desktop-linux bash -e << 'DRAW'
work=$(mktemp -d)
draw() { rsvg-convert -w "$1" -h "$1" icon.svg -o "$work/one.png" && convert "$work/one.png" -strip "PNG32:$2"; }
draw 32 icons/32x32.png
draw 128 icons/128x128.png
draw 256 icons/128x128@2x.png
for size in 256 64 48 32 24 16; do draw $size "$work/$size.png"; done
convert "$work"/{256,64,48,32,24,16}.png icons/icon.ico
DRAW
