// The Import section: takes a file, asks what its contents mean, and proposes
// the terrain they make.

import { begin } from './progress.js';
import * as api from './api.js';
import { Asker } from './asker.js';
import { World } from './world.js';

const $ = (id) => document.getElementById(id);

export class Importer {
  // propose(source, size, name) shows terrain. opened(map) hears of project
  // files, which are added as they are. failed(err) shows a problem.
  // water(level) hears of the water level that came with a region.
  constructor({ propose, opened, failed, busy, water, sizes }) {
    Object.assign(this, { propose, opened, failed, busy, water });
    this.form = $('fit');
    this.field = this.form.elements;
    for (const o of sizes) this.field.size.add(o.cloneNode(true));
    this.file = null;
    this.turn = 0;
    this.world = new World(this.form, () => this.update());
    this.asker = new Asker((step) => this.propose({ upload: this.file.id, area: this.world.area(this.size) }, this.size, this.name, step));

    $('choose-file').addEventListener('click', () => $('file').click());
    $('file').addEventListener('change', () => {
      const [f] = $('file').files;
      $('file').value = ''; // so the same file can be chosen again
      if (f) this.take(f);
    });
    this.form.addEventListener('submit', (e) => e.preventDefault());
    this.form.addEventListener('input', ({ target }) => {
      clearTimeout(this.settle);
      const again = [this.field.kind, this.field.width, this.field.part].includes(target);
      this.settle = setTimeout(() => (again ? this.read() : this.update()), target.type === 'number' ? 400 : 0);
    });

    // Dropping a file anywhere imports it.
    let depth = 0;
    const files = (e) => e.dataTransfer?.types.includes('Files');
    const over = (n) => { depth = n; $('drop').hidden = depth <= 0; };
    addEventListener('dragenter', (e) => { if (files(e)) over(depth + 1); });
    addEventListener('dragleave', (e) => { if (files(e)) over(depth - 1); });
    addEventListener('dragover', (e) => { if (files(e)) e.preventDefault(); });
    addEventListener('drop', (e) => {
      if (!files(e)) return;
      e.preventDefault();
      over(0);
      const [f] = e.dataTransfer.files;
      if (f) this.take(f);
    });
  }

  async take(file) {
    const turn = ++this.turn, stop = new AbortController();
    this.busy(`Reading ${file.name}…`);
    const over = begin(`Reading ${file.name}…`, { cancel: () => { stop.abort(); this.busy('Stopped.'); } });
    try {
      const up = await api.upload(file, stop.signal);
      if (turn !== this.turn) return;
      if (up.map) return this.opened(up.map);
      this.field.keep.value = '';
      this.field.turn.value = '0';
      this.field.flipEW.checked = this.field.flipNS.checked = false;
      this.field.east.value = this.field.north.value = 0;
      this.show(up);
    } catch (err) {
      if (turn === this.turn && !stop.signal.aborted) this.failed(err);
    } finally {
      over();
    }
  }

  async read() {
    const turn = ++this.turn;
    try {
      const up = await api.readUpload(this.file.id, { kind: this.field.kind.value, width: Number(this.field.width.value), part: Number(this.field.part.value) });
      if (turn === this.turn) this.show(up);
    } catch (err) {
      if (turn === this.turn) this.failed(err);
    }
  }

  get size() { return Number(this.field.size.value); }
  get name() { return this.file.parts?.[this.file.part] ?? this.file.name.replace(/\.[^.]*$/, ''); }

  show(up) {
    this.file = up;
    this.form.hidden = false;
    $('upload-name').textContent = up.problem ? up.name : `${up.name}, ${up.w} × ${up.h}`;
    $('part-row').hidden = !(up.parts?.length > 1);
    this.field.part.replaceChildren(...(up.parts ?? []).map((p, i) => new Option(p, i)));
    this.field.part.value = up.part;
    $('kind-row').hidden = $('width-row').hidden = !up.kinds?.length;
    for (const o of this.field.kind.options) o.hidden = o.disabled = !up.kinds?.includes(o.value);
    if (up.kind) this.field.kind.value = up.kind;
    this.field.width.value = up.w || '';
    $('fit-rest').hidden = Boolean(up.problem);
    $('fit-note').textContent = up.problem || [up.water && `This region's water is at ${up.water} m.`, up.note].filter(Boolean).join(' ');
    $('fit-note').hidden = !$('fit-note').textContent;
    if (up.problem) return this.failed(new Error(`${up.problem[0].toUpperCase()}${up.problem.slice(1)}.`));
    if (up.water) this.water(up.water);
    $('levels').hidden = up.metres;
    $('plain').hidden = Boolean(up.world);
    this.world.show(up);
    this.field.low.value = up.low;
    this.field.high.value = up.high;
    this.field.size.value = up.size;
    this.update();
  }

  update() {
    const f = this.field;
    this.world.labels(this.size);
    $('keep-options').hidden = !f.keep.value;
    if (!this.file || this.file.problem) return;
    if (!this.form.checkValidity()) return this.failed(new Error('Check the highlighted setting.'));
    if (this.file.world) return this.asker.changed(this.size);
    const fit = {
      size: this.size, turn: Number(f.turn.value), flipEW: f.flipEW.checked, flipNS: f.flipNS.checked,
      low: Number(f.low.value), high: Number(f.high.value), keep: Boolean(f.keep.value),
      east: Number(f.east.value), north: Number(f.north.value), pad: Number(f.pad.value),
    };
    this.propose({ upload: this.file.id, fit }, fit.size, this.name);
  }

  // Forgets the file.
  close() {
    this.turn++;
    this.asker.stop();
    if (this.file) api.dropUpload(this.file.id);
    this.file = null;
    this.form.hidden = true;
  }
}
