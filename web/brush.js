// What brushes do to heights. Nothing here knows about the page.

import { TILE } from './api.js';

export const LOWEST = -100, HIGHEST = 4000; // what OpenSim allows
export const LABELS = { raise: 'Raise', lower: 'Lower', smooth: 'Smooth', flatten: 'Flatten', roughen: 'Roughen',
  ramp: 'Ramp', erode: 'Erode', terrace: 'Terrace', clone: 'Clone', restore: 'Restore', stamp: 'Stamp' };

const fade = (t) => t * t * (3 - 2 * t);
// How strongly a brush works at a distance from its middle, where 1 is its edge.
export const softness = (soft) => (d) => (d > 1 ? 0 : d > 1 - soft ? fade((1 - d) / soft) : 1);

// Bumps for roughening: a square of layered noise that repeats without a seam.
const BUMPS = 512;
let bumps;
function makeBumps() {
  bumps = new Float32Array(BUMPS * BUMPS);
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

// Lets rain run down a w by h block: each drop follows the slope, carries off
// ground where it speeds up and leaves it where it slows down. reach is how
// many metres to each side of its path a drop wears. allow(i, j) says whether a
// drop may be at a place.
function rain(block, w, h, drops, reach, allow) {
  const kernel = [];
  let total = 0;
  for (let y = -reach; y <= reach; y++) {
    for (let x = -reach; x <= reach; x++) {
      const k = 1 - Math.hypot(x, y) / (reach + 1);
      if (k > 0) { kernel.push([x, y, k]); total += k; }
    }
  }
  for (const k of kernel) k[2] /= total;
  const step = Math.max(1, reach / 2);
  for (let n = 0; n < drops; n++) {
    let x = Math.random() * (w - 1), y = Math.random() * (h - 1);
    if (!allow(x, y)) continue;
    let dx = 0, dy = 0, speed = 1, water = 1, load = 0;
    for (let life = 0; life < 40; life++) {
      const i = Math.floor(x), j = Math.floor(y), u = x - i, v = y - j, at = j * w + i;
      if (i < 0 || j < 0 || i >= w - 1 || j >= h - 1) break;
      const sw = block[at], se = block[at + 1], nw = block[at + w], ne = block[at + w + 1];
      const gx = (se - sw) * (1 - v) + (ne - nw) * v, gy = (nw - sw) * (1 - u) + (ne - se) * u;
      dx = dx * 0.1 - gx * 0.9;
      dy = dy * 0.1 - gy * 0.9;
      const length = Math.hypot(dx, dy);
      if (length < 1e-4) break;
      x += dx / length * step;
      y += dy / length * step;
      const i1 = Math.floor(x), j1 = Math.floor(y);
      if (i1 < 0 || j1 < 0 || i1 >= w - 1 || j1 >= h - 1 || !allow(x, y)) break; // washed out of the brush
      const u1 = x - i1, v1 = y - j1, to = j1 * w + i1;
      const here = (sw * (1 - u) + se * u) * (1 - v) + (nw * (1 - u) + ne * u) * v;
      const there = (block[to] * (1 - u1) + block[to + 1] * u1) * (1 - v1) + (block[to + w] * (1 - u1) + block[to + w + 1] * u1) * v1;
      const drop = here - there;
      const room = Math.max(drop / step, 0.02) * speed * water;
      if (drop < 0 || load > room) {
        // Fill a hollow no higher than its way out.
        const give = Math.min(drop < 0 ? Math.min(-drop, load) : (load - room) * 0.3, load);
        load -= give;
        for (const [kx, ky, k] of kernel) {
          const a = i + kx, b = j + ky;
          if (a >= 0 && b >= 0 && a < w && b < h) block[b * w + a] += give * k;
        }
      } else {
        const take = Math.min((room - load) * 0.1, drop * 0.5);
        load += take;
        for (const [kx, ky, k] of kernel) {
          const a = i + kx, b = j + ky;
          if (a >= 0 && b >= 0 && a < w && b < h) block[b * w + a] -= take * k;
        }
      }
      speed = Math.min(4, Math.sqrt(Math.max(0, speed * speed + drop * 2)));
      water *= 0.96;
    }
  }
}

// Lets ground steeper than a pile of loose stones can be slide down a little,
// east and west or, with north, north and south.
function slide(block, w, h, north) {
  const steepest = 1.2, next = north ? w : 1;
  const across = north ? w : w - 1, up = north ? h - 1 : h;
  for (let j = 0; j < up; j++) {
    for (let i = 0; i < across; i++) {
      const at = j * w + i, d = block[at] - block[at + next];
      if (d <= steepest && d >= -steepest) continue;
      const move = (d > 0 ? d - steepest : d + steepest) * 0.4;
      block[at] -= move;
      block[at + next] += move;
    }
  }
}

// Turns a slope into level steps, each a whole number of rises high.
export function terraced(h, rise) {
  const t = h / rise, k = Math.floor(t), f = (t - k - 0.5) / 0.3 + 0.5;
  return (k + fade(Math.min(1, Math.max(0, f)))) * rise;
}

// The limits stop a brush but don't move ground already past them.
const limit = (h, was, low, high) => (h > was ? Math.min(h, Math.max(high, was)) : Math.max(h, Math.min(low, was)));

function snapped(h, snap, low, high) {
  const r = Math.round(h / snap) * snap;
  if (r > high && h <= high) return r - snap;
  if (r < low && h >= low) return r + snap;
  return r;
}

// One stroke of a brush, from pressing the button to letting go.
export class Stroke {
  // brush is { kind, radius, strength, soft, square, low, high, snap } and, for
  // some kinds, target: the height to flatten to; rise: the height of a step;
  // from: [metres east, north, up] to what is cloned; past: the heights to
  // restore; stamp: what shapeStamp gives. Strength and soft run from 0 to 1.
  // With shut, ground whose value in areas it marks is left alone.
  // loose is scratch space as big as the map, needed only with snap. first is
  // a copy of the heights, needed to terrace, clone, ramp and stamp.
  constructor(heights, size, brush, loose, first) {
    Object.assign(this, { heights, size, brush, first });
    this.shaped = new Set(); // the tiles a ramp or stamp covers now
    this.owed = 0; // part of a drop of rain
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
    const { size, heights, work, brush, first } = this;
    const { kind, radius, strength, soft, square, snap, areas, shut } = brush;
    const x0 = Math.max(0, Math.ceil(x - radius)), x1 = Math.min(size, Math.floor(x + radius) + 1);
    const y0 = Math.max(0, Math.ceil(y - radius)), y1 = Math.min(size, Math.floor(y + radius) + 1);
    if (x0 >= x1 || y0 >= y1) return null;
    this.touch(x0, y0, x1, y1);
    const w = x1 - x0;

    const distance = (dx, dy) => (square ? Math.max(Math.abs(dx), Math.abs(dy)) : Math.sqrt(dx * dx + dy * dy)) / radius;
    let block; // what the ground here should become
    if (kind === 'smooth' || kind === 'erode') {
      block = new Float32Array(w * (y1 - y0));
      for (let j = y0; j < y1; j++) block.set(work.subarray(j * size + x0, j * size + x1), (j - y0) * w);
    }
    if (kind === 'smooth') block = blur(block, w, y1 - y0, Math.max(1, Math.min(24, Math.round(radius / 8))));
    if (kind === 'erode') {
      const reach = Math.max(1, Math.min(4, Math.round(radius / 40)));
      this.owed += Math.min(80000, w * (y1 - y0) * 3 / (reach * reach)) * strength * seconds;
      // More rain makes a frame slower, and a slower frame asks for more rain.
      this.owed = Math.min(this.owed, 60000 / (2 * reach + 1) ** 2);
      const drops = Math.floor(this.owed);
      this.owed -= drops;
      rain(block, w, y1 - y0, drops, reach, (i, j) => distance(i + x0 - x, j + y0 - y) < 1);
      slide(block, w, y1 - y0, this.north = !this.north);
    }
    if (kind === 'roughen' && !bumps) makeBumps();

    // Bigger brushes move faster, so a hill takes as long at any size.
    const metres = strength * (1.5 + radius * 0.4) * seconds * (kind === 'lower' ? -1 : 1);
    const rough = strength * 8 * seconds;
    const share = 1 - Math.exp(-strength * 15 * seconds); // of the way to the goal
    const low = Math.max(LOWEST, brush.low ?? LOWEST), high = Math.min(HIGHEST, brush.high ?? HIGHEST);
    const edge = 1 - soft;
    for (let j = y0; j < y1; j++) {
      for (let i = x0; i < x1; i++) {
        const d = distance(i - x, j - y);
        if (d > 1 || (shut && shut[areas[j * size + i]])) continue;
        const weight = d > edge ? fade((1 - d) / soft) : 1;
        const at = j * size + i, was = work[at];
        let h;
        if (kind === 'smooth') h = was + (block[(j - y0) * w + i - x0] - was) * share * weight;
        else if (kind === 'erode') h = was + (block[(j - y0) * w + i - x0] - was) * weight;
        else if (kind === 'flatten') h = was + (brush.target - was) * share * weight;
        else if (kind === 'restore') h = was + (brush.past[at] - was) * share * weight;
        else if (kind === 'terrace') h = was + (terraced(first[at], brush.rise) - was) * share * weight;
        else if (kind === 'clone') {
          const a = i + brush.from[0], b = j + brush.from[1];
          if (a < 0 || b < 0 || a >= size || b >= size) continue;
          h = was + (first[b * size + a] + brush.from[2] - was) * share * weight;
        }
        else if (kind === 'roughen') {
          h = was + rough * weight * bumps[((j + this.offset[1]) % BUMPS) * BUMPS + (i + this.offset[0]) % BUMPS];
        } else h = was + metres * weight;
        work[at] = h = limit(h, was, low, high);
        if (snap) heights[at] = h = snapped(h, snap, low, high);
        if (h < this.lowest) this.lowest = h;
        if (h > this.highest) this.highest = h;
      }
    }
    return [x0, y0, w, y1 - y0];
  }

  // Ramps and stamps can be moved until the button is let go, so each time they
  // are worked out afresh from the ground before the stroke. covers(x, y) says
  // whether a tile with its middle there is touched, and f(x, y, h) gives the
  // new height at a place. Only tiles in the box count. Gives the block that
  // changed, or null.
  shape([west, south, east, north], covers, f) {
    const { size, heights, first, brush } = this, { areas, shut } = brush, across = size / TILE;
    const low = Math.max(LOWEST, brush.low ?? LOWEST), high = Math.min(HIGHEST, brush.high ?? HIGHEST);
    const old = this.shaped, now = this.shaped = new Set();
    const box = [Infinity, Infinity, -Infinity, -Infinity];
    const grow = (x, y) => {
      box[0] = Math.min(box[0], x); box[1] = Math.min(box[1], y);
      box[2] = Math.max(box[2], x + TILE); box[3] = Math.max(box[3], y + TILE);
    };
    for (let ty = Math.max(0, Math.floor(south / TILE)); ty < across && ty * TILE <= north; ty++) {
      for (let tx = Math.max(0, Math.floor(west / TILE)); tx < across && tx * TILE <= east; tx++) {
        const x0 = tx * TILE, y0 = ty * TILE;
        if (!covers(x0 + TILE / 2, y0 + TILE / 2)) continue;
        now.add(ty * across + tx);
        grow(x0, y0);
        this.touch(x0, y0, x0 + TILE, y0 + TILE);
        for (let y = y0; y < y0 + TILE; y++) {
          for (let x = x0; x < x0 + TILE; x++) {
            const at = y * size + x, was = first[at], wanted = shut && shut[areas[at]] ? was : f(x, y, was);
            let h = was;
            if (wanted !== was) {
              h = limit(wanted, was, low, high);
              if (brush.snap) h = snapped(h, brush.snap, low, high);
              if (h < this.lowest) this.lowest = h;
              if (h > this.highest) this.highest = h;
            }
            heights[at] = h;
          }
        }
      }
    }
    for (const tile of old) {
      if (now.has(tile)) continue;
      const x = tile % across * TILE, y = Math.floor(tile / across) * TILE;
      grow(x, y);
      for (let row = y; row < y + TILE; row++) heights.set(first.subarray(row * size + x, row * size + x + TILE), row * size + x);
    }
    return box[0] === Infinity ? null : [box[0], box[1], box[2] - box[0], box[3] - box[1]];
  }

  // An even slope between two places, each [east, north, up]. A square brush
  // cuts it off at its ends; a round one rounds them.
  ramp([x0, y0, h0], [x1, y1, h1]) {
    const { radius, soft, square } = this.brush, weight = softness(soft);
    const dx = x1 - x0, dy = y1 - y0, long = dx * dx + dy * dy;
    const near = (x, y) => {
      const t = long ? ((x - x0) * dx + (y - y0) * dy) / long : 0, along = Math.min(1, Math.max(0, t));
      return [t, along, Math.hypot(x - x0 - along * dx, y - y0 - along * dy)];
    };
    const box = [Math.min(x0, x1) - radius, Math.min(y0, y1) - radius, Math.max(x0, x1) + radius, Math.max(y0, y1) + radius];
    return this.shape(box, (x, y) => long >= 1 && near(x, y)[2] <= radius + TILE * Math.SQRT1_2, (x, y, was) => {
      const [t, along, d] = near(x, y);
      if (d > radius || (square && t !== along)) return was;
      return was + (h0 + (h1 - h0) * along - was) * weight(d / radius);
    });
  }

  // The brush's stamp with its middle at a place.
  stamp(x, y) {
    const { side, values } = this.brush.stamp, x0 = Math.round(x) - (side >> 1), y0 = Math.round(y) - (side >> 1);
    return this.shape([x0, y0, x0 + side - 1, y0 + side - 1], () => true, (x, y, was) => {
      const i = x - x0, j = y - y0;
      return i < 0 || j < 0 || i >= side || j >= side ? was : was + values[j * side + i];
    });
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
