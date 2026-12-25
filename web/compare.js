// Working out how two versions of a map differ.

const SAME = 0.01; // metres; less than this counts as no change

// before and after are the heights of one map at two times. Gives the change at
// each metre of ground, how much was raised and lowered (area in square metres,
// volume in cubic metres, most in metres), and a round number of metres that
// suits a colour scale: nearly all of the change is within it.
export function differences(before, after) {
  const change = new Float32Array(after.length);
  const raised = { area: 0, volume: 0, most: 0 }, lowered = { area: 0, volume: 0, most: 0 };
  for (let i = 0; i < change.length; i++) {
    const d = change[i] = after[i] - before[i];
    const size = Math.abs(d);
    if (size < SAME) continue;
    const side = d > 0 ? raised : lowered;
    side.area++;
    side.volume += size;
    if (size > side.most) side.most = size;
  }
  const area = raised.area + lowered.area, sample = [];
  const every = Math.max(1, Math.floor(area / 50000));
  for (let i = 0, n = 0; i < change.length; i++) {
    const size = Math.abs(change[i]);
    if (size >= SAME && n++ % every === 0) sample.push(size);
  }
  sample.sort((a, b) => a - b);
  return { change, raised, lowered, scale: round(sample[Math.floor(sample.length * 0.98)] ?? 1) };
}

// The next round number up.
function round(v) {
  const ten = 10 ** Math.floor(Math.log10(v));
  return Number(([1, 1.5, 2, 3, 4, 5, 7.5, 10].find((n) => n * ten >= v * 0.9999) * ten).toPrecision(2));
}
