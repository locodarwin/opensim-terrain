// The Select tab: choosing part of the map, and protecting it.

import { help } from './help.js';
import { SELECTED, PROTECTED, box, circle, loop, like } from './areas.js';

const $ = (id) => document.getElementById(id);

export class Selector {
  // begin() says whether a selection may start. areas() gives the map's areas,
  // making them if there are none yet. changed(...kinds) hears which kinds to
  // save. say(text, bad) shows a message.
  // ground takes up, copies or pastes ground: 'lift', 'copy' or 'paste'.
  constructor({ view, begin, areas, changed, ground, say }) {
    Object.assign(this, { view, begin, areas, changed, ground, say });
    this.canvas = view.renderer.domElement;
    this.form = $('select');
    this.field = this.form.elements;
    this.on = false;
    this.drag = null; // { tool, mode, points }
    this.form.addEventListener('submit', (e) => { e.preventDefault(); this.alike(); });
    this.form.addEventListener('input', () => this.labels());

    this.canvas.parentElement.addEventListener('pointerdown', (e) => this.down(e), true);
    this.canvas.addEventListener('pointermove', (e) => this.move(e));
    this.canvas.addEventListener('pointerleave', () => { if (!this.drag) this.hover(null); });
    this.canvas.addEventListener('pointerup', (e) => { if (e.button === 0) this.end(); });
    this.canvas.addEventListener('pointercancel', () => this.cancel());

    const act = (id, kinds, job) => $(id).addEventListener('click', () => {
      if (!this.begin()) return;
      job(this.areas());
      this.changed(...kinds);
    });
    act('select-all', [SELECTED], (a) => a.selectAll());
    act('invert', [SELECTED], (a) => a.invert());
    act('deselect', [SELECTED], (a) => a.deselect());
    act('protect', [PROTECTED, SELECTED], (a) => a.protect());
    act('unprotect', [PROTECTED], (a) => a.unprotect());
    act('unprotect-all', [PROTECTED], (a) => a.unprotectAll());
    act('select-protected', [SELECTED], (a) => a.selectProtected());
    act('under-water', [SELECTED], (a) => a.select(like(view.heights, view.size, { high: view.water }), this.mode()));
    for (const [id, what] of [['lift', 'lift'], ['copy-ground', 'copy'], ['paste-ground', 'paste']]) $(id).addEventListener('click', () => this.ground(what));
    this.labels();
  }

  use(on) {
    this.on = on;
    if (!on) {
      this.cancel();
      this.hover(null);
      return;
    }
    this.view.setSculpting(true);
    help('Drag to select, right-drag to turn, middle-drag to pan, scroll to zoom');
    this.labels();
  }

  get tool() { return this.field.tool.value; }
  get radius() { return Math.min(2 ** this.field.size.value, this.view.size) / 2; }

  // Shift adds and Ctrl takes away, whatever the setting.
  mode(e) {
    if (e?.shiftKey) return 'add';
    if (e?.ctrlKey || e?.metaKey) return 'subtract';
    return this.field.mode.value;
  }

  labels() {
    const d = this.radius * 2;
    this.field.sizeOut.value = `${d < 10 ? d.toFixed(1) : Math.round(d)} m`;
    $('paint-size').hidden = this.tool !== 'paint';
    this.outline();
  }

  // Shows how much is selected and protected. a may be null.
  show(a) {
    const part = (n) => `${n.toLocaleString()} m², ${n === a.data.length ? 'all of the map' : `${(n / a.data.length * 100).toFixed(n / a.data.length < 0.1 ? 1 : 0)}% of the map`}`;
    $('selected-size').textContent = a?.selected ? `Selected: ${part(a.selected)}` : 'Nothing is selected, so tools work everywhere.';
    $('protected-size').textContent = a?.protected ? `Protected: ${part(a.protected)}` : 'Nothing is protected.';
    $('lift').disabled = $('copy-ground').disabled = $('deselect').disabled = $('protect').disabled = !a?.selected;
    $('unprotect').disabled = !a?.selected || !a.protected;
    $('unprotect-all').disabled = $('select-protected').disabled = !a?.protected;
  }

  hover(at) {
    this.at = at;
    this.outline();
  }

  outline() {
    if (!this.on) return;
    const { at } = this;
    this.view.setBrush(this.tool === 'paint' && at && { x: at[0], y: at[1], radius: this.radius, inner: 1 });
  }

  // Where a pointer is on the ground, or beside the map at the last height.
  find(e) {
    return this.view.pointAt(e.offsetX, e.offsetY) ?? this.view.planeAt(e.offsetX, e.offsetY, this.at?.[2] ?? this.view.low);
  }

  down(e) {
    if (!this.on || e.target !== this.canvas || this.view.hands) return;
    this.view.controls.enabled = !this.drag;
    if (e.button !== 0 || e.altKey) return; // the camera's
    e.stopPropagation();
    if (this.drag || this.view.texel !== 1) return;
    this.canvas.focus();
    const at = this.find(e);
    if (!at || !this.begin()) return;
    this.canvas.setPointerCapture(e.pointerId);
    this.at = at;
    this.drag = { tool: this.tool, mode: this.mode(e), points: [at] };
    if (this.drag.tool === 'paint') {
      const a = this.areas();
      this.drag.before = a.data.slice();
      if (this.drag.mode === 'replace') { a.deselect(); this.view.areasChanged(); }
      if (this.drag.mode !== 'subtract') this.drag.mode = 'add';
      this.paint(at, at);
    }
  }

