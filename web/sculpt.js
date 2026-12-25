// The Sculpt tab: brush settings, and turning the mouse into strokes.

import { help } from './help.js';
import * as api from './api.js';
import { Stroke, LABELS, softness } from './brush.js';
import { make } from './library.js';
import { READY, ready, shapeStamp } from './stamps.js';

const $ = (id) => document.getElementById(id);
const KINDS = Object.keys(LABELS);
const KEYS = '1234567890-'; // in the same order
const SHAPED = ['ramp', 'stamp']; // laid down once, not painted
const LOOK_BACK = [...SHAPED, 'terrace', 'clone']; // work from the ground before the stroke

export class Sculptor {
  // begin() says whether a stroke may start. finish(label, stroke) saves one.
  // areas() gives the map's areas, or null. say(text, bad) shows a message.
  constructor({ view, begin, finish, areas, say }) {
    Object.assign(this, { view, begin, finish, areas, say });
    this.canvas = view.renderer.domElement;
    this.form = $('sculpt');
    this.field = this.form.elements;
    this.on = false;
    this.stroke = null;
    this.at = null; // where the pointer meets the ground: east, north, up
    this.form.addEventListener('submit', (e) => e.preventDefault());
    this.form.addEventListener('input', ({ target }) => {
      if (target.name === 'stamp') this.field.rises.value = Number(this.chosen.height.toFixed(2));
      if (target.name === 'brush') this.setPicking(false);
      this.labels();
      this.load();
    });
    for (const b of this.form.querySelectorAll('.pick')) b.addEventListener('click', () => this.setPicking(!this.picking));
    $('stamp-image').addEventListener('click', () => $('stamp-file').click());
    $('stamp-file').addEventListener('change', () => {
      const [f] = $('stamp-file').files;
      $('stamp-file').value = '';
      if (f) this.addStamp(f.name, '', f);
    });
    $('delete-stamp').addEventListener('click', () => this.deleteStamp());
    this.map = null; // the open map's id
    this.source = null; // where cloning copies from
    this.offset = null; // from the brush to there, once cloning has begun
    this.past = null; // the snapshot to restore from: { id, heights }
    this.own = []; // saved stamps
    this.values = new Map(); // their contents, once loaded
    this.showStamps('hill');
    this.listStamps();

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
    this.load();
    help(on
      ? 'Drag to sculpt, right-drag to turn, middle-drag to pan, scroll to zoom'
      : 'Drag to turn, right-drag to pan, scroll to zoom');
  }

  get kind() { return this.field.brush.value; }
  get radius() { return Math.min(2 ** this.field.size.value, this.view.size) / 2; }

  // The stamp that is picked. Ready-made ones have no soft edge of their own.
  get chosen() { return [...READY, ...this.own].find((s) => s.id === this.field.stamp.value) ?? READY[0]; }
  get readyMade() { return this.kind === 'stamp' && !this.picking && READY.includes(this.chosen); }

  // Hears which map is open and which snapshots it has.
  setMap(map) {
    if (map?.id !== this.map) {
      this.map = map?.id;
      this.source = this.offset = this.past = null;
    }
    const was = this.field.past.value, list = [...map?.snapshots ?? []].reverse();
    this.field.past.replaceChildren(...list.map((s) => new Option(s.name, s.id)));
    if (list.some((s) => s.id === was)) this.field.past.value = was;
    this.labels();
    this.load();
  }

  // Fetches what the chosen brush needs. Gives true once it is there.
  async load() {
    const { kind, map } = this;
    if (!this.on) return;
    try {
      if (kind === 'restore') {
        const id = this.field.past.value;
        if (!id || this.past?.id === id || this.asked === id) return;
        this.asked = id;
        this.past = null;
        try {
          const { heights } = await api.heights(map, id);
          if (map === this.map && this.asked === id) this.past = { id, heights };
        } finally {
          if (this.asked === id) this.asked = null;
        }
      } else if (kind === 'stamp') {
        const { id, side } = this.chosen;
        if (READY.includes(this.chosen) || this.values.has(id)) return;
        this.values.set(id, null); // on its way
        try {
          this.values.set(id, { side, values: await api.stampValues(id) });
        } finally {
          if (!this.values.get(id)) this.values.delete(id);
        }
      }
    } catch (err) {
      this.say(err.message, true);
    }
  }

