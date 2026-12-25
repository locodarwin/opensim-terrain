// The Shape tab: things that work on the whole map, such as rain and rivers.

import { Asker } from './asker.js';
import { listMaps } from './api.js';

const $ = (id) => document.getElementById(id);

export class Shaper {
  // begin() makes the map ready to work on and gives it, or null if it can't be.
  // propose(source, size, name, step) shows terrain. turn(how) turns the whole
  // map. range() gives the lowest and highest place. failed(err) shows a problem.
  constructor({ begin, propose, turn, range, sizes, failed }) {
    Object.assign(this, { begin, range, failed });
    this.form = $('shape');
    this.field = this.form.elements;
    this.others = [];
    this.seed = 1;
    this.asker = new Asker((step) => propose(this.source, this.size, this.kind === 'resize' ? this.map.name : `${this.map.name}, ${this.word}`, step));
    this.form.addEventListener('submit', (e) => e.preventDefault());
    this.form.addEventListener('input', () => { this.labels(); this.changed(); });
    this.field.newSize.append(...sizes.map((s) => s.cloneNode(true)));
    for (const b of this.form.querySelectorAll('[data-seed]')) {
      b.addEventListener('click', () => {
        this.seed = Math.floor(Math.random() * 2 ** 32);
        this.changed();
      });
    }
    for (const b of $('turning').querySelectorAll('button')) {
      b.addEventListener('click', () => turn(b.dataset.flip ? { [b.dataset.flip]: true } : { turn: Number(b.dataset.turn) }).catch(failed));
    }
    this.clear();
  }

  get kind() { return this.field.kind.value; }
  get word() {
    return { rain: 'rained on', rivers: 'with rivers', beaches: 'with beaches', terraces: 'terraced', heights: 'new heights',
      smooth: 'smoothed', roughen: 'roughened', edges: 'with shores', combine: 'combined' }[this.kind];
  }
  get size() { return this.kind === 'resize' ? Number(this.field.newSize.value) : this.map.size; }

  get source() {
    if (this.kind !== 'resize') return { process: this.process };
    const f = this.field, keep = f.fit.value === 'keep';
    return { resize: { map: this.map.id, size: this.size, stretch: !keep,
      east: keep ? Number(f.moveEast.value) : 0, north: keep ? Number(f.moveNorth.value) : 0, pad: Number(f.pad.value) } };
  }

  get process() {
    const f = this.field, n = (name) => Number(f[name].value), common = { map: this.map.id, kind: this.kind, water: Number($('water').value) };
    return { ...common, ...{
      rain: () => ({ strength: n('rain') / 100, scale: Math.min(64, Math.max(1, 2 ** Math.round(n('valleys') + Math.log2(this.map.size / 1024)))) }),
      rivers: () => ({ count: n('count'), width: n('width'), depth: n('depth'), flood: f.flood.checked }),
      beaches: () => ({ width: n('beach'), cliffs: f.cliffs.checked }),
      terraces: () => ({ height: n('rise'), strength: n('sharp') / 100 }),
      heights: () => (f.how.value === 'range' ? { range: true, low: n('low'), high: n('high') } : { raise: n('raise') }),
      smooth: () => ({ width: n('reach'), strength: n('even') / 100 }),
      roughen: () => ({ height: n('bump'), width: n('lump'), seed: this.seed }),
      edges: () => ({ width: n('shelf'), depth: n('sink'), strength: n('wander') / 100, seed: this.seed,
        sides: [...this.form.querySelectorAll('[name=side]:checked')].map((s) => s.value).join('') }),
      combine: () => ({ other: f.other.value, mode: f.mode.value, strength: n('share') / 100, level: f.zero.value === '' ? common.water : n('zero') }),
    }[this.kind]() };
  }

