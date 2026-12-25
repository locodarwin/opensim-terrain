// The 3D view. Heights live in a texture on the graphics card and the shader
// lifts flat tiles to match, so a new map only means a new texture.
//
// OpenSim's axes are east, north, up. Three.js points up along y, so a place
// (east, north, up) is drawn at (east, up, -north), which keeps left and right.

import * as THREE from 'three';
import { OrbitControls } from './vendor/OrbitControls.js';
import { TILE, chooseTiles } from './tiles.js';
import { TILE as SAVED } from './api.js';
import { meet } from './brush.js';
import { daylight, shadowHeights, thin } from './light.js';
import { USUAL } from './soil.js';
import { Things, scatter } from './things.js';
import * as glsl from './shaders.js';

const MAX_TILES = 4096;
const WIDE = 50, NARROW = 3; // degrees the camera sees: in 3D, and from straight above
const CLOSER = Math.tan(NARROW * Math.PI / 360) / Math.tan(WIDE * Math.PI / 360);
const STANDING = 65; // degrees, for someone who stands there
const FINE = 2048; // the most places across that shadows are worked out for
const OUT = 24; // how many map widths the sea goes on for

function floats(values, side) {
  const t = new THREE.DataTexture(values, side, side, THREE.RedFormat, THREE.FloatType);
  t.internalFormat = 'R32F';
  t.needsUpdate = true;
  return t;
}

