// The help panel: what the mouse, the keys and fingers do.

import { about } from './api.js';
import { make } from './library.js';

const $ = (id) => document.getElementById(id);

const PARTS = [
  ['Looking around', [
    ['Drag', 'Turn the view'], ['Right-drag', 'Move along the ground'], ['Scroll', 'Zoom to the pointer'],
    ['T', 'Look from straight above, and back'], ['M', 'Measure'], ['P', 'Hide or show the panel'], ['?', 'This help'],
  ]],
  ['While a tool is on', [
    ['Drag', 'Use the tool'], ['Right-drag, or Alt and drag', 'Turn the view'], ['Middle-drag', 'Move along the ground'],
    ['Esc', 'Drop what you are in the middle of'], ['Ctrl Z', 'Undo'], ['Ctrl Shift Z', 'Redo'],
  ]],
  ['Sculpt', [
    ['1 to 9, 0 and -', 'Pick a brush'], ['[ and ]', 'Smaller or larger brush'], ['Shift [ and ]', 'Weaker or stronger'],
    ['Shift and drag', 'Lower instead of raise, and the other way round'], ['Ctrl click', 'Pick a height, or a place to copy from'],
  ]],
  ['Draw', [
    ['Click', 'Add a point'], ['Enter, or click the last point', 'Finish'], ['Backspace', 'Remove the last point, or the picked one'], ['Drag', 'Move a point or the whole line'],
  ]],
  ['Select', [
    ['Shift and drag', 'Add to what is selected'], ['Ctrl and drag', 'Take away from it'], ['Ctrl C, Ctrl V', 'Copy and paste ground'],
  ]],
  ['Walking', [
    ['W A S D, or arrows', 'Move'], ['Drag', 'Look round'], ['Shift', 'Go faster'], ['F', 'Fly, or land'], ['E and C', 'Up and down'], ['Esc', 'Leave'],
  ]],
  ['Touch', [
    ['One finger', 'Turn the view, or use the tool'], ['Two fingers', 'Move and zoom, even while a tool is on'], ['Move view', 'Turn with one finger while a tool is on'],
  ]],
];

export class Guide {
  constructor(tour) {
    const kbd = (keys) => make('dt', {}, make('kbd', { textContent: keys }));
    $('guide-parts').append(...PARTS.map(([title, rows]) => make('section', {}, make('h2', { textContent: title }),
      make('dl', {}, ...rows.flatMap(([keys, what]) => [kbd(keys), make('dd', { textContent: what })])))));
    $('help-button').addEventListener('click', () => this.open());
    $('guide-close').addEventListener('click', () => $('guide').close());
    $('guide').addEventListener('click', (e) => { if (e.target === $('guide')) $('guide').close(); });
    $('guide-tour').addEventListener('click', () => { $('guide').close(); tour.start(); });
    about().then((v) => {
      $('version').textContent = `OpenSim Terrain ${[v.version, v.commit && `(${[v.commit, v.date].filter(Boolean).join(', ')})`].filter(Boolean).join(' ')}`;
    }, () => {});
  }

  open() { if (!$('guide').open) $('guide').showModal(); }
}
