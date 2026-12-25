// What brushes do to heights. Nothing here knows about the page.

import { TILE } from './api.js';

export const LOWEST = -100, HIGHEST = 4000; // what OpenSim allows
export const LABELS = { raise: 'Raise', lower: 'Lower', smooth: 'Smooth', flatten: 'Flatten', roughen: 'Roughen' };

// Bumps for roughening: a square of layered noise that repeats without a seam.
const BUMPS = 512;
let bumps;
function makeBumps() {
  bumps = new Float32Array(BUMPS * BUMPS);
  const fade = (t) => t * t * (3 - 2 * t);
  let height = 1;
  for (let cell = 32; cell >= 2; cell /= 2, height *= 0.62) {
    const n = BUMPS / cell;
    const grid = Float32Array.from({ length: n * n }, () => Math.random() * 2 - 1);
    for (let y = 0; y < BUMPS; y++) {
      const y0 = Math.floor(y / cell), y1 = (y0 + 1) % n, v = fade(y / cell - y0);
      for (let x = 0; x < BUMPS; x++) {
        const x0 = Math.floor(x / cell), x1 = (x0 + 1) % n, u = fade(x / cell - x0);
        const south = grid[y0 * n + x0] * (1 - u) + grid[y0 * n + x1] * u;
        const north = grid[y1 * n + x0] * (1 - u) + grid[y1 * n + x1] * u;
        bumps[y * BUMPS + x] += height * (south * (1 - v) + north * v);
      }
    }
  }
}

// Averages a w by h block over squares reaching r each way. The block's edges
// are repeated outward.
function blur(block, w, h, r) {
  const across = new Float32Array(block.length), out = new Float32Array(block.length);
  const pass = (from, to, count, length, next, step) => {
    for (let k = 0; k < count; k++) {
      const at = (i) => from[k * next + Math.min(length - 1, Math.max(0, i)) * step];
      let sum = 0;
      for (let i = -r; i <= r; i++) sum += at(i);
      for (let i = 0; i < length; i++) {
        to[k * next + i * step] = sum / (2 * r + 1);
        sum += at(i + r + 1) - at(i - r);
      }
    }
  };
  pass(block, across, h, w, w, 1);
  pass(across, out, w, h, 1, w);
  return out;
}

// One stroke of a brush, from pressing the button to letting go.
export class Stroke {
  // brush is { kind, radius, strength, soft, square, target, low, high, snap }.
  // Strength and soft run from 0 to 1. target is the height to flatten to.
  // loose is scratch space as big as the map, needed only with snap.
  constructor(heights, size, brush, loose) {
    Object.assign(this, { heights, size, brush });
    this.work = brush.snap ? loose : heights; // heights before rounding
    this.before = new Map(); // tile number to its heights before the stroke
    this.offset = [Math.floor(Math.random() * BUMPS), Math.floor(Math.random() * BUMPS)];
    this.lowest = Infinity;
    this.highest = -Infinity;
  }

  // Keeps a copy of the tiles that a block touches.
  touch(x0, y0, x1, y1) {
    const { size, heights, work } = this, across = size / TILE;
    for (let ty = Math.floor(y0 / TILE); ty * TILE < y1; ty++) {
      for (let tx = Math.floor(x0 / TILE); tx * TILE < x1; tx++) {
        const tile = ty * across + tx;
        if (this.before.has(tile)) continue;
        this.before.set(tile, this.copy(tile));
        if (work === heights) continue;
        for (let row = 0; row < TILE; row++) {
          const from = (ty * TILE + row) * size + tx * TILE;
          work.set(heights.subarray(from, from + TILE), from);
        }
      }
    }
  }

  copy(tile) {
    const { size, heights } = this, across = size / TILE;
    const out = new Float32Array(TILE * TILE);
    const start = Math.floor(tile / across) * TILE * size + (tile % across) * TILE;
    for (let row = 0; row < TILE; row++) {
      out.set(heights.subarray(start + row * size, start + row * size + TILE), row * TILE);
    }
    return out;
  }