  move(e) {
    if (!this.on || (e.buttons && !this.drag)) return;
    const at = this.find(e), { drag } = this;
    if (!at) return;
    const last = this.at;
    this.hover(at);
    if (!drag) return;
    if (drag.tool === 'paint') return this.paint(last, at);
    if (drag.tool === 'lasso') {
      const [x, y] = drag.points.at(-1);
      if (Math.hypot(at[0] - x, at[1] - y) > 0.7) drag.points.push(at);
    } else drag.points[1] = at;
    this.trace();
  }

  // Marks the ground a round brush passes over.
  paint(from, to) {
    const a = this.areas(), { size, data } = a, r = this.radius;
    const add = this.drag.mode === 'add';
    const steps = Math.max(1, Math.ceil(Math.hypot(to[0] - from[0], to[1] - from[1]) / Math.max(1, r / 3)));
    const x0 = clampTo(Math.ceil(Math.min(from[0], to[0]) - r), size), x1 = clampTo(Math.floor(Math.max(from[0], to[0]) + r) + 1, size);
    const y0 = clampTo(Math.ceil(Math.min(from[1], to[1]) - r), size), y1 = clampTo(Math.floor(Math.max(from[1], to[1]) + r) + 1, size);
    if (x0 >= x1 || y0 >= y1) return;
    const row = new Uint8Array(size);
    const discs = Array.from({ length: steps }, (_, i) => circle([0, 1].map((k) => from[k] + (to[k] - from[k]) * (i + 1) / steps), r));
    for (let y = y0; y < y1; y++) {
      row.fill(0);
      for (const d of discs) if (y >= d.rows[0] && y < d.rows[1]) d.row(y, row);
      for (let x = x0, at = y * size + x0; x < x1; x++, at++) if (row[x]) data[at] = add ? data[at] | SELECTED : data[at] & ~SELECTED;
    }
    this.view.areasChanged(x0, y0, x1 - x0, y1 - y0);
  }

  // The outline of what is being dragged, as places on the ground.
  path() {
    const { tool, points } = this.drag, [a, b = a] = points;
    if (tool === 'lasso') return points;
    if (tool === 'circle') {
      const r = Math.hypot(b[0] - a[0], b[1] - a[1]);
      return Array.from({ length: 96 }, (_, i) => [a[0] + r * Math.cos(i * Math.PI / 48), a[1] + r * Math.sin(i * Math.PI / 48)]);
    }
    const corners = [[a[0], a[1]], [b[0], a[1]], [b[0], b[1]], [a[0], b[1]]];
    return corners.flatMap(([x, y], i) => {
      const [u, v] = corners[(i + 1) % 4];
      return Array.from({ length: 24 }, (_, k) => [x + (u - x) * k / 24, y + (v - y) * k / 24]);
    });
  }

  trace() {
    $('path').toggleAttribute('hidden', !this.drag); // SVG has no hidden property
    if (!this.drag) return;
    const text = this.path().map(([x, y]) => this.view.onScreen(x, y)?.map((v) => v.toFixed(1)).join()).filter(Boolean).join(' ');
    for (const line of $('path').children) line.setAttribute('points', text);
  }

  end() {
    const { drag } = this;
    if (!drag) return;
    const a = this.areas(), [from, to = from] = drag.points;
    const far = Math.hypot(to[0] - from[0], to[1] - from[1]);
    if (drag.tool === 'paint') a.count();
    else if (drag.tool === 'lasso' ? drag.points.length < 3 : far < 1) {
      this.stop();
      return this.say('Drag across the ground to select it.');
    } else {
      a.select(drag.tool === 'box' ? box(from, to) : drag.tool === 'circle' ? circle(from, far) : loop(drag.points), drag.mode);
    }
    this.stop();
    this.changed(SELECTED);
  }

  // Gives true if there was something to drop.
  cancel() {
    const { drag } = this;
    if (!drag) return false;
    if (drag.before) {
      const a = this.areas();
      a.data.set(drag.before);
      a.count();
      this.view.areasChanged();
    }
    this.stop();
    return true;
  }

  stop() {
    this.drag = null;
    this.view.controls.enabled = true;
    this.trace();
  }

  // Selects by height and steepness.
  alike() {
    const f = this.field, number = (name) => (f[name].value === '' ? undefined : Number(f[name].value));
    const [low, high, gentle, steep] = ['low', 'high', 'gentle', 'steep'].map(number);
    if ([low, high, gentle, steep].every((v) => v === undefined)) return this.say('Fill in a height or a steepness first.', true);
    if (low > high || gentle > steep) return this.say('The first number of a pair has to be the lower one.', true);
    if (this.view.texel !== 1 || !this.begin()) return;
    this.areas().select(like(this.view.heights, this.view.size, { low, high, gentle, steep }), this.mode());
    this.changed(SELECTED);
  }

  key(e) {
    if (!this.on) return false;
    const what = (e.ctrlKey || e.metaKey) && !e.altKey && !e.shiftKey && { c: 'copy', v: 'paste' }[e.key.toLowerCase()];
    if (what && !$(`${what}-ground`).disabled) {
      this.ground(what);
      return true;
    }
    return e.key === 'Escape' && this.cancel();
  }
}

const clampTo = (v, size) => Math.min(size, Math.max(0, v));
