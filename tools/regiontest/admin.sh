#!/usr/bin/env bash
# Sends terrain to a real, throwaway OpenSim region through remote admin, fetches
# it, and puts backups back, through a shared folder and through a link.
#
#   OPENSIM_BIN=/path/to/opensim/bin tools/regiontest/admin.sh
#
# The simulator and the test run in one container with no network. OPENSIM_BIN and
# OPENSIM_IMAGE are as in run.sh.
set -euo pipefail
: "${OPENSIM_BIN:?set OPENSIM_BIN to the bin folder of an OpenSim release}"
here=$(cd "$(dirname "$0")" && pwd)
engine=${CONTAINER_ENGINE:-$(command -v podman || command -v docker)}
if [ -z "${OPENSIM_IMAGE:-}" ]; then
  OPENSIM_IMAGE=opensim-regiontest
  "$engine" build -q -t "$OPENSIM_IMAGE" "$here" > /dev/null
fi
work=$(mktemp -d "${TMPDIR:-/tmp}/regiontest.XXXXXX")
trap 'rm -rf "$work"' EXIT
cp -r "$OPENSIM_BIN" "$work/bin"
chmod -R u+rwX "$work"
mkdir "$work/bin/admincfg"
(cd "$here/../.." && CGO_ENABLED=0 go test -c -o "$work/bin/admincfg/check" ./internal/server)
cat > "$work/bin/Regions/Regions.ini" <<INI
[Test]
RegionUUID = 11111111-2222-3333-4444-555555555555
Location = 1000,1000
SizeX = 512
SizeY = 512
InternalAddress = 127.0.0.1
InternalPort = 9100
AllowAlternatePorts = False
ExternalHostName = 127.0.0.1
INI
cat > "$work/bin/admincfg/test.ini" <<INI
[Architecture]
Include-Architecture = "config-include/Standalone.ini"
[RemoteAdmin]
enabled = true
access_password = "sesame & more"
enabled_methods = admin_get_opensim_version|admin_get_agent_count|admin_load_heightmap|admin_save_heightmap
[Estates]
DefaultEstateName = Test
DefaultEstateOwnerName = Test Owner
DefaultEstateOwnerUUID = 00000000-0000-0000-0000-0000000000a1
DefaultEstateOwnerEMail = test@example.invalid
DefaultEstateOwnerPassword = test
INI
timeout 150 "$engine" run --rm --init --network none --memory 6g --entrypoint bash -v "$work/bin:/sim:Z" -w /sim "$OPENSIM_IMAGE" -c '
  sleep 140 | dotnet OpenSim.dll -console=basic -inifile=OpenSim.ini -inidirectory=admincfg > log 2>&1 &
  for i in $(seq 300); do grep -q "INITIALIZATION COMPLETE FOR Test" log && break; sleep 0.2; done
  OPENSIM_ADDRESS=http://127.0.0.1:9000 admincfg/check -test.v -test.run TestRealSimulator'