export class TerrainView {
  // onTurn(angle) hears of every frame. onGround() hears when the ground or the
  // water is different.
  constructor(canvas, onTurn = () => {}, onGround = () => {}) {
    this.renderer = new THREE.WebGLRenderer({ canvas, antialias: true, powerPreference: 'high-performance' });
    this.maxTexture = this.renderer.capabilities.maxTextureSize;
    this.scene = new THREE.Scene();
    this.camera = new THREE.PerspectiveCamera(WIDE, 1, 1, 30000);
    this.controls = new OrbitControls(this.camera, canvas);
    this.controls.enableDamping = true;
    this.controls.dampingFactor = 0.12;
    this.controls.screenSpacePanning = false; // pan along the ground
    this.controls.zoomToCursor = true;
    this.controls.minDistance = 5;
    this.controls.maxPolarAngle = Math.PI * 0.49;
    this.controls.addEventListener('change', () => this.redraw());
    this.onTurn = onTurn;
    this.onGround = onGround;
    this.top = false;
    this.size = 0;
    this.high = 0;

    this.grid = new THREE.PlaneGeometry(TILE, TILE, TILE, TILE).translate(TILE / 2, TILE / 2, 0);
    this.uniforms = {
      heights: { value: null },
      size: { value: 256 },
      texel: { value: 1 },
      water: { value: 20 },
      snow: { value: 110 },
      brush: { value: new THREE.Vector4() },
      square: { value: false },
      turn: { value: 0 },
      mark: { value: new THREE.Vector3() },
      change: { value: null },
      scale: { value: 0 },
      areas: { value: null },
      marks: { value: 0 },
      tint: { value: 0 },
      span: { value: new THREE.Vector2(0, 1) },
      contours: { value: 0 },
      grids: { value: new THREE.Vector3() },
      steep: { value: new THREE.Vector2() },
      eye: { value: new THREE.Vector3() },
      flipped: { value: false },
      floorAt: { value: 0 },
      soils: { value: null },
      soilLow: { value: new THREE.Vector4() },
      soilSpan: { value: new THREE.Vector4() },
      cameraAt: { value: new THREE.Vector3() },
      shade: { value: floats(new Float32Array([-1e9]), 1) },
      shadows: { value: false },
      picture: { value: null },
      reflecting: { value: false },
      land: { value: false },
      screen: { value: new THREE.Vector2() },
      time: { value: 0 },
      night: { value: 0 },
    };
    for (const name of ['sunDir', 'sunLight', 'underLight', 'overLight', 'horizon', 'zenith']) this.uniforms[name] = { value: new THREE.Vector3() };
    this.setSoil(USUAL);
    const material = (vertexShader, fragmentShader, more = {}, uniforms = this.uniforms) =>
      new THREE.ShaderMaterial({ glslVersion: THREE.GLSL3, uniforms, vertexShader, fragmentShader, side: THREE.DoubleSide, ...more });

    // The map, and copies of it on every side as if in a mirror, so that they
    // meet it at its edges.
    this.pieces = [];
    const piece = (east, north, own = {}) => {
      const tiles = new THREE.InstancedBufferGeometry();
      tiles.index = this.grid.index;
      tiles.setAttribute('position', this.grid.getAttribute('position'));
      const data = new THREE.InstancedBufferAttribute(new Float32Array(MAX_TILES * 3), 3);
      data.setUsage(THREE.DynamicDrawUsage);
      tiles.setAttribute('tile', data);
      const uniforms = {
        ...this.uniforms, origin: { value: new THREE.Vector2() }, mirrored: { value: new THREE.Vector2(east, north) }, aside: { value: east || north ? 1 : 0 }, ...own,
      };
      const mesh = new THREE.Mesh(tiles, material(glsl.groundVertex, glsl.groundFragment, {}, uniforms));
      mesh.frustumCulled = false; // chooseTiles does it, tile by tile
      mesh.visible = false;
      this.scene.add(mesh);
      return { mesh, tiles, data, east, north, origin: uniforms.origin.value, uniforms };
    };
    for (const at of [[0, 0], [1, 0], [-1, 0], [0, 1], [0, -1], [1, 1], [1, -1], [-1, 1], [-1, -1]]) this.pieces.push(piece(...at));
    // Another map, beside this one.
    this.beside = piece(0, 0, { aside: { value: 1 }, heights: { value: null }, size: { value: 256 }, texel: { value: 1 }, shadows: { value: false }, scale: { value: 0 } });
    this.beside.shown = false;
    this.ground = this.pieces[0].mesh;
    this.tiles = this.pieces[0].tiles;

    this.sky = new THREE.Mesh(new THREE.PlaneGeometry(2, 2), material(glsl.skyVertex, glsl.skyFragment, { depthWrite: false }));
    this.sky.frustumCulled = false;
    this.sky.renderOrder = 1; // after the ground, for what is left

    this.sides = new THREE.Mesh(new THREE.BufferGeometry(), material(glsl.sideVertex, glsl.sideFragment));
    this.sides.frustumCulled = false;
    this.sides.visible = false;

    this.plain = new THREE.MeshBasicMaterial({ color: 0x2f6f8f, transparent: true, opacity: 0.62, depthWrite: false, side: THREE.DoubleSide });
    this.wavy = material(glsl.seaVertex, glsl.seaFragment, { transparent: true, depthWrite: false });
    this.sea = new THREE.Mesh(new THREE.PlaneGeometry(1, 1).rotateX(-Math.PI / 2), this.wavy);
    this.sea.visible = false;
    this.scene.add(this.sky, this.sides, this.sea);
    this.mirror = new THREE.WebGLRenderTarget(1, 1, { type: THREE.HalfFloatType });
    this.uniforms.picture.value = this.mirror.texture;
    this.flat = new THREE.PerspectiveCamera(); // sees the picture in the water
    this.flat.matrixAutoUpdate = this.flat.matrixWorldAutoUpdate = false;

    this.things = new Things(this.scene, material(glsl.thingVertex, glsl.thingFragment));
    this.show = { hour: 14.5, shadows: true, waves: false, beyond: 'none', trees: '', houses: false };
    this.figure = null; // where the figure stands, as [east, north]
    this.setHour(this.show.hour);

    this.frustum = new THREE.Frustum();
    this.box = new THREE.Box3();
    new ResizeObserver(() => this.resize()).observe(canvas.parentElement);
    this.resize();
  }

  // heights is a square map, south row first. A preview has fewer heights than
  // the map has metres.
  setMap(heights, size) {
    const side = Math.round(Math.sqrt(heights.length));
    const texel = size / side;
    const old = this.uniforms.heights.value;
    if (old && old.image.width === side) {
      old.image.data = heights;
      old.needsUpdate = true;
    } else {
      this.uniforms.heights.value = floats(heights, side);
      old?.dispose();
    }
    this.heights = heights;
    this.texel = texel;
    this.measure();
    this.setWater(this.uniforms.water.value);
    this.uniforms.size.value = size;
    this.uniforms.texel.value = texel;
    this.ground.visible = true;
    this.sea.position.x = size / 2;
    this.sea.position.z = -size / 2;
    if (size !== this.size) {
      this.size = size;
      if (this.figure) this.figure = this.figure.map((v) => Math.min(size - 1, v));
      for (const p of this.pieces) p.origin.set(p.east * size, p.north * size);
      this.buildSides();
      this.resetCamera();
    }
    this.surround();
    this.furnish();
    this.redraw();
  }

