# opensim-terrain

An app for making OpenSim terrain, on your own server or as a desktop app for Windows
and Linux. Generate a map or import one, look around it in 3D, and download a file that
loads straight into a region.

- Twelve kinds of terrain, from hills and mountains to archipelagos, lagoons,
  coasts, volcanoes, canyons, mesas, dunes and valleys, at every region size
  OpenSim supports: 256 to 4096 m, in steps of 256.
- Rain erosion, rivers, beaches and terraces over a whole map or part of it, seen
  before you use them.
- Whole-map tools: raise or restretch the heights, smooth, roughen, sink the edges
  into the sea, turn, mirror, change the region size, and combine two maps.
- Copy, move, turn and scale a piece of ground, on one map or from one to another.
- Roads, rivers, channels, lakes, harbours, building pads, ridges, valleys and
  cliffs drawn on the ground, which you can move and change at any time.
- Layers: the ground, hand edits, drawings and tools are kept apart, so new terrain
  can go under what you have built. Hide, reorder or delete any of them.
- Ways to read a map: a top-down view, a mini-map, contour lines, grids for regions,
  patches and parcels, colours by height or steepness, ground that is too steep
  marked, figures for the whole map, saved views, and a measuring line with the
  ground seen from the side.
- Works with a mouse or with fingers, in light or dark, with a panel that folds
  away or is as wide as you like, a help page and a short tour. Slow work shows how far it is and can be
  stopped.
- Ways to see it as it will be in-world: walk or fly over it at an avatar's height
  and speed, the time of day, shadows, water with waves and reflections, open sea
  or more land past the edge, and trees, houses and a person for scale. The ground
  can show the four textures of a region, or your own, blended by height as viewers
  do it, with the numbers and console commands to set your region up the same way.
- A sketch pad: paint roughly where sea, land, hills and peaks go, and it fills in
  the detail.
- Presets, your own too, a page of nine seeds to pick from, a height curve, and
  sliding the land about to choose which part you get.
- Brushes to raise, lower, smooth, flatten, roughen, erode and terrace the ground,
  lay ramps, copy ground from elsewhere on the map and paint back an earlier
  version. Undo survives closing the page.
- Stamps: a hill, crater, mesa or volcano, or your own from an image or a piece
  of a map.
- Select part of a map by shape, height or steepness, to sculpt or generate only
  there, and protect ground that nothing should change.
- A library of saved maps with notes, tags, snapshots and a 30-day trash. Two
  versions of a map can be compared, with the changes in colour.
- Imports `.r32`, `.raw`, `.r16`, `.ter`, `.png`, `.jpg` and `.tif`, including
  32-bit elevation files, and fits them to a region.
- Divides a large map into several regions, as a ZIP with a load command for each.
  Neighbouring regions can be edited side by side as one landscape, and the edge of
  a map can be matched to the region next to it.
- Checks a map for spikes, sheer drops and heights out of range before you use it.
- Sends maps to regions that are running and fetches their terrain, with a backup
  before anything is replaced.
- Takes the terrain of any region out of an `.oar` archive.
- Turns real places into regions: open a GeoTIFF or `.hgt` elevation file, drag a
  square over the part you want and choose its scale.
- Exports `.r32`, `.ter`, `.raw`, 16-bit `.png` and 32-bit `.tif`, a map picture to
  use as the region's map tile, and 3D models for Blender (`.glb`) or printing (`.stl`).

- Works for one person or a group: one password, or accounts that each have maps of
  their own.
- A documented [web API](web/api.html) for scripts.

[PLAN.md](PLAN.md) says what comes next.

## The desktop app

