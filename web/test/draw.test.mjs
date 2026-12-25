import test from 'node:test';
import assert from 'node:assert/strict';
import { bend, trace, long, padCorners, padLine, closest } from '../line.js';

const near = (a, b, by = 0.001) => a.forEach((v, i) => assert.ok(Math.abs(v - b[i]) < by, `${a} is not ${b}`));

test('lines bend as they do on the server', () => {
  near(bend([0, 0], [100, 0], [120, 60], [300, 80], 0.25), [107.2044, 12.1012]); // also in feature_test.go
});

test('a curve goes through its points and says which it is after', () => {
  const points = [[0, 0], [100, 50], [200, 0]];
  const line = trace(points, { curved: true }, 5);
  for (const p of points) assert.ok(line.some((q) => Math.hypot(q[0] - p[0], q[1] - p[1]) < 1e-9));
  assert.equal(line[0][2], 0);
  assert.equal(line.at(-1)[2], 1);
  assert.ok(long(line) > 2 * Math.hypot(100, 50));
});

test('an outline comes back to where it started', () => {
  const line = trace([[0, 0], [10, 0], [10, 10], [0, 10]], { closed: true }, 2);
  near(line.at(-1), [0, 0, 3]);
  assert.equal(long(line), 40);
});

test('two points make a straight line, curved or not', () => {
  for (const [, y] of trace([[0, 0], [30, 0]], { curved: true }, 3)) assert.equal(y, 0);
});

test('pads turn clockwise', () => {
  const pad = { points: [[100, 100]], width: 20, length: 60, turn: 90 };
  near(padCorners(pad)[0], [130, 90]);
  assert.equal(padLine(pad).length, 49);
  assert.ok(Math.abs(long(padLine(pad)) - 160) < 1e-6);
});

test('the closest part of a line is found', () => {
  const { away, part } = closest([[0, 0], [10, 0], [10, 10]], [13, 5]);
  assert.equal(away, 3);
  assert.equal(part, 2);
});
