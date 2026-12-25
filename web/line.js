// Lines drawn on the ground. Nothing here knows about the page.

// The place t of the way from b to c on a smooth curve through all four. The
// server follows the same one: see bend in internal/terrain/feature.go.
export function bend(a, b, c, d, t) {
  const gap = (p, q) => Math.max(1e-6, Math.sqrt(Math.hypot(q[0] - p[0], q[1] - p[1])));
  const t1 = gap(a, b), t2 = t1 + gap(b, c), t3 = t2 + gap(c, d), at = t1 + (t2 - t1) * t;
  const mix = (p, q, from, to) => [0, 1].map((i) => p[i] + (q[i] - p[i]) * (at - from) / (to - from));
  const ab = mix(a, b, 0, t1), bc = mix(b, c, t1, t2), cd = mix(c, d, t2, t3);
  return mix(mix(ab, bc, 0, t2), mix(bc, cd, t1, t3), t1, t2);
}

// Places along a line, about apart metres from one to the next. Each has a
// third number: which of the points it comes after.
export function trace(points, { curved, closed }, apart) {
  const n = points.length;
  if (n < 2) return points.map((p, i) => [...p, i]);
  const at = (i) => {
    if (closed) return points[(i + n) % n];
    if (i < 0) return [0, 1].map((k) => 2 * points[0][k] - points[1][k]);
    if (i >= n) return [0, 1].map((k) => 2 * points[n - 1][k] - points[n - 2][k]);
    return points[i];
  };
  const out = [[...points[0], 0]];
  for (let i = 0; i < (closed ? n : n - 1); i++) {
    const a = at(i), b = at(i + 1);
    const k = Math.max(1, Math.min(200, Math.ceil(Math.hypot(b[0] - a[0], b[1] - a[1]) / apart)));
    for (let j = 1; j <= k; j++) {
      const t = j / k;
      const p = j === k ? b : curved && n > 2 ? bend(at(i - 1), a, b, at(i + 2), t) : [a[0] + (b[0] - a[0]) * t, a[1] + (b[1] - a[1]) * t];
      out.push([...p, i]);
    }
  }
  return out;
}

export const long = (line) => line.reduce((sum, p, i) => sum + (i ? Math.hypot(p[0] - line[i - 1][0], p[1] - line[i - 1][1]) : 0), 0);

// The outline of a building pad.
export function padLine({ points: [[x, y]], width, length, turn = 0, round }) {
  if (round) return Array.from({ length: 73 }, (_, i) => [x + width / 2 * Math.sin(i * Math.PI / 36), y + width / 2 * Math.cos(i * Math.PI / 36)]);
  const corners = padCorners({ points: [[x, y]], width, length, turn });
  return [...corners, corners[0]].flatMap((c, i, all) => (i ? Array.from({ length: 12 }, (_, k) => [0, 1].map((j) => all[i - 1][j] + (c[j] - all[i - 1][j]) * (k + 1) / 12)) : [c]));
}

// Turns a step east and north by so many degrees clockwise.
export function turned([x, y], degrees) {
  const a = degrees * Math.PI / 180;
  return [x * Math.cos(a) + y * Math.sin(a), y * Math.cos(a) - x * Math.sin(a)];
}

export function padCorners({ points: [[x, y]], width, length, turn = 0 }) {
  return [[1, 1], [1, -1], [-1, -1], [-1, 1]].map(([i, j]) => {
    const [dx, dy] = turned([i * width / 2, j * length / 2], turn);
    return [x + dx, y + dy];
  });
}

// How far a place is from the closest part of a line, and which part.
export function closest(line, [x, y]) {
  let best = { away: Infinity, part: 0 };
  for (let i = 1; i < line.length; i++) {
    const [ax, ay] = line[i - 1], dx = line[i][0] - ax, dy = line[i][1] - ay;
    const t = Math.min(1, Math.max(0, ((x - ax) * dx + (y - ay) * dy) / (dx * dx + dy * dy || 1)));
    const away = Math.hypot(x - ax - t * dx, y - ay - t * dy);
    if (away < best.away) best = { away, part: i };
  }
  return best;
}