  // Finds the lowest and highest places. With tiles, only those have changed
  // since the last time.
  measure(tiles) {
    const { heights } = this, side = this.texel === 1 ? Math.sqrt(heights.length) : 0, across = side / SAVED;
    if (!tiles || this.lows?.length !== across * across) {
      // A rough map is taken as one long row.
      this.lows = new Float32Array(side ? across * across : 1);
      this.highs = new Float32Array(this.lows.length);
      tiles = this.lows.keys();
    }
    const wide = side ? SAVED : heights.length, tall = side ? SAVED : 1;
    for (const t of tiles) {
      const start = side ? Math.floor(t / across) * SAVED * side + (t % across) * SAVED : 0;
      let low = Infinity, high = -Infinity;
      for (let y = 0; y < tall; y++) {
        for (let i = start + y * side, end = i + wide; i < end; i++) {
          const h = heights[i];
          if (h < low) low = h;
          if (h > high) high = h;
        }
      }
      this.lows[t] = low;
      this.highs[t] = high;
    }
    this.low = Math.min(...this.lows);
    this.high = Math.max(...this.highs);
    this.uniforms.span.value.set(this.low, this.high);
    if (tiles) this.furnish(300); // work that can wait until the ground is left alone
    this.onGround();
  }

  // Puts a patch's tiles into the map.
  applyTiles(tiles, data) {
    const across = this.size / SAVED;
    let west = Infinity, south = Infinity, east = 0, north = 0;
    tiles.forEach((tile, i) => {
      const x = (tile % across) * SAVED, y = Math.floor(tile / across) * SAVED;
      for (let row = 0; row < SAVED; row++) {
        const from = (i * SAVED + row) * SAVED;
        this.heights.set(data.subarray(from, from + SAVED), (y + row) * this.size + x);
      }
      west = Math.min(west, x); south = Math.min(south, y);
      east = Math.max(east, x + SAVED); north = Math.max(north, y + SAVED);
    });
    if (!tiles.length) return;
    this.measure(tiles);
    this.setWater(this.uniforms.water.value);
    if (tiles.length * SAVED * SAVED * 4 > (east - west) * (north - south)) return this.changed(west, south, east - west, north - south);
    for (const t of tiles) this.changed((t % across) * SAVED, Math.floor(t / across) * SAVED, SAVED, SAVED); // a thin line across a large map
  }

  // A copy of one tile's heights.
  tile(t) {
    const across = this.size / SAVED, out = new Float32Array(SAVED * SAVED);
    const from = Math.floor(t / across) * SAVED * this.size + (t % across) * SAVED;
    for (let row = 0; row < SAVED; row++) out.set(this.heights.subarray(from + row * this.size, from + row * this.size + SAVED), row * SAVED);
    return out;
  }

  // Sends part of the heights to the graphics card after they were altered.
  changed(x, y, w, h) {
    const texture = this.renderer.properties.get(this.uniforms.heights.value).__webglTexture;
    if (texture) this.upload(texture, this.size, x, y, w, h, 'FLOAT', this.heights);
    this.redraw();
  }

  // Replaces a block of a texture with one value for each metre.
  upload(texture, size, x, y, w, h, type, data) {
    const gl = this.renderer.getContext();
    this.renderer.state.bindTexture(gl.TEXTURE_2D, texture);
    // Three.js sets these three for each of its own uploads, but not the ones after.
    gl.pixelStorei(gl.UNPACK_FLIP_Y_WEBGL, false);
    gl.pixelStorei(gl.UNPACK_PREMULTIPLY_ALPHA_WEBGL, false);
    gl.pixelStorei(gl.UNPACK_ALIGNMENT, 1);
    gl.pixelStorei(gl.UNPACK_ROW_LENGTH, size);
    gl.pixelStorei(gl.UNPACK_SKIP_PIXELS, x);
    gl.pixelStorei(gl.UNPACK_SKIP_ROWS, y);
    gl.texSubImage2D(gl.TEXTURE_2D, 0, x, y, w, h, gl.RED, gl[type], data);
    gl.pixelStorei(gl.UNPACK_ROW_LENGTH, 0);
    gl.pixelStorei(gl.UNPACK_SKIP_PIXELS, 0);
    gl.pixelStorei(gl.UNPACK_SKIP_ROWS, 0);
  }

