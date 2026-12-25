import { test } from 'node:test';
import assert from 'node:assert/strict';
import { SIDE, dab, decode, encode, example } from '../sketch.js';

test('a sketch survives being written and read', () => {
  const s = Uint8Array.from({ length: SIDE * SIDE }, (_, i) => (i * i + (i >> 3)) % 4);
  assert.deepEqual(decode(encode(s)), s);
  assert.deepEqual(decode(encode(example())), example());
  assert.equal(encode(new Uint8Array(SIDE * SIDE)), '4096s');
});

test('damaged sketches are refused', () => {
  for (const bad of ['', '4095s', '4097s', '4096x', '4096s1l', '4000s96']) assert.equal(decode(bad), null, bad);
});

test('a dab is round and stays on the pad', () => {
  const s = new Uint8Array(SIDE * SIDE);
  dab(s, 32, 32, 5, 1);
  const n = s.reduce((a, b) => a + b);
  assert.ok(Math.abs(n - Math.PI * 25) < 6, String(n));
  dab(s, 0, 0, 3, 2);
  dab(s, SIDE, SIDE, 3, 3);
  assert.equal(s[0], 2);
  assert.equal(s[SIDE * SIDE - 1], 3);
  assert.equal(s[SIDE - 1], 0);
});
