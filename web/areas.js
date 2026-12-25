// Which ground is selected and which is protected. Nothing here knows about
// the page.

export const SELECTED = 1, PROTECTED = 2; // bits in Areas.data

// Shapes to select. Each says which rows of the map it touches, and fills in a
// row: 1 where it covers the ground.
const clamp = (v, size) => Math.min(size, Math.max(0, v));

export const box = ([x0, y0], [x1, y1]) => ({
  rows: [Math.ceil(Math.min(y0, y1)), Math.floor(Math.max(y0, y1)) + 1],
  row(y, out) { out.fill(1, clamp(Math.ceil(Math.min(x0, x1)), out.length), clamp(Math.floor(Math.max(x0, x1)) + 1, out.length)); },
});

export const circle = ([x, y], radius) => ({
  rows: [Math.ceil(y - radius), Math.floor(y + radius) + 1],
  row(j, out) {
    const half = Math.sqrt(Math.max(0, radius * radius - (j - y) ** 2));
    out.fill(1, clamp(Math.ceil(x - half), out.length), clamp(Math.floor(x + half) + 1, out.length));
  },
});

// The inside of a loop through points; where it crosses itself, every other part.
export const loop = (points) => ({
  rows: [Math.ceil(Math.min(...points.map((p) => p[1]))), Math.floor(Math.max(...points.map((p) => p[1]))) + 1],
  row(j, out) {
    const cuts = [];
    points.forEach(([x0, y0], i) => {
      const [x1, y1] = points[(i + 1) % points.length];
      if ((y0 <= j) !== (y1 <= j)) cuts.push(x0 + (x1 - x0) * (j - y0) / (y1 - y0));
    });
    cuts.sort((a, b) => a - b);
    for (let i = 0; i + 1 < cuts.length; i += 2) out.fill(1, clamp(Math.ceil(cuts[i]), out.length), clamp(Math.floor(cuts[i + 1]) + 1, out.length));
  },
});

// Ground between two heights and two steepnesses, in degrees.
export const like = (heights, size, { low = -Infinity, high = Infinity, gentle = 0, steep = 90 }) => ({
  rows: [0, size],
  row(j, out) {
    const south = Math.max(0, j - 1), north = Math.min(size - 1, j + 1);
    for (let i = 0; i < size; i++) {
      const h = heights[j * size + i];
      if (h < low || h > high) continue;
      if (gentle > 0 || steep < 90) {
        const west = Math.max(0, i - 1), east = Math.min(size - 1, i + 1);
        const dx = (heights[j * size + east] - heights[j * size + west]) / (east - west);
        const dy = (heights[north * size + i] - heights[south * size + i]) / (north - south);
        const angle = Math.atan(Math.hypot(dx, dy)) * 180 / Math.PI;
        if (angle < gentle || angle > steep) continue;
      }
      out[i] = 1;
    }
  },
});

export class Areas {
  constructor(size) {
    this.size = size;
    this.data = new Uint8Array(size * size); // one byte for each metre
    this.count();
  }

  // Works out how many square metres each kind has.
  count() {
    const n = [0, 0, 0, 0];
    for (const v of this.data) n[v]++;
    this.selected = n[1] + n[3];
    this.protected = n[2] + n[3];
  }

  // Selects a shape. mode is 'replace', 'add', 'subtract' or 'overlap'.
  select(shape, mode) {
    const { size, data } = this, row = new Uint8Array(size);
    for (let y = 0; y < size; y++) {
      const touched = y >= shape.rows[0] && y < shape.rows[1];
      if (!touched && (mode === 'add' || mode === 'subtract')) continue;
      row.fill(0);
      if (touched) shape.row(y, row);
      for (let x = 0, at = y * size; x < size; x++, at++) {
        const was = data[at], inside = row[x];
        if (mode === 'add') data[at] = was | inside;
        else if (mode === 'subtract') data[at] = was & ~inside;
        else if (mode === 'overlap') data[at] = was & (PROTECTED | inside);
        else data[at] = (was & PROTECTED) | inside;
      }
    }
    this.count();
  }

  // Changes every place by looking its value up in a table of four.
  map(table) {
    const { data } = this;
    for (let i = 0; i < data.length; i++) data[i] = table[data[i]];
    this.count();
  }

  selectAll() { this.map([1, 1, 3, 3]); }
  deselect() { this.map([0, 0, 2, 2]); }
  invert() { this.map([1, 0, 3, 2]); }
  protect() { this.map([0, 2, 2, 2]); } // what is selected, which is then let go
  unprotect() { this.map([0, 1, 2, 1]); } // only what is selected
  unprotectAll() { this.map([0, 1, 0, 1]); }
  selectProtected() { this.map([0, 0, 3, 3]); }

  // Where brushes can't work, as a table by value. Null if they can anywhere.
  shut() {
    if (this.selected) return [1, 0, 1, 1];
    return this.protected ? [0, 0, 1, 1] : null;
  }

  // One kind as the server keeps it: a bit for each metre.
  pack(kind) {
    const { data } = this, out = new Uint8Array(data.length >> 3);
    for (let i = 0; i < data.length; i++) if (data[i] & kind) out[i >> 3] |= 1 << (i & 7);
    return out;
  }

  unpack(kind, bits) {
    const { data } = this;
    for (let i = 0; i < data.length; i++) data[i] = (data[i] & ~kind) | (bits[i >> 3] >> (i & 7) & 1 ? kind : 0);
    this.count();
  }
}
