// The ground as a viewer paints it: four textures blended by height, with a
// low height and a span for each corner. Nothing here knows about the page.

export const CORNERS = ['South-west', 'North-west', 'South-east', 'North-east']; // in OpenSim's order
export const USUAL = { low: [10, 10, 10, 10], span: [60, 60, 60, 60], images: ['', '', '', ''] };
export const REPEAT = 12; // metres that a texture covers in a viewer

// Which texture is where: 0 to 3, with parts for a blend. Viewers also stir it
// up with noise.
export const layerAt = (height, low, span) => Math.min(3, Math.max(0, (height - low) * 4 / Math.max(span, 0.01)));

// The heights at which each texture stands alone.
export const alone = (low, span) => [0, 1, 2, 3].map((i) => low + span * i / 4);

// Settings that spread the four textures over the land of a map.
export function fitting(low, high, water) {
  const from = Math.round(Math.max(low, Math.min(water + 1, high)) * 10) / 10, span = Math.max(4, Math.round((high - from) * 4 / 3));
  return { low: Array(4).fill(from), span: Array(4).fill(span) };
}

// Console commands that set a region up the same way.
export function commands({ low, span }, water) {
  const number = (v) => String(Number(v.toFixed(2)));
  const same = low.every((v) => v === low[0]) && span.every((v) => v === span[0]);
  const lines = same ? [`set terrain heights -1 ${number(low[0])} ${number(span[0])}`] : low.map((v, i) => `set terrain heights ${i} ${number(v)} ${number(span[i])}`);
  return [...lines, `set water height ${number(water)}`].join('\n');
}

// ---- Stand-ins for the usual textures

// Noise that repeats after n steps, from 0 to 1.
function tile(n, seed) {
  const v = new Float32Array(n * n);
  let s = seed >>> 0;
  for (let i = 0; i < v.length; i++) v[i] = (s = (Math.imul(s, 1664525) + 1013904223) >>> 0) / 2 ** 32;
  return (x, y) => {
    const i = Math.floor(x), j = Math.floor(y), a = x - i, b = y - j, u = a * a * (3 - 2 * a), w = b * b * (3 - 2 * b);
    const at = (p, q) => v[(q % n) * n + (p % n)];
    return (at(i, j) * (1 - u) + at(i + 1, j) * u) * (1 - w) + (at(i, j + 1) * (1 - u) + at(i + 1, j + 1) * u) * w;
  };
}

function cloud(seed, from, octaves) {
  const parts = Array.from({ length: octaves }, (_, i) => [from * 2 ** i, tile(from * 2 ** i, seed + i * 77), 0.55 ** i]);
  const all = parts.reduce((sum, p) => sum + p[2], 0);
  return (u, v) => parts.reduce((sum, [n, f, k]) => sum + f(u * n, v * n) * k, 0) / all;
}

// Makes one of the four, side pixels across, as RGBA.
export function makeTexture(which, side) {
  const out = new Uint8ClampedArray(side * side * 4);
  const big = cloud(11 + which, 4, 5), fine = cloud(501 + which, 32, 3), crack = cloud(901 + which, 5, 4);
  const colours = [ // dark, light and a third for spots
    [[104, 82, 60], [158, 131, 101], [178, 160, 134]], // dirt
    [[52, 74, 30], [104, 128, 58], [134, 142, 80]], // grass
    [[84, 78, 62], [138, 130, 110], [92, 102, 62]], // mountain: rock with a little green
    [[96, 94, 92], [168, 166, 162], [70, 68, 68]], // bare rock
  ][which];
  for (let y = 0, i = 0; y < side; y++) {
    for (let x = 0; x < side; x++, i += 4) {
      const u = x / side, v = y / side, f = fine(u, v), b = big(u, v);
      const seam = which < 2 ? 0 : 1 - Math.min(1, Math.abs(crack(u, v) - 0.5) * 22);
      const t = Math.min(1, Math.max(0, (b * 0.55 + f * 0.45 - 0.5) * (which === 1 ? 2.6 : 2) + 0.5));
      const spot = which === 3 ? seam * 0.55 : Math.max(0, (which === 2 ? b : f) - 0.6) * 2.2;
      for (let k = 0; k < 3; k++) {
        const c = colours[0][k] + (colours[1][k] - colours[0][k]) * t;
        out[i + k] = (c + (colours[2][k] - c) * Math.min(1, spot)) * (which === 2 ? 1 - seam * 0.3 : 1);
      }
      out[i + 3] = 255;
    }
  }
  return out;
}
