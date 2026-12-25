// The Generate tab: the settings that make new terrain.

import * as api from './api.js';
import { make } from './library.js';
import { curve, STRAIGHT } from './curve.js';
import { SketchPad, decode, example } from './sketch.js';

const $ = (id) => document.getElementById(id);
const usual = {
  flat: [0, 25], hills: [12, 45], mountains: [8, 190], island: [2, 70], volcano: [2, 160],
  valley: [18, 150], canyons: [18, 90], mesas: [21, 95], dunes: [21, 45],
};
// These have their coast at the water level, so their heights go with it.
const coastal = { archipelago: [-18, 40], coast: [-18, 50], lagoon: [-14, 10], sketch: [-18, 90] };
const POINTS = ['north', 'north-east', 'east', 'south-east', 'south', 'south-west', 'west', 'north-west'];
const PREVIEW_SIDE = 512; // heights along a side while a setting is being dragged

// Settings to start from. feature is a share of the map's side.
const PRESETS = [
  { name: 'Rolling hills', kind: 'hills', min: 14, max: 42, feature: 0.5, roughness: 0.3 },
  { name: 'Water meadows', kind: 'hills', min: 16, max: 36, feature: 0.35, roughness: 0.35, curve: [0.25, 0.42, 0.55, 0.75] },
  { name: 'High moor', kind: 'hills', min: 21, max: 80, feature: 0.7, roughness: 0.6, curve: [0.3, 0.58, 0.72, 0.84] },
  { name: 'Foothills', kind: 'mountains', min: 14, max: 95, feature: 0.35, roughness: 0.4, curve: [0.1, 0.22, 0.42, 0.7] },
  { name: 'Alpine peaks', kind: 'mountains', min: 15, max: 270, feature: 0.6, roughness: 0.6, curve: [0.08, 0.2, 0.4, 0.68] },
  { name: 'Old, worn mountains', kind: 'mountains', min: 18, max: 120, feature: 0.8, roughness: 0.15 },
  { name: 'Tropical island', kind: 'island', min: 2, max: 65, feature: 0.4, roughness: 0.4, curve: [0.24, 0.33, 0.44, 0.65] },
  { name: 'Steep island', kind: 'island', min: 0, max: 170, feature: 0.5, roughness: 0.7 },
  { name: 'Low, sandy island', kind: 'island', min: 8, max: 29, feature: 0.3, roughness: 0.2 },
  { name: 'Island chain', kind: 'archipelago', min: 0, max: 48, feature: 0.3, roughness: 0.4, count: 9 },
  { name: 'Two big islands', kind: 'archipelago', min: 0, max: 85, feature: 0.45, roughness: 0.5, count: 2 },
  { name: 'Coral atoll', kind: 'lagoon', min: 8, max: 26, feature: 0.3, roughness: 0.2 },
  { name: 'Sheltered bay', kind: 'coast', min: 4, max: 70, feature: 0.5, roughness: 0.4, sides: 'new' },
  { name: 'Volcanic island', kind: 'volcano', min: 0, max: 180, feature: 0.4, roughness: 0.5 },
  { name: 'River canyons', kind: 'canyons', min: 17, max: 100, feature: 0.5, roughness: 0.5 },
  { name: 'Desert mesas', kind: 'mesas', min: 22, max: 105, feature: 0.4, roughness: 0.4 },
  { name: 'Sand sea', kind: 'dunes', min: 21, max: 52, feature: 0.25, roughness: 0.3, angle: 70 },
  { name: 'Mountain valley', kind: 'valley', min: 19, max: 210, feature: 0.45, roughness: 0.5, angle: 20 },
  { name: 'Level building land', kind: 'flat', min: 25, max: 25, feature: 0.5, roughness: 0.5 },
].map((p, i) => ({ ...p, id: `ready-${i}` }));

