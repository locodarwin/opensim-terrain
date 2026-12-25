// The Draw tab: roads, water, building pads and the like, drawn on the ground
// and moved about afterwards.

import { help } from './help.js';
import * as api from './api.js';
import { TILE } from './api.js';
import { make } from './library.js';
import { trace, long, padLine, padCorners, turned, closest } from './line.js';

const $ = (id) => document.getElementById(id);
const CLOSED = ['lake', 'harbour'];
const REACH = 11; // how close to a handle a click has to be, in pixels
const curved = ['curved', 'Curve between the points', true];
const rough = ['rough', 'Ragged', '%', 0, 100, 5, 50];

// The settings of each kind: name, label, unit, lowest and highest on the
// slider, step, what it starts at and, if that is higher, the most it can be.
// Those with only a label are to be ticked.
const SETTINGS = {
  road: [['width', 'Width', 'm', 2, 40, 1, 8, 100], ['blend', 'Soft shoulders', 'm', 0, 60, 1, 10, 300], ['slope', 'Steepest', '%', 1, 40, 1, 10, 100],
    ['dry', 'Stay above the water', true], curved],
  river: [['width', 'Width', 'm', 2, 100, 1, 14, 300], ['depth', 'Depth', 'm', 0.5, 20, 0.5, 3, 100],
    ['flood', 'Cut low ground down so it holds water', true], curved],
  channel: [['width', 'Width', 'm', 4, 200, 2, 30, 500], ['depth', 'Depth of water', 'm', 1, 30, 0.5, 6, 100], ['blend', 'Sides get deep over', 'm', 1, 60, 1, 8, 200], curved],
  lake: [['depth', 'Depth', 'm', 0.5, 30, 0.5, 4, 100], ['blend', 'Shore gets deep over', 'm', 1, 100, 1, 15, 500],
    ['flood', 'Dig down to the water level', true], curved],
  harbour: [['depth', 'Depth of water', 'm', 1, 30, 0.5, 8, 100], ['blend', 'Sides get deep over', 'm', 1, 40, 1, 2, 200], ['curved', 'Curve between the points', false]],
  pad: [['round', 'Round', false], ['width', 'Width', 'm', 2, 300, 1, 40, 4096], ['length', 'Length', 'm', 2, 300, 1, 30, 4096],
    ['turn', 'Turn', '°', -180, 180, 5, 0], ['blend', 'Blend edges over', 'm', 0, 100, 1, 10, 1000]],
  ridge: [['height', 'Height', 'm', 1, 200, 1, 25, 1000], ['width', 'Width', 'm', 10, 600, 5, 100, 2000], rough, curved],
  valley: [['height', 'Depth', 'm', 1, 200, 1, 20, 1000], ['width', 'Width', 'm', 10, 600, 5, 100, 2000], rough, curved],
  piece: [['turn', 'Turn', '°', -180, 180, 5, 0], ['scale', 'Size', '%', 25, 400, 5, 100, 1000], ['flip', 'Mirrored', false],
    ['meet', 'Raise or lower it to meet the ground', true], ['height', 'Then raise by', 'm', -100, 100, 1, 0, 1000], ['blend', 'Blend edges over', 'm', 0, 100, 1, 10, 1000]],
  cliff: [['height', 'Height', 'm', 1, 200, 1, 20, 1000], ['slope', 'Steepness', '°', 30, 85, 1, 75, 88], ['width', 'Slopes back over', 'm', 5, 600, 5, 100, 2000],
    rough, ['flip', 'High on the other side', false], curved],
};
const HINTS = {
  road: 'It cuts through rises and fills dips to keep to the steepness you set.',
  river: 'It always runs downhill, from the higher end to the lower. OpenSim has one water level for the region, so higher up the bed stays dry until you add water in-world.',
  channel: 'It is dug below the water level all the way along.',
  lake: 'Off, the lake keeps the height of its lowest shore, and stays dry until you add water in-world.',
  harbour: 'It is dug below the water level, with steep sides for boats to tie up at.',
  pad: '',
  piece: 'Drag it where you want it. Its corners change its size.',
  ridge: 'It fades out at both ends.',
  valley: 'It fades out at both ends.',
  cliff: 'The ticks point to the high side.',
};
const BOXES = ['pad', 'piece']; // placed by their middle, not drawn as a line
const of = (name) => (name === 'rough' || name === 'scale' ? 100 : 1); // settings shown as a percentage
const ORDER = 'Click the ground to add points. Click the last one again, or press Enter, to finish.';
const AROUND = 'Click around the outline. Click the first or last point again, or press Enter, to finish.';

