// The 3D view. Heights live in a texture on the graphics card and the shader
// lifts flat tiles to match, so a new map only means a new texture.
//
// OpenSim's axes are east, north, up. Three.js points up along y, so a place
// (east, north, up) is drawn at (east, up, -north), which keeps left and right.

import * as THREE from 'three';
import { OrbitControls } from './vendor/OrbitControls.js';
import { TILE, RANGE, chooseTiles } from './tiles.js';
import { TILE as SAVED } from './api.js';

const MAX_TILES = 4096;

const heightLookup = /* glsl */`
  uniform highp sampler2D heights;
  uniform float size;   // metres along a side
  uniform float texel;  // metres between heights
  float heightAt(vec2 p) {
    vec2 t = clamp(p / texel, vec2(0.0), vec2(textureSize(heights, 0) - 1));
    ivec2 a = ivec2(t), b = min(a + 1, textureSize(heights, 0) - 1);
    vec2 f = t - vec2(a);
    return mix(
      mix(texelFetch(heights, a, 0).r, texelFetch(heights, ivec2(b.x, a.y), 0).r, f.x),
      mix(texelFetch(heights, ivec2(a.x, b.y), 0).r, texelFetch(heights, b, 0).r, f.x), f.y);
  }`;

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
  in vec2 ground;
  out vec4 color;
  float speckle(vec2 p) { // cheap variation so slopes don't look painted
    vec2 i = floor(p), f = fract(p);
    f = f * f * (3.0 - 2.0 * f);
    #define H(o) fract(sin(dot(i + o, vec2(127.1, 311.7))) * 43758.5453)
    return mix(mix(H(vec2(0, 0)), H(vec2(1, 0)), f.x), mix(H(vec2(0, 1)), H(vec2(1, 1)), f.x), f.y);
  }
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

    float sun = max(dot(n, normalize(vec3(-0.62, -0.32, 0.72))), 0.0);
    vec3 light = vec3(1.0, 0.95, 0.86) * sun * 0.78 + mix(vec3(0.27, 0.26, 0.26), vec3(0.30, 0.34, 0.39), n.z);
    c *= c * light * light;
    if (brush.z > 0.0) {
      vec2 q = (ground - brush.xy) / brush.z;
      float d = square ? max(abs(q.x), abs(q.y)) : length(q);
      float pixel = max(fwidth(d), 1e-5);
      float ring = abs(d - 1.0) / pixel, inner = abs(d - brush.w) / pixel;
      if (pixel > 0.34) ring = inner = 9.0; // a hill's silhouette, not the outline
      c = mix(c, vec3(0.0), 0.55 * (1.0 - smoothstep(2.0, 3.2, ring)));
      c = mix(c, vec3(1.0), 1.0 - smoothstep(0.8, 1.8, ring));
      if (brush.w > 0.02 && brush.w < 0.98) c = mix(c, vec3(1.0), 0.45 * (1.0 - smoothstep(0.4, 1.2, inner)));
    }
    color = linearToOutputTexel(vec4(c, 1.0));
  }`;

export class TerrainView {
  constructor(canvas, onTurn = () => {}) {
    this.renderer = new THREE.WebGLRenderer({ canvas, antialias: true, powerPreference: 'high-performance' });
    this.maxTexture = this.renderer.capabilities.maxTextureSize;
    this.scene = new THREE.Scene();
    this.scene.background = new THREE.Color(0xb9cbd8);
    this.camera = new THREE.PerspectiveCamera(50, 1, 1, 30000);
    this.controls = new OrbitControls(this.camera, canvas);
    this.controls.enableDamping = true;
    this.controls.dampingFactor = 0.12;
    this.controls.screenSpacePanning = false; // pan along the ground
    this.controls.zoomToCursor = true;
    this.controls.minDistance = 5;
    this.controls.maxPolarAngle = Math.PI * 0.49;
    this.controls.addEventListener('change', () => this.redraw());
    this.onTurn = onTurn;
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
      const t = new THREE.DataTexture(heights, side, side, THREE.RedFormat, THREE.FloatType);
      t.internalFormat = 'R32F';
      t.needsUpdate = true;
      this.uniforms.heights.value = t;
      old?.dispose();
    }
    this.heights = heights;
    this.texel = texel;
    this.measure();
    this.setWater(this.uniforms.water.value);
    this.uniforms.size.value = size;
    this.uniforms.texel.value = texel;
    this.ground.visible = this.sea.visible = true;
    this.sea.scale.set(size, 1, size);
    this.sea.position.x = size / 2;
    this.sea.position.z = -size / 2;
    if (size !== this.size) {
      this.size = size;
      this.controls.maxDistance = size * 4;
      this.resetCamera();
    }
    this.redraw();
  }

  measure() {
    let low = Infinity, high = -Infinity;
    for (const h of this.heights) { if (h < low) low = h; if (h > high) high = h; }
    this.low = low;
    this.high = high;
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
    this.measure();
    this.setWater(this.uniforms.water.value);
    this.changed(west, south, east - west, north - south);
  }

  // Sends part of the heights to the graphics card after they were altered.
  changed(x, y, w, h) {
    const texture = this.renderer.properties.get(this.uniforms.heights.value).__webglTexture;
    if (texture) {
      const gl = this.renderer.getContext();
      this.renderer.state.bindTexture(gl.TEXTURE_2D, texture);
      // Three.js sets these three for each of its own uploads, but not the ones after.
      gl.pixelStorei(gl.UNPACK_FLIP_Y_WEBGL, false);
      gl.pixelStorei(gl.UNPACK_PREMULTIPLY_ALPHA_WEBGL, false);
      gl.pixelStorei(gl.UNPACK_ALIGNMENT, 4);
      gl.pixelStorei(gl.UNPACK_ROW_LENGTH, this.size);
      gl.pixelStorei(gl.UNPACK_SKIP_PIXELS, x);
      gl.pixelStorei(gl.UNPACK_SKIP_ROWS, y);
      gl.texSubImage2D(gl.TEXTURE_2D, 0, x, y, w, h, gl.RED, gl.FLOAT, this.heights);
      gl.pixelStorei(gl.UNPACK_ROW_LENGTH, 0);
      gl.pixelStorei(gl.UNPACK_SKIP_PIXELS, 0);
      gl.pixelStorei(gl.UNPACK_SKIP_ROWS, 0);
    }
    this.redraw();
  }

  // A picture of the view as it is on screen, without the brush.
  picture() {
    this.setBrush(null);
    this.draw(); // the browser clears the canvas after showing it
    return new Promise((done) => this.renderer.domElement.toBlob(done, 'image/png'));
  }

  // Draws a brush's outline on the ground, or none.
  setBrush(b) {
    if (b) this.uniforms.brush.value.set(b.x, b.y, b.radius, b.inner);
    else this.uniforms.brush.value.z = 0;
    this.uniforms.square.value = Boolean(b?.square);
    this.redraw();
  }

  // While sculpting, the left button is the brush's unless Alt is held.
  setSculpting(on) {
    const { ROTATE, PAN, DOLLY } = THREE.MOUSE;
    this.controls.mouseButtons = on ? { LEFT: ROTATE, MIDDLE: PAN, RIGHT: ROTATE } : { LEFT: ROTATE, MIDDLE: DOLLY, RIGHT: PAN };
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
    this.redraw();
  }

  // Looks north from above the southern edge.
  resetCamera() {
    const s = this.size;
    this.controls.target.set(s / 2, this.heightAt(s / 2, s / 2), -s / 2);
    this.camera.position.set(s / 2, this.controls.target.y + s * 0.7, s * 0.6);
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
    camera.near = Math.max(0.5, eye.distanceTo(this.controls.target) / 200);
    camera.far = this.size * 8 + this.high - this.low;
    camera.updateProjectionMatrix();
    camera.updateMatrixWorld();
    this.frustum.setFromProjectionMatrix(
      new THREE.Matrix4().multiplyMatrices(camera.projectionMatrix, camera.matrixWorldInverse));

    // Detail depends on the height above the ground under the camera. Using one
    // reference for the whole frame keeps neighbouring tiles in agreement.
    this.uniforms.eye.value.set(eye.x, -eye.z, eye.y - this.heightAt(eye.x, -eye.z));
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
