#!/usr/bin/env bash
# Loads .r32 files into real OpenSim regions and checks that OpenSim read them
# correctly: heights at lopsided points must match, and saving the region must
# give back an identical file.
#
#   tools/regiontest/run.sh map.r32 [more.r32 ...]
#
# Each map gets its own throwaway standalone OpenSim in a container with no
# network. OPENSIM_BIN is the bin folder of an unmodified OpenSim release and is
# only copied from. OPENSIM_IMAGE names an image with bash, .NET 8 and libgdiplus;
# without it, one is built from the Dockerfile here.
set -euo pipefail
: "${OPENSIM_BIN:?set OPENSIM_BIN to the bin folder of an OpenSim release}"
engine=${CONTAINER_ENGINE:-$(command -v podman || command -v docker)}
if [ -z "${OPENSIM_IMAGE:-}" ]; then
  OPENSIM_IMAGE=opensim-regiontest
  "$engine" build -q -t "$OPENSIM_IMAGE" "$(dirname "$0")" > /dev/null
fi
work=$(mktemp -d "${TMPDIR:-/tmp}/regiontest.XXXXXX")
trap 'rm -rf "$work"' EXIT

height() { # file size east north
  od -An -tf4 -j $((($4 * $2 + $3) * 4)) -N4 "$1" | tr -d ' '
}

check() {
  local map=$1 run=$work/$2 bytes size log a b
  bytes=$(stat -c %s "$map")
  size=$(awk -v n="$bytes" 'BEGIN { printf "%d", sqrt(n / 4) + 0.5 }')
  [ $((size * size * 4)) = "$bytes" ] || { echo "FAIL $map: not a square .r32 file"; return 1; }
  mkdir -p "$run/maps" "$run/cfg"
  cp -r "$OPENSIM_BIN" "$run/bin"
  cp "$map" "$run/maps/in.r32"
  chmod -R u+rwX "$run"
  cat > "$run/bin/Regions/Regions.ini" <<INI
[Test]
RegionUUID = 11111111-2222-3333-4444-555555555555
Location = 1000,1000
SizeX = $size
SizeY = $size
InternalAddress = 127.0.0.1
InternalPort = 9000
AllowAlternatePorts = False
ExternalHostName = 127.0.0.1
INI
  cat > "$run/cfg/test.ini" <<INI
[Architecture]
Include-Architecture = "config-include/Standalone.ini"
[Estates]
DefaultEstateName = Test
DefaultEstateOwnerName = Test Owner
DefaultEstateOwnerUUID = 00000000-0000-0000-0000-0000000000a1
DefaultEstateOwnerEMail = test@example.invalid
DefaultEstateOwnerPassword = test
INI
  log=$run/log
  : > "$log"
  a="$((size * 8 / 10)),$((size / 10))"
  b="$((size / 10)),$((size * 8 / 10))"
  await() { # text seconds
    for ((i = 0; i < $2 * 5; i++)); do
      grep -q "$1" "$log" && return 0
      [ -e "$run/ended" ] && return 1
      grep -q "Fatal error" "$log" && return 1
      sleep 0.2
    done
    return 1
  }
  {
    if await 'INITIALIZATION COMPLETE FOR Test' 60; then
      printf '%s\n' 'change region Test' 'terrain load /maps/in.r32' "terrain show $a" "terrain show $b" \
        'terrain save /maps/out.r32' 'terrain show 0,0'
      await 'Terrain height at <0, 0>' 60 || true
    fi
    echo quit
    sleep 1
  } | {
    timeout 150 "$engine" run -i --rm --network none --memory 6g --entrypoint bash \
      -v "$run/bin:/sim:Z" -v "$run/cfg:/cfg:Z" -v "$run/maps:/maps:Z" -w /sim "$OPENSIM_IMAGE" \
      -c 'exec dotnet OpenSim.dll -console=basic -inifile=OpenSim.ini -inidirectory=/cfg' > "$log" 2>&1 || true
    touch "$run/ended"
  }
  local ok=1 point east north want got
  for point in "$a" "$b"; do
    east=${point%,*} north=${point#*,}
    want=$(height "$map" "$size" "$east" "$north")
    got=$(sed -n "s/.*Terrain height at <$east, $north> is //p" "$log" | tr -d '\r')
    awk -v a="$want" -v b="${got:-nan}" 'BEGIN { d = a - b; exit !(b != "nan" && d < 0.001 && d > -0.001) }' ||
      { echo "  $map: $east east, $north north should be $want, OpenSim says ${got:-nothing}"; ok=0; }
  done
  cmp -s "$map" "$run/maps/out.r32" || { echo "  $map: saved heights differ"; ok=0; }
  if [ $ok = 1 ]; then echo "PASS $map ($size x $size)"; return 0; fi
  echo "FAIL $map"; grep -iE 'unable|fatal|error' "$log" | tail -5 | cut -c1-300
  return 1
}

pids=() failed=0 n=0
for map in "$@"; do
  n=$((n + 1))
  check "$map" $n &
  pids+=($!)
done
[ $n -gt 0 ] || { sed -n '2,11p' "$0"; exit 2; }
for pid in "${pids[@]}"; do wait "$pid" || failed=1; done
exit $failed
