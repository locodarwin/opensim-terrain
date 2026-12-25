import test from 'node:test';
import assert from 'node:assert/strict';
import { Areas, SELECTED, PROTECTED, box, circle, loop, like } from '../areas.js';
import { curve, STRAIGHT } from '../curve.js';
import { Stroke } from '../brush.js';

const SIZE = 256;
const has = (a, x, y, kind = SELECTED) => Boolean(a.data[y * SIZE + x] & kind);

test('shapes select the ground inside them, in each mode', () => {
  const a = new Areas(SIZE);
  a.select(box([20.4, 50], [10, 30.2]), 'replace');
  assert.equal(a.selected, 11 * 20); // 10 to 20 east, 31 to 50 north
  a.select(circle([100, 100], 10), 'add');
  assert.ok(has(a, 110, 100) && !has(a, 108, 108) && has(a, 10, 31));
  assert.ok(Math.abs(a.selected - 220 - Math.PI * 100) < 10);
  a.select(box([100, 0], [255, 255]), 'subtract');
  assert.ok(!has(a, 100, 100) && has(a, 99, 100));
  a.select(box([0, 0], [255, 60]), 'overlap');
  assert.equal(a.selected, 220);
  a.select(box([-50, -50], [400, 5]), 'replace'); // past the map's edges
  assert.equal(a.selected, 256 * 6);
});

test('a loop selects its inside, also when it is hollow', () => {
  const a = new Areas(SIZE);
  a.select(loop([[10, 10], [110, 10], [110, 110], [60, 40], [10, 110]]), 'replace');
  assert.ok(has(a, 15, 100) && has(a, 105, 100) && !has(a, 60, 80) && has(a, 60, 30));
  a.select(loop([[10, 10], [60, 60], [10, 60], [60, 10]]), 'replace'); // a bow tie
  assert.ok(has(a, 35, 20) && has(a, 35, 50) && !has(a, 15, 35));
});

test('selecting by height and steepness', () => {
  const heights = Float32Array.from({ length: SIZE * SIZE }, (_, i) => (i % SIZE < 100 ? 10 : 10 + (i % SIZE - 99)));
  const a = new Areas(SIZE);
  a.select(like(heights, SIZE, { high: 20 }), 'replace');
  assert.ok(has(a, 0, 0) && has(a, 109, 9) && !has(a, 110, 9));
  a.select(like(heights, SIZE, { gentle: 40, steep: 50 }), 'replace'); // the 45 degree part
  assert.ok(!has(a, 50, 50) && has(a, 200, 50) && has(a, 255, 255));
});

test('protecting, and turning the selection around', () => {
  const a = new Areas(SIZE);
  assert.equal(a.shut(), null);
  a.select(box([0, 0], [9, 9]), 'replace');
  a.protect();
  assert.deepEqual([a.selected, a.protected], [0, 100]);
  a.invert();
  assert.equal(a.selected, SIZE * SIZE); // a protected place can be selected too
  a.deselect();
  a.select(box([0, 0], [4, 9]), 'replace');
  a.unprotect();
  assert.deepEqual([a.selected, a.protected], [50, 50]);
  const b = new Areas(SIZE);
  b.unpack(PROTECTED, a.pack(PROTECTED));
  b.unpack(SELECTED, a.pack(SELECTED));
  assert.deepEqual(b.data, a.data);
});

test('brushes keep to the selection and off protected ground', () => {
  const a = new Areas(SIZE);
  a.select(box([120, 0], [135, 255]), 'replace');
  a.protect();
  const first = new Float32Array(SIZE * SIZE).fill(50);
  for (const kind of ['raise', 'smooth', 'erode', 'ramp']) {
    const h = first.map((v, i) => v + (kind === 'raise' ? 0 : (i * 7919) % 5)), was = h.slice();
    a.select(box([100, 100], [200, 110]), 'replace');
    const s = new Stroke(h, SIZE, { kind, radius: 40, strength: 1, soft: 0.2, square: false, snap: 0, areas: a.data, shut: a.shut() }, null, was);
    if (kind === 'ramp') s.ramp([90, 105, 40], [180, 105, 90]); else for (let i = 0; i < 30; i++) s.dab(128, 105, 1 / 60);
    let moved = 0;
    for (let i = 0; i < h.length; i++) {
      if (a.data[i] !== SELECTED) assert.equal(h[i], was[i], `${kind} at ${i % SIZE}, ${Math.floor(i / SIZE)}`);
      else if (h[i] !== was[i]) moved++;
    }
    assert.ok(moved > 100, `${kind} changed ${moved}`);
  }
});

test('the height curve rises through its points', () => {
  const straight = curve(STRAIGHT), bent = curve([0, 0.1, 0.1, 0.9]);
  let last = 0;
  for (let i = 0; i <= 500; i++) {
    assert.ok(Math.abs(straight(i / 500) - i / 500) < 1e-9);
    const v = bent(i / 500);
    assert.ok(v >= last - 1e-12 && v <= 1 + 1e-12);
    last = v;
  }
  assert.ok(Math.abs(bent(0.8) - 0.9) < 1e-9);
});
