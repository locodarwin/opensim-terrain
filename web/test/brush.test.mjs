import test from 'node:test';
import assert from 'node:assert/strict';
import { Stroke, meet, terraced, softness } from '../brush.js';
import { READY, ready, shapeStamp } from '../stamps.js';
import { differences } from '../compare.js';

const SIZE = 256;
const brush = (o) => ({ kind: 'raise', radius: 20, strength: 0.5, soft: 0.5, square: false, target: 0, snap: 0, ...o });
const land = (f) => Float32Array.from({ length: SIZE * SIZE }, (_, i) => f(i % SIZE, Math.floor(i / SIZE)));
const at = (h, x, y) => h[y * SIZE + x];
const press = (h, o, x = 128, y = 100, times = 60) => {
  const s = new Stroke(h, SIZE, brush(o), new Float32Array(h.length), h.slice());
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

test('terrace cuts level steps, however long it is held', () => {
  const h = land((x) => 20 + x / 8);
  press(h, { kind: 'terrace', rise: 5, strength: 1, soft: 0, radius: 60 }, 128, 100, 200);
  const once = h.slice();
  assert.equal(terraced(31, 5), 30);
  assert.equal(terraced(34, 5), 35);
  assert.ok(Math.abs(at(h, 88, 100) - 30) < 0.01 && Math.abs(at(h, 112, 100) - 35) < 0.01);
  assert.ok(at(h, 100, 100) > 31 && at(h, 100, 100) < 34); // the slope between them is still a slope
  press(h, { kind: 'terrace', rise: 5, strength: 1, soft: 0, radius: 60 }, 128, 100, 1);
  assert.ok(Math.abs(at(h, 88, 100) - at(once, 88, 100)) < 0.01);
});

test('clone copies ground, also where the two places overlap', () => {
  const shape = (x, y) => 30 + 8 * Math.sin(x / 11) + 5 * Math.cos(y / 6);
  const h = land(shape);
  press(h, { kind: 'clone', from: [-15, 7, 3], strength: 1, soft: 0 }, 128, 100, 200);
  for (const [x, y] of [[128, 100], [115, 110], [140, 95]]) assert.ok(Math.abs(at(h, x, y) - shape(x - 15, y + 7) - 3) < 0.01);
  const edge = land(shape);
  press(edge, { kind: 'clone', from: [-120, 0, 0], strength: 1, soft: 0 }, 128, 100, 200);
  assert.equal(at(edge, 115, 100), Math.fround(shape(115, 100))); // there is nothing to copy there
  assert.ok(Math.abs(at(edge, 130, 100) - shape(10, 100)) < 0.01);
});

test('restore brings back other heights only under the brush', () => {
  const h = land(() => 50), past = land((x) => x / 4);
  press(h, { kind: 'restore', past, strength: 1, soft: 0 }, 128, 100, 200);
  assert.ok(Math.abs(at(h, 135, 100) - 135 / 4) < 0.01);
  assert.equal(at(h, 160, 100), 50);
});

test('erosion wears slopes, stays under the brush and makes no spikes', () => {
  const shape = (x, y) => 20 + 60 * Math.exp(-((x - 128) ** 2 + (y - 128) ** 2) / 1500) + Math.sin(x * 1.3) * Math.cos(y * 1.7) * 0.4;
  const h = land(shape);
  press(h, { kind: 'erode', radius: 50, strength: 1, soft: 0.3 }, 128, 128, 240);
  let worn = 0, most = 0, spike = 0;
  for (let y = 70; y < 186; y++) {
    for (let x = 70; x < 186; x++) {
      const d = at(h, x, y) - shape(x, y);
      if (Math.hypot(x - 128, y - 128) > 50) assert.ok(Math.abs(d) < 1e-4);
      worn += Math.abs(d);
      most = Math.max(most, Math.abs(d));
      spike = Math.max(spike, Math.abs(at(h, x, y) - (at(h, x - 1, y) + at(h, x + 1, y) + at(h, x, y - 1) + at(h, x, y + 1)) / 4));
    }
  }
  assert.ok(worn / 7850 > 0.2, `mean change ${worn / 7850}`);
  assert.ok(most < 25 && spike < 3, `most ${most}, spike ${spike}`);
});

test('a ramp is even, and moving it leaves nothing behind', () => {
  const before = land((x, y) => 40 + 6 * Math.sin(x / 9) + 3 * Math.cos(y / 5)), h = before.slice();
  const s = new Stroke(h, SIZE, brush({ kind: 'ramp', radius: 10, soft: 0.4, square: true }), null, before.slice());
  s.ramp([20, 40, 30], [240, 220, 90]);
  s.ramp([50, 60, 30], [150, 60, 50]);
  for (const x of [50, 75, 100, 150]) assert.ok(Math.abs(at(h, x, 60) - (30 + (x - 50) / 5)) < 1e-4);
  assert.ok(Math.abs(at(h, 100, 64) - 40) < 1e-4);
  for (let y = 0; y < SIZE; y++) {
    for (let x = 0; x < SIZE; x++) {
      if (x < 50 || x > 150 || Math.abs(y - 60) > 10) assert.equal(at(h, x, y), at(before, x, y));
    }
  }
  assert.ok(s.changes().tiles.length <= 6);
  s.ramp([50, 60, 30], [50, 60, 30]);
  assert.deepEqual(h, before);
});

test('ready-made stamps end level, and land where they are put', () => {
  for (const { id, height } of READY) {
    const { side, values } = shapeStamp(ready(id), { radius: 40, turn: 30, height, square: false, weight: () => 1 });
    assert.equal(side, 81);
    for (let i = 0; i < side; i++) for (const k of [i, i * side, i * side + side - 1]) assert.ok(Math.abs(values[k]) < height * 0.03, `${id} ${values[k]}`);
    const low = Math.min(...values), high = Math.max(...values);
    assert.ok(high - low > height * 0.8 && high - low < height * 1.15, `${id} from ${low} to ${high}`);
  }
  const before = land(() => 20), h = before.slice();
  const stamp = shapeStamp(ready('hill'), { radius: 20, turn: 0, height: 10, square: false, weight: () => 1 });
  const s = new Stroke(h, SIZE, brush({ kind: 'stamp', stamp, high: 28 }), null, before.slice());
  s.stamp(200, 200);
  s.stamp(5, 100); // over the edge
  assert.equal(at(h, 5, 100), 28);
  assert.equal(at(h, 200, 200), 20);
});

test('a stamp turns clockwise and keeps its size and height', () => {
  const side = 64, values = new Float32Array(side * side);
  for (let j = 44; j < 60; j++) for (let i = 28; i < 36; i++) values[j * side + i] = 1; // a block in the north
  const turned = (turn) => shapeStamp({ side, values }, { radius: 32, turn, height: 5, square: true, weight: softness(0) });
  const near = (s, x, y) => s.values[(y + (s.side >> 1)) * s.side + x + (s.side >> 1)];
  assert.ok(Math.abs(near(turned(0), 0, 20) - 5) < 0.01 && Math.abs(near(turned(0), 20, 0)) < 0.01);
  assert.ok(Math.abs(near(turned(90), 20, 0) - 5) < 0.01 && Math.abs(near(turned(90), 0, 20)) < 0.01);
  assert.ok(turned(45).side > turned(0).side); // room for its corners
});

test('differences measures what was raised and lowered', () => {
  const a = land(() => 50), b = a.slice();
  for (let i = 0; i < 100; i++) b[i] += 4;
  for (let i = 500; i < 550; i++) b[i] -= 1.5;
  b[900] += 0.001;
  const { change, raised, lowered, scale } = differences(a, b);
  assert.deepEqual([raised, lowered, scale], [{ area: 100, volume: 400, most: 4 }, { area: 50, volume: 75, most: 1.5 }, 4]);
  assert.equal(change[510], -1.5);
  assert.equal(differences(a, a).scale, 1);
});
