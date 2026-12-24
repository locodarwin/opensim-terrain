#!/bin/sh
# Leaves only what a test machine needs: a program for each system and a starter.
set -eu
export CGO_ENABLED=0
PATH=$PATH:/usr/local/go/bin
mkdir -p out
GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o out/opensim-terrain . &
GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o out/opensim-terrain.exe . &
wait
test -s out/opensim-terrain && test -s out/opensim-terrain.exe
cat > out/run.py <<'PY'
import os, subprocess, sys
name = "opensim-terrain.exe" if os.name == "nt" else "opensim-terrain"
try:
    sys.exit(subprocess.call([os.path.join(os.path.dirname(os.path.abspath(__file__)), name), *sys.argv[1:]]))
except KeyboardInterrupt:
    pass
PY
find . -mindepth 1 -maxdepth 1 ! -name out -exec rm -rf {} +
mv out/* . && rmdir out
