// Stamps: shapes to press into the ground. A stamp is a square of values, rows
// running west to east, southernmost first. Each says how far to move the
// ground, as a share of the stamp's height.

const SIDE = 512;
const smoothstep = (a, b, x) => {
  const t = Math.min(1, Math.max(0, (x - a) / (b - a)));
  return t * t * (3 - 2 * t);
};
// Fixed waves around the middle, so the shapes aren't perfectly round.
const wave = (a, ...parts) => parts.reduce((sum, [times, size, at]) => sum + size * Math.sin(times * a + at), 0);

// Each shape gives a value for a distance from the middle (1 is the edge) and
// a direction. They all reach 0 at the edge.
const SHAPES = {
  hill: { name: 'Hill', height: 30, at(r, a) {
    const d = r * (1 + wave(a, [2, 0.2, 1], [3, 0.15, 4], [5, 0.08, 2]) * r * (1 - r));
    return (1 - smoothstep(0, 1, d)) * (1 - 0.08 * smoothstep(0.1, 0.5, r) * wave(a, [3, 0.6, 0], [7, 0.4, 3]));
  } },
  crater: { name: 'Crater', height: 25, at(r, a) {
    const rim = 0.6 + wave(a, [3, 0.012, 0], [5, 0.012, 2], [9, 0.006, 5]), top = 0.3 * (1 + wave(a, [2, 0.12, 1], [7, 0.1, 3]));
    if (r < rim) return -0.7 + (0.7 + top) * smoothstep(0.35, 1.12, r / rim) / smoothstep(0.35, 1.12, 1);
    return top * ((1 - r) / (1 - rim)) ** 2.2;
  } },
  mesa: { name: 'Mesa', height: 40, at(r, a) {
    const d = r + wave(a, [2, 0.03, 0], [5, 0.025, 1], [11, 0.014, 4], [17, 0.008, 2]) * smoothstep(0, 0.4, r);
    return 0.72 * (1 - smoothstep(0.58, 0.68, d)) + 0.28 * (1 - Math.min(1, Math.max(0, (d - 0.6) / 0.33))) ** 1.6;
  } },
  volcano: { name: 'Volcano', height: 120, at(r, a) {
    const gully = Math.abs(Math.sin(4.5 * a + 1.3 * Math.sin(2 * a) + 2.5 * r)) + 0.5 * Math.abs(Math.sin(10 * a + 3 * r));
    const cone = (1 - r) ** 1.7 * (1 - 0.16 * smoothstep(0.12, 0.4, r) * (1 - gully / 1.5));
    const lip = 0.13 + wave(a, [2, 0.008, 0], [5, 0.006, 1]);
    return r < lip ? cone - ((1 - r) ** 1.7 - (1 - lip) ** 1.7) - 0.17 * (1 - smoothstep(0, 1, r / lip)) : cone;
  } },
};

const made = {};
// The ready-made stamps, worked out when first wanted.
export const READY = Object.entries(SHAPES).map(([id, { name, height }]) => ({ id, name, height }));
export function ready(id) {
  if (!made[id]) {
    const values = new Float32Array(SIDE * SIDE);
    for (let j = 0; j < SIDE; j++) {
      const y = (j + 0.5) / SIDE * 2 - 1;
      for (let i = 0; i < SIDE; i++) {
        const x = (i + 0.5) / SIDE * 2 - 1, r = Math.hypot(x, y);
        if (r < 1) values[j * SIDE + i] = SHAPES[id].at(r, Math.atan2(y, x));
      }
    }
    made[id] = { side: SIDE, values };
  }
  return made[id];
}

function halve({ side, values }) {
  const n = side >> 1, out = new Float32Array(n * n);
  for (let j = 0; j < n; j++) {
    for (let i = 0; i < n; i++) {
      const at = 2 * j * side + 2 * i;
      out[j * n + i] = (values[at] + values[at + 1] + values[at + side] + values[at + side + 1]) / 4;
    }
  }
  return { side: n, values: out };
}

// Works out what a stamp adds to each metre of ground. turn is in degrees,
// clockwise. weight(d) fades it towards the edge, where d is 1; square says how
// d is measured. Gives { side, values } with the stamp's middle in the middle.
export function shapeStamp(stamp, { radius, turn, height, square, weight }) {
  while (stamp.side > radius * 4) stamp = halve(stamp); // so fine detail doesn't turn into noise
  const { side: n, values } = stamp;
  const c = Math.cos(turn * Math.PI / 180), s = Math.sin(turn * Math.PI / 180);
  const reach = Math.ceil(radius * (square ? Math.abs(c) + Math.abs(s) : 1));
  const side = 2 * reach + 1, out = new Float32Array(side * side);
  const last = n - 1, w = new Float64Array(4), v = new Float64Array(4);
  const curve = (t, k) => { // Catmull-Rom
    k[0] = ((2 - t) * t - 1) * t / 2;
    k[1] = ((3 * t - 5) * t * t + 2) / 2;
    k[2] = ((4 - 3 * t) * t + 1) * t / 2;
    k[3] = (t - 1) * t * t / 2;
  };
  for (let j = 0; j < side; j++) {
    for (let i = 0; i < side; i++) {
      const dx = (i - reach) / radius, dy = (j - reach) / radius;
      const x = dx * c - dy * s, y = dx * s + dy * c;
      const d = square ? Math.max(Math.abs(x), Math.abs(y)) : Math.hypot(x, y);
      if (d > 1) continue;
      const px = (x + 1) / 2 * n - 0.5, py = (y + 1) / 2 * n - 0.5;
      const x0 = Math.floor(px), y0 = Math.floor(py);
      curve(px - x0, w);
      curve(py - y0, v);
      let sum = 0;
      for (let b = 0; b < 4; b++) {
        const row = Math.min(last, Math.max(0, y0 - 1 + b)) * n;
        let across = 0;
        for (let a = 0; a < 4; a++) across += w[a] * values[row + Math.min(last, Math.max(0, x0 - 1 + a))];
        sum += v[b] * across;
      }
      out[j * side + i] = sum * height * weight(d);
    }
  }
  return { side, values: out };
}
