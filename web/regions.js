// The Regions tab: dividing a large map into regions, and editing several maps
// as one landscape.

import * as api from './api.js';
import { make } from './library.js';

const $ = (id) => document.getElementById(id);
const svg = (name, attributes, text) => {
  const e = document.createElementNS('http://www.w3.org/2000/svg', name);
  for (const [k, v] of Object.entries(attributes)) e.setAttribute(k, v);
  if (text !== undefined) e.textContent = text;
  return e;
};
const count = (n, word) => `${n} ${word}${n === 1 ? '' : 's'}`;

export class Regions {
  // map() gives the open map, and size() how large what is on screen is.
  // ready() makes sure it is saved. run(job) saves something, and know(map)
  // hears what came of it. open(id) opens a map. save(name, url)
  // saves a file from the address that url() gives, and fileName() is the map's
  // name for one.
  constructor(use) {
    Object.assign(this, use);
    this.form = $('divide');
    this.field = this.form.elements;
    this.tab = $('regions');
    this.form.addEventListener('input', () => this.later());
    const act = (id, job) => $(id).addEventListener('click', () => job().catch(this.failed));
    this.form.addEventListener('submit', (e) => { e.preventDefault(); this.download().catch(this.failed); });
    act('make-maps', () => this.split());
    act('send-parts', () => this.send());
    act('take-parts', () => this.sync('take', 'Took in what was changed.'));
    act('release-parts', async () => {
      if (confirm('Stop editing these regions together? Their maps stay as they are, and this one becomes an ordinary map.')) await this.sync('release', 'This is an ordinary map now.');
    });
    this.board = new Board(this);
  }

  get options() {
    const f = this.field;
    return { size: f.size.value || 256, east: f.east.value, north: f.north.value, format: 'r32' };
  }

  // The open map is different, or its tab was opened.
  show() {
    const map = this.map(), size = this.size(), parts = map?.parts;
    const sizes = [];
    for (let s = 256; s < size; s += 256) if (size % s === 0) sizes.push(s);
    if (this.field.size.dataset.of !== String(size)) {
      this.field.size.dataset.of = size;
      const was = Number(this.field.size.value);
      this.field.size.replaceChildren(...sizes.map((s) => new Option(`${s} m, ${(size / s) ** 2} regions`, s)));
      this.field.size.value = sizes.includes(was) ? was : sizes.find((s) => (size / s) ** 2 <= 16) ?? '';
    }
    $('undivided').hidden = sizes.length > 0 || Boolean(parts);
    $('divide-rest').hidden = !sizes.length && !parts;
    $('divide-size').hidden = $('make-maps').hidden = $('make-hint').hidden = Boolean(parts);
    $('together').hidden = !parts;
    $('divide-title').textContent = parts ? 'Take them to your grid' : 'Several regions from this map';
    this.place();
    if (!this.tab.hidden) this.later(parts ? 150 : 0);
  }

  later(wait = 250) {
    clearTimeout(this.timer);
    this.timer = setTimeout(() => this.look().catch(this.failed), wait);
  }

  // Asks for the commands, and how the regions stand to the landscape.
  async look() {
    const map = this.map();
    this.form.querySelector('details').hidden = !map;
    if (!map || this.tab.hidden || !this.form.checkValidity()) return;
    const mine = () => this.map()?.id === map.id;
    if (map.parts || !$('divide-rest').hidden) {
      const list = await api.regions(map.id, this.options);
      if (!mine()) return;
      $('commands').textContent = list.flatMap((r) => r.commands).join('\n');
    }
    if (!map.parts) return;
    const { parts, unsent } = await api.parts(map.id);
    if (!mine()) return;
    this.states = parts;
    const changed = parts.filter((p) => p.state === 'changed'), gone = parts.filter((p) => p.state === 'gone');
    $('together-text').textContent = unsent ? 'What you changed here isn\'t in the regions\' own maps yet.'
      : changed.length ? `${changed.length === 1 ? changed[0].name : count(changed.length, 'region')} changed by itself since. Take that in to see it here.` : 'The regions\' own maps are up to date.';
    if (gone.length) $('together-text').textContent += ` ${count(gone.length, 'map')} ${gone.length === 1 ? 'is' : 'are'} gone.`;
    $('send-parts').disabled = !unsent && !changed.length;
    $('take-parts').disabled = !changed.length;
    $('part-list').replaceChildren(...parts.map((p) => {
      const b = make('button', { type: 'button', textContent: p.name || 'Deleted map', disabled: p.state === 'gone', title: 'Open this region by itself' });
      b.addEventListener('click', () => this.open(p.map));
      return make('li', {}, b, make('small', { textContent: { same: `${p.size} m`, changed: 'changed by itself', gone: 'gone' }[p.state] }));
    }));
    this.place();
  }