export class Generator {
  // propose(source, size, name, step) shows terrain. failed(err) shows a problem.
  constructor({ propose, failed, sizes }) {
    Object.assign(this, { propose, failed });
    this.form = $('generate');
    this.field = this.form.elements;
    this.points = [0, 1, 2, 3].map((i) => this.field[`curve${i}`]);
    this.own = []; // saved presets
    this.sides = [...this.form.querySelectorAll('[name=side]')];
    this.pad = new SketchPad($('sketch-pad'), {
      kind: () => Number(this.field.ink.value), radius: () => Number(this.field.nib.value),
      changed: () => { this.field.preset.value = ''; this.changed(); },
      undoable: (yes) => { $('sketch-undo').disabled = !yes; },
    });
    $('sketch-undo').addEventListener('click', () => this.pad.undo());
    $('sketch-clear').addEventListener('click', () => this.pad.clear());
    for (const o of sizes) this.field.size.add(o.cloneNode(true));
    this.form.addEventListener('submit', (e) => e.preventDefault());
    this.form.addEventListener('input', ({ target }) => {
      if (target === this.field.preset) return this.usePreset();
      if (target.name === 'ink' || target.name === 'nib') return this.labels();
      if (target.name === 'kind') this.usualHeights();
      if (target === this.field.size) {
        this.feature *= target.value / this.sizeBefore; // the same shapes, scaled up
        this.sizeBefore = target.value;
      }
      const point = this.points.indexOf(target);
      if (point >= 0) this.push(point);
      if (!['size', 'seed', 'east', 'north'].includes(target.name)) this.field.preset.value = '';
      this.changed();
    });
    $('shuffle').addEventListener('click', () => { this.newSeed(); this.changed(); });
    $('straighten').addEventListener('click', () => { this.curve = STRAIGHT; this.changed(); });
    $('centre').addEventListener('click', () => { this.field.east.value = this.field.north.value = 0; this.changed(); });
    $('slide').addEventListener('click', () => this.setSliding(!this.sliding));
    $('save-preset').addEventListener('click', () => this.savePreset());
    $('delete-preset').addEventListener('click', () => this.deletePreset());
    $('see-seeds').addEventListener('click', () => { this.showSeeds(); $('seeds').showModal(); });
    $('more-seeds').addEventListener('click', () => this.showSeeds());
    $('close-seeds').addEventListener('click', () => $('seeds').close());
    $('seeds').addEventListener('click', (e) => { if (e.target === $('seeds')) $('seeds').close(); });
    this.showPresets();
    api.listPresets().then((all) => { this.own = all; this.showPresets(); }, failed);
    this.fill({});
  }

  newSeed() { this.field.seed.value = Math.floor(Math.random() * 1e6); }

  usualHeights() {
    const kind = this.field.kind.value, water = Number($('water').value);
    [this.field.min.value, this.field.max.value] = usual[kind] ?? coastal[kind].map((h) => Math.max(-100, Math.min(4000, h + water)));
  }

  // The water level decides where the coast goes.
  waterMoved() { if (this.field.kind.value in coastal) this.changed(); }

  get feature() { return Math.round(2 ** this.field.feature.value); }
  set feature(m) { this.field.feature.value = Math.log2(m); }

  get curve() { return this.points.map((p) => Number(p.value)); }
  set curve(c) { this.points.forEach((p, i) => { p.value = c[i]; }); }

  // Keeps the curve rising after one of its points moved.
  push(point) {
    const v = this.points[point].value;
    this.points.forEach((p, i) => {
      if (i < point ? Number(p.value) > v : Number(p.value) < v) p.value = v;
    });
  }

  get params() {
    const f = this.field;
    const kind = f.kind.value;
    const p = {
      kind, size: Number(f.size.value), seed: Number(f.seed.value),
      min: Number(kind === 'flat' ? f.max.value : f.min.value), max: Number(f.max.value),
      feature: this.feature, roughness: Number(f.roughness.value),
    };
    // Moving the land east means looking further west.
    if (Number(f.east.value)) p.east = -f.east.value;
    if (Number(f.north.value)) p.north = -f.north.value;
    if (this.curve.some((v, i) => Math.abs(v - STRAIGHT[i]) > 0.001)) p.curve = this.curve;
    if (kind in coastal) p.shore = Number($('water').value);
    if (kind === 'archipelago') p.count = Number(f.count.value);
    if (kind === 'coast') p.sides = this.sides.filter((s) => s.checked).map((s) => s.value).join('');
    if ((kind === 'dunes' || kind === 'valley') && Number(f.angle.value)) p.angle = Number(f.angle.value);
    if (kind === 'sketch') p.sketch = this.pad.text;
    return p;
  }