[Releases](https://github.com/locodarwin/opensim-terrain/releases) from 0.19.0 on have
it for 64-bit Intel and AMD computers:

- **Windows 10 and 11:** `opensim-terrain-<version>-windows-setup.exe` installs it for
  you alone, without administrator rights. The `-portable.zip` runs without installing.
  Neither is signed, so Windows warns you the first time: choose "More info", then
  "Run anyway". Both use Microsoft's WebView2, which Windows 11 has and the installer
  adds where it is missing.
- **Linux:** make `opensim-terrain-<version>-x86_64.AppImage` executable and start it.
  It needs glibc 2.35 or newer, as in Ubuntu 22.04 or Fedora 36. If the window stays
  empty, which some graphics drivers cause, start it with
  `WEBKIT_DISABLE_DMABUF_RENDERER=1` set.

Your maps stay on your computer, in `%LOCALAPPDATA%\opensim-terrain-desktop` or
`~/.local/share/opensim-terrain-desktop`; `TERRAIN_DATA` can name another folder. They
are apart from those of a server you run, and "Export project" and Import take a map
from one to the other. Removing the app leaves them there. It doesn't update itself:
install a newer release over it.

Nothing else can connect to the app, so for scripts, other people or other devices, run
it as a server. It can send maps to regions on the same computer, or anywhere through
a folder that both reach.

## Run it as a server

With Go 1.26 or newer:

```sh
go build
./opensim-terrain
```

Or in a container, with Docker or Podman:

```sh
docker run --rm -p 127.0.0.1:8347:8347 -v terrain-maps:/data ghcr.io/locodarwin/opensim-terrain:latest
```

The image is for 64-bit Intel/AMD and ARM machines. Each release also has its own
tag, such as `:0.19.0`. To build the image yourself instead, run
`docker build -t opensim-terrain .`

With Docker Compose:

```yaml
services:
  opensim-terrain:
    image: ghcr.io/locodarwin/opensim-terrain:0.19.0 # change it to update
    restart: unless-stopped
    ports: ["127.0.0.1:8347:8347"]
    volumes: [terrain-maps:/data]
volumes:
  terrain-maps:
```

Then open http://127.0.0.1:8347/ in a current browser.

If it runs on another machine that you reach over SSH, forward the port from
your own computer first, then open the same address there:

```sh
ssh -L 8347:127.0.0.1:8347 <that machine>
```

| Setting | Meaning |
| --- | --- |
| `-addr` or `TERRAIN_ADDR` | Where to listen. Only this machine can connect by default (`127.0.0.1:8347`). Use `0.0.0.0:8347` to let others in. |
| `-data` or `TERRAIN_DATA` | The folder that maps are kept in. By default `~/.local/share/opensim-terrain`, or `%LOCALAPPDATA%\opensim-terrain` on Windows. In a container it is `/data`. |
| `-share` or `TERRAIN_SHARE` | A folder that your simulators can reach too, to exchange terrain with running regions. By default `share` in the data folder. |
| `TERRAIN_PASSWORD` | Ask visitors for this password. Any user name works. |

### Accounts

Without accounts, everyone who can reach the app shares the same maps. To give
people maps of their own, add an account for each:

```sh
opensim-terrain account add Ann        # prints a password, which Ann can change
opensim-terrain account list
opensim-terrain account password Ann   # makes a new one, if it is lost
opensim-terrain account remove Ann     # the maps stay in the data folder
```

From the first account on, everyone has to sign in and `TERRAIN_PASSWORD` isn't
used. The first account gets the maps that are there already. A running app
notices by itself. If the maps are in another folder than usual, say so with
`-data`, before `account`. In a container, use
`docker exec <container> /opensim-terrain account add Ann`.

People also have their own stamps, presets and simulators.

### Scripts

Everything the page does, scripts can do too. The app has the documentation at
`/api.html`, for example http://127.0.0.1:8347/api.html, with a link to it under Help.
With accounts, a script uses a key that you make in the library, under your name.

### Passwords

A password sent over plain HTTP can be read on the way, so put the app behind an
HTTPS proxy before using it outside a trusted network.

## Load a map into OpenSim

The desktop app always asks where to save a file. In Chrome and Edge, saving a file asks where to put it. Browsers allow that only
over `https`, or on the machine the app runs on. Otherwise the file goes to the
browser's download folder, unless its own settings say to ask.

Copy the `.r32` file to the machine that runs the region, then in the OpenSim
console:

```
change region <region name>
terrain load /path/to/mountains-1024-42.r32
```

The file has to be the same size as the region. Loading replaces the region's
terrain; `terrain save backup.r32` keeps the old one.

`.ter` and `.raw` load the same way. They are less exact, and the Files tab says
by how much. Images are for other tools: OpenSim reads them with only 256 levels.

## Send maps to running regions

The Regions tab can put a map in a region that is running, and fetch what is there.
It uses OpenSim's remote admin, which is off unless `OpenSim.ini` has:

```ini
[RemoteAdmin]
enabled = true
access_password = "choose one"
enabled_methods = admin_get_opensim_version|admin_get_agent_count|admin_load_heightmap|admin_save_heightmap
```

`access_ip_addresses` can limit it further, to the machine that this app is on.
Remote admin sends its password as plain text, so keep it inside a trusted network.

Terrain travels in one of two ways:

- **Through a folder** that the simulator and this app can both reach. Heights
  arrive exactly, the app reads them back to make sure, and it can fetch terrain.
  On one machine the app's own folder will do if the simulator is allowed to write
  there. Otherwise use a network folder and set `-share` to where this app sees it.
- **Through a link** to this app, where there is no such folder. Heights are rounded
  by a few millimetres. OpenSim has no way to send terrain back, so nothing can be
  fetched, and backups stay in the simulator's own folder. The link works without
  the app's password, for that one transfer.

What was in the region is backed up first, every time, and the last 20 backups of
each region can be put back. If a backup can't be made the region is left alone.

Anyone who can use this app can change the regions you add to it, so set
`TERRAIN_PASSWORD` or add accounts first.

## Back up your maps

Copy the data folder, with the app closed if it is the desktop app. Each map is a folder in it, with its heights as a plain
`.r32` file. Your own stamps and presets are
in it too, and so are your simulators with their remote admin passwords,
and `accounts.json`. "Export project" saves one map, with its notes and snapshots, as a
file that another copy of the app can import.

Only one copy of the app can use a data folder at a time.

## Develop

```sh
go test ./...
node --test web/test/*.test.mjs    # optional, needs Node
```

`tools/regiontest/run.sh` loads `.r32`, `.ter` and `.raw` files into real, throwaway OpenSim regions
and checks that OpenSim read them correctly. It needs Podman or Docker and an
unpacked OpenSim release:

```sh
OPENSIM_BIN=/path/to/opensim-0.9.3.0/bin tools/regiontest/run.sh map.r32
```

`tools/publish.sh` builds the container image for Intel/AMD and ARM machines and
publishes it where you say, or saves it as files for `docker load`.

`tools/desktop.sh <folder>` builds the desktop apps on Linux, in containers. They are
this program in a [Tauri](https://tauri.app) window.

`tools/regiontest/admin.sh` does the same for sending, fetching and backups.
`go run ./tools/fakesim` is a stand-in simulator for trying them without OpenSim.

| Path | What |
| --- | --- |
| `internal/terrain` | Heightmaps, noise, generators, tools and what is drawn |
| `internal/format` | Reading, writing and fitting other programs' files |
| `internal/store` | Saved maps, their layers and undo history |
| `internal/server` | The web server |
| `web` | The browser app, embedded in the program |
| `web/vendor` | Three.js |
| `desktop` | The desktop app's window |

## Licence

[MIT](LICENSE). It includes Three.js, which has [a licence of its own](web/vendor/three-LICENSE.txt), also MIT.
The AppImage also holds libraries from Ubuntu 22.04, such as WebKitGTK and GTK, which are
under the LGPL.
