// A short walk round the page for someone who hasn't seen it before.

const $ = (id) => document.getElementById(id);
const KEY = 'terrain-toured';

const STEPS = [
  ['#kinds', 'generate', 'Start with some terrain', 'Pick a kind of land and move the sliders. The ground changes as you go, and nothing is kept until you save it.'],
  ['#view', 'generate', 'Look around', 'Drag to turn the view, right-drag to move along and scroll to zoom. With fingers: one turns, two move and zoom.'],
  ['#proposal', 'generate', 'Save it', 'Saving puts the map in your library. From then on every change saves itself.', '#saved'],
  ['#brushes', 'sculpt', 'Shape it by hand', 'Brushes raise, lower, smooth and flatten the ground where you drag. Undo works even after you close the page.'],
  ['#tab-draw', 'draw', 'Draw roads and rivers', 'Click along the ground to lay a road, a river, a lake or a building pad. You can move them later.'],
  ['#corner', 'draw', 'See what you have', 'Measure, look from above, or walk over it as an avatar. View has the time of day, ground textures, grids and more.'],
  ['#export', 'files', 'Take it to your region', 'Download the map and paste the command into the region\'s console. That\'s all. Help has the keys, and this tour.'],
];

export class Tour {
  // choose(tab) opens a tab of the panel. unfold() shows the panel.
  constructor({ choose, unfold }) {
    Object.assign(this, { choose, unfold, at: -1 });
    $('take-tour').addEventListener('click', () => this.start());
    $('skip-tour').addEventListener('click', () => { this.seen(); $('view').focus(); });
    $('tour-next').addEventListener('click', () => this.go(this.at + 1));
    $('tour-back').addEventListener('click', () => this.go(this.at - 1));
    $('tour-end').addEventListener('click', () => this.end());
    $('tour').addEventListener('keydown', (e) => {
      const by = { ArrowRight: 1, ArrowLeft: -1 }[e.key];
      if (e.key === 'Escape') this.end();
      else if (by && this.at + by >= 0) this.go(this.at + by);
      else return;
      e.preventDefault();
      e.stopPropagation();
    });
    addEventListener('resize', () => this.place());
    let toured = true;
    try { toured = Boolean(localStorage.getItem(KEY)); } catch { /* it would ask each time */ }
    $('welcome').hidden = toured;
  }

  seen() {
    $('welcome').hidden = true;
    try { localStorage.setItem(KEY, 'true'); } catch { /* it asks again next time */ }
  }

  start() {
    this.seen();
    this.go(0);
  }

  go(n) {
    if (n >= STEPS.length) return this.end();
    this.at = n;
    const [, tab, title, text] = STEPS[n];
    this.unfold();
    this.choose($(`tab-${tab}`));
    $('tour').hidden = false;
    $('tour-title').textContent = title;
    $('tour-text').textContent = text;
    $('tour-count').textContent = `${n + 1} of ${STEPS.length}`;
    $('tour-back').hidden = !n;
    $('tour-next').textContent = n === STEPS.length - 1 ? 'Done' : 'Next';
    this.place();
    $('tour-next').focus();
  }

  end() {
    if (this.at < 0) return;
    this.at = -1;
    $('tour').hidden = true;
    document.querySelector('.toured')?.classList.remove('toured');
    $('view').focus();
  }

  // Rings what a step is about, and puts the words beside it.
  place() {
    document.querySelector('.toured')?.classList.remove('toured');
    if (this.at < 0) return;
    const [where, , , , instead] = STEPS[this.at], box = $('tour');
    let about = document.querySelector(where);
    if (instead && !about?.offsetParent) about = document.querySelector(instead);
    about.classList.add('toured');
    about.scrollIntoView({ block: 'nearest' });
    const r = about.getBoundingClientRect(), { offsetWidth: w, offsetHeight: h } = box, gap = 14;
    let left = r.right + gap, top = r.top;
    if (left + w > innerWidth - gap) { // no room on the right
      left = Math.min(r.left, innerWidth - w - gap);
      top = r.bottom + gap;
    }
    if (top + h > innerHeight - gap) top = Math.max(gap, Math.min(innerHeight - h - gap, r.top - h - gap));
    if (r.width > innerWidth / 2) [left, top] = [(r.left + r.right - w) / 2, innerHeight - h - 80];
    box.style.left = `${Math.max(gap, left)}px`;
    box.style.top = `${Math.max(gap, top)}px`;
  }
}
