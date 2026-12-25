// The Import section: takes a file, asks what its contents mean, and proposes
// the terrain they make.

import * as api from './api.js';

const $ = (id) => document.getElementById(id);

export class Importer {
  // propose(source, size, name) shows terrain. opened(map) hears of project
  // files, which are added as they are. failed(err) shows a problem.
  constructor({ propose, opened, failed, busy, sizes }) {
    Object.assign(this, { propose, opened, failed, busy });
    this.form = $('fit');
    this.field = this.form.elements;
    for (const o of sizes) this.field.size.add(o.cloneNode(true));
    this.file = null;
    this.turn = 0;

    $('choose-file').addEventListener('click', () => $('file').click());
    $('file').addEventListener('change', () => {
      const [f] = $('file').files;
      $('file').value = ''; // so the same file can be chosen again
      if (f) this.take(f);
    });
    this.form.addEventListener('submit', (e) => e.preventDefault());
    this.form.addEventListener('input', ({ target }) => {
      clearTimeout(this.settle);
      const again = target === this.field.kind || target === this.field.width;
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
    const turn = ++this.turn;
    this.busy(`Reading ${file.name}…`);
    try {
      const up = await api.upload(file);
      if (turn !== this.turn) return;
      if (up.map) return this.opened(up.map);
      this.field.keep.value = '';
      this.field.turn.value = '0';
      this.field.flipEW.checked = this.field.flipNS.checked = false;
      this.field.east.value = this.field.north.value = 0;
      this.show(up);
    } catch (err) {
      if (turn === this.turn) this.failed(err);
    }
  }

  async read() {
    const turn = ++this.turn;
    try {
      const up = await api.readUpload(this.file.id, this.field.kind.value, Number(this.field.width.value));
      if (turn === this.turn) this.show(up);
    } catch (err) {
      if (turn === this.turn) this.failed(err);
    }
  }

  show(up) {
    this.file = up;
    this.form.hidden = false;
    $('upload-name').textContent = up.problem ? up.name : `${up.name}, ${up.w} × ${up.h}`;
    $('kind-row').hidden = $('width-row').hidden = !up.kinds?.length;
    for (const o of this.field.kind.options) o.hidden = o.disabled = !up.kinds?.includes(o.value);
    if (up.kind) this.field.kind.value = up.kind;
    this.field.width.value = up.w || '';
    $('fit-rest').hidden = Boolean(up.problem);
    $('fit-note').textContent = up.problem || up.note;
    $('fit-note').hidden = !$('fit-note').textContent;
    if (up.problem) return this.failed(new Error(`${up.problem[0].toUpperCase()}${up.problem.slice(1)}.`));
    $('levels').hidden = up.metres;
    this.field.low.value = up.low;
    this.field.high.value = up.high;
    this.field.size.value = up.size;
    this.update();
  }

  update() {
    const f = this.field;
    $('keep-options').hidden = !f.keep.value;
    if (!this.file || this.file.problem) return;
    if (!this.form.checkValidity()) return this.failed(new Error('Check the highlighted setting.'));
    const fit = {
      size: Number(f.size.value), turn: Number(f.turn.value), flipEW: f.flipEW.checked, flipNS: f.flipNS.checked,
      low: Number(f.low.value), high: Number(f.high.value), keep: Boolean(f.keep.value),
      east: Number(f.east.value), north: Number(f.north.value), pad: Number(f.pad.value),
    };
    this.propose({ upload: this.file.id, fit }, fit.size, this.file.name.replace(/\.[^.]*$/, ''));
  }

  // Forgets the file.
  close() {
    this.turn++;
    if (this.file) api.dropUpload(this.file.id);
    this.file = null;
    this.form.hidden = true;
  }
}
