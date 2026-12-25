// The height curve, worked out as the server does it (internal/terrain/curve.go).

export const STRAIGHT = [0.2, 0.4, 0.6, 0.8];

export function curve(points) {
  const y = [0, ...points, 1], n = y.length - 1;
  const rise = Array.from({ length: n }, (_, i) => y[i + 1] - y[i]);
  const slope = y.map((_, i) => {
    if (i === 0) return rise[0];
    if (i === n) return rise[n - 1];
    return rise[i - 1] > 0 && rise[i] > 0 ? 2 * rise[i - 1] * rise[i] / (rise[i - 1] + rise[i]) : 0;
  });
  return (v) => {
    const at = v * n, i = Math.max(0, Math.min(n - 1, Math.floor(at))), t = at - i, u = 1 - t;
    return y[i] * (1 + 2 * t) * u * u + slope[i] * t * u * u + y[i + 1] * t * t * (3 - 2 * t) - slope[i + 1] * t * t * u;
  };
}
