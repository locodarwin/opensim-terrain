// The Layers tab: what the map is made of, from the top down.

import { make } from './library.js';

const $ = (id) => document.getElementById(id);
const ABOUT = { ground: 'What new terrain replaces', edits: 'Brushes', terrain: 'New terrain in an area', process: 'Works on what is below it' };

export class Layers {
  // change(what) saves a change to the layers and shows it. edit(layer) opens
  // the settings of one. ready() says whether changes can be made now.
  constructor({ change, edit, ready, failed }) {
    Object.assign(this, { change, edit, ready, failed });
    this.map = null;
    this.chosen = null;
    const act = (id, job) => $(id).addEventListener('click', () => { if (this.layer) job(this.layer, this.index); });
    act('layer-edit', (l) => this.edit(l));
    act('layer-rename', (l) => {
      const name = prompt('Name this layer', l.name);
      if (name?.trim() && name.trim() !== l.name) this.do({ id: l.id, name });
    });
    act('layer-up', (l, i) => this.do({ id: l.id, to: i + 1 }));
    act('layer-down', (l, i) => this.do({ id: l.id, to: i - 1 }));
    act('layer-delete', (l) => this.do({ id: l.id, delete: true }));
    this.show();
  }

  get index() { return this.map?.layers.findIndex((l) => l.id === this.chosen) ?? -1; }
  get layer() { return this.map?.layers[this.index]; }

  setMap(map) {
    this.map = map;
    this.show();
  }

  async do(what) {
    if (this.busy || !this.ready()) return;
    this.busy = true;
    this.show();
    try {
      await this.change(what);
    } catch (err) {
      this.failed(err);
    } finally {
      this.busy = false;
      this.show();
    }
  }

  show() {
    const list = this.map?.layers ?? [], back = document.activeElement?.closest?.('#layer-list li')?.dataset.id;
    const part = document.activeElement?.className;
    $('layer-list').replaceChildren(...list.map((l) => {
      const eye = make('button', { type: 'button', className: 'eye', title: l.hidden ? 'Show' : 'Hide', disabled: this.busy });
      eye.innerHTML = `<svg viewBox="0 0 20 20"><path d="M2 10c4-7 12-7 16 0-4 7-12 7-16 0z"/><circle cx="10" cy="10" r="2.5"/>${l.hidden ? '<path d="M4 17 16 3"/>' : ''}</svg>`;
      eye.setAttribute('aria-label', `${l.name} shows`);
      eye.setAttribute('aria-pressed', !l.hidden);
      eye.addEventListener('click', () => this.do({ id: l.id, hidden: !l.hidden }));
      if (l.kind === 'ground') eye.style.visibility = 'hidden';
      const about = [ABOUT[l.kind] ?? 'Drawn', l.partial && 'not everywhere', l.hidden && 'hidden'].filter(Boolean).join(', ');
      const pick = make('button', { type: 'button', className: 'pick-layer' }, l.name, make('small', { textContent: about }));
      pick.setAttribute('aria-pressed', l.id === this.chosen);
      pick.addEventListener('click', () => { this.chosen = l.id; this.show(); });
      pick.addEventListener('dblclick', () => { if (l.feature || l.kind === 'ground') this.edit(l); });
      const row = make('li', { className: l.hidden ? 'off' : '' }, eye, pick);
      row.dataset.id = l.id;
      return row;
    }).reverse());
    $('no-layers').hidden = list.length > 0;
    const { layer, index } = this, fixed = !layer || layer.kind === 'ground' || this.busy;
    $('layer-edit').disabled = !layer || !(layer.feature || layer.kind === 'ground');
    $('layer-rename').disabled = !layer || this.busy;
    $('layer-up').disabled = fixed || index === list.length - 1;
    $('layer-down').disabled = fixed || index === 1;
    $('layer-delete').disabled = fixed;
    if (back) [...$('layer-list').children].find((r) => r.dataset.id === back)?.querySelector(`.${part}`)?.focus();
  }
}
