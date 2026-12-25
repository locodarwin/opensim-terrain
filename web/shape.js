// The Shape tab: things that work on the whole map, such as rain and rivers.

import { Asker } from './asker.js';

const $ = (id) => document.getElementById(id);

export class Shaper {
  // begin() makes the map ready to work on and gives it, or null if it can't be.
  // propose(source, size, name, step) shows terrain. failed(err) shows a problem.
  constructor({ begin, propose, failed }) {
    Object.assign(this, { begin, failed });
    this.form = $('shape');
    this.field = this.form.elements;
    this.asker = new Asker((step) => propose({ process: this.process }, this.map.size, `${this.map.name}, ${this.word}`, step));
    this.form.addEventListener('submit', (e) => e.preventDefault());
    this.form.addEventListener('input', () => { this.labels(); this.changed(); });
    this.clear();
  }

  get kind() { return this.field.kind.value; }
  get word() { return { rain: 'rained on', rivers: 'with rivers', beaches: 'with beaches', terraces: 'terraced' }[this.kind]; }

  get process() {
    const f = this.field, n = (name) => Number(f[name].value), common = { map: this.map.id, kind: this.kind, water: Number($('water').value) };
    return { ...common, ...{
      rain: () => ({ strength: n('rain') / 100, scale: Math.min(64, Math.max(1, 2 ** Math.round(n('valleys') + Math.log2(this.map.size / 1024)))) }),
      rivers: () => ({ count: n('count'), width: n('width'), depth: n('depth'), flood: f.flood.checked }),
      beaches: () => ({ width: n('beach'), cliffs: f.cliffs.checked }),
      terraces: () => ({ height: n('rise'), strength: n('sharp') / 100 }),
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
      } catch (err) {
        this.failed(err);
      } finally {
        this.starting = false;
      }
      if (!map) return this.clear();
      if (!this.kind) return; // put away while the map was being saved
      this.map = map;
    }
    this.asker.changed(this.map.size);
  }

  waterMoved() { if (this.map) this.changed(); }

  // Puts the tool away. Its settings stay for the next time.
  clear() {
    this.asker.stop();
    this.map = null;
    for (const r of this.field.kind) r.checked = false;
    this.labels();
  }
}