  // Shows settings, using the usual ones for any that are missing.
  fill(p) {
    const f = this.field;
    f.kind.value = p.kind in usual || p.kind in coastal ? p.kind : 'hills';
    f.size.value = [...f.size.options].some((o) => o.value === String(p.size)) ? p.size : 256;
    if (p.seed === undefined) this.newSeed(); else f.seed.value = p.seed;
    this.usualHeights();
    if (p.min !== undefined && p.kind !== 'flat') f.min.value = p.min;
    if (p.max !== undefined) f.max.value = p.max;
    this.feature = p.feature || f.size.value / 2;
    f.roughness.value = p.roughness ?? 0.5;
    f.east.value = -(p.east ?? 0) || 0;
    f.north.value = -(p.north ?? 0) || 0;
    this.curve = p.curve?.length === STRAIGHT.length ? p.curve : STRAIGHT;
    f.count.value = p.count || 6;
    for (const s of this.sides) s.checked = (p.sides || 'n').includes(s.value);
    f.angle.value = p.angle || 0;
    this.pad.set((p.sketch && decode(p.sketch)) || example());
    f.preset.value = '';
    this.sizeBefore = f.size.value;
    this.labels();
  }

  labels() {
    const kind = this.field.kind.value, flat = kind === 'flat';
    for (const e of this.form.querySelectorAll('[data-kinds]')) e.hidden = !e.dataset.kinds.split(' ').includes(kind);
    this.field.countOut.value = this.field.count.value;
    this.field.nibOut.value = this.field.nib.value;
    $('angle-label').textContent = kind === 'dunes' ? 'Wind blows to the' : 'Runs down to the';
    this.field.angleOut.value = `${POINTS[Math.round(this.field.angle.value / 45) % 8]}, ${this.field.angle.value}°`;
    this.form.classList.toggle('flat', flat);
    $('max-label').textContent = flat ? 'Height' : 'Highest point';
    this.field.featureOut.value = `${this.feature} m`;
    this.field.roughnessOut.value = `${Math.round(this.field.roughness.value * 100)}%`;
    $('delete-preset').hidden = !this.own.some((p) => p.id === this.field.preset.value);
    const f = curve(this.curve);
    $('curve-line').setAttribute('points', Array.from({ length: 51 }, (_, i) => `${i * 2},${(100 - 100 * f(i / 50)).toFixed(1)}`).join(' '));
    if (flat) this.setSliding(false);
  }

  // Proposes a rough map at once, then the full one when the settings stop moving.
  changed() {
    this.labels();
    clearTimeout(this.settle);
    this.again = false;
    const p = this.params;
    if (!this.form.checkValidity()) return this.failed(new Error('Check the highlighted setting.'));
    if (p.min > p.max) return this.failed(new Error('The lowest point is above the highest point.'));
    if (p.sides === '') return this.failed(new Error('Pick at least one side with land.'));
    const quick = 2 ** Math.ceil(Math.log2(Math.max(1, p.size / PREVIEW_SIDE)));
    this.show(quick);
    if (quick > 1) this.settle = setTimeout(() => this.ask(1), 350);
  }

  ask(step) {
    const p = this.params;
    return this.propose({ generate: p }, p.size, `${p.kind[0].toUpperCase()}${p.kind.slice(1)} ${p.seed}`, step);
  }

  // Asks for terrain, one request at a time: while a setting is dragged, the
  // latest value is asked for when the one before has arrived.
  async show(step) {
    this.again = step;
    if (this.asking) return;
    this.asking = true;
    while (this.again) {
      const now = this.again;
      this.again = false;
      await this.ask(now);
    }
    this.asking = false;
  }

  stop() {
    clearTimeout(this.settle);
    this.again = false;
  }

  // ---- Presets

