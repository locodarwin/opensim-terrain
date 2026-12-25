// The Sculpt tab: brush settings, and turning the mouse into strokes.

import { Stroke, LABELS, meet } from './brush.js';

const $ = (id) => document.getElementById(id);
const KINDS = Object.keys(LABELS);

export class Sculptor {
  // begin() says whether a stroke may start. finish(label, stroke) saves one.
  constructor({ view, begin, finish, say }) {
    Object.assign(this, { view, begin, finish, say });
    this.canvas = view.renderer.domElement;
    this.form = $('sculpt');
    this.field = this.form.elements;
    this.on = false;
    this.stroke = null;
    this.at = null; // where the pointer meets the ground: east, north, up
    this.form.addEventListener('submit', (e) => e.preventDefault());
    this.form.addEventListener('input', () => this.labels());
    $('pick').addEventListener('click', () => this.setPicking(!this.picking));

    // These hear the pointer before the camera controls do.
    const frame = this.canvas.parentElement;
    frame.addEventListener('pointerdown', (e) => this.down(e), true);
    this.canvas.addEventListener('pointermove', (e) => this.move(e));
    this.canvas.addEventListener('pointerleave', () => { if (!this.stroke) this.hover(null); });
    this.canvas.addEventListener('pointerup', (e) => { if (e.button === 0) this.end(); });
    this.canvas.addEventListener('pointercancel', () => this.cancel());
    addEventListener('blur', () => this.end());
    this.labels();
  }

  // Turns sculpting on or off with its tab.
  use(on) {
    this.on = on;
    if (!on) {
      this.end();
      this.setPicking(false);
      this.hover(null);
    }
    this.view.setSculpting(on);
    this.labels();
    $('help').textContent = on
      ? 'Drag to sculpt, right-drag to turn, middle-drag to pan, scroll to zoom'
      : 'Drag to turn, right-drag to pan, scroll to zoom';
  }

  get kind() { return this.field.brush.value; }
  get radius() { return Math.min(2 ** this.field.size.value, this.view.size) / 2; }

  number(name) {
    const v = this.field[name].value;
    return v === '' || !this.field[name].checkValidity() ? undefined : Number(v);
  }

  labels() {
    const d = this.radius * 2;
    this.field.sizeOut.value = `${d < 10 ? d.toFixed(1) : Math.round(d)} m`;
    this.field.strengthOut.value = `${this.field.strength.value}%`;
    this.field.softOut.value = `${this.field.soft.value}%`;
    $('flatten-height').hidden = this.kind !== 'flatten';
    if (this.kind !== 'flatten') this.setPicking(false);
    this.outline();
  }

  setPicking(on) {
    this.picking = on;
    $('pick').setAttribute('aria-pressed', on);
    this.canvas.style.cursor = on ? 'crosshair' : '';
  }

  outline() {
    this.view.setBrush(this.on && this.at && { x: this.at[0], y: this.at[1], radius: this.radius,
      inner: 1 - this.field.soft.value / 100, square: this.field.shape.value === 'square' });
  }

  hover(at) {
    this.at = at;
    this.outline();
  }

  // Where a pointer event meets the ground. Just off the edge of the map it is
  // where the ground would carry on level, so a brush can overlap the edge.
  find(e) {
    const { view } = this;
    if (!view.heights || view.texel !== 1) return null;
    const { from, along } = view.ray(e.offsetX, e.offsetY);
    const hit = meet(view.heights, view.size, from, along, view.low, view.high);
    if (hit) return hit;
    const level = this.at?.[2] ?? view.low, t = (level - from[2]) / along[2];
    if (!(t > 0)) return null;
    const x = from[0] + along[0] * t, y = from[1] + along[1] * t, r = this.radius;
    return x > -r && y > -r && x < view.size + r && y < view.size + r ? [x, y, level] : null;
  }