export class Drawer {
  // begin() says whether something may be drawn. saved() waits until the map is
  // saved. change(what) saves a change to the layers and shows it, and gives
  // the server's answer. say(text, bad) shows a message.
  constructor({ view, begin, saved, change, failed, say }) {
    Object.assign(this, { view, begin, saved, change, failed, say });
    this.canvas = view.renderer.domElement;
    this.form = $('draw');
    this.svg = $('lines');
    this.on = false;
    this.map = null;
    this.now = null; // what is being drawn or changed: { id, name, feature }
    this.drawing = false; // points are being added
    this.drag = null;
    this.under = new Map(); // the ground beneath a preview, by tile
    this.turn = 0; // goes up when a preview on its way is no longer wanted
    this.usual = Object.fromEntries(Object.entries(SETTINGS).map(([kind, list]) => [kind,
      Object.fromEntries(list.map((s) => (s.length === 3 ? [s[0], s[2]] : [s[0], s[6] / of(s[0])])))]));

    this.form.addEventListener('submit', (e) => e.preventDefault());
    this.form.addEventListener('input', ({ target }) => (target.name === 'draw' ? this.start(target.value) : this.read(target)));
    this.form.addEventListener('change', ({ target }) => { if (target.name !== 'draw' && this.now?.id) this.save(); });
    const act = (id, job) => $(id).addEventListener('click', job);
    act('draw-finish', () => this.finish());
    act('draw-drop', () => this.drop());
    act('draw-point', () => this.unpoint());
    act('draw-done', () => this.select(null));
    act('draw-delete', () => this.remove());

    const frame = this.canvas.parentElement;
    frame.addEventListener('pointerdown', (e) => this.down(e), true);
    this.canvas.addEventListener('pointermove', (e) => this.move(e));
    this.canvas.addEventListener('pointerup', (e) => { if (e.button === 0) this.up(); });
    this.canvas.addEventListener('pointercancel', () => this.abandon());
    this.show();
  }

  use(on) {
    if (this.on === on) return;
    this.on = on;
    if (on) {
      this.view.setSculpting(true);
      help('Click to draw or pick, drag to move, right-drag to turn, middle-drag to pan, scroll to zoom');
    } else {
      this.settle();
      this.canvas.style.cursor = '';
    }
    this.show();
  }

  // Leaves nothing half-done: saves what is complete and drops the rest.
  settle() {
    this.up();
    if (this.drawing) {
      if (this.enough) this.finish(); else this.drop();
    }
    this.select(null);
    return this.saving;
  }

  // Puts everything away without saving, when the map is closed.
  clear() {
    this.turn++;
    this.drag = this.now = null;
    this.drawing = this.touched = false;
    this.lift();
    this.show();
  }

  // Hears what the open map is made of.
  setMap(map) {
    this.map = map;
    const { now } = this;
    if (now?.id && !this.drag) {
      const layer = map?.layers.find((l) => l.id === now.id);
      if (!layer) this.now = null;
      else if (!this.saving && !this.touched) this.now = { id: layer.id, name: layer.name, feature: structuredClone(layer.feature) };
    }
    this.show();
  }

  get features() { return this.map?.layers.filter((l) => l.feature && !l.hidden) ?? []; }
  get least() { const { kind } = this.now.feature; return BOXES.includes(kind) ? 1 : CLOSED.includes(kind) ? 3 : 2; }
  get enough() { return this.now.feature.points.length >= this.least; }

  // ---- Starting and finishing