  async download() {
    await this.save(`${this.fileName()}-regions.zip`, async () => {
      await this.ready();
      return api.regionsURL(this.map().id, this.options);
    });
  }

  async split() {
    await this.ready();
    const map = this.map(), n = (map.size / this.field.size.value) ** 2;
    if (n > 16 && !confirm(`This adds ${n} maps to your library. Go on?`)) return;
    const next = await this.run(() => api.split(map.id, this.rev(map.id), Number(this.field.size.value), map.name));
    this.say(`Made ${n} maps, tagged "${map.name}". Changes here go to them when you update them.`);
    this.know(next);
  }

  async send() {
    const map = this.map();
    const { parts } = await api.parts(map.id), changed = parts.filter((p) => p.state === 'changed').map((p) => p.name);
    if (changed.length && !confirm(`${changed.join(', ')} changed by itself since. Updating replaces that with what is here. It can be undone in that map. Go on?`)) return;
    await this.sync('send', '', changed.length > 0);
  }

  async sync(action, words, force = false) {
    const { id } = this.map();
    const done = await this.run(() => api.syncParts(id, this.rev(id), action, force));
    if (this.map()?.id !== id) return;
    if (action === 'take') await this.open(id);
    else this.know(done.map);
    this.say(words || (done.sent ? `Updated ${count(done.sent, 'region')}.` : 'The regions had everything already.'));
  }

  // Draws where one region ends and the next begins.
  place() {
    const { view } = this, box = $('borders'), map = this.map(), parts = map?.parts;
    const on = Boolean(parts) && view.size === map.size && view.heights && !view.standing;
    box.toggleAttribute('hidden', !on);
    if (!on) return;
    const steps = parts.length > 30 ? 4 : 20, seen = new Set(), lines = [];
    for (const { x, y, size: s } of parts) {
      for (const [a, b] of [[[x, y], [x + s, y]], [[x, y + s], [x + s, y + s]], [[x, y], [x, y + s]], [[x + s, y], [x + s, y + s]]]) {
        const key = `${a} ${b}`;
        if (seen.has(key)) continue;
        seen.add(key);
        let pen = 'M';
        for (let i = 0; i <= steps; i++) {
          const at = view.onScreen(a[0] + (b[0] - a[0]) * i / steps, a[1] + (b[1] - a[1]) * i / steps);
          if (at) lines.push(`${pen}${at[0].toFixed(1)} ${at[1].toFixed(1)}`);
          pen = at ? 'L' : 'M';
        }
      }
    }
    const d = lines.join('');
    const names = this.states?.length === parts.length && parts.length <= 36 ? this.states : [];
    box.replaceChildren(svg('path', { d, class: 'under' }), svg('path', { d }), ...names.flatMap((p) => {
      const at = p.map && view.onScreen(p.x + p.size / 2, p.y + p.size / 2);
      return at ? [svg('text', { x: at[0].toFixed(1), y: at[1].toFixed(1) }, p.name)] : [];
    }));
  }

  // Another map is open.
  forget() { this.states = null; }
}

// Arranges maps on a grid.
class Board {
  constructor(regions) {
    this.regions = regions;
    this.dialog = $('board');
    this.placed = [];
    $('open-board').addEventListener('click', () => this.open().catch(regions.failed));
    $('close-board').addEventListener('click', () => this.dialog.close());
    $('board-map').addEventListener('input', () => this.show());
    $('board-form').addEventListener('submit', (e) => { e.preventDefault(); this.make().catch((err) => { $('board-problem').textContent = err.message; }); });
    new ResizeObserver(() => { if (this.dialog.open) this.show(); }).observe($('board-field'));
  }

  async open() {
    const { regions } = this;
    await regions.ready();
    this.maps = (await api.listMaps()).filter((m) => !m.trashed).sort((a, b) => b.updated.localeCompare(a.updated));
    const here = this.maps.find((m) => m.id === regions.map()?.id);
    this.placed = here && !here.parts ? [{ map: here, x: 0, y: 0 }] : [];
    $('board-form').elements.name.value = '';
    this.dialog.showModal();
    this.show();
  }

