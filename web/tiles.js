// Chooses which tiles of the map to draw, and how finely, for one frame.
//
// The map is a quadtree. A tile at level L has TILE x TILE cells of 2^L metres.
// Tiles nearer than RANGE * 2^L metres are split into finer ones. In the outer
// quarter of that distance the shader slides every second vertex onto its
// neighbour, so each level has turned into the next one where they meet and no
// cracks show.

export const TILE = 32;
export const RANGE = 200;

// eye is [metres east, metres north, metres above the ground reference].
// visible(x, y, size) says whether a square of ground could be on screen.
// Results go to out as x, y, cell size; the number of tiles is returned.
export function chooseTiles(size, eye, visible, out) {
  let count = 0;
  const near = (x, y, span, range) => {
    const dx = Math.max(x - eye[0], 0, eye[0] - x - span);
    const dy = Math.max(y - eye[1], 0, eye[1] - y - span);
    return dx * dx + dy * dy + eye[2] * eye[2] < range * range;
  };
  const visit = (x, y, cell) => {
    const span = TILE * cell;
    if (x >= size || y >= size || !visible(x, y, span)) return;
    if (cell > 1 && near(x, y, span, RANGE * (cell / 2))) {
      const half = span / 2;
      for (const [i, j] of [[0, 0], [half, 0], [0, half], [half, half]]) visit(x + i, y + j, cell / 2);
      return;
    }
    out[count * 3] = x;
    out[count * 3 + 1] = y;
    out[count * 3 + 2] = cell;
    count++;
  };
  let root = 1;
  while (TILE * root < size) root *= 2;
  visit(0, 0, root);
  return count;
}