  start(kind) {
    this.settle();
    if (!this.begin()) return this.show();
    this.saved().catch(() => {}); // the reason is on screen
    this.now = { id: '', name: kind, feature: { kind, points: [], ...this.usual[kind] } };
    this.drawing = true;
    this.show();
  }

  select(id) {
    if (this.drawing) this.drop();
    const layer = this.map?.layers.find((l) => l.id === id);
    this.now = layer?.feature ? { id, name: layer.name, feature: structuredClone(layer.feature) } : null;
    this.show();
  }

  finish() {
    if (!this.drawing || !this.enough) return;
    this.drawing = false;
    this.save();
    this.show();
  }

  drop() {
    if (!this.drawing) return;
    this.clear();
    this.say('Dropped. Nothing changed.');
  }

  async remove() {
    const { now } = this;
    if (!now?.id) return this.drop();
    this.now = null;
    this.show();
    await this.saving;
    this.change({ id: now.id, delete: true }).catch(this.failed);
  }

  // Takes the last point back. Gives true if there was one.
  back() {
    if (!this.drawing || !this.now.feature.points.length) return false;
    this.now.feature.points.pop();
    this.ask();
    this.show();
    return true;
  }

  // Takes away the last point while drawing, or the one that was picked.
  unpoint() {
    if (this.drawing) return this.back();
    const { points } = this.now.feature;
    if (points.length <= this.least) return this.say('It has as few points as it can. Use Delete to remove all of it.');
    if (!points[this.last]) return this.say('Click the point first.');
    points.splice(this.last, 1);
    this.last = undefined;
    this.save();
    this.show();
  }

  // ---- Showing and saving

  get body() {
    const feature = { ...this.now.feature, water: Number($('water').value) };
    return { id: this.now.id, feature };
  }

  // Shows what the drawing does to the ground. One request at a time: the
  // latest is asked for when the one before has arrived.
  async ask() {
    this.again = true;
    if (this.asking) return;
    this.asking = true;
    while (this.again) {
      this.again = false;
      await this.saving;
      if (!this.now) break;
      const { turn } = this;
      if (!this.enough) { this.lift(); continue; }
      try {
        await this.saved();
        if (turn !== this.turn || !this.now) continue;
        const { tiles, data } = await api.changeLayers(this.map.id, { try: true, ...this.body });
        if (turn !== this.turn || !this.now) continue;
        this.lay(tiles, data);
        this.describe();
      } catch (err) {
        if (turn === this.turn) this.failed(err);
      }
    }
    this.asking = false;
  }

  describe() {
    const { now } = this, { feature } = now, line = this.line(feature, 2);
    if (feature.kind === 'piece') return this.say(`${now.name}, ${Math.round(feature.width * feature.scale)} by ${Math.round(feature.length * feature.scale)} m`);
    if (feature.kind === 'pad') return this.say(`Building pad, ${Math.round(feature.width)} ${feature.round ? 'm across' : `by ${Math.round(feature.length)} m`}`);
    if (!CLOSED.includes(feature.kind)) return this.say(`${title(now.name)}, ${Math.round(long(line)).toLocaleString()} m long`);
    const area = Math.abs(line.reduce((sum, [x, y], i) => sum + (i ? line[i - 1][0] * y - x * line[i - 1][1] : 0), 0)) / 2;
    this.say(`${title(now.name)}, ${Math.round(area).toLocaleString()} m²`);
  }

  // Saves the drawing as it is now, after whatever is being saved already.
  save() {
    const { now } = this, body = structuredClone(this.body), was = this.map?.layers.find((l) => l.id === now.id)?.feature;
    if (was && sameFeature(was, body.feature)) return;
    this.turn++;
    this.again = this.touched = false;
    const mine = this.saving = (async (before) => {
      await before;
      try {
        await this.saved();
        const answer = await this.change({ ...body, id: now.id });
        if (answer && this.now === now) now.id = answer.drawn;
      } catch (err) {
        this.lift();
        if (this.now === now) this.now = null;
        this.failed(err);
      }
      if (this.saving !== mine) return;
      this.saving = null;
      this.setMap(this.map);
    })(this.saving);
  }