  labels() {
    const f = this.field;
    for (const e of this.form.querySelectorAll('[data-kinds]')) e.hidden = e.dataset.kinds !== this.kind;
    $('shape-hint').hidden = Boolean(this.kind);
    f.rainOut.value = `${f.rain.value}%`;
    f.valleysOut.value = ['fine gullies', 'narrow', 'medium', 'wide', 'very wide'][f.valleys.value];
    f.countOut.value = f.count.value;
    f.widthOut.value = `${f.width.value} m`;
    f.depthOut.value = `${f.depth.value} m`;
    f.beachOut.value = `${f.beach.value} m`;
    f.riseOut.value = `${f.rise.value} m`;
    f.sharpOut.value = `${f.sharp.value}%`;
    for (const e of this.form.querySelectorAll('[data-how]')) e.hidden = e.dataset.how !== f.how.value;
    f.reachOut.value = `${f.reach.value} m`;
    f.evenOut.value = `${f.even.value}%`;
    f.bumpOut.value = `${f.bump.value} m`;
    f.lumpOut.value = `${f.lump.value} m`;
    f.shelfOut.value = `${f.shelf.value} m`;
    f.sinkOut.value = `${f.sink.value} m`;
    f.wanderOut.value = `${f.wander.value}%`;
    f.shareOut.value = `${f.share.value}%`;
    for (const e of this.form.querySelectorAll('[data-mode]')) e.hidden = !['add', 'subtract'].includes(f.mode.value);
    const other = this.others.find((m) => m.id === f.other.value), off = this.map && other && other.size !== this.map.size;
    $('other-size').hidden = !off;
    if (off) $('other-size').textContent = `That map is ${other.size} m, so it is stretched to ${this.map.size} m.`;
    const stretch = f.fit.value === 'stretch';
    this.form.querySelector('[data-fit]').hidden = stretch;
    this.form.querySelector('[data-stretched]').hidden = !stretch;
  }

  // Starts a tool's settings from the open map.
  async fill() {
    const f = this.field, { map } = this;
    const [low, high] = this.range();
    f.low.value = Math.round(low * 10) / 10;
    f.high.value = Math.round(high * 10) / 10;
    f.shelf.max = Math.min(1024, map.size / 2);
    f.newSize.value = map.size;
    f.pad.value = Math.max(0, Math.round((Number($('water').value) - 10) * 10) / 10);
    const was = f.other.value;
    this.others = (await listMaps()).filter((m) => !m.trashed && m.id !== map.id);
    f.other.replaceChildren(...this.others.map((m) => new Option(`${m.name} (${m.size} m)`, m.id)));
    if (this.others.some((m) => m.id === was)) f.other.value = was;
    this.labels();
  }

  // What keeps the tool from working as it is set, if anything.
  get missing() {
    const f = this.field;
    if (!this.form.checkValidity()) return 'Check the highlighted setting.';
    if (this.kind === 'edges' && !this.process.sides) return 'Choose at least one edge to lower.';
    if (this.kind === 'combine' && !f.other.value) return 'There is no other map to combine this one with. Make or upload one first.';
    if (this.kind === 'heights' && f.how.value === 'range' && Number(f.low.value) > Number(f.high.value)) return 'The lowest point has to be under the highest.';
    return '';
  }

  // The first change of a tool starts from the map as it is.
  async changed() {
    if (!this.kind) return;
    if (!this.map) {
      if (this.starting) return;
      this.starting = true;
      let map = null;
      try {
        map = await this.begin();
        if (map) {
          this.map = map;
          await this.fill();
        }
      } catch (err) {
        map = null;
        this.failed(err);
      } finally {
        this.starting = false;
      }
      if (!map) return this.clear();
      if (!this.kind) this.map = null; // put away while the map was being saved
      if (!this.map) return;
    }
    const { missing } = this;
    if (missing) {
      this.asker.stop();
      return this.failed(new Error(missing));
    }
    this.asker.changed(this.size);
  }

  waterMoved() { if (this.map && this.kind !== 'resize') this.changed(); }

  // Puts the tool away. Its settings stay for the next time.
  clear() {
    this.asker.stop();
    this.map = null;
    for (const r of this.field.kind) r.checked = false;
    this.labels();
  }
}
