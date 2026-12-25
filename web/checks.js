// Looks the map over before it is downloaded, and shows where something may be
// wrong.

import * as api from './api.js';
import { make } from './library.js';

const $ = (id) => document.getElementById(id);
const SIDES = { n: 'north', e: 'east', s: 'south', w: 'west' };
const metres = (v) => `${v < 10 ? v.toFixed(1) : Math.round(v)} m`;

// Puts findings in words: { text, warn, places }.
export function words(findings) {
  const out = [], edges = findings.filter((f) => f.kind === 'edge');
  for (const { kind, count, most, places } of findings) {
    const many = count.toLocaleString();
    if (kind === 'limit') out.push({ warn: true, places, text: `${many} ${count === 1 ? 'place is' : 'places are'} as high or low as OpenSim allows, from −100 to 4000 m. Land may be cut off flat there.` });
    if (kind === 'spike') out.push({ warn: true, places, text: `${many} ${count === 1 ? 'place sticks' : 'places stick'} out like a spike or a hole, by up to ${metres(most)}. The Smooth brush takes them away.` });
    if (kind === 'cliff') out.push({ warn: true, places, text: `Sheer drops, up to ${metres(most)} from one metre to the next. Ground textures stretch there.` });
  }
  if (edges.length) {
    const sides = edges.map((f) => SIDES[f.side]), last = sides.pop();
    out.push({
      warn: false, places: edges.map((f) => f.places[0]),
      text: `Land stands up to ${metres(Math.max(...edges.map((f) => f.most)))} above the water at the ${sides.length ? `${sides.join(', ')} and ` : ''}${last} edge${edges.length > 1 ? 's' : ''}. That is fine beside a region that matches. Beside open sea it looks like a wall.`,
    });
  }
  return out;
}

export class Checks {
  constructor({ view, map, failed }) { Object.assign(this, { view, map, failed }); }

  // Looks again if the map is different.
  async show() {
    const map = this.map();
    $('checks').hidden = !map;
    if (!map || $('files').hidden) return;
    const key = `${map.id} ${map.rev} ${map.water}`;
    if (this.key === key) return;
    this.key = key;
    $('checked').textContent = 'Checking the terrain…';
    $('findings').replaceChildren();
    try {
      const { findings } = await api.check(map.id);
      if (this.key !== key) return;
      const list = words(findings), wrong = list.some((f) => f.warn);
      $('checked').textContent = wrong ? 'Worth a look before you use it:' : list.length ? 'Checked: no spikes, sheer drops or heights out of range.' : 'Checked: nothing in the way.';
      $('findings').replaceChildren(...list.map(({ text, warn, places }) => make('li', { className: warn ? 'warn' : '' }, text,
        make('div', { className: 'spots' }, ...places.map(([x, y]) => {
          const b = make('button', { type: 'button', textContent: `${x}, ${y}` });
          b.setAttribute('aria-label', `Show the place at east ${x}, north ${y}`);
          b.addEventListener('click', () => this.view.visit(x, y));
          return b;
        })))));
    } catch (err) {
      if (this.key !== key) return;
      this.key = null;
      $('checked').textContent = '';
      this.failed(err);
    }
  }
}