  // Puts a preview on the map, keeping the ground beneath it.
  lay(tiles, data) {
    const { view, under } = this, next = new Set(tiles), all = [...tiles];
    for (const t of under.keys()) if (!next.has(t)) all.push(t);
    const values = new Float32Array(all.length * TILE * TILE);
    values.set(data);
    all.forEach((t, i) => {
      if (i >= tiles.length) {
        values.set(under.get(t), i * TILE * TILE);
        under.delete(t);
      } else if (!under.has(t)) under.set(t, view.tile(t));
    });
    view.applyTiles(all, values);
  }

  // Takes a preview off again.
  lift() { if (this.under.size) this.lay([], new Float32Array()); }

  // ---- Settings

  show() {
    const { now, drawing } = this, kind = now?.feature.kind;
    for (const r of this.form.draw) r.checked = drawing && r.value === kind;
    $('draw-hint').hidden = Boolean(now);
    $('draw-settings').hidden = !now;
    $('draw-finish').hidden = $('draw-drop').hidden = !drawing;
    $('draw-done').hidden = $('draw-delete').hidden = drawing;
    $('draw-point').hidden = !this.now || BOXES.includes(this.now.feature.kind) || (drawing ? !this.now.feature.points.length : this.last === undefined);
    $('draw-limits').classList.toggle('aside', kind === 'piece'); // pieces ignore the selection
    if (now) {
      $('draw-finish').hidden ||= kind === 'pad';
      $('draw-finish').disabled = !this.enough;
      $('draw-name').textContent = drawing ? (kind === 'pad' ? 'Drag from corner to corner.' : CLOSED.includes(kind) ? AROUND : ORDER)
        : `${now.name}: drag ${BOXES.includes(kind) ? 'it or its corners' : 'its points or the line itself to move it'}.${BOXES.includes(kind) ? '' : ' Drag a small dot to add a point. Delete removes the last point you moved.'}`;
      $('draw-about').textContent = HINTS[kind];
      $('draw-about').hidden = !HINTS[kind];
      if (this.shown !== kind) this.build(kind);
      this.fill();
    }
    this.place();
  }

  // Makes the fields of a kind.
  build(kind) {
    this.shown = kind;
    $('draw-fields').replaceChildren(...SETTINGS[kind].map((s) => {
      const [name, label, unit, min, max, step, , most = max] = s;
      if (s.length === 3) return make('label', { className: 'check' }, make('input', { type: 'checkbox', name }), label);
      const number = make('input', { type: 'number', name, min: most > max && min < 0 ? -most : name === 'scale' ? 10 : min, max: most, step: 'any', required: true });
      const slide = make('input', { type: 'range', min, max, step });
      slide.dataset.slides = name;
      slide.setAttribute('aria-label', label);
      return make('div', { className: 'slider' }, make('label', {}, label, make('span', { className: 'unit' }, number, ` ${unit}`)), slide);
    }));
    if (kind === 'pad') {
      $('draw-fields').append(make('label', { className: 'row' }, 'Level at', make('span', { className: 'unit' },
        make('input', { type: 'number', name: 'level', min: -100, max: 4000, step: 'any', placeholder: 'average' }), ' m')));
    }
  }

  fill() {
    const { feature } = this.now;
    for (const i of $('draw-fields').querySelectorAll('input')) {
      if (i === document.activeElement && i.type === 'number') continue; // being typed in
      const name = i.name || i.dataset.slides, v = feature[name] ?? (name === 'level' ? '' : 0);
      if (i.type === 'checkbox') i.checked = Boolean(v);
      else i.value = name === 'level' && v === '' ? '' : Math.round(v * of(name) * 100) / 100;
    }
    const length = $('draw-fields').querySelector('[name=length]');
    if (length) length.closest('.slider').hidden = feature.round;
    const turn = $('draw-fields').querySelector('[name=turn]');
    if (turn) turn.closest('.slider').hidden = feature.round;
  }

