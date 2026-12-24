// Run with: node --test web/test/
import test from 'node:test';
import assert from 'node:assert/strict';
import { TILE, RANGE, chooseTiles } from '../tiles.js';

const all = () => true;
const choose = (size, eye) => {
  const out = new Float32Array(4096 * 3);
  const n = chooseTiles(size, eye, all, out);
  return Array.from({ length: n }, (_, i) => [out[i * 3], out[i * 3 + 1], out[i * 3 + 2]]);
};
// How far a vertex has slid towards the next coarser level, as in the shader.
const morph = (x, y, cell, eye) =>
  Math.min(1, Math.max(0, Math.hypot(x - eye[0], y - eye[1], eye[2]) / (RANGE * cell) * 4 - 3));

const eyes = [[0, 0, 2], [130, 77, 2], [2048, 2048, 40], [-300, 900, 300], [2000, -500, 2500]];

test('tiles cover every size exactly once and fit the buffer', () => {
  for (let size = 256; size <= 4096; size += 256) {
    for (const eye of eyes) {
      const tiles = choose(size, eye);
      assert.ok(tiles.length < 4096, `${tiles.length} tiles`);
      const area = tiles.reduce((a, [x, y, c]) =>
        a + Math.max(0, Math.min(size, x + TILE * c) - x) * Math.max(0, Math.min(size, y + TILE * c) - y), 0);
      assert.equal(area, size * size, `size ${size}`);
    }
  }
});

test('levels meet without cracks', () => {
  for (const eye of eyes) {
    const tiles = choose(4096, eye);
    const cellAt = (px, py) => tiles.find(([x, y, c]) => px >= x && py >= y && px < x + TILE * c && py < y + TILE * c)?.[2];
    for (const [x, y, c] of tiles) {
      for (let i = 0; i <= TILE; i += 8) {
        for (const [px, py, qx, qy] of [
          [x + i * c, y, x + i * c, y - 0.5], [x + i * c, y + TILE * c, x + i * c, y + TILE * c + 0.5],
          [x, y + i * c, x - 0.5, y + i * c], [x + TILE * c, y + i * c, x + TILE * c + 0.5, y + i * c]]) {
          const other = cellAt(qx, qy);
          if (!other || other <= c) continue;
          assert.equal(other, c * 2, 'neighbours differ by more than one level');
          assert.equal(morph(px, py, c, eye), 1, 'the finer side has not finished turning');
          assert.equal(morph(px, py, other, eye), 0, 'the coarser side has started turning');
        }
      }
    }
  }
});