  showPresets() {
    const group = (label, list) => make('optgroup', { label }, ...list.map((p) => new Option(p.name, p.id)));
    const was = this.field.preset.value;
    this.field.preset.replaceChildren(new Option('Choose a preset…', ''), group('Ready-made', PRESETS));
    if (this.own.length) this.field.preset.append(group('Yours', this.own));
    this.field.preset.value = was;
    if (!this.field.preset.value) this.field.preset.value = '';
  }

  usePreset() {
    const { value } = this.field.preset, p = [...PRESETS, ...this.own].find((q) => q.id === value);
    if (!p) return this.labels();
    const { size, seed, east, north } = this.params;
    this.fill({ ...p, size, seed, east, north, feature: Math.min(8192, Math.max(16, p.feature * size)) });
    this.field.preset.value = value;
    this.changed();
  }

  async savePreset() {
    if (!this.form.checkValidity()) return this.failed(new Error('Check the highlighted setting.'));
    const name = prompt('Name this preset');
    if (!name?.trim()) return;
    const { feature, size, seed, east, north, shore, ...rest } = this.params;
    try {
      const saved = await api.addPreset({ ...rest, name, feature: feature / size });
      this.own.push(saved);
      this.showPresets();
      this.field.preset.value = saved.id;
      this.labels();
    } catch (err) {
      this.failed(err);
    }
  }

  async deletePreset() {
    const p = this.own.find((q) => q.id === this.field.preset.value);
    if (!p || !confirm(`Delete the preset "${p.name}"? This can't be undone.`)) return;
    try {
      await api.deletePreset(p.id);
    } catch (err) {
      if (err.status !== 404) return this.failed(err); // or it is gone already
    }
    this.own = this.own.filter((q) => q !== p);
    this.showPresets();
    this.labels();
  }

  // ---- Nine seeds at once

  showSeeds() {
    const p = this.params, water = Number($('water').value);
    $('seed-list').replaceChildren(...Array.from({ length: 9 }, () => {
      const seed = Math.floor(Math.random() * 1e6);
      const b = make('button', { type: 'button', className: 'open' },
        make('img', { src: api.sampleURL({ ...p, seed, water }), alt: '', width: 256, height: 256 }), String(seed));
      b.setAttribute('aria-label', `Use seed ${seed}`);
      b.addEventListener('click', () => {
        this.field.seed.value = seed;
        $('seeds').close();
        this.changed();
      });
      return make('li', {}, b);
    }));
  }

  // ---- Sliding the land about with the mouse

  attach(view) {
    this.view = view;
    const canvas = view.renderer.domElement;
    let from = null;
    canvas.parentElement.addEventListener('pointerdown', (e) => {
      if (!this.sliding || e.target !== canvas) return;
      view.controls.enabled = !from;
      if (e.button !== 0 || e.altKey) return; // the camera's
      e.stopPropagation();
      const at = view.pointAt(e.offsetX, e.offsetY) ?? view.planeAt(e.offsetX, e.offsetY, view.low);
      if (!at) return;
      canvas.setPointerCapture(e.pointerId);
      from = { at, east: Number(this.field.east.value), north: Number(this.field.north.value) };
    }, true);
    canvas.addEventListener('pointermove', (e) => {
      const at = from && view.planeAt(e.offsetX, e.offsetY, from.at[2]);
      if (!at) return;
      const limit = (v) => Math.max(-1e6, Math.min(1e6, Math.round(v)));
      const east = limit(from.east + at[0] - from.at[0]), north = limit(from.north + at[1] - from.at[1]);
      if (east === Number(this.field.east.value) && north === Number(this.field.north.value)) return;
      this.field.east.value = east;
      this.field.north.value = north;
      this.changed();
    });
    for (const type of ['pointerup', 'pointercancel']) {
      canvas.addEventListener(type, () => { if (from) { from = null; view.controls.enabled = true; } });
    }
  }

  setSliding(on) {
    if (Boolean(this.sliding) === on) return;
    this.sliding = on;
    $('slide').setAttribute('aria-pressed', on);
    this.view.setSculpting(on);
    this.view.renderer.domElement.style.cursor = on ? 'grab' : '';
    $('help').textContent = on ? 'Drag to slide the land, right-drag to turn, middle-drag to pan, scroll to zoom'
      : 'Drag to turn, right-drag to pan, scroll to zoom';
  }
}
