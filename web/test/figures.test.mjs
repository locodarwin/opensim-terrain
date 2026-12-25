import test from 'node:test';
import assert from 'node:assert/strict';
import { heightAt, steepness, figures, profile, ticks } from '../figures.js';

const slope = (size, f) => Float32Array.from({ length: size * size }, (_, i) => f(i % size, Math.floor(i / size)));
const near = (a, b, by = 1e-3) => assert.ok(Math.abs(a - b) <= by, `${a} is not ${b}`);

test('heights between the metres and past the edge', () => {
  const h = slope(16, (x, y) => x + 10 * y);
  near(heightAt(h, 16, 2.5, 3.25), 35);
  near(heightAt(h, 16, -5, 99), 150);
  near(heightAt(h, 16, 15, 15), 165);
});

test('steepness is the same whichever way the ground slopes', () => {
  near(steepness(slope(16, (x) => x), 16, 5, 5), 45);
  near(steepness(slope(16, (x, y) => -y), 16, 0, 0), 45);
  near(steepness(slope(16, (x, y) => (x + y) / Math.SQRT2), 16, 15, 8), 45);
  near(steepness(slope(16, () => 7), 16, 3, 3), 0);
});

test('figures of a map that is half sea, a quarter plain and a quarter steep', () => {
  const h = slope(64, (x, y) => (y < 32 ? 5 : x < 32 ? 30 : 30 + 2 * (x - 31)));
  const f = figures(h, 64, 20, { flat: 10, steep: 45 });
  assert.equal(f.land, 2048);
  assert.equal(f.water, 2048);
  assert.equal(f.low, 5);
  assert.equal(f.high, 94);
  near(f.mean, h.reduce((a, b) => a + b) / 4096);
  near(f.landMean, h.slice(2048).reduce((a, b) => a + b) / 2048);
  assert.equal(f.flat, 31 * 31); // not next to the shore or the slope
  assert.ok(f.steep >= 31 * 31 && f.steep <= 34 * 32 + 32, f.steep);
});

test('figures agree with the steepness of each place', () => {
  const h = slope(48, (x, y) => 40 + 9 * Math.sin(x / 5) + 7 * Math.cos(y / 4)), f = figures(h, 48, 30, { flat: 20, steep: 50 });
  let flat = 0, steep = 0;
  for (let y = 0; y < 48; y++) {
    for (let x = 0; x < 48; x++) {
      const d = steepness(h, 48, x, y);
      if (h[y * 48 + x] < 30) continue;
      if (d <= 20) flat++; else if (d > 50) steep++;
    }
  }
  assert.deepEqual([f.flat, f.steep], [flat, steep]);
});

test('a profile measures along the line and over the ground', () => {
  const f = profile(slope(256, (x) => x * 0.75), 256, [10, 10], [110, 10]);
  near(f.flat, 100);
  near(f.along, 125, 0.01);
  near(f.rise, 75, 0.01);
  near(f.slope, 36.87, 0.01);
  near(f.steepest, 36.87, 0.05);
  assert.deepEqual(f.points[0], [0, 7.5]);
  const spot = profile(slope(256, () => 3), 256, [9, 9], [9, 9]);
  assert.equal(spot.flat, 0);
  assert.equal(spot.slope, 0);
  assert.equal(profile(new Float32Array(4096 * 4096), 4096, [0, 0], [4095, 4095]).points.length, 1501);
});

test('ticks are round and inside', () => {
  assert.deepEqual(ticks(0, 100, 5), [0, 20, 40, 60, 80, 100]);
  assert.deepEqual(ticks(-7, 13, 4), [-5, 0, 5, 10]);
  assert.ok(ticks(20, 20.0001, 4).length < 12);
});