  // Colours the ground by how it changed, up to scale metres. Null stops it.
  compare(change, scale) {
    this.uniforms.change.value?.dispose();
    this.uniforms.change.value = change && floats(change, this.size);
    this.uniforms.scale.value = change ? scale : 0;
    this.showSea();
    this.redraw();
  }

  // Shows which ground is selected and protected, from an Areas. Null stops it.
  // filled colours it in; otherwise only its outline shows.
  setAreas(areas, filled) {
    const { uniforms } = this;
    if (uniforms.areas.value?.image.data !== areas?.data) {
      uniforms.areas.value?.dispose();
      uniforms.areas.value = null;
      if (areas) {
        uniforms.areas.value = new THREE.DataTexture(areas.data, areas.size, areas.size, THREE.RedFormat, THREE.UnsignedByteType);
        this.areasChanged();
      }
    }
    uniforms.marks.value = !areas ? 0 : filled ? 2 : 1;
    this.redraw();
  }

  // Sends areas to the graphics card after they were altered: all, or a block.
  areasChanged(x, y, w, h) {
    const t = this.uniforms.areas.value;
    if (!t) return;
    const texture = this.renderer.properties.get(t).__webglTexture;
    if (x === undefined || !texture) t.needsUpdate = true;
    else this.upload(texture, t.image.width, x, y, w, h, 'UNSIGNED_BYTE', t.image.data);
    this.redraw();
  }

  get water() { return this.uniforms.water.value; }

  // Where a place on the ground is on the canvas, as [x, y], or null if it is
  // behind the camera. Places beside the map count as level with its edge.
  onScreen(east, north, over = 0) {
    const { clientWidth: w, clientHeight: h } = this.renderer.domElement;
    const p = new THREE.Vector3(east, this.heightAt(east, north) + over, -north).applyMatrix4(this.camera.matrixWorldInverse);
    if (p.z > -this.camera.near) return null;
    p.applyMatrix4(this.camera.projectionMatrix);
    return [(p.x + 1) / 2 * w, (1 - p.y) / 2 * h];
  }

  // Where the line of sight through a point on the canvas reaches a height.
  planeAt(x, y, level) {
    const { from, along } = this.ray(x, y), t = (level - from[2]) / along[2];
    return t > 0 && t < this.size * 20 / (this.top ? CLOSER : 1) ? [from[0] + along[0] * t, from[1] + along[1] * t, level] : null;
  }

  // Where a point on the canvas shows ground, as [east, north, up], or null.
  // heights can be an earlier state of the map.
  pointAt(x, y, heights = this.heights) {
    if (!heights || this.texel !== 1) return null;
    const { from, along } = this.ray(x, y);
    return meet(heights, this.size, from, along, this.low, this.high);
  }

  // A picture of the view as it is on screen, without the brush.
  picture() {
    this.setBrush(null);
    this.draw(); // the browser clears the canvas after showing it
    return new Promise((done) => this.renderer.domElement.toBlob(done, 'image/png'));
  }

  // Draws a brush's outline on the ground, or none. With mark it also shows
  // another place, [east, north], at the same size.
  setBrush(b) {
    if (b) this.uniforms.brush.value.set(b.x, b.y, b.radius, b.inner);
    else this.uniforms.brush.value.z = 0;
    this.uniforms.square.value = Boolean(b?.square);
    this.uniforms.turn.value = (b?.turn ?? 0) * Math.PI / 180;
    if (b?.mark) this.uniforms.mark.value.set(...b.mark, b.radius);
    else this.uniforms.mark.value.z = 0;
    this.redraw();
  }

  // While sculpting, the left button is the brush's unless Alt is held.
  setSculpting(on) {
    const { ROTATE, PAN, DOLLY } = THREE.MOUSE;
    this.sculpting = Boolean(on);
    this.onTool?.(Boolean(on));
    this.controls.mouseButtons = this.top ? { LEFT: PAN, MIDDLE: on ? PAN : DOLLY, RIGHT: PAN }
      : on ? { LEFT: ROTATE, MIDDLE: PAN, RIGHT: ROTATE } : { LEFT: ROTATE, MIDDLE: DOLLY, RIGHT: PAN };
  }

