// The 3D view. Heights live in a texture on the graphics card and the shader
// lifts flat tiles to match, so a new map only means a new texture.
//
// OpenSim's axes are east, north, up. Three.js points up along y, so a place
// (east, north, up) is drawn at (east, up, -north), which keeps left and right.

import * as THREE from 'three';
import { OrbitControls } from './vendor/OrbitControls.js';
import { TILE, RANGE, chooseTiles } from './tiles.js';
import { TILE as SAVED } from './api.js';
import { meet } from './brush.js';

const MAX_TILES = 4096;
const WIDE = 50, NARROW = 3; // degrees the camera sees: in 3D, and from straight above
const CLOSER = Math.tan(NARROW * Math.PI / 360) / Math.tan(WIDE * Math.PI / 360);

const heightLookup = /* glsl */`
  uniform highp sampler2D heights;
  uniform float size;   // metres along a side
  uniform float texel;  // metres between heights
  float lookUp(highp sampler2D map, vec2 p) {
    vec2 t = clamp(p / texel, vec2(0.0), vec2(textureSize(map, 0) - 1));
    ivec2 a = ivec2(t), b = min(a + 1, textureSize(map, 0) - 1);
    vec2 f = t - vec2(a);
    return mix(
      mix(texelFetch(map, a, 0).r, texelFetch(map, ivec2(b.x, a.y), 0).r, f.x),
      mix(texelFetch(map, ivec2(a.x, b.y), 0).r, texelFetch(map, b, 0).r, f.x), f.y);
  }
  float heightAt(vec2 p) { return lookUp(heights, p); }`;

const vertexShader = /* glsl */`
  ${heightLookup}
  uniform vec3 eye;
  in vec3 tile; // metres east, metres north, cell size
  out vec2 ground;
  void main() {
    vec2 grid = position.xy;
    vec2 p = tile.xy + grid * tile.z;
    float reach = length(vec3(p - eye.xy, eye.z)) / (${RANGE.toFixed(1)} * tile.z);
    p -= fract(grid * 0.5) * 2.0 * tile.z * clamp(reach * 4.0 - 3.0, 0.0, 1.0);
    ground = min(p, size);
    gl_Position = projectionMatrix * viewMatrix * vec4(ground.x, heightAt(ground), -ground.y, 1.0);
  }`;