  // Takes in a setting that was changed.
  read(input) {
    const { now } = this, name = input.name || input.dataset.slides;
    if (!now || !name) return;
    if (!input.checkValidity()) return this.say('Check the highlighted setting.', true);
    const { feature } = now;
    if (input.type === 'checkbox') feature[name] = input.checked;
    else if (input.value === '') delete feature[name];
    else feature[name] = Number(input.value) / of(name);
    this.touched = true;
    if (feature.kind !== 'piece' && name in this.usual[feature.kind]) this.usual[feature.kind][name] = feature[name];
    this.fill();
    this.place();
    this.ask();
  }

  waterMoved() { if (this.drawing) this.ask(); }

  // ---- The mouse

  // Where a pointer is on the ground, or beside the map at the last height.
  find(e) {
    const { view } = this, at = view.pointAt(e.offsetX, e.offsetY, this.drag ? this.still : undefined) ?? view.planeAt(e.offsetX, e.offsetY, this.level ?? view.low);
    if (!at) return null;
    this.level = at[2];
    return at.slice(0, 2).map((v) => Math.round(Math.min(view.size * 1.5, Math.max(-view.size / 2, v)) * 10) / 10);
  }

  // What is under the pointer: { point }, { mid } or { corner } of the drawing,
  // { line } if it is on its line, or { other } for another's.
  hit(e) {
    const more = e.pointerType === 'touch' ? 2 : 1; // fingers are less exact
    const near = (p, reach = REACH) => {
      const s = p && this.view.onScreen(...p);
      return s && Math.hypot(s[0] - e.offsetX, s[1] - e.offsetY) <= reach * more;
    };
    const on = (feature) => {
      const line = this.line(feature).map((p) => this.view.onScreen(p[0], p[1]));
      return line.every(Boolean) && closest(line, [e.offsetX, e.offsetY]).away <= 8 * more;
    };
    if (this.now) {
      const { feature } = this.now, { points } = feature;
      if (BOXES.includes(feature.kind)) {
        const corner = points.length ? this.corners(feature).findIndex((p) => near(p)) : -1;
        if (corner >= 0) return { corner };
      }
      const point = points.findLastIndex((p) => near(p));
      if (point >= 0) return { point };
      if (this.drawing) return null;
      const mid = this.mids(feature).find((m) => near(m.at, 9));
      if (mid) return { mid };
      if (on(feature) || (BOXES.includes(feature.kind) && this.inside(feature, e))) return { line: true };
    }
    const other = this.drawing ? null : this.features.findLast((l) => l.id !== this.now?.id && (on(l.feature) || (BOXES.includes(l.feature.kind) && near(l.feature.points[0], 16))));
    return other ? { other: other.id } : null;
  }

  corners(feature) {
    if (!feature.round) return padCorners(real(feature));
    const [x, y] = feature.points[0], r = feature.width / 2;
    return [[x + r, y], [x, y + r], [x - r, y], [x, y - r]];
  }

  inside(it, e) {
    const feature = real(it);
    const at = this.view.pointAt(e.offsetX, e.offsetY);
    if (!at) return false;
    const [x, y] = turned([at[0] - feature.points[0][0], at[1] - feature.points[0][1]], -feature.turn || 0);
    return feature.round ? Math.hypot(x, y) < feature.width / 2 : Math.abs(x) < feature.width / 2 && Math.abs(y) < feature.length / 2;
  }

