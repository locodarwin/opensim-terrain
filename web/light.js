// Daylight and shadows. Nothing here knows about the page. Directions are east,
// north and up.

const mix = (a, b, t) => a.map((v, i) => v + (b[i] - v) * t);
const step = (a, b, v) => { const t = Math.min(1, Math.max(0, (v - a) / (b - a))); return t * t * (3 - 2 * t); };

// The light at an hour of the day, 0 to 24. The sun rises in the east at 6 and
// sets in the west at 18. At night the moon takes its place.
export function daylight(hour) {
  const a = (hour - 6) / 12 * Math.PI, day = Math.sin(a), k = Math.hypot(1, 0.4 * day);
  const sun = [Math.cos(a) / k, -0.4 * day / k, day / k];
  const night = day < -0.02, at = night ? [-sun[0], -sun[1] * 0.6, -sun[2]] : sun, up = Math.abs(at[2]);
  const low = 1 - step(0.02, 0.45, up), dark = 1 - step(-0.12, 0.12, sun[2]), strong = step(-0.02, 0.16, up);
  const glow = low * (1 - dark) * step(-0.15, 0.05, sun[2]);
  return {
    dir: at,
    sun: night ? [0.17 * strong, 0.21 * strong, 0.31 * strong] : mix([0.72, 0.684, 0.619], [0.86, 0.47, 0.2], low).map((v) => v * strong),
    // Light from all around: from below, then from the sky.
    under: mix([0.34, 0.33, 0.33], [0.1, 0.11, 0.15], dark),
    over: mix(mix([0.38, 0.42, 0.47], [0.42, 0.37, 0.4], glow), [0.13, 0.15, 0.21], dark),
    horizon: mix(mix([0.485, 0.597, 0.686], [0.78, 0.4, 0.2], glow * 0.8), [0.017, 0.024, 0.05], dark),
    zenith: mix(mix([0.13, 0.27, 0.52], [0.16, 0.2, 0.38], glow), [0.003, 0.005, 0.016], dark),
    night: dark,
  };
}

// How high the shadow of the ground reaches at each place of a map that is n
// places across and spacing metres apart: what is lower than that is in the
// shade. It follows the light across the map, one row or column at a time.
export function shadowHeights(heights, n, spacing, dir, out = new Float32Array(n * n)) {
  const flat = Math.hypot(dir[0], dir[1]);
  if (flat < 1e-6 || dir[2] <= 0) return out.fill(dir[2] <= 0 ? 1e9 : -1e9);
  const byRow = Math.abs(dir[1]) >= Math.abs(dir[0]); // the light mostly comes from the north or south
  const [main, side] = byRow ? [dir[1], dir[0]] : [dir[0], dir[1]];
  const lean = side / Math.abs(main); // how far it drifts sideways from one line to the next
  const drop = spacing * Math.hypot(1, lean) * dir[2] / flat;
  const toward = main > 0 ? 1 : -1; // where the light is
  const [line, along] = byRow ? [n, 1] : [1, n];
  const base = Math.floor(lean), part = lean - base;
  for (let i = 0; i < n; i++) {
    const at = main > 0 ? n - 1 - i : i, here = at * line, before = (at + toward) * line;
    for (let j = 0; j < n; j++) {
      const a = j + base, b = a + 1;
      let high = -1e9;
      if (i && b >= 0 && a < n) {
        // Off the map's edge there is nothing to throw a shadow.
        const p = before + Math.min(n - 1, Math.max(0, a)) * along, q = before + Math.min(n - 1, Math.max(0, b)) * along;
        const u = Math.max(heights[p], out[p]), v = Math.max(heights[q], out[q]);
        high = (u < -1e8 || v < -1e8 ? Math.min(u, v) : u + (v - u) * part) - drop;
      }
      out[here + j * along] = high;
    }
  }
  return out;
}

// Every k-th height, for shadows that needn't be so fine.
export function thin(heights, n, k) {
  if (k === 1) return heights;
  const m = n / k, out = new Float32Array(m * m);
  for (let y = 0, i = 0; y < m; y++) for (let x = 0; x < m; x++, i++) out[i] = heights[y * k * n + x * k];
  return out;
}