  // The line of sight through a point on the canvas, as [east, north, up].
  ray(x, y) {
    const { clientWidth: w, clientHeight: h } = this.renderer.domElement;
    const eye = this.camera.position;
    const d = new THREE.Vector3(x / w * 2 - 1, 1 - y / h * 2, 0.5).unproject(this.camera).sub(eye).normalize();
    return { from: [eye.x, -eye.z, eye.y], along: [d.x, -d.z, d.y] };
  }

  setWater(level) {
    this.uniforms.water.value = level;
    // Only the top of the tallest maps is white, however tall they are.
    this.uniforms.snow.value = Math.max(110, 0.62 * (this.high - level));
    this.sea.position.y = level;
    this.uniforms.floorAt.value = Math.min(this.low ?? 0, level) - Math.max(4, this.size * 0.02);
    if (level !== this.planted?.water) this.furnish(300);
    this.onGround();
    this.redraw();
  }

  // Draws lines and colours over the ground, and sets the scene around it.
  look({ tint, contours, regions, patches, parcels, steep, build, walk, ...show }) {
    const { uniforms: u } = this;
    u.tint.value = { height: 1, steepness: 2, soil: 3 }[tint] ?? 0;
    u.contours.value = contours;
    u.grids.value.set(regions, patches, parcels);
    u.steep.value.set(steep ? build : 0, steep ? walk : 0);
    const was = this.show;
    this.show = { ...was, ...show };
    if (this.show.hour !== was.hour) this.setHour(this.show.hour);
    this.sea.material = this.show.waves ? this.wavy : this.plain;
    this.surround();
    if (['hour', 'shadows', 'trees', 'houses'].some((k) => was[k] !== this.show[k])) this.furnish();
    this.redraw();
  }

  // Shows another map next to this one, with its south-west corner some metres
  // from this one's. Without heights it goes away.
  setBeside(heights, size, east, north) {
    const { beside } = this, { uniforms: u } = beside;
    if (!heights && !beside.shown) return;
    if (u.heights.value?.image.data !== heights) {
      u.heights.value?.dispose();
      u.heights.value = heights && floats(heights, size);
      beside.low = Infinity;
      beside.high = -Infinity;
      for (const h of heights ?? []) {
        if (h < beside.low) beside.low = h;
        if (h > beside.high) beside.high = h;
      }
    }
    beside.shown = beside.mesh.visible = Boolean(heights);
    beside.size = u.size.value = size ?? 256;
    if (heights) beside.origin.set(east, north);
    this.surround();
    this.redraw();
  }

  // The sea would tint the colours that mean something.
  showSea() { this.sea.visible = this.ground.visible && !this.uniforms.scale.value && ![1, 2].includes(this.uniforms.tint.value); }

  // What is past the map's edges. Someone who stands there sees the sea.
  surround() {
    const beyond = this.beside.shown || (this.show.beyond === 'none' && this.standing) ? 'sea' : this.show.beyond, { size } = this;
    if (!size) return;
    this.beyond = beyond;
    for (const p of this.pieces.slice(1)) p.mesh.visible = beyond === 'land';
    this.uniforms.land.value = beyond === 'land';
    this.sides.visible = beyond !== 'land' && !this.top;
    const wide = beyond === 'none' ? size : size * OUT;
    this.sea.scale.set(wide, 1, wide);
    this.showSea();
  }

  // The four walls below the map's edges.
  buildSides() {
    const steps = Math.min(1024, this.size), at = [], index = [];
    for (let side = 0; side < 4; side++) {
      for (let i = 0; i <= steps; i++) {
        at.push(i / steps, 0, side, i / steps, 1, side);
        if (i === steps) continue;
        const a = (side * (steps + 1) + i) * 2;
        index.push(a, a + 2, a + 1, a + 1, a + 2, a + 3);
      }
    }
    this.sides.geometry.dispose();
    this.sides.geometry = new THREE.BufferGeometry();
    this.sides.geometry.setAttribute('position', new THREE.Float32BufferAttribute(at, 3));
    this.sides.geometry.setIndex(index);
  }

  // ---- Light, shadows and things that stand on the ground