  // Where a map of some size can go: on any side of those that are there.
  free(size) {
    if (!this.placed.length) return [[0, 0]];
    const spots = this.placed.flatMap(({ map: { size: s }, x, y }) => [[x + s, y], [x - size, y], [x, y + s], [x, y - size]]);
    return spots.filter(([x, y], i) => spots.findIndex((o) => o[0] === x && o[1] === y) === i
      && !this.placed.some((p) => x < p.x + p.map.size && p.x < x + size && y < p.y + p.map.size && p.y < y + size));
  }

  show() {
    $('board-problem').textContent = '';
    const left = this.maps.filter((m) => !this.placed.some((p) => p.map === m)), choice = $('board-map');
    const was = choice.value;
    choice.replaceChildren(...left.map((m) => new Option(`${m.name} (${m.size} m)`, m.id)));
    if (left.some((m) => m.id === was)) choice.value = was;
    choice.disabled = !left.length;
    const next = left.find((m) => m.id === choice.value), spots = next ? this.free(next.size) : [];
    const all = [...this.placed.map((p) => [p.x, p.y, p.map.size]), ...spots.map(([x, y]) => [x, y, next.size])];
    const west = Math.min(...all.map((a) => a[0])), south = Math.min(...all.map((a) => a[1]));
    const wide = Math.max(...all.map((a) => a[0] + a[2])) - west, high = Math.max(...all.map((a) => a[1] + a[2])) - south;
    const { clientWidth: w, clientHeight: h } = $('board-field');
    const k = Math.min((w - 20) / wide, (h - 20) / high, 0.5), left0 = (w - wide * k) / 2, top0 = (h - high * k) / 2;
    const at = (e, x, y, size) => {
      Object.assign(e.style, { left: `${left0 + (x - west) * k}px`, top: `${top0 + (south + high - y - size) * k}px`, width: `${size * k}px`, height: `${size * k}px` });
      return e;
    };
    const ground = $('board-ground');
    ground.replaceChildren(...this.placed.map((p) => {
      const away = make('button', { type: 'button', textContent: '×', title: 'Remove' });
      away.setAttribute('aria-label', `Remove ${p.map.name}`);
      away.addEventListener('click', () => { this.placed = this.placed.filter((o) => o !== p); this.show(); });
      return at(make('figure', {}, make('img', { src: api.thumbURL(p.map), alt: '' }), make('figcaption', { textContent: p.map.name, title: p.map.name }), away), p.x, p.y, p.map.size);
    }), ...spots.map(([x, y]) => {
      const plus = make('button', { type: 'button', className: 'plus', textContent: '+' });
      const near = this.placed.find((p) => [[p.x + p.map.size, p.y], [p.x - next.size, p.y], [p.x, p.y + p.map.size], [p.x, p.y - next.size]].some((s) => s[0] === x && s[1] === y));
      const side = near && (x >= near.x + near.map.size ? 'east' : y >= near.y + near.map.size ? 'north' : x < near.x ? 'west' : 'south');
      plus.setAttribute('aria-label', near ? `Put ${next.name} ${side} of ${near.map.name}` : `Put ${next.name} here`);
      plus.addEventListener('click', () => {
        this.placed.push({ map: next, x, y });
        this.show();
        ground.querySelector('.plus')?.focus();
      });
      return at(plus, x, y, next.size);
    }));
    const { size } = this.extent();
    $('board-size').textContent = this.placed.length ? `${count(this.placed.length, 'region')}, ${size} m across` : '';
    $('board-form').querySelector('.primary').disabled = this.placed.length < 2;
  }

  extent() {
    const xs = this.placed.map((p) => p.x), ys = this.placed.map((p) => p.y), west = Math.min(...xs), south = Math.min(...ys);
    return { west, south, size: Math.max(0, ...this.placed.map((p) => Math.max(p.x - west, p.y - south) + p.map.size)) };
  }

  async make() {
    const { regions, placed } = this, { west, south } = this.extent();
    const made = await regions.run(() => api.landscape($('board-form').elements.name.value.trim() || 'Landscape', placed[0].map.water,
      placed.map((p) => ({ map: p.map.id, x: p.x - west, y: p.y - south }))));
    this.dialog.close();
    await regions.open(made.id);
  }
}