  async listStamps() {
    try {
      this.own = await api.listStamps();
      this.showStamps(this.field.stamp.value);
    } catch (err) {
      this.say(err.message, true);
    }
  }

  showStamps(pick) {
    const row = (s) => make('label', { title: s.name }, make('input', { type: 'radio', name: 'stamp', value: s.id, checked: s.id === pick }), s.name);
    $('stamps').replaceChildren($('stamps').firstElementChild, ...[...READY, ...this.own].map(row));
    this.labels();
  }

  async addStamp(file, name, data) {
    this.say('Making the stamp…');
    try {
      const added = await api.addStamp(file, name, data);
      this.own.push(added);
      this.field.rises.value = Number(added.height.toFixed(2));
      this.showStamps(added.id);
      this.load();
      this.say(`Added the stamp "${added.name}". It works on every map.`);
    } catch (err) {
      this.say(err.message, true);
    }
  }

  async deleteStamp() {
    const { chosen } = this;
    if (!confirm(`Delete the stamp "${chosen.name}"? This can't be undone. Maps you used it on stay as they are.`)) return;
    try {
      await api.deleteStamp(chosen.id);
    } catch (err) {
      if (err.status !== 404) return this.say(err.message, true); // or it is gone already
    }
    this.own = this.own.filter((s) => s !== chosen);
    this.values.delete(chosen.id);
    this.field.rises.value = READY[0].height;
    this.showStamps(READY[0].id);
  }

  // Makes a stamp from the square of ground under the brush.
  take([x, y]) {
    const { size, heights } = this.view;
    const side = Math.min(size, 1024, Math.max(2, Math.round(this.radius * 2)));
    const start = (v) => Math.min(size - side, Math.max(0, Math.round(v - side / 2)));
    const x0 = start(x), y0 = start(y), piece = new Float32Array(side * side);
    for (let row = 0; row < side; row++) {
      const from = (y0 + row) * size + x0;
      piece.set(heights.subarray(from, from + side), row * side);
    }
    const name = prompt('Name this stamp', `Piece of ${$('name').value.trim() || 'a map'}`);
    if (name !== null) this.addStamp('piece.r32', name, piece);
  }

  number(name) {
    const v = this.field[name].value;
    return v === '' || !this.field[name].checkValidity() ? undefined : Number(v);
  }

  labels() {
    const d = this.radius * 2;
    this.field.sizeOut.value = `${d < 10 ? d.toFixed(1) : Math.round(d)} m`;
    this.field.strengthOut.value = `${this.field.strength.value}%`;
    this.field.softOut.value = `${this.field.soft.value}%`;
    this.field.turnOut.value = `${this.field.turn.value}°`;
    const { kind, readyMade } = this;
    for (const e of this.form.querySelectorAll('[data-for]')) {
      e.hidden = e.dataset.for !== kind;
      // Settings of other brushes shouldn't stop this one.
      for (const i of e.querySelectorAll('input[type=number]')) i.disabled = e.hidden;
      if (e.matches('label')) e.querySelector('input').disabled = e.hidden;
    }
    for (const e of this.form.querySelectorAll('[data-not]')) {
      e.hidden = e.dataset.not.split(' ').some((k) => k === kind || (k === 'ready' && readyMade));
    }
    $('source-text').textContent = this.source ? `Copying from ${Math.round(this.source[0])} east, ${Math.round(this.source[1])} north` : 'Copy from';
    $('no-past').hidden = this.field.past.length > 0;
    this.field.past.hidden = !this.field.past.length;
    $('delete-stamp').hidden = !this.own.includes(this.chosen);
    $('take-hint').hidden = !(kind === 'stamp' && this.picking);
    this.outline();
  }