const fragmentShader = /* glsl */`
  ${heightLookup}
  uniform float water;
  uniform float snow; // metres above the water where it starts
  uniform vec4 brush; // east, north, radius (0 for none), inner edge from 0 to 1
  uniform bool square;
  uniform float turn; // of a square brush, in radians
  uniform vec3 mark;  // a second outline: east, north, radius
  uniform highp sampler2D change; // metres raised or lowered, for comparing
  uniform float scale; // metres of change with the strongest colour; 0 when not comparing
  uniform highp sampler2D areas; // for each metre, 1 if selected plus 2 if protected
  uniform int tint;       // 0 as it would look, 1 by height, 2 by steepness
  uniform vec2 span;      // the lowest and highest place
  uniform float contours; // metres from one to the next; 0 for none
  uniform vec3 grids;     // which to draw: 256, 16 and 4 m
  uniform vec2 steep;     // degrees that are too steep to build on and to walk; 0 for neither
  uniform int marks; // how to show them: 0 not at all, 1 by outline, 2 filled in
  in vec2 ground;
  out vec4 color;
  float speckle(vec2 p) { // cheap variation so slopes don't look painted
    vec2 i = floor(p), f = fract(p);
    f = f * f * (3.0 - 2.0 * f);
    #define H(o) fract(sin(dot(i + o, vec2(127.1, 311.7))) * 43758.5453)
    return mix(mix(H(vec2(0, 0)), H(vec2(1, 0)), f.x), mix(H(vec2(0, 1)), H(vec2(1, 1)), f.x), f.y);
  }
  int areaAt(vec2 p) {
    return int(texelFetch(areas, clamp(ivec2(p + 0.5), ivec2(0), textureSize(areas, 0) - 1), 0).r * 255.0 + 0.5);
  }
  // How much of a pixel is on a line, where lines are at whole values of v.
  float lineAt(float v, float width) {
    float f = fwidth(v);
    if (f < 1e-6) return 0.0;
    return (1.0 - smoothstep(width - 0.5, width + 0.5, abs(fract(v - 0.5) - 0.5) / f)) * (1.0 - smoothstep(0.15, 0.4, f));
  }
  float gridAt(float every, float width) {
    return max(lineAt(ground.x / every, width), lineAt(ground.y / every, width));
  }
  vec3 ramp(vec3 a, vec3 b, vec3 c, float t) { return t < 0.5 ? mix(a, b, t * 2.0) : mix(b, c, t * 2.0 - 1.0); }
  void main() {
    // Measure the slope over at least one pixel, so distant ground doesn't shimmer.
    float e = max(texel, 0.5 * length(fwidth(ground)));
    vec2 lo = max(ground - e, 0.0), hi = min(ground + e, size - texel);
    vec3 n = normalize(vec3(
      (heightAt(vec2(lo.x, ground.y)) - heightAt(vec2(hi.x, ground.y))) / max(hi.x - lo.x, texel),
      (heightAt(vec2(ground.x, lo.y)) - heightAt(vec2(ground.x, hi.y))) / max(hi.y - lo.y, texel),
      1.0));
    float above = heightAt(ground) - water;
    float vary = speckle(ground / 23.0) * 0.6 + speckle(ground / 5.0) * 0.4 - 0.5;
    float slope = 1.0 - n.z;

    vec3 c = mix(vec3(0.27, 0.39, 0.15), vec3(0.41, 0.47, 0.21), smoothstep(5.0, 90.0, above + vary * 40.0));
    c = mix(c, vec3(0.43, 0.40, 0.36) * (1.0 + vary * 0.25), smoothstep(0.13, 0.32, slope + vary * 0.08));
    c = mix(c, vec3(0.92, 0.94, 0.97), smoothstep(snow, snow + 40.0, above + vary * 40.0) * (1.0 - smoothstep(0.3, 0.5, slope)));
    c = mix(vec3(0.74, 0.67, 0.48), c, smoothstep(1.0, 3.5, above + vary * 2.0));
    c *= mix(1.0, 0.45, smoothstep(0.0, -25.0, above));

    float degreesUp = degrees(acos(clamp(n.z, 0.0, 1.0)));
    if (tint == 1) {
      c = above < 0.0 ? ramp(vec3(0.875, 0.910, 0.933), vec3(0.318, 0.612, 0.929), vec3(0.055, 0.239, 0.494), clamp(above / min(-0.01, span.x - water), 0.0, 1.0))
        : ramp(vec3(0.953, 0.925, 0.875), vec3(0.867, 0.506, 0.212), vec3(0.341, 0.125, 0.039), clamp(above / max(0.01, span.y - water), 0.0, 1.0));
    } else if (tint == 2) {
      c = ramp(vec3(0.969, 0.918, 0.851), vec3(0.867, 0.506, 0.212), vec3(0.341, 0.125, 0.039), clamp(degreesUp / 60.0, 0.0, 1.0));
    }

    if (scale > 0.0) {
      float d = lookUp(change, ground);
      c = vec3(0.62);
      if (abs(d) >= 0.01) c = mix(c, d > 0.0 ? vec3(0.93, 0.36, 0.06) : vec3(0.08, 0.36, 0.86), 0.35 + 0.65 * min(1.0, abs(d) / scale));
    }

    float sun = max(dot(n, normalize(vec3(-0.62, -0.32, 0.72))), 0.0);
    vec3 light = vec3(1.0, 0.95, 0.86) * sun * 0.78 + mix(vec3(0.27, 0.26, 0.26), vec3(0.30, 0.34, 0.39), n.z);
    if (tint > 0) light = mix(light, vec3(1.0), 0.72); // the colours have to match the key
    c *= c * light * light;
    if (steep.x > 0.0 && above >= 0.0 && degreesUp > min(steep.x, steep.y)) {
      c = mix(min(c, vec3(0.35)), degreesUp > steep.y ? vec3(0.72, 0.045, 0.047) : vec3(0.965, 0.45, 0.007), 0.62);
    }
    if (contours > 0.0) {
      float v = heightAt(ground) / contours;
      float l = max(lineAt(v, 0.6) * 0.55, lineAt(v / 5.0, 1.1) * 0.8); // every fifth is stronger
      c = mix(c, tint > 0 ? vec3(0.05) : vec3(0.02), l);
    }
    if (grids.z > 0.0) c = mix(c, vec3(1.0), 0.28 * gridAt(4.0, 0.5));
    if (grids.y > 0.0) c = mix(c, vec3(1.0), 0.5 * gridAt(16.0, 0.6));
    if (grids.x > 0.0) c = mix(c, vec3(1.0, 0.83, 0.12), 0.95 * gridAt(256.0, 1.2));
    if (marks > 0) {
      int a = areaAt(ground);
      float w = max(0.5, length(fwidth(ground)));
      int around = (a ^ areaAt(ground + vec2(w, 0))) | (a ^ areaAt(ground - vec2(w, 0))) | (a ^ areaAt(ground + vec2(0, w))) | (a ^ areaAt(ground - vec2(0, w)));
      float dash = mod(gl_FragCoord.x + gl_FragCoord.y, 12.0);
      if ((a & 2) != 0 && dash < 2.5) c = mix(c, vec3(0.86, 0.13, 0.10), marks == 2 ? 0.75 : 0.4);
      if (marks == 2 && (a & 1) != 0) c = mix(c, vec3(1.0, 0.80, 0.16), 0.38);
      if ((around & 2) != 0) c = vec3(0.86, 0.13, 0.10);
      if ((around & 1) != 0) c = dash < 6.0 ? vec3(1.0, 0.92, 0.45) : vec3(0.12);
    }
    if (brush.z > 0.0) {
      vec2 q = (ground - brush.xy) / brush.z;
      q = mat2(cos(turn), sin(turn), -sin(turn), cos(turn)) * q;
      float d = square ? max(abs(q.x), abs(q.y)) : length(q);
      float pixel = max(fwidth(d), 1e-5);
      float ring = abs(d - 1.0) / pixel, inner = abs(d - brush.w) / pixel;
      if (pixel > 0.34) ring = inner = 9.0; // a hill's silhouette, not the outline
      c = mix(c, vec3(0.0), 0.55 * (1.0 - smoothstep(2.0, 3.2, ring)));
      c = mix(c, vec3(1.0), 1.0 - smoothstep(0.8, 1.8, ring));
      if (brush.w > 0.02 && brush.w < 0.98) c = mix(c, vec3(1.0), 0.45 * (1.0 - smoothstep(0.4, 1.2, inner)));
    }
    if (mark.z > 0.0) {
      float d = length(ground - mark.xy) / mark.z, pixel = max(fwidth(d), 1e-5);
      float ring = pixel > 0.34 ? 9.0 : min(abs(d - 1.0), d) / pixel;
      c = mix(c, vec3(0.0), 0.55 * (1.0 - smoothstep(2.0, 3.2, ring)));
      c = mix(c, vec3(1.0, 0.72, 0.05), 1.0 - smoothstep(0.8, 1.8, ring));
    }
    color = linearToOutputTexel(vec4(c, 1.0));
  }`;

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
    this.scene.background = new THREE.Color(0xb9cbd8);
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

    const grid = new THREE.PlaneGeometry(TILE, TILE, TILE, TILE).translate(TILE / 2, TILE / 2, 0);
    this.tiles = new THREE.InstancedBufferGeometry();
    this.tiles.index = grid.index;
    this.tiles.setAttribute('position', grid.getAttribute('position'));
    this.tileData = new THREE.InstancedBufferAttribute(new Float32Array(MAX_TILES * 3), 3);
    this.tileData.setUsage(THREE.DynamicDrawUsage);
    this.tiles.setAttribute('tile', this.tileData);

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
    };
    this.ground = new THREE.Mesh(this.tiles, new THREE.ShaderMaterial({
      glslVersion: THREE.GLSL3, uniforms: this.uniforms, vertexShader, fragmentShader, side: THREE.DoubleSide,
    }));
    this.ground.frustumCulled = false; // chooseTiles does it, tile by tile
    this.ground.visible = false;

    this.sea = new THREE.Mesh(
      new THREE.PlaneGeometry(1, 1).rotateX(-Math.PI / 2),
      new THREE.MeshBasicMaterial({ color: 0x2f6f8f, transparent: true, opacity: 0.62, depthWrite: false, side: THREE.DoubleSide }));
    this.sea.visible = false;
    this.scene.add(this.ground, this.sea);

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
    this.showSea();
    this.sea.scale.set(size, 1, size);
    this.sea.position.x = size / 2;
    this.sea.position.z = -size / 2;
    if (size !== this.size) {
      this.size = size;
      this.resetCamera();
    }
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
  onScreen(east, north) {
    const { clientWidth: w, clientHeight: h } = this.renderer.domElement;
    const p = new THREE.Vector3(east, this.heightAt(east, north), -north).applyMatrix4(this.camera.matrixWorldInverse);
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
    this.sculpting = on;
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
    this.onGround();
    this.redraw();
  }

  // Draws lines and colours over the ground.
  look({ tint, contours, regions, patches, parcels, steep, build, walk }) {
    const { uniforms: u } = this;
    u.tint.value = { height: 1, steepness: 2 }[tint] ?? 0;
    u.contours.value = contours;
    u.grids.value.set(regions, patches, parcels);
    u.steep.value.set(steep ? build : 0, steep ? walk : 0);
    this.showSea();
    this.redraw();
  }

  // The sea would tint the colours that mean something.
  showSea() { this.sea.visible = this.ground.visible && !this.uniforms.scale.value && !this.uniforms.tint.value; }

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
    this.setSculpting(this.sculpting);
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
    this.draw();
  }

  redraw() {
    this.pending ??= requestAnimationFrame(() => {
      this.pending = null;
      this.controls.update(); // keeps asking for frames while the view glides
      this.draw();
    });
  }

  draw() {
    if (!this.ground.visible) {
      this.renderer.render(this.scene, this.camera);
      return;
    }
    const { camera } = this;
    const eye = camera.position;
    // Stay above ground, including outside the map.
    eye.y = Math.max(eye.y, this.heightAt(eye.x, -eye.z) + 2);
    const far = eye.distanceTo(this.controls.target);
    camera.near = this.top ? Math.max(1, (eye.y - this.high) * 0.9) : Math.max(0.5, far / 200);
    camera.far = this.top ? eye.y - this.low + this.size : this.size * 8 + this.high - this.low;
    camera.updateProjectionMatrix();
    camera.updateMatrixWorld();
    this.frustum.setFromProjectionMatrix(
      new THREE.Matrix4().multiplyMatrices(camera.projectionMatrix, camera.matrixWorldInverse));

    // Detail depends on the height above the ground under the camera. Using one
    // reference for the whole frame keeps neighbouring tiles in agreement.
    this.uniforms.eye.value.set(eye.x, -eye.z, (eye.y - this.heightAt(eye.x, -eye.z)) * (this.top ? CLOSER : 1));
    this.tiles.instanceCount = chooseTiles(this.size, this.uniforms.eye.value.toArray(), (x, y, span) => {
      this.box.min.set(x, this.low, -y - span);
      this.box.max.set(x + span, this.high, -y);
      return this.frustum.intersectsBox(this.box);
    }, this.tileData.array);
    this.tileData.needsUpdate = true;
    this.renderer.render(this.scene, camera);
    this.onTurn(this.controls.getAzimuthalAngle());
  }
}
