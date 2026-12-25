// The View panel: how the map is shown, what it measures, and places to look
// from. The settings are kept in this browser.

import { figures } from './figures.js';
import { help } from './help.js';
import { make } from './library.js';
import { Soils } from './soils.js';

const $ = (id) => document.getElementById(id);
const KEY = 'terrain-look';

export class Look {
  // map() gives the open map. save(views) keeps its views. ready() makes sure
  // it is saved. failed(err) shows a problem.
  constructor({ view, minimap, map, ready, run, save, failed }) {
    Object.assign(this, { view, minimap, map, ready, save, failed });
    this.form = $('look');
    this.soils = new Soils({ view, form: this.form, map, ready, run, failed });
    try {
      const kept = JSON.parse(localStorage.getItem(KEY)) ?? {};
      for (const e of this.form.elements) {
        if (!e.name || !(e.name in kept) || !this.keeps(e.name)) continue;
        if (e.type === 'checkbox') e.checked = Boolean(kept[e.name]);
        else e.value = kept[e.name];
        if (e.value === '' || !e.validity.valid) e.value = e.defaultValue ?? e.options?.[0].value;
      }
    } catch { /* this browser keeps nothing */ }
    this.form.addEventListener('input', (e) => (this.soils.owns(e.target.name) ? this.soils.typed() : this.apply()));
    $('figure-here').addEventListener('click', () => this.stand());
    view.still = matchMedia('(prefers-reduced-motion: reduce)').matches;
    this.form.addEventListener('submit', (e) => { e.preventDefault(); this.keep(); });
    $('look-button').addEventListener('click', () => this.open($('look').hidden));
    $('look-close').addEventListener('click', () => { this.open(false); $('look-button').focus(); });
    this.apply();
  }

  open(on) {
    $('look').hidden = !on;
    $('look-button').setAttribute('aria-expanded', on);
    this.measure();
  }

  // Whether a setting is for this browser, rather than for the map.
  keeps(name) { return name && !['viewName', 'figure'].includes(name) && !this.soils.owns(name); }

  number(name, fallback) {
    const e = this.form.elements[name];
    return e.value !== '' && e.validity.valid ? Number(e.value) : fallback;
  }

  apply() {
    const f = this.form.elements, kept = {};
    for (const e of f) if (this.keeps(e.name)) kept[e.name] = e.type === 'checkbox' ? e.checked : e.value;
    try { localStorage.setItem(KEY, JSON.stringify(kept)); } catch { /* it still works until the page closes */ }
    this.view.look({
      tint: f.tint.value, contours: Number(f.contours.value),
      regions: f.regions.checked, patches: f.patches.checked, parcels: f.parcels.checked,
      steep: f.steep.checked, build: this.number('build', 10), walk: this.number('walk', 45),
      hour: Number(f.hour.value), shadows: f.shadows.checked, waves: f.waves.checked, beyond: f.beyond.value, trees: f.trees.value, houses: f.houses.checked,
    });
    $('hour-out').value = `${Math.floor(f.hour.value)}:${String(f.hour.value % 1 * 60).padStart(2, '0')}`;
    if (this.soils.on !== (f.tint.value === 'soil')) this.soils.show(f.tint.value === 'soil');
    if (f.figure.checked !== Boolean(this.view.figure)) this.stand(f.figure.checked);
    this.minimap.show(f.minimap.checked);
    this.changed();
  }

  // Puts the figure in the middle of the view, or away.
  stand(on = true) {
    const { x, z } = this.view.controls.target, keep = (v) => Math.min(this.view.size - 1, Math.max(0, Math.round(v)));
    this.view.setFigure(on && this.view.heights ? [keep(x), keep(-z)] : null);
    this.form.elements.figure.checked = Boolean(this.view.figure);
    $('figure-here').hidden = !this.view.figure;
  }

  // Keeps the figure's label over its head.
  place() {
    const { figure } = this.view, at = figure && !this.view.standing && this.view.onScreen(...figure, 2.1), pin = $('figure-pin');
    pin.hidden = !at;
    if (at) pin.style.transform = `translate(${at[0].toFixed(1)}px, ${at[1].toFixed(1)}px) translate(-50%, calc(-100% - 6px))`;
  }

  // The ground or the water is different.
  changed() {
    const { view } = this, tint = this.form.elements.tint.value;
    $('tint-height').hidden = tint !== 'height';
    $('tint-steep').hidden = tint !== 'steepness';
    if (view.heights) {
      const { low, high, water } = view, part = Math.min(100, Math.max(0, (water - low) / (high - low || 1) * 100));
      $('tint-low').textContent = `${Math.round(low)} m`;
      $('tint-high').textContent = `${Math.round(high)} m`;
      $('tint-water').textContent = part > 0 && part < 100 ? `water ${water} m` : '';
      if (this.soils.on) this.soils.show();
      $('tint-ramp').style.setProperty('--sea', `${part}%`);
    }
    clearTimeout(this.timer);
    this.timer = setTimeout(() => this.measure(), 350);
  }

  measure() {
    const { view } = this;
    if ($('look').hidden || !view.heights || view.texel !== 1) return;
    const build = this.number('build', 10), walk = this.number('walk', 45);
    const f = figures(view.heights, view.size, view.water, { flat: build, steep: walk }), all = view.size ** 2;
    const area = (n) => `${n >= 1e5 ? `${(n / 1e6).toFixed(2)} km²` : `${n.toLocaleString()} m²`}, ${(n / all * 100).toFixed(n && n < all / 100 ? 1 : 0)}%`;
    $('figures').replaceChildren(...[
      ['Land', area(f.land)], ['Under water', area(f.water)], ['Average height', `${f.mean.toFixed(1)} m`],
      ['Average of the land', f.land ? `${f.landMean.toFixed(1)} m` : 'none'], ['Lowest and highest', `${f.low.toFixed(1)} and ${f.high.toFixed(1)} m`],
      [`Land level enough to build on (up to ${build}°)`, area(f.flat)], [`Land too steep to walk (over ${walk}°)`, area(f.steep)],
    ].flatMap(([k, v]) => [make('dt', { textContent: k }), make('dd', { textContent: v })]));
  }

  // ---- Saved views

  setMap(map) {
    this.soils.setMap(map);
    const views = map?.views ?? [];
    $('views').replaceChildren(...views.map((v, i) => {
      const go = make('button', { type: 'button', className: 'space', textContent: v.name }), drop = make('button', { type: 'button', textContent: 'Delete' });
      drop.setAttribute('aria-label', `Delete the view ${v.name}`);
      go.addEventListener('click', () => { this.moved(v.top); this.view.go(v); });
      drop.addEventListener('click', () => this.save(views.filter((_, j) => j !== i)).catch(this.failed));
      return make('li', { className: 'pair' }, go, drop);
    }));
  }

  moved(top) {
    $('top').setAttribute('aria-pressed', Boolean(top));
    help(undefined, Boolean(top));
  }

  async keep() {
    const { viewName } = this.form.elements;
    const here = this.view.place();
    try {
      await this.ready();
      const views = this.map().views ?? [];
      await this.save([...views, { name: viewName.value.trim() || `View ${views.length + 1}`, ...here }]);
      viewName.value = '';
    } catch (err) {
      this.failed(err);
    }
  }
}
