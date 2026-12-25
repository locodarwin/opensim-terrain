// Measuring between two places: distance, rise, slope and the ground along the
// line, seen from the side.

import { help } from './help.js';
import { profile, ticks } from './figures.js';

const $ = (id) => document.getElementById(id);
const svg = (name, attributes, text) => {
  const e = document.createElementNS('http://www.w3.org/2000/svg', name);
  for (const [k, v] of Object.entries(attributes)) e.setAttribute(k, v);
  if (text !== undefined) e.textContent = text;
  return e;
};
const metres = (v) => `${v >= 1000 ? Math.round(v).toLocaleString() : v.toFixed(1)} m`;
const [LEFT, RIGHT, TOP, BOTTOM] = [44, 10, 8, 20]; // around the plot, in pixels

export class Measurer {
  constructor(view) {
    this.view = view;
    this.canvas = view.renderer.domElement;
    this.on = false;
    this.ends = [];
    this.drag = null; // which end is being moved
    this.canvas.parentElement.addEventListener('pointerdown', (e) => this.down(e), true);
    this.canvas.addEventListener('pointermove', (e) => this.move(e));
    this.canvas.addEventListener('pointerup', () => this.up());
    this.canvas.addEventListener('pointercancel', () => {
      if (this.drag !== null && this.fresh) { this.ends = []; this.show(); }
      this.up();
    });
    const plot = $('profile');
    plot.addEventListener('pointermove', (e) => this.point(e.clientX - plot.getBoundingClientRect().left));
    plot.addEventListener('pointerleave', () => this.point(null));
    plot.addEventListener('keydown', (e) => {
      const by = { ArrowLeft: -1, ArrowRight: 1 }[e.key];
      if (!by || !this.found) return;
      e.preventDefault();
      const { flat } = this.found;
      this.at = Math.min(flat, Math.max(0, (this.at ?? (by > 0 ? -flat / 50 : flat * 1.02)) + by * flat / 50));
      this.mark();
    });
    plot.addEventListener('blur', () => this.point(null));
    new ResizeObserver(() => this.show()).observe(plot);
  }

  use(on) {
    if (this.on === on) return;
    this.on = on;
    this.up();
    $('measure').setAttribute('aria-pressed', on);
    $('measured').hidden = !on;
    if (on) {
      this.view.setSculpting(true);
      this.canvas.style.cursor = 'crosshair';
      help('Drag from one place to another to measure, right-drag to turn, scroll to zoom');
    } else {
      this.canvas.style.cursor = '';
      this.ends = [];
    }
    this.show();
  }

  find(e) {
    const { view } = this, at = view.pointAt(e.offsetX, e.offsetY) ?? view.planeAt(e.offsetX, e.offsetY, view.water);
    return at && at.slice(0, 2).map((v) => Math.min(view.size - 1, Math.max(0, Math.round(v * 10) / 10)));
  }

  down(e) {
    if (!this.on || e.target !== this.canvas || this.view.hands || e.button !== 0 || e.altKey) return;
    e.stopPropagation();
    this.canvas.focus();
    const at = this.find(e);
    if (!at || this.view.texel !== 1) return;
    this.canvas.setPointerCapture(e.pointerId);
    this.view.controls.enabled = false;
    const near = this.ends.findIndex((p) => {
      const s = this.view.onScreen(...p);
      return s && Math.hypot(s[0] - e.offsetX, s[1] - e.offsetY) < 14;
    });
    if (near >= 0 && this.ends.length === 2) this.drag = near;
    else if (this.ends.length === 1) { // the second of two clicks
      this.ends.push(at);
      this.drag = 1;
    } else {
      this.ends = [at];
      this.drag = 1;
    }
    this.fresh = near < 0;
    this.show();
  }

  move(e) {
    if (!this.on || this.drag === null) return;
    const at = this.find(e);
    if (!at) return;
    const [x, y] = this.ends[1 - this.drag] ?? this.ends[0];
    if (this.ends.length === 1 && Math.hypot(at[0] - x, at[1] - y) < 0.5) return;
    this.ends[this.drag] = at;
    this.show();
  }

  up() {
    if (this.drag === null) return;
    this.drag = null;
    this.view.controls.enabled = true;
  }

  key(e) {
    if (!this.on || e.key !== 'Escape') return false;
    if (!this.ends.length) return false;
    this.ends = [];
    this.show();
    return true;
  }

  // Shows the figures and the ground from the side.
  show() {
    if (!this.on) return this.place();
    const { view, ends } = this, ready = ends.length === 2 && view.texel === 1;
    this.found = ready ? profile(view.heights, view.size, ...ends) : null;
    this.at = null;
    $('measure-hint').hidden = ready;
    $('measure-figures').hidden = $('profile').parentElement.hidden = !ready;
    if (ready) {
      const f = this.found, slope = (d) => `${d.toFixed(1)}° (${Math.round(Math.tan(d * Math.PI / 180) * 100)}%)`;
      const list = [['Distance', metres(f.flat)], ['Over the ground', metres(f.along)], [f.rise < 0 ? 'Falls' : 'Rises', metres(Math.abs(f.rise))],
        ['Slope overall', slope(Math.abs(f.slope))], ['Steepest', slope(f.steepest)], ['Lowest to highest', `${f.low.toFixed(1)} to ${f.high.toFixed(1)} m`]];
      $('measure-figures').replaceChildren(...list.map(([k, v]) => {
        const d = document.createElement('div'), dt = document.createElement('dt'), dd = document.createElement('dd');
        dt.textContent = k;
        dd.textContent = v;
        d.append(dt, dd);
        return d;
      }));
      this.plot();
    }
    this.place();
  }

