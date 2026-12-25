# opensim-terrain

A self-hosted web app for making OpenSim terrain. Generate a map, look around it
in 3D, and download a file that loads straight into a region.

It makes hills, mountains, islands and flat ground at every region size OpenSim
supports: 256 to 4096 m, in steps of 256. Uploading, saving and editing maps come
next; see [PLAN.md](PLAN.md).

## Run it

With Go 1.26 or newer:

```sh
go build
./opensim-terrain
```

Or in a container, with Docker or Podman:

```sh
docker build -t opensim-terrain .
docker run --rm -p 127.0.0.1:8347:8347 opensim-terrain
```

Then open http://127.0.0.1:8347/ in a current desktop browser.

If it runs on another machine that you reach over SSH, forward the port from
your own computer first, then open the same address there:

```sh
ssh -L 8347:127.0.0.1:8347 <that machine>
```

| Setting | Meaning |
| --- | --- |
| `-addr` or `TERRAIN_ADDR` | Where to listen. Only this machine can connect by default (`127.0.0.1:8347`). Use `0.0.0.0:8347` to let others in. |
| `TERRAIN_PASSWORD` | Ask visitors for this password. Any user name works. |

A password sent over plain HTTP can be read on the way, so put the app behind an
HTTPS proxy before using it outside a trusted network.

## Load a map into OpenSim

Copy the `.r32` file to the machine that runs the region, then in the OpenSim
console:

```
change region <region name>
terrain load /path/to/mountains-1024-42.r32
```

The file has to be the same size as the region. Loading replaces the region's
terrain; `terrain save backup.r32` keeps the old one.

The settings, including the seed, are in the page's address. Bookmark it to get
the same map again from the same version of the app.

## Develop

```sh
go test ./...
node --test web/test/tiles.test.mjs    # optional, needs Node
```

`tools/regiontest/run.sh` loads `.r32` files into real, throwaway OpenSim regions
and checks that OpenSim read them correctly. It needs Podman or Docker and an
unpacked OpenSim release:

```sh
OPENSIM_BIN=/path/to/opensim-0.9.3.0/bin tools/regiontest/run.sh map.r32
```

| Path | What |
| --- | --- |
| `internal/terrain` | Heightmaps, noise, generators and file formats |
| `internal/server` | The web server |
| `web` | The browser app, embedded in the program |
| `web/vendor` | Three.js |