  down(e) {
    if (!this.on || e.target !== this.canvas || this.view.hands) return;
    this.view.controls.enabled = !this.drag;
    if (e.button !== 0 || e.altKey) return; // the camera's
    e.stopPropagation();
    if (this.drag || this.view.texel !== 1) return;
    this.canvas.focus();
    if (!this.begin()) return;
    const hit = this.hit(e), at = this.find(e);
    if (!at) return;
    if (hit?.other) return this.select(hit.other);
    if (!this.now) return this.say('Pick something to draw first, or click a line that is there to change it.');
    if (!hit && !this.drawing) return this.select(null);
    const { feature } = this.now;
    this.canvas.setPointerCapture(e.pointerId);
    // A drawing that rises under the pointer mustn't get in its own way.
    if (this.still?.length !== this.view.heights.length) this.still = new Float32Array(this.view.heights.length);
    this.still.set(this.view.heights);
    this.drag = { from: at, screen: [e.offsetX, e.offsetY], was: structuredClone(feature), moved: false, ...hit };
    if (hit?.mid) {
      feature.points.splice(hit.mid.after + 1, 0, at);
      Object.assign(this.drag, { point: hit.mid.after + 1, moved: true });
    } else if (!hit) {
      feature.points.push(at);
      this.drag.fresh = true;
      if (feature.kind === 'pad') this.drag.sizing = true; else this.drag.point = feature.points.length - 1;
      this.ask();
    }
    this.last = this.drag.point;
    this.show();
  }

  move(e) {
    if (!this.on) return;
    const { drag, now } = this;
    if (!drag) {
      if (!e.buttons) this.canvas.style.cursor = this.hit(e) ? 'move' : this.drawing ? 'crosshair' : '';
      return;
    }
    if (!drag.moved && Math.hypot(e.offsetX - drag.screen[0], e.offsetY - drag.screen[1]) < 4) return;
    const at = this.find(e);
    if (!at) return;
    drag.moved = true;
    const { feature } = now, [dx, dy] = [at[0] - drag.from[0], at[1] - drag.from[1]];
    const fit = (v) => Math.min(4096, Math.max(2, Math.round(v * 10) / 10));
    if (drag.sizing && feature.round) feature.width = fit(2 * Math.hypot(dx, dy)); // out from the middle
    else if (drag.sizing) this.stretch(feature, drag.from, at, fit);
    else if (drag.corner !== undefined && feature.round) feature.width = fit(2 * Math.hypot(at[0] - feature.points[0][0], at[1] - feature.points[0][1]));
    else if (drag.corner !== undefined && feature.kind === 'piece') {
      const [x, y] = feature.points[0], was = Math.hypot(feature.width, feature.length) / 2;
      feature.scale = Math.min(10, Math.max(0.1, Math.round(Math.hypot(at[0] - x, at[1] - y) / was * 100) / 100));
    } else if (drag.corner !== undefined) this.stretch(feature, padCorners(drag.was)[(drag.corner + 2) % 4], at, fit);
    else if (drag.point !== undefined) feature.points[drag.point] = at;
    else feature.points = drag.was.points.map(([x, y]) => [x + dx, y + dy]);
    this.fill();
    this.place();
    this.ask();
  }

  // Forgets what a drag has done so far.
  abandon() {
    if (!this.drag || !this.now) return;
    this.now.feature = this.drag.was;
    this.drag = null;
    this.view.controls.enabled = true;
    this.turn++;
    this.lift();
    if (this.drawing && this.now.feature.points.length) this.ask();
    this.fill();
    this.show();
  }

  // Makes a pad reach from one corner to the opposite one.
  stretch(feature, a, b, fit) {
    const [w, l] = turned([b[0] - a[0], b[1] - a[1]], -feature.turn || 0);
    feature.width = fit(Math.abs(w));
    feature.length = fit(Math.abs(l));
    feature.points = [[(a[0] + b[0]) / 2, (a[1] + b[1]) / 2]];
  }

  up() {
    const { drag, now } = this;
    if (!drag) return;
    this.drag = null;
    this.view.controls.enabled = true;
    if (!now) return;
    if (this.drawing) {
      const { points } = now.feature, clicked = !drag.moved && !drag.fresh;
      const ends = drag.point === points.length - 1 || (drag.point === 0 && CLOSED.includes(now.feature.kind));
      if (now.feature.kind === 'pad' || (clicked && ends && this.enough)) return this.finish();
    } else if (drag.moved) this.save();
    this.show();
  }

  // ---- The lines on screen

  line(feature, apart = Math.max(3, this.view.size / 120)) {
    if (!feature.points.length) return [];
    return BOXES.includes(feature.kind) ? padLine(real(feature)) : trace(feature.points, { curved: feature.curved, closed: CLOSED.includes(feature.kind) && feature.points.length > 2 }, apart);
  }

