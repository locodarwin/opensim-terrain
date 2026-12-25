#!/usr/bin/env bash
# Loads terrain files into real OpenSim regions and checks that OpenSim read them
# correctly: heights at lopsided points must match, and saving the region must
# give back an identical file.
#
#   tools/regiontest/run.sh map.r32 [map.ter map.raw ...]
#
# A .ter or .raw file is compared with the .r32 file of the same name beside it,
# allowing for the precision its format loses.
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
  local file=$1 map=${1%.*}.r32 ext=${1##*.} run=$work/$2 bytes size log a b near
  case $ext in r32) near=0.001 ;; ter) near=0.01 ;; raw) near=0.6 ;; *) echo "FAIL $file: unknown kind"; return 1 ;; esac
  bytes=$(stat -c %s "$map")
  size=$(awk -v n="$bytes" 'BEGIN { printf "%d", sqrt(n / 4) + 0.5 }')
  [ $((size * size * 4)) = "$bytes" ] || { echo "FAIL $map: not a square .r32 file"; return 1; }
  mkdir -p "$run/maps" "$run/cfg"
  cp -r "$OPENSIM_BIN" "$run/bin"
  cp "$file" "$run/maps/in.$ext"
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
      printf '%s\n' 'change region Test' "terrain load /maps/in.$ext" "terrain show $a" "terrain show $b" \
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
    awk -v a="$want" -v b="${got:-nan}" -v near=$near 'BEGIN { d = a - b; exit !(b != "nan" && d < near && d > -near) }' ||
      { echo "  $file: $east east, $north north should be $want, OpenSim says ${got:-nothing}"; ok=0; }
  done
  if [ "$ext" = r32 ]; then
    cmp -s "$map" "$run/maps/out.r32" || { echo "  $file: saved heights differ"; ok=0; }
  else
    paste <(od -An -v -w4 -tf4 "$map") <(od -An -v -w4 -tf4 "$run/maps/out.r32") |
      awk -v near=$near 'NF != 2 || $1 - $2 > near || $2 - $1 > near { exit 1 }' ||
      { echo "  $file: saved heights differ by more than $near m"; ok=0; }
  fi
  if [ $ok = 1 ]; then echo "PASS $file ($size x $size)"; return 0; fi
  echo "FAIL $file"; grep -iE 'unable|fatal|error' "$log" | tail -5 | cut -c1-300
  return 1
}

pids=() failed=0 n=0
for map in "$@"; do
  n=$((n + 1))
  check "$map" $n &
  pids+=($!)
done
[ $n -gt 0 ] || { sed -n '2,14p' "$0"; exit 2; }
for pid in "${pids[@]}"; do wait "$pid" || failed=1; done
exit $failed
