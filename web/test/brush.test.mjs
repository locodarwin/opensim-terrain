import test from 'node:test';
import assert from 'node:assert/strict';
import { Stroke, meet } from '../brush.js';

const SIZE = 256;
const brush = (o) => ({ kind: 'raise', radius: 20, strength: 0.5, soft: 0.5, square: false, target: 0, snap: 0, ...o });
const land = (f) => Float32Array.from({ length: SIZE * SIZE }, (_, i) => f(i % SIZE, Math.floor(i / SIZE)));
const at = (h, x, y) => h[y * SIZE + x];
const press = (h, o, x = 128, y = 100, times = 60) => {
  const s = new Stroke(h, SIZE, brush(o), new Float32Array(h.length));
  for (let i = 0; i < times; i++) s.dab(x, y, 1 / 60);
  return s;
};

test('raise and lower are strongest in the middle and stop at the edge', () => {
  for (const [kind, sign] of [['raise', 1], ['lower', -1]]) {
    const h = land(() => 50);
    press(h, { kind });
    const moved = (x, y) => (at(h, x, y) - 50) * sign + 0;
    assert.ok(moved(128, 100) > 1);
    assert.ok(moved(143, 100) > 0 && moved(143, 100) < moved(128, 100));
    assert.equal(moved(149, 100), 0);
    assert.equal(moved(143, 115), 0); // a round brush misses the corners
  }
  const h = land(() => 50);
  press(h, { square: true, soft: 0 });
  assert.ok(Math.abs(at(h, 147, 119) - at(h, 128, 100)) < 1e-4);
});

test('the result does not depend on the frame rate', () => {
  for (const kind of ['raise', 'flatten']) {
    const a = land((x) => x / 4), b = a.slice();
    const s = new Stroke(a, SIZE, brush({ kind, target: 90 })), t = new Stroke(b, SIZE, brush({ kind, target: 90 }));
    for (let i = 0; i < 120; i++) s.dab(128, 100, 1 / 120);
    for (let i = 0; i < 20; i++) t.dab(128, 100, 1 / 20);
    assert.ok(Math.abs(at(a, 130, 100) - at(b, 130, 100)) < 0.01);
  }
});

test('smooth removes bumps, flatten reaches its height, roughen adds bumps', () => {
  const bumpy = land((x, y) => 50 + ((x + y) % 2) * 4);
  press(bumpy, { kind: 'smooth', strength: 1 });
  assert.ok(Math.abs(at(bumpy, 128, 100) - at(bumpy, 129, 100)) < 0.1);
  assert.ok(Math.abs(at(bumpy, 128, 100) - 52) < 0.1);
  const slope = land((x) => x);
  press(slope, { kind: 'flatten', target: 40, strength: 1 });
  assert.ok(Math.abs(at(slope, 130, 100) - 40) < 0.01);
  const level = land(() => 50);
  press(level, { kind: 'roughen' });
  let spread = 0;
  for (let x = 120; x < 136; x++) spread = Math.max(spread, Math.abs(at(level, x, 100) - 50));
  assert.ok(spread > 0.3 && spread < 20, `${spread}`);
});

test('limits stop the brush but leave ground that is already past them', () => {
  const h = land((x) => (x < 128 ? 50 : 70));
  press(h, { high: 60 }, 128, 100, 600);
  assert.equal(at(h, 120, 100), 60);
  assert.equal(at(h, 136, 100), 70);
  const deep = land(() => -99);
  press(deep, { kind: 'lower' }, 128, 100, 600);
  assert.equal(at(deep, 128, 100), -100);
});

test('snapped heights are whole steps, and slow brushes still move them', () => {
  const h = land(() => 50.2);
  press(h, { snap: 0.5, strength: 0.05, high: 51.3 }, 128, 100, 600);
  assert.equal(at(h, 128, 100), 51); // 51.5 would be past the limit
  for (let x = 110; x < 147; x++) assert.equal(at(h, x, 100) % 0.5, 0);
  assert.equal(at(h, 60, 100), Math.fround(50.2)); // out of reach
});

test('a stroke knows what it changed, and can put it back', () => {
  const before = land((x, y) => 50 + Math.sin(x / 9) * Math.cos(y / 7));
  const h = before.slice();
  const s = press(h, {}, 0, 64); // overlaps the map's edge and two tiles
  const { tiles, data } = s.changes();
  assert.deepEqual(tiles, [0, 4]);
  const patched = before.slice();
  const put = (into, p) => p.tiles.forEach((t, i) => {
    for (let k = 0; k < 4096; k++) into[(Math.floor(t / 4) * 64 + Math.floor(k / 64)) * SIZE + (t % 4) * 64 + k % 64] = p.data[i * 4096 + k];
  });
  put(patched, { tiles, data });
  assert.deepEqual(patched, h);
  put(h, s.original());
  assert.deepEqual(h, before);
  assert.equal(press(before.slice(), { high: 10 }).changes().tiles.length, 0);
});

test('a ray finds the ground it can see', () => {
  const h = land((x) => (x > 100 && x < 110 ? 60 : 10));
  const down = meet(h, SIZE, [50, 50, 300], [0, 0, -1], 10, 60);
  assert.ok(Math.abs(down[2] - 10) < 0.1 && down[0] === 50);
  const wall = meet(h, SIZE, [0, 50, 40], [1, 0, 0], 10, 60);
  assert.ok(wall[0] > 99 && wall[0] < 102);
  const far = meet(h, SIZE, [400, 50, 200], [-0.8, 0, -0.6], 10, 60); // from outside the map
  assert.ok(Math.abs(far[0] - (400 - 190 * 0.8 / 0.6)) < 1);
  assert.equal(meet(h, SIZE, [50, 50, 300], [0, 0, 1], 10, 60), null);
  assert.equal(meet(h, SIZE, [500, 500, 300], [0, 0, -1], 10, 60), null);
});
