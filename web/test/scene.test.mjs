import test from 'node:test';
import assert from 'node:assert/strict';
import { daylight, shadowHeights, thin } from '../light.js';
import { USUAL, alone, commands, fitting, layerAt, makeTexture } from '../soil.js';
import { move, EYES, WALK, RUN, FLY } from '../walk.js';

const near = (a, b, by, what) => assert.ok(Math.abs(a - b) <= by, `${what ?? ''} ${a} is not ${b}`);

test('the sun goes from east to west by way of the south', () => {
  near(daylight(6).dir[0], 1, 0.01);
  near(daylight(18).dir[0], -1, 0.01);
  const noon = daylight(12).dir;
  assert.ok(noon[1] < 0 && noon[2] > 0.9);
  for (let h = 0; h <= 24; h += 0.25) {
    const l = daylight(h);
    near(Math.hypot(...l.dir), 1, 0.25, `at ${h}`);
    assert.ok(l.dir[2] >= -0.03, `the light is under the ground at ${h}`);
    for (const c of [l.sun, l.under, l.over, l.horizon, l.zenith]) assert.ok(c.every((v) => v >= 0 && v <= 1), `at ${h}: ${c}`);
  }
  assert.ok(daylight(0).sun[0] < 0.3 && daylight(12).sun[0] > 0.7);
});

test('a wall throws a shadow as long as the sun says', () => {
  const n = 64;
  for (const [dx, dy] of [[1, 0], [-1, 0], [0, 1], [0, -1], [0.8, 0.6], [-0.6, 0.8], [0.6, -0.8]]) {
    const heights = new Float32Array(n * n);
    for (let y = 31; y <= 32; y++) for (let x = 31; x <= 32; x++) heights[y * n + x] = 10;
    const out = shadowHeights(heights, n, 1, [dx / Math.SQRT2, dy / Math.SQRT2, Math.SQRT1_2]); // 45 degrees up
    // Away from the light the shadow falls a metre each metre.
    const at = (d) => { const x = Math.round(31.5 - dx * d), y = Math.round(31.5 - dy * d); return out[y * n + x] - heights[y * n + x]; };
    near(at(6), 4.5, 1.6, `${dx},${dy}`);
    assert.ok(at(14) < 0 && at(-6) < 0, `${dx},${dy}: ${at(14)}, ${at(-6)}`);
  }
  const flat = shadowHeights(new Float32Array(n * n), n, 1, daylight(9).dir);
  assert.ok(flat.every((v) => v <= 0));
  assert.deepEqual([...thin(Float32Array.from({ length: 16 }, (_, i) => i), 4, 2)], [0, 2, 8, 10]);
});

test('ground textures go by height as in a viewer', () => {
  assert.equal(layerAt(10, 10, 60), 0);
  near(layerAt(25, 10, 60), 1, 1e-9);
  assert.equal(layerAt(55, 10, 60), 3);
  assert.deepEqual(alone(10, 60), [10, 25, 40, 55]);
  const f = fitting(4, 190, 20);
  near(alone(f.low[0], f.span[0])[3], 190, 1);
  assert.ok(fitting(5, 5, 20).span[0] >= 4 && fitting(5, 5, 20).low[0] === 5);
  assert.equal(commands(USUAL, 20), 'set terrain heights -1 10 60\nset water height 20');
  assert.equal(commands({ low: [1, 2, 3, 4], span: [5, 6, 7, 8.123] }, 20.5).split('\n')[3], 'set terrain heights 3 4 8.12');
});

test('the stand-in textures repeat without a seam', () => {
  const side = 128;
  for (let which = 0; which < 4; which++) {
    const t = makeTexture(which, side), step = (a, b) => Math.abs(t[a] - t[b]) + Math.abs(t[a + 1] - t[b + 1]);
    let seam = 0, inside = 0;
    for (let i = 0; i < side; i++) {
      seam += step(i * side * 4, (i * side + side - 1) * 4) + step(i * 4, ((side - 1) * side + i) * 4);
      inside += step((i * side + 60) * 4, (i * side + 59) * 4) + step((60 * side + i) * 4, (59 * side + i) * 4);
    }
    assert.ok(seam < inside * 1.8, `texture ${which}: ${seam} against ${inside}`);
  }
});

test('walking keeps to the ground and to the speed of an avatar', () => {
  const slope = (x) => x / 10, go = (who, held, seconds) => { for (let i = 0; i < seconds * 50; i++) move(who, held, 0.02, slope, 256); return who; };
  const who = () => ({ x: 100, y: 100, z: 10 + EYES, turn: 0, flying: false });
  let w = go(who(), { ahead: true }, 5);
  near(w.y, 100 + 5 * WALK, 0.01);
  near(w.x, 100, 0.01);
  w = go({ ...who(), turn: Math.PI / 2 }, { ahead: true, fast: true }, 5); // west
  near(w.x, 100 - 5 * RUN, 0.01);
  near(w.z, w.x / 10 + EYES, 0.1);
  w = go({ ...who(), flying: true }, { ahead: true, right: true, up: true }, 2);
  near(Math.hypot(w.x - 100, w.y - 100), 2 * FLY, 0.01);
  assert.ok(w.x > 100 && w.z > 40);
  w = go({ ...w, flying: false }, {}, 6); // falls
  near(w.z, w.x / 10 + EYES, 0.01);
  w = go(who(), { back: true }, 100);
  assert.equal(w.y, 0);
});
