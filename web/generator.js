// The Generate tab: the settings that make new terrain.

const $ = (id) => document.getElementById(id);
const usual = { flat: [0, 25], hills: [12, 45], mountains: [8, 190], island: [2, 70] };
const PREVIEW_SIDE = 512; // heights along a side while a setting is being dragged

export class Generator {
  // propose(source, size, name, step) shows terrain. failed(err) shows a problem.
  constructor({ propose, failed, sizes }) {
    Object.assign(this, { propose, failed });
    this.form = $('generate');
    this.field = this.form.elements;
    for (const o of sizes) this.field.size.add(o.cloneNode(true));
    this.form.addEventListener('submit', (e) => e.preventDefault());
    this.form.addEventListener('input', ({ target }) => {
      if (target.name === 'kind') this.usualHeights();
      if (target === this.field.size) {
        this.feature *= target.value / this.sizeBefore; // the same shapes, scaled up
        this.sizeBefore = target.value;
      }
      this.changed();
    });
    $('shuffle').addEventListener('click', () => { this.newSeed(); this.changed(); });
    this.fill({});
  }

  newSeed() { this.field.seed.value = Math.floor(Math.random() * 1e6); }

  usualHeights() { [this.field.min.value, this.field.max.value] = usual[this.field.kind.value]; }

  get feature() { return Math.round(2 ** this.field.feature.value); }
  set feature(m) { this.field.feature.value = Math.log2(m); }

  get params() {
    const f = this.field;
    const kind = f.kind.value;
    return {
      kind, size: Number(f.size.value), seed: Number(f.seed.value),
      min: Number(kind === 'flat' ? f.max.value : f.min.value), max: Number(f.max.value),
      feature: this.feature, roughness: Number(f.roughness.value),
    };
  }

  // Shows settings, using the usual ones for any that are missing.
  fill(p) {
    const f = this.field;
    f.kind.value = p.kind in usual ? p.kind : 'hills';
    f.size.value = [...f.size.options].some((o) => o.value === String(p.size)) ? p.size : 256;
    if (p.seed === undefined) this.newSeed(); else f.seed.value = p.seed;
    this.usualHeights();
    if (p.min !== undefined && p.kind !== 'flat') f.min.value = p.min;
    if (p.max !== undefined) f.max.value = p.max;
    this.feature = p.feature || f.size.value / 2;
    f.roughness.value = p.roughness ?? 0.5;
    this.sizeBefore = f.size.value;
    this.labels();
  }

  labels() {
    const flat = this.field.kind.value === 'flat';
    this.form.classList.toggle('flat', flat);
    $('max-label').textContent = flat ? 'Height' : 'Highest point';
    this.field.featureOut.value = `${this.feature} m`;
    this.field.roughnessOut.value = `${Math.round(this.field.roughness.value * 100)}%`;
  }

  // Proposes a rough map at once, then the full one when the settings stop moving.
  changed() {
    this.labels();
    clearTimeout(this.settle);
    const p = this.params;
    if (!this.form.checkValidity()) return this.failed(new Error('Check the highlighted setting.'));
    if (p.min > p.max) return this.failed(new Error('The lowest point is above the highest point.'));
    const name = `${p.kind[0].toUpperCase()}${p.kind.slice(1)} ${p.seed}`;
    const quick = 2 ** Math.ceil(Math.log2(Math.max(1, p.size / PREVIEW_SIDE)));
    if (quick > 1) this.propose({ generate: p }, p.size, name, quick);
    this.settle = setTimeout(() => this.propose({ generate: p }, p.size, name, 1), quick > 1 ? 350 : 30);
  }

  stop() { clearTimeout(this.settle); }
}