  // The places half way between points, where one can be added.
  mids(feature) {
    if (BOXES.includes(feature.kind)) return [];
    const line = this.line(feature), parts = Math.max(0, ...line.map((p) => p[2])) + 1;
    return Array.from({ length: line.length > 1 ? parts : 0 }, (_, after) => {
      const part = line.filter((p, i) => i && p[2] === after);
      return { after, at: part[Math.floor((part.length - 1) / 2)] };
    }).filter((m) => m.at);
  }

  // Draws the lines where the ground they are on is now.
  place() {
    const off = !this.on || this.view.texel !== 1;
    this.svg.toggleAttribute('hidden', off); // SVG has no hidden property
    if (off) return;
    const path = (line) => {
      let pen = 'M', d = '';
      for (const p of line) {
        const s = this.view.onScreen(p[0], p[1]);
        if (!s) { pen = 'M'; continue; }
        d += `${pen}${s[0].toFixed(1)} ${s[1].toFixed(1)}`;
        pen = 'L';
      }
      return d;
    };
    const dot = (p, r, kind) => {
      const s = this.view.onScreen(p[0], p[1]);
      return s ? `<circle class="${kind}" cx="${s[0].toFixed(1)}" cy="${s[1].toFixed(1)}" r="${r}"/>` : '';
    };
    let out = '';
    for (const l of this.features) if (l.id !== this.now?.id) out += `<path class="other" d="${path(this.line(l.feature))}"/>`;
    if (this.now?.feature.points.length) {
      const { feature } = this.now, line = this.line(feature);
      let d = path(line);
      if (feature.kind === 'cliff') {
        const by = this.view.size / 50, every = Math.max(1, Math.floor(line.length / 14));
        for (let i = 1; i < line.length; i += every) {
          const dx = line[i][0] - line[i - 1][0], dy = line[i][1] - line[i - 1][1], k = by / (Math.hypot(dx, dy) || 1) * (feature.flip ? -1 : 1);
          d += path([line[i], [line[i][0] - dy * k, line[i][1] + dx * k]]);
        }
      }
      out += `<path class="under" d="${d}"/><path class="now" d="${d}"/>`;
      if (!this.drawing) for (const m of this.mids(feature)) out += dot(m.at, 4, 'mid');
      if (BOXES.includes(feature.kind)) for (const c of this.corners(feature)) out += dot(c, 6, 'point');
      feature.points.forEach((p, i) => { out += dot(p, 6, i === this.last && !this.drawing ? 'point last' : 'point'); });
    }
    this.svg.innerHTML = out; // only numbers
  }

  // Gives true if the key meant something here.
  key(e) {
    if (!this.on || !this.now) return false;
    if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'z' && !e.shiftKey) return this.back();
    if (e.ctrlKey || e.metaKey || e.altKey) return false;
    if (e.key === 'Enter' && this.drawing && this.enough) {
      this.finish();
      return true;
    }
    if (e.key === 'Escape') {
      if (this.drag && !this.drawing) this.abandon();
      else if (this.drawing) this.drop();
      else this.select(null);
      return true;
    }
    if (e.key === 'Delete' || e.key === 'Backspace') {
      if (this.drag) return true;
      if (!this.drawing && this.last === undefined) this.remove(); else this.unpoint();
      return true;
    }
    return false;
  }
}

// A piece of ground at the size it has now.
function real(feature) {
  return feature.kind === 'piece' ? { ...feature, width: feature.width * feature.scale, length: feature.length * feature.scale } : feature;
}

const title = (s) => s[0].toUpperCase() + s.slice(1);

// The server leaves out settings that are 0 or off.
function sameFeature(a, b) {
  const plain = (f) => JSON.stringify(Object.entries(f).filter(([k, v]) => (v || k === 'level') && k !== 'water').sort(([x], [y]) => (x < y ? -1 : 1)));
  return plain(a) === plain(b);
}