  setPicking(on) {
    this.picking = on;
    for (const b of this.form.querySelectorAll('.pick')) b.setAttribute('aria-pressed', on);
    this.canvas.style.cursor = on ? 'crosshair' : '';
    this.labels();
  }

  outline() {
    const { at, kind, picking, field } = this, taking = kind === 'stamp' && picking;
    let mark;
    if (kind === 'clone' && this.source && !picking) mark = this.offset && at ? [at[0] + this.offset[0], at[1] + this.offset[1]] : this.source;
    this.view.setBrush(this.on && at && {
      x: at[0], y: at[1], radius: this.radius, mark,
      inner: this.readyMade || taking ? 1 : 1 - field.soft.value / 100,
      square: taking || (!this.readyMade && field.shape.value === 'square'),
      turn: kind === 'stamp' && !picking ? Number(field.turn.value) : 0,
    });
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
    // A ramp or stamp being moved mustn't get in its own way.
    const hit = view.pointAt(e.offsetX, e.offsetY, SHAPED.includes(this.stroke?.brush.kind) ? this.first : undefined);
    if (hit) return hit;
    const { from, along } = view.ray(e.offsetX, e.offsetY);
    const level = this.at?.[2] ?? view.low, t = (level - from[2]) / along[2];
    if (!(t > 0)) return null;
    const x = from[0] + along[0] * t, y = from[1] + along[1] * t, r = this.radius;
    return x > -r && y > -r && x < view.size + r && y < view.size + r ? [x, y, level] : null;
  }

