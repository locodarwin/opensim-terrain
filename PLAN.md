# Project plan

A self-hosted web app for making OpenSim terrain. Open it in a browser, generate
a map, sculpt it in a live 3D view, and download a file that loads straight into
a region. Upload an existing map to carry on editing it.

Items marked **(added)** were not in the original request. They are proposals
and can be cut.

## What OpenSim accepts

Read from the OpenSim source (`master`, commit `48a3e2ae`, 24 December 2026).

| Rule | Value |
| --- | --- |
| Region size | Square, in multiples of 256 m, from 256 to 4096. That is 16 sizes. |
| Resolution | One height per metre, so a 4096 region has 16.8 million heights. |
| Non-square regions | Forced down to a square of the shorter side. |
| Load command | `terrain load <file>`. The file must match the region size exactly or it is rejected. |
| Water level | 20 m by default, set per region. |
| Terrain height constants | -100 m to 4000 m. The file loaders do not enforce them, so the app should. |

| Format | Precision | Use |
| --- | --- | --- |
| `.r32` | Exact 32-bit heights | **Default download.** 256 KiB at 256, 64 MiB at 4096. |
| `.ter` (Terragen) | 16-bit, scaled to the map's range | Exchange with other terrain tools. |
| `.raw` (LL RAW) | Uneven steps, no heights below 0 | Compatibility with Second Life tools. |
| `.png` | OpenSim reads 8 bits: 0 to 127.5 m in 0.5 m steps | Not good enough as a region file. |

`.r32` has no header and stores the south row first; image formats store the
north row first. Getting this wrong gives a mirrored region, so it gets its own
test.

## Design

- **Server: Go.** Owns generators, whole-map filters, file formats and saved
  maps. Generation uses all CPU cores.
- **View: Three.js on WebGL2, in the browser.** The heightmap goes to the
  graphics card as a texture, drawn as tiles that lose detail with distance.
  A plain mesh would be too heavy at 4096.
- **Brushes run in the browser**, so strokes show immediately. When a stroke
  ends, only the changed tiles go to the server, which saves them and records
  an undo step.
- **One binary.** The web files, including a pinned copy of Three.js, are
  embedded in it. `go build` is the only build step: no Node, no C compiler, no
  outside downloads when the app runs.
- **Container.** A small image from the same source, with one volume for maps.
- **Storage.** One folder per map holding its heights, settings and undo
  history. No database.

Width and height are stored separately inside the app, so non-square maps are a
small change if OpenSim ever allows them.

## Milestones

Each one ends with something usable.

| | Milestone | What it adds |
| --- | --- | --- |
| M01 | Generate, view, download | **Built.** All 16 sizes, four generators, the 3D view, `.r32` |
| M02 | Saving and the library | **Built.** Autosave, thumbnails, trash, search, tags, notes, snapshots, project files |
| M03 | Files in and out | **Built.** `.r32`, `.raw`, `.ter`, images and TIFF both ways, fitting and turning uploads |
| M04 | Sculpting | **Built.** Raise, lower, smooth, flatten, roughen, limits, snapping, lasting undo |
| M05 | More brushes | **Built.** Ramp, erode, terrace, clone, restore, stamps, comparing snapshots |
| M06 | Areas and generator control | **Built.** Selections, protected areas, presets, a gallery of seeds, height curve |
| M07 | More landforms | **Built.** Archipelago, canyons, mesas, volcano, dunes, coastline, lagoon, valley, sketch to terrain |
| M08 | Natural processes | **Built.** Rain erosion, rivers, beaches, terraces |
| M09 | Paths, water and building areas | **Built.** Layers, roads, rivers, channels, lakes, harbours, building pads, ridges, valleys, cliffs |
| M10 | Bigger exchanges | **Built.** OAR archives, real-world elevation, 3D models, map pictures |
| M11 | Whole-map tools | **Built.** Move, copy and turn areas; restretch, smooth, flip, resize and combine maps; lower the edges into the sea |
| M12 | Measuring and reading a map | **Built.** Readout under the pointer, top-down view, mini-map, profiles, contours, grids, steepness and height colours |
| M13 | Seeing it as in-world | **Built.** Walk and fly, ground textures, sun, shadows, water, neighbours, trees and an avatar for scale |
| M14 | Easier to use | **Built.** Folding panel, light and dark, help, progress and cancel, touch, a guided tour, version number |
| M15 | Several regions | **Built.** Checks before download, splitting a large map, matching and editing neighbours |
| M16 | Connected to a grid | **Built.** Send to and fetch from running regions, with backups and a list of regions |
| M17 | Sharing it | Accounts and a documented web API: **built.** The container image is on GitHub with each release |
| M18 | Desktop apps | **Built.** An installer and a portable copy for Windows, and an AppImage for Linux |

How they were checked:

- Files load into real OpenSim 0.9.3.0 regions the right way round. `.r32` comes
  back from `terrain save` identical; `.ter` and `.raw` within their precision.
- An archive saved by a real region is read back, and a real region uses the map
  picture as its tile. Models open in other software, and printable ones are closed.
- Elevation files from three public sources (SRTM, Copernicus and USGS) are read.
- TIFF and PNG reading is tested against files written by other programs.
- The AppImage runs on Fedora 44 and Ubuntu 26.04 without WebKit installed, and turns a
  4096 map at 60 frames a second. The Windows app installs, saves files and closes under
  Wine, which can't show its 3D view. It has not been tried on Windows itself yet.
- Sculpting holds 60 frames a second at 4096 with brushes up to 512 m on an AMD
  Radeon 8060S. Smoothing, eroding and long ramps with the largest brush, 1024 m,
  drop to 15 to 30.

## Gaps filled with a default

The first and fourth were confirmed on 24 December 2026.

| Question | Default |
| --- | --- |
| Who uses it? | One person or a trusted group. Accounts are there for those who want them; without any, everyone shares the maps. |
| How is it protected? | Listens on this machine only unless told otherwise. Optional shared password. HTTPS comes from a reverse proxy. |
| Where do maps live? | On the server, in one data folder that is easy to back up. |
| What happens to edits when regenerating? | They stay on top of the new ground unless you say otherwise. Hand edits are kept as height added or taken away. |
| Can a map be repeated? | Yes. The seed and settings are saved with it, and the same app version gives the same map. |
| Two tabs on one map? | The older tab is told to reload instead of overwriting newer work. |
| Which browsers? | Current Chrome, Edge, Firefox and Safari, on a computer or a tablet. It also opens on a phone, where the panel covers part of the view. |
| Bad or huge uploads? | Size and dimensions are checked before the file is decoded. |
| Licence? | MIT. |

## Main risks

1. **Speed at 4096.** Checked in M01 for viewing and in M04 for sculpting. Older
   or built-in graphics cards have not been tried.
2. **Mirrored or shifted maps.** Tested with a lopsided map loaded into a real
   region, not only by reading back the app's own files.
3. **Erosion preview.** Erosion looks different at low resolution, so its quick
   preview will be approximate.