  plot() {
    const box = $('profile'), { clientWidth: w, clientHeight: h } = box, f = this.found;
    if (!w || !h) return;
    const pad = Math.max(1, (f.high - f.low) * 0.12), low = f.low - pad, high = f.high + pad;
    const x = this.x = (d) => LEFT + (w - LEFT - RIGHT) * (f.flat ? d / f.flat : 0), y = this.y = (v) => TOP + (h - TOP - BOTTOM) * (high - v) / (high - low);
    const parts = [];
    for (const v of ticks(low, high, 4)) {
      parts.push(svg('line', { class: 'rule', x1: LEFT, x2: w - RIGHT, y1: y(v), y2: y(v) }), svg('text', { x: LEFT - 6, y: y(v) + 4, 'text-anchor': 'end' }, v));
    }
    for (const d of ticks(0, f.flat, Math.max(2, Math.floor(w / 130)))) {
      parts.push(svg('text', { x: x(d), y: h - 4, 'text-anchor': d === 0 ? 'start' : x(d) > w - RIGHT - 20 ? 'end' : 'middle' }, `${d.toLocaleString()} m`));
    }
    const { water } = this.view, line = f.points.map((p) => `${x(p[0]).toFixed(1)} ${y(p[1]).toFixed(1)}`).join('L'), floor = h - BOTTOM;
    if (water > low) {
      const top = Math.max(TOP, y(water));
      parts.push(svg('rect', { class: 'sea', x: LEFT, width: w - LEFT - RIGHT, y: top, height: floor - top }));
      if (water < high) parts.push(svg('text', { x: w - RIGHT - 4, y: Math.min(floor - 4, top + 13), 'text-anchor': 'end' }, 'water'));
    }
    parts.push(svg('path', { class: 'earth', d: `M${LEFT} ${floor}L${line}L${w - RIGHT} ${floor}Z` }), svg('path', { class: 'ground', d: `M${line}` }));
    this.cross = [svg('line', { class: 'cross', y1: TOP, y2: floor }), svg('circle', { class: 'dot', r: 5 })];
    box.setAttribute('viewBox', `0 0 ${w} ${h}`);
    box.replaceChildren(...parts, ...this.cross);
    this.mark();
  }

  // Follows the pointer along the profile; x is in pixels.
  point(x) {
    if (!this.found) return;
    const { clientWidth: w } = $('profile'), t = x === null ? null : Math.min(1, Math.max(0, (x - LEFT) / (w - LEFT - RIGHT)));
    this.at = t === null ? null : t * this.found.flat;
    this.mark();
  }

  mark() {
    const f = this.found, on = Boolean(f) && this.at !== null, tip = $('profile-tip');
    tip.hidden = !on;
    for (const e of this.cross ?? []) e.toggleAttribute('hidden', !on);
    if (on) {
      const [d, v] = f.points[Math.round(this.at / (f.flat || 1) * (f.points.length - 1))], x = this.x(d);
      this.cross[0].setAttribute('x1', x);
      this.cross[0].setAttribute('x2', x);
      this.cross[1].setAttribute('cx', x);
      this.cross[1].setAttribute('cy', this.y(v));
      tip.replaceChildren(Object.assign(document.createElement('strong'), { textContent: `${v.toFixed(1)} m high` }), ` ${metres(d)} along`);
      tip.style.left = `${Math.min($('profile').clientWidth - tip.offsetWidth - 4, Math.max(LEFT, x + 10))}px`;
    }
    this.place();
  }

  // Draws the line where the ground it is on is now.
  place() {
    const box = $('ruler'), off = !this.on || !this.ends.length || this.view.texel !== 1;
    box.toggleAttribute('hidden', off); // SVG has no hidden property
    if (off) return;
    const [a, b = a] = this.ends, n = 100, screen = (t) => this.view.onScreen(a[0] + (b[0] - a[0]) * t, a[1] + (b[1] - a[1]) * t);
    let d = '', pen = 'M';
    for (let i = 0; i <= n; i++) {
      const s = screen(i / n);
      if (s) d += `${pen}${s[0].toFixed(1)} ${s[1].toFixed(1)}`;
      pen = s ? 'L' : 'M';
    }
    const dot = (t, r, kind) => {
      const s = screen(t);
      return s ? `<circle class="${kind}" cx="${s[0].toFixed(1)}" cy="${s[1].toFixed(1)}" r="${r}"/>` : '';
    };
    const here = this.at !== null && this.found?.flat ? dot(this.at / this.found.flat, 5, 'here') : '';
    box.innerHTML = `<path class="under" d="${d}"/><path class="now" d="${d}"/>${dot(0, 6, 'point')}${this.ends.length > 1 ? dot(1, 6, 'point') : ''}${here}`; // only numbers
  }
}