  setHour(hour) {
    const l = daylight(hour), u = this.uniforms;
    u.sunDir.value.set(...l.dir);
    u.sunLight.value.set(...l.sun);
    u.underLight.value.set(...l.under);
    u.overLight.value.set(...l.over);
    u.horizon.value.set(...l.horizon);
    u.zenith.value.set(...l.zenith);
    u.night.value = l.night;
    this.sunDir = l.dir;
  }

  // Puts the trees and houses out again and works out the shadows, now or once
  // nothing has changed for some milliseconds.
  furnish(wait = 0) {
    clearTimeout(this.furnishing);
    if (wait) {
      this.furnishing = setTimeout(() => this.furnish(), wait);
      return;
    }
    if (!this.heights) return;
    const { show: { trees, houses, shadows }, heights, size, water } = this;
    const list = (trees || houses) && this.texel === 1 ? scatter(heights, size, water, { trees, houses, clear: this.figure }) : [];
    this.planted = { water, list };
    this.things.place(['pine', 'leafy', 'house'], list);
    const people = this.figure ? [{ kind: 'figure', x: this.figure[0], y: this.figure[1], z: this.heightAt(...this.figure), turn: 0, size: 1 }] : [];
    this.things.place(['figure'], people);

    const u = this.uniforms;
    u.shadows.value = shadows;
    if (shadows) {
      const side = Math.sqrt(heights.length), k = Math.max(1, Math.ceil(side / FINE)), n = side / k, step = size / n;
      let tops = Number.isInteger(n) ? thin(heights, side, k) : heights;
      const across = Math.sqrt(tops.length);
      if (list.length || people.length) {
        if (tops === heights) tops = heights.slice();
        for (const t of [...list, ...people]) {
          const [r, tall] = { pine: [1.7, 9], leafy: [2.4, 6.6], house: [4.5, 5.5], figure: [0, 1.9] }[t.kind].map((v) => v * t.size), high = t.z + tall;
          const [w, e, s, n1] = [t.x - r, t.x + r, t.y - r, t.y + r].map((v) => Math.min(across - 1, Math.max(0, Math.round(v / step))));
          for (let y = s; y <= n1; y++) for (let x = w; x <= e; x++) if (tops[y * across + x] < high) tops[y * across + x] = high;
        }
      }
      const old = u.shade.value, same = old.image.width === across;
      const out = shadowHeights(tops, across, size / across, this.sunDir, same ? old.image.data : undefined);
      if (same) old.needsUpdate = true;
      else {
        u.shade.value = floats(out, across);
        old.dispose();
      }
    }
    this.redraw();
  }

  // Stands a figure somewhere, or takes it away.
  setFigure(at) {
    this.figure = at;
    this.furnish();
  }

  // Where the ground textures go.
  setSoil({ low, span }) {
    this.uniforms.soilLow.value.set(...low);
    this.uniforms.soilSpan.value.set(...span);
    if (this.scene.children.length) this.redraw();
  }

  // The four ground textures, each side pixels square as RGBA, top row first.
  setTextures(pictures, side) {
    const data = new Uint8Array(side * side * 16);
    pictures.forEach((p, n) => {
      for (let y = 0; y < side; y++) data.set(p.subarray(y * side * 4, (y + 1) * side * 4), (n * side + side - 1 - y) * side * 4);
    });
    const t = new THREE.DataArrayTexture(data, side, side, 4);
    t.wrapS = t.wrapT = THREE.RepeatWrapping;
    t.magFilter = THREE.LinearFilter;
    t.minFilter = THREE.LinearMipmapLinearFilter;
    t.generateMipmaps = true;
    t.anisotropy = Math.min(8, this.renderer.capabilities.getMaxAnisotropy());
    t.needsUpdate = true;
    this.uniforms.soils.value?.dispose();
    this.uniforms.soils.value = t;
    this.redraw();
  }

  // ---- The camera

  // Looks straight down with north at the top, from so far that nothing leans.
  // The camera can't turn then.
  setTop(on) {
    if (on === this.top) return;
    const { camera, controls } = this, out = camera.position.clone().sub(controls.target);
    if (on) {
      this.from = out.clone();
      out.set(0, out.length() / CLOSER, 0);
    } else {
      const was = this.from ?? new THREE.Vector3(0, 0.7, 1.1);
      out.copy(was).setLength(out.length() * CLOSER);
    }
    this.frame(on);
    camera.position.copy(controls.target).add(out);
    controls.update();
    this.redraw();
  }