  // Presses the brush at x, y for some seconds. Gives the block that changed
  // as [x, y, width, height], or null.
  dab(x, y, seconds) {
    const { size, heights, work, brush } = this;
    const { kind, radius, strength, soft, square, snap } = brush;
    const x0 = Math.max(0, Math.ceil(x - radius)), x1 = Math.min(size, Math.floor(x + radius) + 1);
    const y0 = Math.max(0, Math.ceil(y - radius)), y1 = Math.min(size, Math.floor(y + radius) + 1);
    if (x0 >= x1 || y0 >= y1) return null;
    this.touch(x0, y0, x1, y1);
    const w = x1 - x0;

    let smooth;
    if (kind === 'smooth') {
      const block = new Float32Array(w * (y1 - y0));
      for (let j = y0; j < y1; j++) block.set(work.subarray(j * size + x0, j * size + x1), (j - y0) * w);
      smooth = blur(block, w, y1 - y0, Math.max(1, Math.min(24, Math.round(radius / 8))));
    }
    if (kind === 'roughen' && !bumps) makeBumps();

    // Bigger brushes move faster, so a hill takes as long at any size.
    const metres = strength * (1.5 + radius * 0.4) * seconds * (kind === 'lower' ? -1 : 1);
    const rough = strength * 8 * seconds;
    const share = 1 - Math.exp(-strength * 15 * seconds); // of the way to the goal
    const low = Math.max(LOWEST, brush.low ?? LOWEST), high = Math.min(HIGHEST, brush.high ?? HIGHEST);
    const edge = 1 - soft;
    for (let j = y0; j < y1; j++) {
      const dy = (j - y) / radius;
      for (let i = x0; i < x1; i++) {
        const dx = (i - x) / radius;
        const d = square ? Math.max(Math.abs(dx), Math.abs(dy)) : Math.sqrt(dx * dx + dy * dy);
        if (d > 1) continue;
        let weight = 1;
        if (d > edge) {
          const t = (1 - d) / soft;
          weight = t * t * (3 - 2 * t);
        }
        const at = j * size + i, was = work[at];
        let h;
        if (kind === 'smooth') h = was + (smooth[(j - y0) * w + i - x0] - was) * share * weight;
        else if (kind === 'flatten') h = was + (brush.target - was) * share * weight;
        else if (kind === 'roughen') {
          h = was + rough * weight * bumps[((j + this.offset[1]) % BUMPS) * BUMPS + (i + this.offset[0]) % BUMPS];
        } else h = was + metres * weight;
        // The limits stop the brush but don't move ground already past them.
        if (h > was) h = Math.min(h, Math.max(high, was));
        else h = Math.max(h, Math.min(low, was));
        work[at] = h;
        if (snap) {
          let r = Math.round(h / snap) * snap;
          if (r > high && h <= high) r -= snap;
          if (r < low && h >= low) r += snap;
          heights[at] = h = r;
        }
        if (h < this.lowest) this.lowest = h;
        if (h > this.highest) this.highest = h;
      }
    }
    return [x0, y0, w, y1 - y0];
  }

  // The tiles that ended up different, as a patch.
  changes() {
    const tiles = [], blocks = [];
    for (const tile of [...this.before.keys()].sort((a, b) => a - b)) {
      const was = this.before.get(tile), now = this.copy(tile);
      if (now.every((h, i) => h === was[i])) continue;
      tiles.push(tile);
      blocks.push(now);
    }
    const data = new Float32Array(tiles.length * TILE * TILE);
    blocks.forEach((b, i) => data.set(b, i * TILE * TILE));
    return { tiles, data };
  }

  // The tiles as they were, as a patch.
  original() {
    const tiles = [...this.before.keys()].sort((a, b) => a - b);
    const data = new Float32Array(tiles.length * TILE * TILE);
    tiles.forEach((t, i) => data.set(this.before.get(t), i * TILE * TILE));
    return { tiles, data };
  }
}

// Finds where a ray meets the ground. from and along are [east, north, up].
// Gives [east, north, up], or null.
export function meet(heights, size, from, along, low, high) {
  const last = size - 1;
  const ground = (x, y) => {
    const i = Math.min(last, Math.floor(x)), j = Math.min(last, Math.floor(y));
    const i1 = Math.min(last, i + 1), j1 = Math.min(last, j + 1), u = x - i, v = y - j;
    const south = heights[j * size + i] * (1 - u) + heights[j * size + i1] * u;
    const north = heights[j1 * size + i] * (1 - u) + heights[j1 * size + i1] * u;
    return south * (1 - v) + north * v;
  };
  // Only the part of the ray inside the map's box can touch it.
  let start = 0, end = Infinity;
  for (const [p, d, a, b] of [[from[0], along[0], 0, last], [from[1], along[1], 0, last], [from[2], along[2], low - 1, high + 1]]) {
    if (d === 0) {
      if (p < a || p > b) return null;
      continue;
    }
    const s = (a - p) / d, t = (b - p) / d;
    start = Math.max(start, Math.min(s, t));
    end = Math.min(end, Math.max(s, t));
  }
  if (!(start < end)) return null;
  const above = (t) => from[2] + along[2] * t - ground(
    Math.min(last, Math.max(0, from[0] + along[0] * t)), Math.min(last, Math.max(0, from[1] + along[1] * t)));
  const step = 0.7 / Math.max(Math.hypot(along[0], along[1]), 0.05);
  let t0 = start;
  if (above(t0) < 0) return null; // from below, or through a side
  for (let t = start; ; t += step) {
    const t1 = Math.min(t, end);
    if (above(t1) <= 0) {
      let a = t0, b = t1;
      for (let i = 0; i < 12; i++) {
        const m = (a + b) / 2;
        if (above(m) > 0) a = m; else b = m;
      }
      return [from[0] + along[0] * b, from[1] + along[1] * b, from[2] + along[2] * b];
    }
    if (t >= end) return null;
    t0 = t1;
  }
}
