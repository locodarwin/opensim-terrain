// Measures heights. Nothing here knows about the page.

const DEGREES = 180 / Math.PI;

// The height at a place between the metres, or the nearest one on the map.
export function heightAt(heights, size, x, y) {
  const clamp = (v) => Math.min(size - 1, Math.max(0, v));
  x = clamp(x);
  y = clamp(y);
  const x0 = Math.floor(x), y0 = Math.floor(y), x1 = Math.min(size - 1, x0 + 1), y1 = Math.min(size - 1, y0 + 1), fx = x - x0, fy = y - y0;
  const at = (i, j) => heights[j * size + i];
  return (at(x0, y0) * (1 - fx) + at(x1, y0) * fx) * (1 - fy) + (at(x0, y1) * (1 - fx) + at(x1, y1) * fx) * fy;
}

// How steep the ground is at a metre, in degrees.
export function steepness(heights, size, x, y) {
  const w = Math.max(0, x - 1), e = Math.min(size - 1, x + 1), s = Math.max(0, y - 1), n = Math.min(size - 1, y + 1);
  return Math.atan(Math.hypot((heights[y * size + e] - heights[y * size + w]) / (e - w), (heights[n * size + x] - heights[s * size + x]) / (n - s))) * DEGREES;
}

// What a whole map is like. flat is the steepest that is still level enough to
// build on, and steep where walking gets hard, in degrees. Areas are in m².
export function figures(heights, size, water, { flat, steep }) {
  const level = Math.tan(flat / DEGREES) ** 2, hard = Math.tan(steep / DEGREES) ** 2;
  const f = { land: 0, water: 0, flat: 0, steep: 0, low: Infinity, high: -Infinity, mean: 0, landMean: 0 };
  let sum = 0, dry = 0;
  for (let y = 0, i = 0; y < size; y++) {
    const s = y ? -size : 0, n = y < size - 1 ? size : 0, up = n - s;
    for (let x = 0; x < size; x++, i++) {
      const h = heights[i], w = x ? 1 : 0, e = x < size - 1 ? 1 : 0;
      if (h < f.low) f.low = h;
      if (h > f.high) f.high = h;
      sum += h;
      if (h < water) continue;
      f.land++;
      dry += h;
      const a = (heights[i + e] - heights[i - w]) / (w + e), b = (heights[i + n] - heights[i + s]) / (up / size), k = a * a + b * b;
      if (k <= level) f.flat++;
      else if (k > hard) f.steep++;
    }
  }
  f.water = size * size - f.land;
  f.mean = sum / (size * size);
  f.landMean = f.land ? dry / f.land : 0;
  return f;
}

// The ground along a straight line from a to b: { points: [[metres along,
// height]], flat, along, rise, slope, steepest, low, high }. Slopes are in
// degrees.
export function profile(heights, size, a, b, most = 1500) {
  const flat = Math.hypot(b[0] - a[0], b[1] - a[1]), n = Math.max(1, Math.min(most, Math.ceil(flat)));
  const points = Array.from({ length: n + 1 }, (_, i) => {
    const t = i / n;
    return [flat * t, heightAt(heights, size, a[0] + (b[0] - a[0]) * t, a[1] + (b[1] - a[1]) * t)];
  });
  let along = 0, steepest = 0;
  for (let i = 1; i <= n; i++) {
    const d = points[i][0] - points[i - 1][0], h = points[i][1] - points[i - 1][1];
    along += Math.hypot(d, h);
    if (d) steepest = Math.max(steepest, Math.abs(Math.atan(h / d)) * DEGREES);
  }
  const hs = points.map((p) => p[1]), rise = hs[n] - hs[0];
  return { points, flat, along, rise, slope: flat ? Math.atan(rise / flat) * DEGREES : 0, steepest, low: Math.min(...hs), high: Math.max(...hs) };
}

// Round numbers from low to high, about count of them.
export function ticks(low, high, count) {
  const rough = (high - low) / count || 1, unit = 10 ** Math.floor(Math.log10(rough));
  const step = [1, 2, 5, 10].map((k) => k * unit).find((s) => s >= rough * 0.999);
  const out = [];
  for (let v = Math.ceil(low / step - 1e-9) * step; v <= high + step * 1e-9; v += step) out.push(Number(v.toFixed(6)));
  return out;
}