  // Sets the limits of a kind of view.
  frame(top) {
    const { camera, controls, size } = this, far = top ? 1 / CLOSER : 1;
    this.top = top;
    camera.fov = top ? NARROW : WIDE;
    camera.updateProjectionMatrix();
    controls.enableRotate = !top;
    controls.minPolarAngle = 0;
    controls.maxPolarAngle = top ? 0 : Math.PI * 0.49;
    controls.minDistance = 5 * far;
    controls.maxDistance = size * 4 * far;
    controls.touches = { ONE: top ? THREE.TOUCH.PAN : THREE.TOUCH.ROTATE, TWO: THREE.TOUCH.DOLLY_PAN };
    this.setSculpting(this.sculpting);
    if (size) this.surround();
  }

  // How many metres east and north fit on screen, from straight above.
  span() {
    const { camera, controls } = this, high = 2 * camera.position.distanceTo(controls.target) * Math.tan(camera.fov * Math.PI / 360);
    return [high * camera.aspect, high];
  }

  // Moves the camera along, to look at another place.
  lookAt(east, north) {
    const { camera, controls } = this, clamp = (v) => Math.min(this.size, Math.max(0, v));
    const to = new THREE.Vector3(clamp(east), this.heightAt(clamp(east), clamp(north)), -clamp(north)), by = to.sub(controls.target);
    controls.target.add(by);
    camera.position.add(by);
    controls.update();
    this.redraw();
  }

  // Goes close to a place.
  visit(east, north) {
    const { camera, controls } = this, near = 90 / (this.top ? CLOSER : 1);
    this.lookAt(east, north);
    const out = camera.position.clone().sub(controls.target);
    if (out.length() > near) camera.position.copy(controls.target).add(out.setLength(near));
    controls.update();
    this.redraw();
  }

  // Where the camera is, for going back to it. Lengths are shares of the map,
  // so it still fits if the size changes.
  place() {
    const { camera: { position: p }, controls: { target: t }, size: s } = this;
    return { top: this.top, at: [p.x, -p.z, p.y, t.x, -t.z, t.y].map((v) => Number((v / s).toFixed(5))) };
  }

  go({ top, at }) {
    const [x, y, z, u, v, w] = at.map((n) => n * this.size);
    this.frame(Boolean(top));
    this.camera.position.set(x, z, -y);
    this.controls.target.set(u, w, -v);
    this.controls.update();
    this.redraw();
  }

  // Sees the map as someone who is there does: at is [east, north, up] of the
  // eyes, turn is to the left of north and tilt is upward, in radians. Null
  // goes back to the view from before.
  stand(to) {
    const { camera } = this, was = this.standing;
    if (to && !was) this.before = camera.position.clone();
    this.standing = to;
    if (to) camera.fov = STANDING;
    else if (was) {
      camera.position.copy(this.before);
      camera.fov = this.top ? NARROW : WIDE;
      this.controls.update();
    }
    this.controls.enabled = !to;
    if (Boolean(to) !== Boolean(was)) this.surround();
    this.redraw();
  }

  // Looks north from above the southern edge.
  resetCamera() {
    const s = this.size;
    this.frame(this.top);
    this.controls.target.set(s / 2, this.heightAt(s / 2, s / 2), -s / 2);
    if (this.top) this.camera.position.set(s / 2, this.controls.target.y + s * 0.56 / Math.tan(NARROW * Math.PI / 360), -s / 2);
    else this.camera.position.set(s / 2, this.controls.target.y + s * 0.7, s * 0.6);
    this.controls.update();
    this.redraw();
  }

  heightAt(east, north) {
    const side = this.size / this.texel;
    const clamp = (v) => Math.min(side - 1, Math.max(0, Math.round(v / this.texel)));
    return this.heights[clamp(north) * side + clamp(east)];
  }

  resize() {
    const { clientWidth: w, clientHeight: h } = this.renderer.domElement.parentElement;
    if (!w || !h) return;
    this.renderer.setPixelRatio(Math.min(devicePixelRatio, 2));
    this.renderer.setSize(w, h, false);
    this.camera.aspect = w / h;
    this.camera.updateProjectionMatrix();
    this.renderer.getDrawingBufferSize(this.uniforms.screen.value);
    this.mirror.setSize(...this.uniforms.screen.value.toArray().map((v) => Math.max(1, Math.round(v / 2))));
    this.draw();
  }

