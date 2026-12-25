// The part of the View panel with the four ground textures and the heights
// they go from one to the next at. A map keeps its own.

import * as api from './api.js';
import { make } from './library.js';
import { USUAL, alone, commands, fitting, makeTexture } from './soil.js';

const $ = (id) => document.getElementById(id);
const SIDE = 512; // pixels
const NAMES = ['Dirt', 'Grass', 'Mountain', 'Rock'];

export class Soils {
  // run(job) asks the server for something about the open map, one after
  // another, and takes over the map that it answers with.
  constructor({ view, form, map, ready, run, failed }) {
    Object.assign(this, { view, form, map, ready, run, failed });
    this.soil = structuredClone(USUAL);
    this.pictures = new Map(); // by file name, or by number for the usual ones
    this.file = make('input', { type: 'file', accept: 'image/png,image/jpeg,image/webp', hidden: true });
    this.file.addEventListener('change', () => { if (this.file.files[0]) this.send(this.which, this.file.files[0]).catch(failed); });
    form.append(this.file);
    this.rows = NAMES.map((name, n) => {
      const swatch = make('canvas', { width: 40, height: 40 }), at = make('small'), pick = make('button', { type: 'button', textContent: 'Use image…' });
      const back = make('button', { type: 'button', textContent: 'Usual', hidden: true });
      pick.setAttribute('aria-label', `Use an image in place of ${name.toLowerCase()}`);
      back.setAttribute('aria-label', `Put the usual ${name.toLowerCase()} back`);
      pick.addEventListener('click', () => { this.which = n; this.file.value = ''; this.file.click(); });
      back.addEventListener('click', () => this.send(n, null).catch(failed));
      const li = make('li', {}, swatch, make('span', {}, name, at), pick, back);
      return { li, swatch, at, back };
    });
    $('soils').append(...this.rows.map((r) => r.li));
    $('soil-fit').addEventListener('click', () => this.use(fitting(view.low, view.high, view.water)));
    $('soil-usual').addEventListener('click', () => this.use(USUAL));
  }

  // Whether a field of the form is one of these.
  owns = (name) => /^(low|span)\d$/.test(name);

  setMap(map) {
    if (this.changed && map && !map.soil) return this.keep(); // set before the map was saved
    if (this.changed && map?.id === this.id) return;
    clearTimeout(this.timer);
    this.changed = false;
    this.id = map?.id;
    this.soil = structuredClone(map?.soil ?? USUAL);
    this.fill();
    this.show();
  }

  use({ low, span }) {
    Object.assign(this.soil, { low: [...low], span: [...span] });
    this.fill();
    this.edited();
  }

  // Someone typed a height.
  typed() {
    const read = (name, was) => was.map((v, i) => { const e = this.form.elements[`${name}${i}`]; return e.validity.valid ? Number(e.value) : v; });
    Object.assign(this.soil, { low: read('low', this.soil.low), span: read('span', this.soil.span) });
    this.edited();
  }

  edited() {
    this.changed = true;
    this.show();
    clearTimeout(this.timer);
    if (this.map()) this.timer = setTimeout(() => this.keep(), 600);
  }

  // Saves the heights with the map.
  keep() {
    clearTimeout(this.timer);
    const map = this.map(), { low, span } = this.soil;
    if (!map || !this.changed) return;
    this.changed = false;
    this.id = map.id;
    this.run((id) => api.setDetails(id, { soil: { low, span, images: ['', '', '', ''] } })).catch(this.failed);
  }

  fill() {
    for (const name of ['low', 'span']) {
      this.soil[name].forEach((v, i) => { const e = this.form.elements[`${name}${i}`]; if (document.activeElement !== e) e.value = v; });
    }
  }

  // Gives the map a texture of its own, from a file, or the usual one back.
  async send(n, file) {
    let image = null;
    if (file) {
      const picture = await createImageBitmap(file).catch(() => { throw new Error('This browser can\'t read that image. PNG and JPEG work.'); });
      const side = Math.min(picture.width, picture.height), out = make('canvas', { width: SIDE, height: SIDE });
      out.getContext('2d').drawImage(picture, (picture.width - side) / 2, (picture.height - side) / 2, side, side, 0, 0, SIDE, SIDE);
      image = await new Promise((done) => out.toBlob(done, 'image/jpeg', 0.92));
    }
    await this.ready();
    this.keep();
    await this.run((id) => api.setTexture(id, n, image));
  }

  // Draws everything again, if it is in sight.
  show(on = this.on) {
    this.on = on;
    this.view.setSoil(this.soil);
    $('soil').hidden = !on;
    if (!on) return;
    const mean = (v) => v.reduce((a, b) => a + b) / 4, at = alone(mean(this.soil.low), mean(this.soil.span));
    const level = new Set(this.soil.low).size + new Set(this.soil.span).size === 2;
    this.rows.forEach((r, n) => {
      r.at.textContent = `${level ? '' : 'about '}${n === 0 ? 'up to ' : ''}${Number(at[n].toFixed(1))} m${n === 3 ? ' and up' : ''}`;
      r.back.hidden = !this.soil.images[n];
    });
    $('soil-hint').textContent = 'Each texture blends into the next, with some noise. These are stand-ins that look like OpenSim\'s usual ones: use images of your own to see yours.';
    $('soil-commands').textContent = commands(this.soil, this.view.water);
    this.paint().catch(this.failed);
  }

  // Loads the pictures and hands them to the view.
  async paint() {
    const keys = this.soil.images.map((file, n) => file || n), wanted = keys.join();
    if (this.painted === wanted) return;
    const id = this.map()?.id;
    this.painted = wanted;
    const pictures = await Promise.all(keys.map(async (key, n) => {
      if (this.pictures.has(key)) return this.pictures.get(key);
      const pen = make('canvas', { width: SIDE, height: SIDE }).getContext('2d', { willReadFrequently: true });
      if (key === n) {
        const data = makeTexture(n, SIDE);
        pen.putImageData(new ImageData(data, SIDE, SIDE), 0, 0);
      } else {
        const image = new Image();
        image.src = api.textureURL(id, key);
        await image.decode();
        pen.drawImage(image, 0, 0, SIDE, SIDE);
      }
      const p = { pen, data: pen.getImageData(0, 0, SIDE, SIDE).data };
      this.pictures.set(key, p);
      return p;
    })).catch((err) => { this.painted = ''; throw err; });
    if (this.painted !== wanted) return; // changed meanwhile
    this.view.setTextures(pictures.map((p) => p.data), SIDE);
    pictures.forEach((p, n) => this.rows[n].swatch.getContext('2d').drawImage(p.pen.canvas, 0, 0, SIDE / 2, SIDE / 2, 0, 0, 40, 40));
  }
}