  down(e) {
    if (!this.on || e.target !== this.canvas || this.view.hands) return;
    this.view.controls.enabled = !this.stroke;
    if (e.button !== 0 || e.altKey) return; // the camera's
    e.stopPropagation();
    if (this.stroke) return;
    this.canvas.focus();
    const at = this.find(e);
    if (!at) return;
    this.at = at;
    let { kind } = this;
    const { view } = this, f = this.field;
    if (this.picking || (['flatten', 'clone'].includes(kind) && (e.ctrlKey || e.metaKey))) {
      if (kind === 'flatten') f.target.value = at[2].toFixed(2);
      else if (at[0] < 0 || at[1] < 0 || at[0] > view.size - 1 || at[1] > view.size - 1) return;
      else if (kind === 'clone') [this.source, this.offset] = [at, null];
      else this.take(at);
      if (kind !== 'stamp') this.say('');
      this.setPicking(false);
      return;
    }
    if (!this.form.checkValidity()) return this.say('Check the highlighted setting.', true);
    const low = this.number('low'), high = this.number('high');
    if (low > high) return this.say('The lowest limit is above the highest.', true);
    if (kind === 'clone' && !this.source) return this.say('Pick a place to copy from first: Ctrl+click it.', true);
    if (kind === 'restore' && !f.past.value) return this.say('There is no snapshot to go back to.', true);
    const stamp = kind === 'stamp' && (READY.includes(this.chosen) ? ready(this.chosen.id) : this.values.get(this.chosen.id));
    if ((kind === 'restore' && this.past?.id !== f.past.value) || (kind === 'stamp' && !stamp)) {
      this.load();
      return this.say('Still loading. Try again in a moment.', true);
    }
    if (!this.begin()) return;
    if (e.shiftKey) kind = { raise: 'lower', lower: 'raise' }[kind] ?? kind;
    const snap = Number(f.snap.value), soft = f.soft.value / 100, square = f.shape.value === 'square';
    if (LOOK_BACK.includes(kind)) {
      if (this.first?.length !== view.heights.length) this.first = new Float32Array(view.heights.length);
      this.first.set(view.heights);
    }
    const areas = this.areas(), extra = { areas: areas?.data, shut: areas?.shut() };
    if (kind === 'flatten') extra.target = this.number('target') ?? at[2];
    if (kind === 'terrace') extra.rise = this.number('rise');
    if (kind === 'restore') extra.past = this.past.heights;
    if (kind === 'clone') {
      this.offset ??= [Math.round(this.source[0] - at[0]), Math.round(this.source[1] - at[1]), at[2] - view.heightAt(this.source[0], this.source[1])];
      const [east, north, up] = this.offset;
      extra.from = [east, north, f.level.checked ? up : 0];
    }
    if (stamp) {
      extra.stamp = shapeStamp(stamp, { radius: this.radius, turn: Number(f.turn.value), height: this.number('rises'),
        square: !this.readyMade && square, weight: this.readyMade ? () => 1 : softness(soft) });
    }
    if (snap && this.loose?.length !== view.heights.length) this.loose = new Float32Array(view.heights.length);
    this.canvas.setPointerCapture(e.pointerId);
    this.stroke = new Stroke(view.heights, view.size, {
      kind, radius: this.radius, strength: f.strength.value / 100, soft, square, low, high, snap, ...extra,
    }, this.loose, this.first);
    this.done = at; // how far along its path the brush has been
    this.start = at;
    if (SHAPED.includes(kind)) this.lay();
    else this.dab(0.08); // so a click does something
    this.time = performance.now();
    const tick = (now) => {
      if (!this.stroke) return;
      if (SHAPED.includes(kind)) this.lay();
      else this.dab(Math.min(0.1, Math.max(0, now - this.time) / 1000));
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
    const apart = Math.max(1, stroke.brush.radius * (stroke.brush.kind === 'erode' ? 0.8 : 1 / 3));
    const steps = Math.min(24, Math.max(1, Math.ceil(Math.hypot(x1 - x0, y1 - y0) / apart)));
    let west = Infinity, south = Infinity, east = -Infinity, north = -Infinity;
    for (let i = 1; i <= steps; i++) {
      const block = stroke.dab(x0 + (x1 - x0) * i / steps, y0 + (y1 - y0) * i / steps, seconds / steps);
      if (!block) continue;
      west = Math.min(west, block[0]); south = Math.min(south, block[1]);
      east = Math.max(east, block[0] + block[2]); north = Math.max(north, block[1] + block[3]);
    }
    this.done = this.at;
    if (west !== Infinity) this.show([west, south, east - west, north - south]);
  }

  show(block) {
    const { stroke, view } = this;
    view.low = Math.min(view.low, stroke.lowest);
    view.high = Math.max(view.high, stroke.highest);
    view.changed(...block);
  }

  // Puts a ramp or stamp where the pointer is now.
  lay() {
    const { stroke, start, at } = this;
    if (this.laid === at) return;
    this.laid = at;
    const block = stroke.brush.kind === 'ramp' ? stroke.ramp(start, at) : stroke.stamp(at[0], at[1]);
    if (block) this.show(block);
    if (stroke.brush.kind !== 'ramp') return;
    const long = Math.hypot(at[0] - start[0], at[1] - start[1]), rise = Math.abs(at[2] - start[2]);
    const slope = rise < 0.01 ? 'level' : `rising ${rise.toFixed(1)} m, 1 in ${(long / rise).toFixed(1)} (${(Math.atan2(rise, long) * 180 / Math.PI).toFixed(1)}°)`;
    this.say(long < 1 ? 'Drag to where the ramp ends.' : `Ramp ${long.toFixed(0)} m long, ${slope}`);
  }

  end() {
    if (!this.stroke) return;
    const { stroke } = this;
    if (SHAPED.includes(stroke.brush.kind)) this.lay(); // the last bit of the drag
    this.stop();
    this.finish(LABELS[stroke.brush.kind], stroke);
  }

  // Puts the ground back as it was before this stroke.
  cancel() {
    if (!this.stroke) return false;
    const { tiles, data } = this.stroke.original();
    this.stop();
    this.view.applyTiles(tiles, data);
    this.say('Dropped. Nothing changed.');
    return true;
  }

  stop() {
    cancelAnimationFrame(this.frame);
    this.stroke = this.laid = null;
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
    const kind = KINDS[KEYS.indexOf(e.key)];
    if (!kind) return false;
    this.field.brush.value = kind;
    this.setPicking(false);
    this.load();
    return true;
  }
}