  down(e) {
    if (!this.on || e.target !== this.canvas) return;
    this.view.controls.enabled = !this.stroke;
    if (e.button !== 0 || e.altKey) return; // the camera's
    e.stopPropagation();
    if (this.stroke) return;
    this.canvas.focus();
    const at = this.find(e);
    if (!at) return;
    this.at = at;
    if (this.picking || (this.kind === 'flatten' && (e.ctrlKey || e.metaKey))) {
      this.field.target.value = at[2].toFixed(2);
      this.setPicking(false);
      this.outline();
      return;
    }
    if (!this.form.checkValidity()) return this.say('Check the highlighted setting.', true);
    const low = this.number('low'), high = this.number('high');
    if (low > high) return this.say('The lowest limit is above the highest.', true);
    if (!this.begin()) return;
    let { kind } = this;
    if (e.shiftKey) kind = { raise: 'lower', lower: 'raise' }[kind] ?? kind;
    const { view } = this, f = this.field;
    const snap = Number(f.snap.value);
    if (snap && this.loose?.length !== view.heights.length) this.loose = new Float32Array(view.heights.length);
    this.canvas.setPointerCapture(e.pointerId);
    this.stroke = new Stroke(view.heights, view.size, {
      kind, radius: this.radius, strength: f.strength.value / 100, soft: f.soft.value / 100,
      square: f.shape.value === 'square', target: this.number('target') ?? at[2], low, high, snap,
    }, this.loose);
    this.done = at; // how far along its path the brush has been
    this.dab(0.08); // so a click does something
    this.time = performance.now();
    const tick = (now) => {
      if (!this.stroke) return;
      this.dab(Math.min(0.1, Math.max(0, now - this.time) / 1000));
      this.time = now;
      this.frame = requestAnimationFrame(tick);
    };
    this.frame = requestAnimationFrame(tick);
  }

  move(e) {
    if (!this.on || (e.buttons && !this.stroke)) return;
    const at = this.find(e);
    if (at || !this.stroke) this.hover(at);
  }

  // Presses the brush along the way it has moved since the last time.
  dab(seconds) {
    const { stroke, view } = this;
    const [x0, y0] = this.done, [x1, y1] = this.at;
    const steps = Math.min(24, Math.max(1, Math.ceil(Math.hypot(x1 - x0, y1 - y0) / Math.max(1, stroke.brush.radius / 3))));
    let west = Infinity, south = Infinity, east = -Infinity, north = -Infinity;
    for (let i = 1; i <= steps; i++) {
      const block = stroke.dab(x0 + (x1 - x0) * i / steps, y0 + (y1 - y0) * i / steps, seconds / steps);
      if (!block) continue;
      west = Math.min(west, block[0]); south = Math.min(south, block[1]);
      east = Math.max(east, block[0] + block[2]); north = Math.max(north, block[1] + block[3]);
    }
    this.done = this.at;
    if (west === Infinity) return;
    view.low = Math.min(view.low, stroke.lowest);
    view.high = Math.max(view.high, stroke.highest);
    view.changed(west, south, east - west, north - south);
  }

  end() {
    if (!this.stroke) return;
    const { stroke } = this;
    this.stop();
    this.finish(LABELS[stroke.brush.kind], stroke);
  }

  // Puts the ground back as it was before this stroke.
  cancel() {
    if (!this.stroke) return false;
    const { tiles, data } = this.stroke.original();
    this.stop();
    this.view.applyTiles(tiles, data);
    return true;
  }

  stop() {
    cancelAnimationFrame(this.frame);
    this.stroke = null;
    this.view.controls.enabled = true;
  }

  // Gives true if the key meant something here.
  key(e) {
    if (!this.on || e.ctrlKey || e.metaKey || e.altKey) return false;
    const nudge = (name, by) => {
      const f = this.field[name];
      f.value = Number(f.value) + by;
      this.labels();
      return true;
    };
    if (e.key === 'Escape') {
      if (this.picking) this.setPicking(false);
      return this.cancel();
    }
    if (this.stroke) return false;
    if (e.code === 'BracketLeft') return e.shiftKey ? nudge('strength', -5) : nudge('size', -0.2);
    if (e.code === 'BracketRight') return e.shiftKey ? nudge('strength', 5) : nudge('size', 0.2);
    const kind = KINDS[e.key - 1];
    if (!kind) return false;
    this.field.brush.value = kind;
    this.labels();
    return true;
  }
}
