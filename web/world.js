// Chooses which piece of a file of real-world elevation becomes the region: a
// square to drag on a map of the file, and how far it reaches.

import * as api from './api.js';

const $ = (id) => document.getElementById(id);

export const distance = (m) => (m < 1000 ? `${Math.round(m)} m` : `${Number((m / 1000).toPrecision(3))} km`);

export class World {
  // changed() is called when another area is chosen.
  constructor(form, changed) {
    Object.assign(this, { changed, field: form.elements });
    this.canvas = $('world-map');
    this.ink = this.canvas.getContext('2d');
    this.world = null;
    this.field.covers.addEventListener('input', () => this.draw());
    this.field.size.addEventListener('input', () => this.draw());

    const { canvas } = this;
    canvas.addEventListener('pointerdown', (e) => {
      if (e.button || !this.world) return;
      canvas.setPointerCapture(e.pointerId);
      const at = this.at(e), half = this.across / 2;
      // Outside the square, it jumps to the pointer.
      const inside = Math.abs(at[0] - this.east) < half && Math.abs(at[1] - this.north) < half;
      this.grip = inside ? [this.east - at[0], this.north - at[1]] : [0, 0];
      this.move(at[0] + this.grip[0], at[1] + this.grip[1]);
    });
    canvas.addEventListener('pointermove', (e) => {
      if (!this.grip) return;
      const at = this.at(e);
      this.move(at[0] + this.grip[0], at[1] + this.grip[1]);
    });
    for (const end of ['pointerup', 'pointercancel']) canvas.addEventListener(end, () => { this.grip = null; });
    canvas.addEventListener('keydown', (e) => {
      const way = { ArrowLeft: [-1, 0], ArrowRight: [1, 0], ArrowUp: [0, 1], ArrowDown: [0, -1] }[e.key];
      if (!way || !this.world) return;
      e.preventDefault();
      const step = this.across * (e.shiftKey ? 0.5 : 0.1);
      this.move(this.east + way[0] * step, this.north + way[1] * step);
    });
  }

  // How much of the world the region covers, in metres. The slider's steps are
  // even ratios, so it is as fine at 1 km as at 100.
  get across() {
    const least = Math.min(this.world.most, 50);
    return least * (this.world.most / least) ** Number(this.field.covers.value);
  }

  show(up) {
    this.world = up.world ?? null;
    $('world').hidden = $('world-heights').hidden = !this.world;
    if (!this.world) return;
    const { most, wide, high, middleEast, middleNorth } = this.world;
    this.east = middleEast;
    this.north = middleNorth;
    this.field.covers.value = Math.log(Math.min(1, 10_000 / most) * most / Math.min(most, 50)) / Math.log(most / Math.min(most, 50)) || 1;
    // A coast has its sea at 0.
    this.field.sea.value = up.low < 1 && up.low > -30 ? '1' : '';
    const water = Number($('water').value);
    this.field.base.value = this.field.sea.value ? water : water + 1;
    this.field.stretch.value = 1;
    this.canvas.width = 568;
    this.canvas.height = Math.round(568 * high / wide);
    const picture = new Image();
    picture.onload = () => { if (this.world === up.world) { this.picture = picture; this.draw(); } };
    this.picture = null;
    picture.src = api.uploadPictureURL(up.id);
    this.draw();
  }

  at(e) {
    const r = this.canvas.getBoundingClientRect();
    return [(e.clientX - r.x) / r.width * this.world.wide, (1 - (e.clientY - r.y) / r.height) * this.world.high];
  }

  move(east, north) {
    this.east = east;
    this.north = north;
    this.draw();
    this.changed();
  }

  draw() {
    if (!this.world) return;
    const { wide, high } = this.world, { across, ink, canvas } = this, half = across / 2;
    this.east = Math.max(half, Math.min(wide - half, this.east));
    this.north = Math.max(half, Math.min(high - half, this.north));
    const scale = canvas.width / wide, side = Math.max(4, across * scale);
    const x = this.east * scale - side / 2, y = canvas.height - this.north * scale - side / 2;
    ink.clearRect(0, 0, canvas.width, canvas.height);
    if (this.picture) ink.drawImage(this.picture, 0, 0, canvas.width, canvas.height);
    ink.fillStyle = '#0007';
    ink.beginPath();
    ink.rect(0, 0, canvas.width, canvas.height);
    ink.rect(x, y, side, side);
    ink.fill('evenodd');
    ink.lineWidth = 6;
    ink.strokeStyle = '#000a';
    ink.strokeRect(x, y, side, side);
    ink.lineWidth = 3;
    ink.strokeStyle = '#ffd84a';
    ink.strokeRect(x, y, side, side);
  }

  labels(size) {
    if (!this.world) return;
    const { across, world } = this, ratio = across / size;
    this.field.coversOut.value = `${distance(across)} each way`;
    const same = Math.abs(ratio - 1) < 0.02 ? 'It is life size.' : `1 m in the region is ${Number(ratio.toPrecision(2))} m of the real world.`;
    const every = Math.max(world.east, world.north), rough = every > ratio * 4 ? ` The file has a height every ${Math.round(every)} m, so this will look smooth.` : '';
    $('world-scale').textContent = `${[world.place, same].filter(Boolean).join('. ')}${rough}`;
  }

  area(size) {
    const f = this.field;
    return {
      size, east: this.east, north: this.north, across: this.across,
      stretch: Number(f.stretch.value), sea: Boolean(f.sea.value), base: Number(f.base.value),
    };
  }
}
