// The sketch pad: a small square to paint sea, land, hills and mountains on,
// which the server turns into terrain (internal/terrain/landforms.go).

export const SIDE = 64;
const LETTERS = 'slhm'; // sea, land, hills, mountains
const COLOURS = ['#3f74a6', '#8fae63', '#5f7f3d', '#8d8377'];

// A sketch is written southernmost row first, each run of the same thing as a
// length and a letter.
export function encode(squares) {
  let out = '';
  for (let i = 0, from = 0; i < squares.length; from = i) {
    while (i < squares.length && squares[i] === squares[from]) i++;
    out += `${i - from}${LETTERS[squares[from]]}`;
  }
  return out;
}

// Reads a sketch, or gives null if it isn't one.
export function decode(text) {
  const out = new Uint8Array(SIDE * SIDE);
  let at = 0;
  for (const [, run, letter] of text.matchAll(/(\d*)(\D)/g)) {
    const n = Number(run) || 1, k = LETTERS.indexOf(letter);
    if (k < 0 || at + n > out.length) return null;
    out.fill(k, at, at += n);
  }
  return at === out.length ? out : null;
}

// Paints a round dab. x runs east and y north, in squares.
export function dab(squares, x, y, radius, kind) {
  for (let j = Math.max(0, Math.floor(y - radius)); j < Math.min(SIDE, y + radius + 1); j++) {
    for (let i = Math.max(0, Math.floor(x - radius)); i < Math.min(SIDE, x + radius + 1); i++) {
      if (Math.hypot(i + 0.5 - x, j + 0.5 - y) <= radius) squares[j * SIDE + i] = kind;
    }
  }
}

// Something to start from: an island with hills and a mountain.
export function example() {
  const s = new Uint8Array(SIDE * SIDE);
  for (const [x, y, r, kind] of [[27, 30, 17, 1], [41, 37, 12, 1], [24, 33, 10, 2], [38, 39, 7, 2], [23, 35, 5, 3]]) dab(s, x, y, r, kind);
  return s;
}

export class SketchPad {
  // changed() is called while the sketch is painted.
  constructor(canvas, { kind, radius, changed, undoable }) {
    Object.assign(this, { canvas, kind, radius, changed, undoable });
    canvas.width = canvas.height = SIDE;
    this.context = canvas.getContext('2d');
    this.set(example());
    let last = null;
    const spot = (e) => {
      const r = canvas.getBoundingClientRect();
      return [(e.clientX - r.x) / r.width * SIDE, (1 - (e.clientY - r.y) / r.height) * SIDE];
    };
    const paint = (to) => {
      const from = last ?? to, steps = Math.ceil(Math.hypot(to[0] - from[0], to[1] - from[1])) || 1;
      for (let i = 1; i <= steps; i++) {
        const t = i / steps;
        dab(this.squares, from[0] + (to[0] - from[0]) * t, from[1] + (to[1] - from[1]) * t, this.radius(), this.kind());
      }
      last = to;
      this.draw();
      this.changed();
    };
    canvas.addEventListener('pointerdown', (e) => {
      if (e.button !== 0 || last) return;
      canvas.setPointerCapture(e.pointerId);
      this.keep();
      paint(spot(e));
    });
    canvas.addEventListener('pointermove', (e) => { if (last) paint(spot(e)); });
    for (const type of ['pointerup', 'pointercancel']) canvas.addEventListener(type, () => { last = null; });
  }

  get text() { return encode(this.squares); }

  // Shows another sketch, with nothing to undo.
  set(squares) {
    this.squares = squares;
    this.before = [];
    this.draw();
    this.undoable(false);
  }

  keep() {
    this.before.push(this.squares.slice());
    if (this.before.length > 50) this.before.shift();
    this.undoable(true);
  }

  clear() {
    this.keep();
    this.squares.fill(0);
    this.draw();
    this.changed();
  }

  undo() {
    if (!this.before.length) return;
    this.squares = this.before.pop();
    this.undoable(this.before.length > 0);
    this.draw();
    this.changed();
  }

  draw() {
    for (let y = 0; y < SIDE; y++) {
      for (let x = 0; x < SIDE; x++) {
        this.context.fillStyle = COLOURS[this.squares[y * SIDE + x]];
        this.context.fillRect(x, SIDE - 1 - y, 1, 1);
      }
    }
  }
}