  redraw() {
    this.pending ??= requestAnimationFrame(() => {
      this.pending = null;
      if (!this.standing) this.controls.update(); // keeps asking for frames while the view glides
      this.draw();
    });
  }

  draw() {
    if (!this.ground.visible) {
      this.renderer.render(this.scene, this.camera);
      return;
    }
    const { camera, uniforms: u, standing, size } = this, eye = camera.position;
    const wide = size * (this.beyond === 'none' ? 8 : OUT) + this.high - this.low;
    if (standing) {
      const [x, y, z] = standing.at;
      eye.set(x, z, -y);
      camera.rotation.set(standing.tilt, standing.turn, 0, 'YXZ');
      camera.near = 0.15;
      camera.far = wide;
    } else {
      // Stay above ground, including outside the map.
      eye.y = Math.max(eye.y, this.heightAt(eye.x, -eye.z) + 2);
      camera.near = this.top ? Math.max(1, (eye.y - this.high) * 0.9) : Math.max(0.5, eye.distanceTo(this.controls.target) / 200);
      camera.far = this.top ? eye.y - this.low + size : wide;
    }
    camera.updateProjectionMatrix();
    camera.updateMatrixWorld();
    u.cameraAt.value.set(eye.x, -eye.z, eye.y);

    // Detail depends on the height above the ground under the camera. Using one
    // reference for the whole frame keeps neighbouring tiles in agreement.
    u.eye.value.set(eye.x, -eye.z, (eye.y - this.heightAt(eye.x, -eye.z)) * (this.top ? CLOSER : 1));
    const wet = this.sea.visible && this.show.waves, level = this.water;
    u.reflecting.value = wet && !this.top && eye.y > level && (this.low < level || this.beyond !== 'none');
    if (u.reflecting.value) this.reflect(level);
    this.choose(camera);
    this.renderer.render(this.scene, camera);
    this.onTurn(standing ? standing.turn : this.controls.getAzimuthalAngle());
    clearTimeout(this.waving);
    if (wet && !this.still) {
      this.waving = setTimeout(() => {
        u.time.value = performance.now() / 1000 % 3600;
        this.redraw();
      }, 30);
    }
  }

  // Draws what the water mirrors, by turning the world over at its surface.
  reflect(level) {
    const { camera, flat, renderer, uniforms: u } = this;
    flat.projectionMatrix.copy(camera.projectionMatrix);
    flat.projectionMatrixInverse.copy(camera.projectionMatrixInverse);
    flat.matrixWorldInverse.copy(camera.matrixWorldInverse).multiply(new THREE.Matrix4().set(1, 0, 0, 0, 0, -1, 0, 2 * level, 0, 0, 1, 0, 0, 0, 0, 1));
    flat.matrixWorld.copy(flat.matrixWorldInverse).invert();
    this.choose(flat);
    const { sky, sea } = this;
    u.flipped.value = true;
    u.picture.value = null; // it can't be read while it is drawn on
    sky.visible = sea.visible = false;
    renderer.setRenderTarget(this.mirror);
    renderer.setClearColor(0, 0);
    renderer.clear();
    renderer.render(this.scene, flat);
    renderer.setRenderTarget(null);
    sky.visible = sea.visible = true;
    u.picture.value = this.mirror.texture;
    u.flipped.value = false;
  }

  // Chooses the tiles that a camera sees.
  choose(camera) {
    this.frustum.setFromProjectionMatrix(new THREE.Matrix4().multiplyMatrices(camera.projectionMatrix, camera.matrixWorldInverse));
    const [x0, y0, up] = this.uniforms.eye.value.toArray();
    for (const { mesh, tiles, data, origin, size = this.size, low = this.low, high = this.high } of [...this.pieces, this.beside]) {
      if (!mesh.visible) continue;
      tiles.instanceCount = chooseTiles(size, [x0 - origin.x, y0 - origin.y, up], (x, y, span) => {
        this.box.min.set(x + origin.x, low, -y - origin.y - span);
        this.box.max.set(x + origin.x + span, high, -y - origin.y);
        return this.frustum.intersectsBox(this.box);
      }, data.array);
      data.needsUpdate = true;
    }
  }
}
