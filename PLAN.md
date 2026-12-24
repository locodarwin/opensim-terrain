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
- **Container.** A small image from the same source. It gets one data volume when
  milestone 2 adds saved maps.
- **Storage.** One folder per map holding its heights, settings and undo
  history. No database.

Width and height are stored separately inside the app, so non-square maps are a
small change if OpenSim ever allows them.

## Milestones

Each one ends with something usable.

**1. Generate, view, download** (built)
- Choose any of the 16 sizes.
- Generators: flat, rolling hills, mountains, island. Each has a seed, height
  range, feature size and roughness.
- 3D view with pan, zoom and rotate, a water plane and height-based colours.
- `.r32` download, with the exact console command to load it.
- Native build, container build and automated tests.
- *Checked:* maps at 256, 768, 1024 and 4096 load into real OpenSim 0.9.3.0
  regions the right way round, and `terrain save` gives back identical files.

**2. Save, upload, continue**
- Map library: name, open, duplicate, delete, autosave **(added)**.
- Upload `.r32`, `.ter`, `.raw` and `.png`; download all four.
- When an upload is the wrong size, choose to resample, crop or pad **(added)**.

**3. Edit**
- Brushes: raise, lower, smooth, flatten to a height, roughen, ramp. Adjustable
  size, strength and falloff.
- Undo and redo that survive a page reload **(added)**.
- Cursor readout of position and height, and a brush ring on the ground
  **(added)**.
- Whole-map tools: raise or lower, rescale heights, smooth, flip, rotate.
- *Done when* sculpting stays smooth at 4096 on an ordinary graphics card. The
  target is 60 frames per second.

**4. Richer control**
- Water and thermal erosion, terraces, rivers, plateaus and beaches.
- Combine generators in layers, keeping hand edits separate so that
  regenerating does not lose them.
- Masks: limit a generator, filter or brush to an area, height or slope.
- Preview with OpenSim's four ground textures and their height ranges.

**Later, if wanted**
- One large map split across several neighbouring regions with matching edges.
- Matching the edge of an existing neighbour.
- Sending a map to a running region through OpenSim's remote admin interface.
- Reading and writing terrain inside OAR archives.

## Gaps filled with a default

The first and fourth were confirmed on 24 December 2026.

| Question | Default |
| --- | --- |
| Who uses it? | One person or a trusted group. No accounts. |
| How is it protected? | Listens on this machine only unless told otherwise. Optional shared password. HTTPS comes from a reverse proxy. |
| Where do maps live? | On the server, in one data folder that is easy to back up. |
| What happens to edits when regenerating? | The map is replaced and undo brings it back. Layers in milestone 4 remove the conflict. |
| Can a map be repeated? | Yes. The seed and settings are saved with it, and the same app version gives the same map. |
| Two tabs on one map? | The older tab is told to reload instead of overwriting newer work. |
| Which browsers? | Current desktop Chrome, Edge, Firefox and Safari. No phone or tablet editing. |
| Bad or huge uploads? | Size and dimensions are checked before the file is decoded. |
| Licence? | None while private. Choose one before making it public. |

## Main risks

1. **Speed at 4096.** Milestone 1 includes the 4096 view so that a problem shows
   up before the editor is built on top of it.
2. **Mirrored or shifted maps.** Tested with a lopsided map loaded into a real
   region, not only by reading back the app's own files.
3. **Erosion preview.** Erosion looks different at low resolution, so its quick
   preview will be approximate.
