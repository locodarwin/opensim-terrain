// Ties the page together: which map is open, what is proposed, and saving.

import * as api from './api.js';
import { TerrainView } from './view.js';
import { Library, make, ago } from './library.js';
import { Saver } from './saver.js';
import { asks, saveFile } from './save.js';
import { beforeClosing, inApp } from './desktop.js';
import { Generator } from './generator.js';
import { Shaper } from './shape.js';
import { Importer } from './importer.js';
import { Sculptor } from './sculpt.js';
import { Selector } from './select.js';
import { Drawer } from './draw.js';
import { Layers } from './layers.js';
import { Areas, SELECTED, PROTECTED } from './areas.js';
import { differences } from './compare.js';
import { MiniMap } from './minimap.js';
import { Measurer } from './measure.js';
import { Look } from './look.js';
import { Regions } from './regions.js';
import { Grid } from './grid.js';
import { Account } from './account.js';
import { Checks } from './checks.js';
import { help } from './help.js';
import { Walk } from './walk.js';
import { Touch } from './touch.js';
import { Tour } from './tour.js';
import { Guide } from './guide.js';
import { begin as beginSlow, newName } from './progress.js';
import { steepness } from './figures.js';

const $ = (id) => document.getElementById(id);

let map = null; // the open map as the server describes it; null until it is saved
const revs = new Map(); // the latest revision of each map, for changes still waiting to be sent
let kept = null; // the open map's heights
// Terrain that is on screen but not in the open map: { source, size, name, ready }.
let draft = null;
let areas = null; // what is selected and protected on the open map, if anything ever was
let request = null;
let comparing = null; // the change at each metre, while two versions are compared
let view;
let sculptor;
let selector;
let drawer;
let layers;
let minimap;
let measurer;
let look;
let walk;
let regions, grid;
let checks;

const sizes = [];
for (let s = 256; s <= 4096; s += 256) sizes.push(new Option(`${s} × ${s} m`, s));

function status(text, bad = false) {
  $('status').textContent = text;
  $('status').classList.toggle('bad', bad);
}

function failed(err) {
  if (err.name === 'AbortError') return;
  status(err.message, true);
}

const saver = new Saver((state, message) => {
  $('saved').className = state;
  $('saved').textContent = message ?? (state === 'saving' ? 'Saving…' : map ? 'Saved' : 'Not saved yet');
  showButtons();
});

// ---- What is on screen

let lost = ''; // why the map that was asked for isn't here
function describe(size, extra = '') {
  sculptor?.labels(); // a brush is never wider than the map
  status(`${size} × ${size} m, heights ${view.low.toFixed(1)} to ${view.high.toFixed(1)} m${extra}`);
  if (lost && !map) status(`${lost} This is new terrain instead.`, true);
}

// Shows terrain that isn't part of the open map yet. Step 1 is the real thing;
// a higher step is a rough version to go on with.
async function propose(source, size, name, step = 1) {
  stopComparing();
  request?.abort();
  const mine = request = new AbortController();
  if (source.upload === undefined) importer.close();
  if (!source.generate) generator.stop();
  if (!source.process && !source.resize) shaper.clear();
  draft = { source, size, name, ready: false, sent: { ...source, into: source.resize ? undefined : into(size, source.process) } };
  if (!map) history.replaceState(null, '', source.generate ? `#${new URLSearchParams(source.generate)}` : '#');
  showDraft();
  if (!step || step === 1) status('Working…');
  const job = step === 1 ? newName() : undefined;
  const over = job && beginSlow('Working…', { name: job, cancel: () => stopWorking(mine) });
  mine.signal.addEventListener('abort', () => over?.());
  try {
    if (size > view.maxTexture) throw new Error(`This browser can only draw maps up to ${view.maxTexture} m.`);
    if (draft.sent.into || source.process || source.resize) await saver.idle(); // the server has to know the ground and the areas
    if (mine.signal.aborted) return;
    const { heights, limited } = await api.preview(draft.sent, step, { signal: mine.signal, name: job });
    if (mine.signal.aborted) return;
    view.setMap(heights, size);
    if (step > 1) return;
    draft.ready = true;
    draft.heights = heights;
    showDraft();
    const same = (source.process || source.resize) && size === map?.size && heights.every((h, i) => h === kept[i]);
    describe(size, same ? '. This changes nothing here' : limited ? `. ${limited.toLocaleString()} heights were limited to what OpenSim allows, −100 to 4000 m` : '');
  } catch (err) {
    if (mine.signal.aborted) return;
    failed(err);
  } finally {
    over?.();
  }
}

// Someone doesn't want to wait for terrain any longer.
function stopWorking(mine) {
  mine.abort();
  generator.stop();
  if (map) cancel();
  status('Stopped. Change a setting to go on.');
}

// Says how new terrain goes into the open map, if some of the map has to stay.
function into(size, process) {
  if (!map || size !== map.size) return undefined;
  const blend = $('blend'), limited = areas?.selected || areas?.protected, within = Boolean(areas?.selected) && $('within').checked;
  const keep = !process && !within && map.layers.length > 1 && $('keep').checked;
  if (!limited && !keep) return undefined;
  return { map: map.id, within, blend: limited && blend.checkValidity() ? Number(blend.value) : 0, keep };
}
for (const id of ['within', 'blend', 'keep']) {
  $(id).addEventListener('input', () => { if (draft && map) propose(draft.source, draft.size, draft.name); });
}

// A setting that can't be used leaves the last terrain on screen but takes
// away the choice to use it.
function refused(err) {
  request?.abort();
  if (draft) draft.ready = false;
  showDraft();
  failed(err);
}

function showDraft() {
  $('proposal').hidden = !draft;
  if (draft) {
    const fits = !map || draft.size === map.size;
    $('proposal-text').textContent = !map ? 'Not saved yet'
      : draft.source.resize && !fits ? `${draft.size} m, not saved yet` : fits ? 'New terrain, not used yet' : `${draft.size} m doesn't fit this ${map.size} m map`;
    $('use').textContent = map ? 'Use this terrain' : 'Save';
    $('use').hidden = !fits;
    $('save-new').hidden = $('cancel').hidden = !map;
    $('use').disabled = $('save-new').disabled = !draft.ready;
    $('within-row').hidden = !map || !fits || draft.source.resize || !areas?.selected;
    const over = !map || !fits || draft.source.process || draft.source.resize || (areas?.selected && $('within').checked) ? [] : map.layers.slice(1);
    $('keep-row').hidden = !over.length;
    $('keep-text').textContent = `Keep what's on top: ${over.slice(0, 3).map((l) => l.name).join(', ')}${over.length > 3 ? ` and ${over.length - 3} more` : ''}`;
    $('blend-row').hidden = !map || !fits || draft.source.resize || !(areas?.protected || (areas?.selected && $('within').checked));
  }
  showAreas();
  showButtons();
}

// Draws the areas, unless the ground on screen isn't the open map's.
let filling = false; // the Select tab is open
function showAreas() {
  const any = areas && (areas.selected || areas.protected);
  view.setAreas((any || filling) && areas?.size === (draft?.size ?? view.size) && !comparing ? areas : null, filling);
  selector?.show(areas);
  $('limits').hidden = !any;
  $('limits-off').hidden = !areas?.selected;
  $('draw-limits').hidden = !any;
  $('draw-limits').textContent = areas?.selected ? 'Drawings only change the selected area.' : 'Drawings leave protected ground alone.';
  $('limits-text').textContent = areas?.selected ? 'Brushes only work in the selected area.' : 'Brushes leave protected ground alone.';
}

// The open map's areas, made when first needed.
function theAreas() {
  if (areas?.size !== view.size) {
    areas = new Areas(view.size);
    showAreas();
  }
  return areas;
}

// Saves areas after they changed.
async function areasChanged(...kinds) {
  view.areasChanged();
  showAreas();
  try {
    await creating;
  } catch {
    return; // the reason is on screen already
  }
  const { id } = map;
  for (const kind of kinds) {
    const bits = areas[kind === SELECTED ? 'selected' : 'protected'] ? areas.pack(kind) : new Uint8Array();
    saver.run(() => api.setArea(id, kind === SELECTED ? 'selected' : 'protected', bits)).then((next) => { if (map?.id === id) know(next); }, failed);
  }
}
$('limits-off').addEventListener('click', () => $('deselect').click());

function showButtons() {
  const still = Boolean(map) && !draft && !comparing && !saver.stuck;
  $('undo').disabled = !still || !map.undo;
  $('redo').disabled = !still || !map.redo;
  $('undo').title = map?.undo ? `Undo ${map.undo} (Ctrl+Z)` : 'Nothing to undo';
  $('redo').title = map?.redo ? `Redo ${map.redo} (Ctrl+Shift+Z)` : 'Nothing to redo';
  $('download').disabled = $('save-project').disabled = draft ? Boolean(map) || !draft.ready : !map;
  $('snap-button').disabled = $('compare-button').disabled = Boolean(draft && map);
  $('waiting').hidden = !(draft && map);
}

// Takes in what the server says about the open map. Fields being typed in are
// left alone.
function know(next) {
  if (map && next.id === map.id && next.rev < map.rev) next = { ...next, rev: map.rev, undo: map.undo, redo: map.redo };
  const changed = !map || map.id !== next.id || map.rev !== next.rev;
  map = next;
  revs.set(map.id, map.rev);
  const fill = (id, value) => { if (document.activeElement !== $(id) && !unsent.has(id)) $(id).value = value; };
  fill('name', map.name);
  fill('notes', map.notes);
  fill('tags', map.tags.join(', '));
  document.title = `${map.name} - OpenSim Terrain`;
  $('snapshots').replaceChildren(...map.snapshots.map(snapshotRow));
  showChoices();
  sculptor.setMap(map);
  drawer.setMap(map);
  layers.setMap(map);
  look.setMap(map);
  regions.show();
  grid.list();
  showButtons();
  showExport();
  if (changed) showLoss();
  checks.show();
}

function setWater(level) {
  $('water').max = Math.max(100, level);
  $('water').value = level;
  $('water-out').value = `${level} m`;
  view.setWater(level);
}

// Starts afresh, with settings if they are known.
function start(params) {
  leave();
  map = kept = null;
  for (const id of ['name', 'notes', 'tags', 'file-name']) $(id).value = '';
  $('snapshots').replaceChildren();
  $('compare').hidden = true;
  sculptor.setMap(null);
  drawer.setMap(null);
  layers.setMap(null);
  look.setMap(null);
  regions.forget();
  regions.show();
  grid.list();
  checks.show();
  $('saved').className = '';
  $('saved').textContent = 'Not saved yet';
  document.title = 'OpenSim Terrain';
  setWater(Number(params?.shore ?? 20));
  generator.fill(params ?? { ...generator.params, seed: undefined, east: 0, north: 0 });
  generator.changed();
}

// Puts the open map away: nothing half-done may land on the next one.
function leave() {
  sendDetails();
  stopComparing();
  request?.abort();
  generator.stop();
  shaper.clear();
  drawer.clear();
  importer.close();
  saver.reset();
  draft = areas = null;
  $('within').checked = true;
}

let opening = 0;
async function open(id) {
  const turn = ++opening;
  leave();
  await saver.idle();
  $('saved').className = '';
  $('saved').textContent = 'Opening…';
  const over = beginSlow('Opening…');
  try {
    const next = await api.getMap(id);
    if (next.size > view.maxTexture) throw new Error(`This browser can only draw maps up to ${view.maxTexture} m.`);
    const [{ rev, heights }, ...bits] = await Promise.all([api.heights(id),
      ...['selected', 'protected'].map((kind) => (next.areas[kind] ? api.area(id, kind) : null))]);
    if (turn !== opening) return;
    if (bits[0] || bits[1]) {
      areas = new Areas(next.size);
      if (bits[0]) areas.unpack(SELECTED, bits[0]);
      if (bits[1]) areas.unpack(PROTECTED, bits[1]);
    }
    map = null;
    show({ ...next, rev }, heights);
  } catch (err) {
    if (turn !== opening) return;
    if (!map) {
      lost = err.message;
      start();
    }
    showDraft();
    failed(err);
  } finally {
    over();
  }
}

function show(next, heights) {
  opening++;
  lost = '';
  draft = null;
  regions.forget();
  kept = heights;
  view.setMap(kept, next.size);
  history.replaceState(null, '', `#map=${next.id}`);
  $('file-name').value = '';
  know(next);
  setWater(next.water);
  generator.fill(next.generated ?? { size: next.size });
  $('saved').className = 'saved';
  $('saved').textContent = `Saved ${ago(next.updated)}`;
  showDraft();
  describe(next.size);
}

// ---- Saving

// Saves what is on screen as a new map. Before that a map exists only in this
// page.
let creating = null;
function saveNew(name) {
  creating ??= (async () => {
    const mine = draft;
    if (!mine?.ready) throw new Error('This terrain isn\'t ready yet.');
    const level = Number($('water').value);
    const notes = map ? '' : $('notes').value, tags = map ? '' : $('tags').value;
    const over = beginSlow('Saving…');
    let next = await saver.run(() => api.createMap(name || mine.name, level, mine.sent)).finally(over);
    if (notes || tags) next = await saver.run(() => api.setDetails(next.id, { notes, tags: tags.split(',') }));
    importer.close();
    unsent.clear();
    if (map) {
      areas = null;
      shaper.clear();
    }
    map = null;
    $('name').value = '';
    show(next, mine.heights);
  })().finally(() => { creating = null; });
  return creating;
}

async function ensureSaved() {
  if (!map) await saveNew($('name').value.trim());
}

async function use() {
  if (!map) return ensureSaved();
  const mine = draft, id = map.id;
  const over = beginSlow('Saving…');
  const next = await saver.run(() => api.replaceMap(id, revs.get(id), mine.sent)).finally(over);
  if (map?.id !== id) return;
  importer.close();
  shaper.clear();
  request?.abort();
  draft = null;
  kept = mine.heights;
  view.setMap(kept, next.size);
  know(next);
  showDraft();
  describe(next.size);
}

function cancel() {
  request?.abort();
  generator.stop();
  shaper.clear();
  importer.close();
  draft = null;
  view.setMap(kept, map.size);
  generator.fill(map.generated ?? { size: map.size });
  showDraft();
  describe(map.size);
}

// Sculpting an unsaved map saves it first, so there is something to add to.
function beginStroke() {
  if (undoing) return false;
  if (layers.busy || (drawer.saving && !drawer.on)) return status('Still working on the last change. Try again in a moment.', true);
  if (comparing) return status('Stop comparing first.', true);
  if (saver.stuck) return failed(saver.stuck);
  if (draft && map) return status('Use or cancel the new terrain first.', true);
  if (!map && !draft?.ready) return status('This terrain isn\'t ready yet.', true);
  if (!map) ensureSaved().catch(() => {}); // finishStroke hears of it too
  return true;
}

async function finishStroke(label, stroke) {
  const { tiles, data } = stroke.changes();
  view.measure();
  view.setWater(Number($('water').value));
  describe(view.size);
  if (!tiles.length) return;
  try {
    await creating;
  } catch (err) {
    const was = stroke.original();
    view.applyTiles(was.tiles, was.data);
    return failed(err);
  }
  const { id } = map;
  saver.run(async () => {
    const next = await api.editMap(id, revs.get(id), label, tiles, data);
    revs.set(id, next.rev); // the page may be showing another map by now
    if (map?.id === id) know(next);
  }).catch(failed);
}

// Changes the map's layers, and shows what that did to the ground.
async function changeLayers(what) {
  const { id } = map;
  status('Working…');
  const answer = await saver.run(async () => {
    const done = await api.changeLayers(id, { rev: revs.get(id), ...what });
    revs.set(id, done.map.rev); // the page may be showing another map by now
    return done;
  });
  if (map?.id !== id) return null;
  drawer.lift();
  view.applyTiles(answer.tiles, answer.data);
  know(answer.map);
  describe(map.size);
  return answer;
}

// Copies, pastes or takes up the selected ground.
let clip = null;
try {
  clip = JSON.parse(localStorage.getItem('terrain-clip'));
} catch { /* this browser keeps nothing */ }
$('paste-ground').disabled = !clip;
async function ground(what) {
  if (!beginStroke()) return;
  try {
    await ensureSaved();
    if (what === 'copy') {
      await saver.idle();
      clip = await api.copyGround(map.id);
      try { localStorage.setItem('terrain-clip', JSON.stringify(clip)); } catch { /* it still works on this page */ }
      $('paste-ground').disabled = false;
      return status(`Copied ${clip.w} by ${clip.h} m. Paste it here or in another map.`);
    }
    const { target } = view.controls, middle = [target.x, -target.z].map((v) => Math.round(Math.min(map.size, Math.max(0, v))));
    const answer = await changeLayers(what === 'lift' ? { lift: true } : { paste: clip.id, at: middle });
    if (!answer) return;
    choose($('tab-draw'));
    drawer.select(answer.drawn);
  } catch (err) {
    failed(err);
  }
}

async function turnMap(how) {
  if (!beginStroke()) return;
  await ensureSaved();
  await changeLayers({ turn: how });
}

let hover = [0, 0];
let undoing = false;
async function undo(redo) {
  if (!redo && drawer.back()) return;
  if (drawer.drawing || drawer.drag || layers.busy) return;
  if (!map || sculptor.stroke || draft || comparing || undoing || !(saver.busy || (redo ? map.redo : map.undo))) return;
  undoing = true;
  const id = map.id;
  try {
    const step = await saver.run(async () => {
      if (map?.id !== id || !(redo ? map.redo : map.undo)) return null;
      const done = await api.undo(id, revs.get(id), redo);
      revs.set(id, done.map.rev);
      return done;
    });
    if (!step || map?.id !== id) return;
    drawer.lift();
    view.applyTiles(step.tiles, step.data);
    know(step.map);
    describe(map.size);
  } catch (err) {
    failed(err);
  } finally {
    undoing = false;
  }
}

// Name, notes, tags and water save themselves shortly after they change.
const unsent = new Set();
let detailTimer;
function detail(id) {
  if (!map) return;
  unsent.add(id);
  clearTimeout(detailTimer);
  detailTimer = setTimeout(sendDetails, 600);
}

function sendDetails() {
  clearTimeout(detailTimer);
  if (!map || !unsent.size) return;
  const { id } = map;
  const d = {};
  if (unsent.has('name') && $('name').value.trim()) d.name = $('name').value;
  if (unsent.has('notes')) d.notes = $('notes').value;
  if (unsent.has('tags')) d.tags = $('tags').value.split(',');
  if (unsent.has('water')) d.water = Number($('water').value);
  unsent.clear();
  saver.run(() => api.setDetails(id, d)).then((next) => { if (map?.id === id) know(next); }, () => {});
}

for (const id of ['name', 'notes', 'tags']) {
  $(id).addEventListener('input', () => detail(id));
  $(id).addEventListener('change', () => {
    sendDetails();
    if (map && id === 'name' && !$('name').value.trim()) $('name').value = map.name;
  });
}
$('water').addEventListener('input', () => { setWater(Number($('water').value)); detail('water'); drawer.waterMoved(); if (draft?.source.generate) generator.waterMoved(); else shaper.waterMoved(); });
addEventListener('visibilitychange', () => { if (document.hidden) sendDetails(); });
addEventListener('beforeunload', (e) => {
  sendDetails();
  if (saver.busy) e.preventDefault(); // the browser asks before leaving
});
if (inApp) {
  beforeClosing(async () => { sendDetails(); await saver.idle(); });
  for (const p of document.querySelectorAll('[data-server]')) p.hidden = true; // only the window can reach it
}

// ---- Snapshots

function snapshotRow(s) {
  const act = (text, job) => {
    const b = make('button', { type: 'button', textContent: text });
    b.setAttribute('aria-label', `${text}: ${s.name}`);
    b.addEventListener('click', () => job().catch(failed));
    return b;
  };
  const id = map.id;
  return make('li', {},
    make('span', {}, s.name, make('small', { textContent: ago(s.created) })),
    act('Restore', async () => {
      if (draft) cancel();
      stopComparing();
      const next = await saver.run(() => api.replaceMap(id, revs.get(id), { snapshot: s.id }));
      const { heights } = await api.heights(id);
      if (map?.id !== id) return;
      kept = heights;
      view.setMap(kept, next.size);
      know(next);
      describe(next.size);
    }),
    act('Delete', async () => {
      if (!confirm(`Delete the snapshot "${s.name}"? This can't be undone.`)) return;
      const next = await saver.run(() => api.deleteSnapshot(id, s.id));
      if (map?.id === id) know(next);
    }));
}

$('snapshot').addEventListener('submit', async (e) => {
  e.preventDefault();
  const input = e.target.elements.name;
  try {
    await ensureSaved();
    const { id } = map;
    const next = await saver.run(() => api.addSnapshot(id, input.value));
    input.value = '';
    if (map?.id === id) know(next);
  } catch (err) {
    failed(err);
  }
});

// ---- Comparing two versions

// Offers the snapshots and the map as it is now, keeping what was chosen.
function showChoices() {
  const { from, to } = $('compare').elements;
  const latest = [...map.snapshots].reverse();
  for (const [select, usual] of [[from, latest[0]?.id], [to, 'now']]) {
    const was = select.dataset.map === map.id ? select.value : '';
    select.replaceChildren(new Option('The map now', 'now'), ...latest.map((s) => new Option(s.name, s.id)));
    select.value = was;
    if (!select.value) select.value = usual;
    select.dataset.map = map.id;
  }
  $('compare').hidden = !latest.length;
}

const amount = (n, unit) => `${n < 100 ? Number(n.toFixed(1)) : Math.round(n).toLocaleString()} ${unit}`;

$('compare').addEventListener('submit', async (e) => {
  e.preventDefault();
  const { from, to } = e.target.elements;
  const { id } = map, turn = opening;
  if (from.value === to.value) return status('Choose two different versions to compare.', true);
  const names = [from, to].map((s) => (s.value === 'now' ? 'the map now' : `"${s.selectedOptions[0].text}"`));
  status('Comparing…');
  try {
    const [before, after] = await Promise.all([from, to].map(async (s) => (s.value === 'now' ? kept : (await api.heights(id, s.value)).heights)));
    if (map?.id !== id || turn !== opening || draft || sculptor.stroke) return;
    const { change, raised, lowered, scale } = differences(before, after);
    comparing = change;
    view.setMap(after, map.size);
    view.compare(change, scale);
    showAreas();
    $('comparison-text').textContent = `From ${names[0]} to ${names[1]}`;
    const more = Math.max(raised.most, lowered.most) > scale ? ' or more' : '';
    $('most-lowered').textContent = `Lowered ${scale} m${more}`;
    $('most-raised').textContent = `Raised ${scale} m${more}`;
    const part = (word, p) => p.area && `${word} ${amount(p.area, 'm²')} by up to ${amount(p.most, 'm')} (${amount(p.volume, 'm³')})`;
    $('comparison-more').textContent = [part('Raised', raised), part('Lowered', lowered)].filter(Boolean).join('. ') || 'Nothing is different.';
    $('comparison').hidden = false;
    showButtons();
    describe(map.size);
  } catch (err) {
    failed(err);
  }
});

function stopComparing() {
  if (!comparing) return;
  comparing = null;
  $('comparison').hidden = true;
  view.compare(null);
  view.setMap(kept, map.size);
  showAreas();
  showButtons();
  describe(map.size);
}
$('stop-comparing').addEventListener('click', stopComparing);

// Says how much the ground under the pointer changed.
$('view').addEventListener('pointermove', (e) => {
  if (!comparing || e.buttons) return;
  const at = view.pointAt(e.offsetX, e.offsetY);
  if (!at) return describe(map.size);
  const d = comparing[Math.round(at[1]) * map.size + Math.round(at[0])];
  status(Math.abs(d) < 0.01 ? 'Here: no change' : `Here: ${d > 0 ? 'raised' : 'lowered'} ${Math.abs(d).toFixed(2)} m`);
});

// ---- Export

const exportForm = $('export').elements;
// The server cleans names the same way: OpenSim's console splits commands at spaces.
const cleanFileName = (s) => s.trim().replace(/ /g, '-').replace(/[^A-Za-z0-9._-]/g, '').replace(/^[.-]+/, '').slice(0, 80) || 'terrain';
const about = {
  raw: 'Holds heights from 0 to 508 m in uneven steps.',
  png: 'Black and white stand for the lowest and highest points. The file name records them.',
  tiff: 'Heights in metres. OpenSim 0.9.3 can\'t load this kind of TIFF.',
};
let suffix = '';
$('own-folder').hidden = asks;

function showExport() {
  $('file-name').placeholder = cleanFileName($('name').value.trim() || draft?.name || 'terrain');
  showCommand(exportName());
  $('load').hidden = !['r32', 'ter', 'raw'].includes(exportForm.format.value);
  const size = draft && !map ? draft.size : map?.size;
  $('ini').textContent = `SizeX = ${size}\nSizeY = ${size}`;
  $('tile-ini').textContent = `MaptileStaticFile = /path/to/${mapPictureName()}.png`;
  showModel(size);
}

// Names a file after the map.
const nameFor = () => cleanFileName($('file-name').value.trim() || $('name').value.trim() || map?.name || draft?.name || '');
const exportName = () => `${nameFor()}${suffix}.${{ tiff: 'tif' }[exportForm.format.value] ?? exportForm.format.value}`;
const showCommand = (file) => { $('command').textContent = `terrain load ${/\s/.test(file) ? `"${file}"` : file}`; };
const mapPictureName = () => `${nameFor()}-map`;

const modelForm = $('model').elements;
function showModel(size) {
  const every = modelForm.every;
  if (every.dataset.size !== String(size)) {
    every.dataset.size = size;
    every.replaceChildren(...[1, 2, 4, 8, 16].filter((n) => size / n >= 32 && size / n <= 4096).map((n) => {
      const points = Math.ceil((size - 1) / n) + 1;
      return new Option(`${n === 1 ? 'every metre' : `every ${n} m`}, ${(points * points / 1e6).toFixed(points > 1000 ? 0 : 1)} M points`, n);
    }));
    every.value = Math.max(1, size / 1024 <= 1 ? 1 : 2 ** Math.ceil(Math.log2(size / 1024)));
  }
  const print = modelForm.format.value === 'stl';
  for (const row of document.querySelectorAll('[data-model]')) row.hidden = !print;
  $('model-sea').textContent = print ? 'Print the water as a level surface' : 'Add the water';
}
$('model').addEventListener('input', () => showModel(modelForm.every.dataset.size));

// Saves something the server makes from the map as it is now. Gives the name it
// got, if that is known.
async function save(name, url) {
  try {
    const kept = await saveFile(name, async () => {
      await ensureSaved();
      await saver.idle();
      return url();
    }, () => status(`Saving ${name}…`));
    if (kept) status(`Saved ${kept}.`);
    return kept;
  } catch (err) {
    failed(err);
  }
}
$('model').addEventListener('submit', (e) => {
  e.preventDefault();
  const { format, every, stretch, width, base, sea } = modelForm;
  save(`${nameFor()}.${format.value}`, () => api.modelURL(map.id, { format: format.value, every: every.value, stretch: stretch.value, width: width.value, base: base.value, name: nameFor(), ...(sea.checked && { sea: 1 }) }));
});
$('map-picture').addEventListener('submit', (e) => {
  e.preventDefault();
  const side = e.target.elements.side.value;
  save(`${mapPictureName()}.png`, () => api.pictureURL(map.id, { name: mapPictureName(), ...(side && { side }) }));
});

// Says what the chosen format would change, measured on this map.
let lossTurn = 0;
async function showLoss() {
  const turn = ++lossTurn;
  const format = exportForm.format.value;
  suffix = '';
  const say = (text, bad) => {
    $('loss').textContent = text ?? '';
    $('loss').hidden = !text;
    $('loss').classList.toggle('bad', Boolean(bad));
    showExport();
  };
  say(about[format]);
  if (!map || $('files').hidden || !['raw', 'png', 'ter'].includes(format)) return;
  try {
    const l = await api.loss(map.id, format);
    if (turn !== lossTurn) return;
    suffix = l.suffix;
    const most = l.most < 0.01 ? 'less than 1 cm' : l.most < 1 ? `up to ${Math.ceil(l.most * 100)} cm` : `up to ${l.most.toFixed(1)} m`;
    const text = [about[format], `Heights on this map change by ${most}.`];
    if (l.changed) text.push(`${l.changed.toLocaleString()} of them change by more than 10 cm. Use .r32 to keep them exact.`);
    say(text.filter(Boolean).join(' '), l.most > 1);
  } catch (err) {
    if (turn === lossTurn) failed(err);
  }
}

$('export').addEventListener('input', ({ target }) => { if (target === exportForm.format) showLoss(); else showExport(); });
$('export').addEventListener('submit', async (e) => {
  e.preventDefault();
  const format = exportForm.format.value, name = nameFor();
  const kept = await save(exportName(), () => api.downloadURL(map.id, format, name));
  if (kept && format === exportForm.format.value) showCommand(kept);
});
$('save-project').addEventListener('click', () => save(`${cleanFileName(map?.name ?? draft?.name ?? '')}.terrain.zip`, () => api.projectURL(map.id)));
$('save-picture').addEventListener('click', async () => {
  const picture = view.picture(); // as it is now, not when the question is answered
  try {
    const kept = await saveFile(`${cleanFileName(map?.name ?? draft?.name ?? '')}-view.png`, () => picture, () => {});
    if (kept) status(`Saved ${kept}.`);
  } catch (err) {
    failed(err);
  }
});
for (const b of document.querySelectorAll('[data-copy]')) {
  b.addEventListener('click', async () => {
    const code = $(b.dataset.copy);
    try {
      await navigator.clipboard.writeText(code.textContent);
    } catch { // browsers only allow that over https
      getSelection().selectAllChildren(code);
      document.execCommand('copy');
    }
    b.textContent = 'Copied';
    setTimeout(() => { b.textContent = 'Copy'; }, 1500);
  });
}

// ---- The rest of the page

const tabs = [...document.querySelectorAll('[role=tab]')];
function choose(tab) {
  for (const t of tabs) {
    const on = t === tab;
    t.setAttribute('aria-selected', on);
    t.tabIndex = on ? 0 : -1;
    $(t.getAttribute('aria-controls')).hidden = !on;
  }
  if (tab.id === 'tab-files') showLoss();
  if (!view) return;
  if (tab.id === 'tab-files') checks.show();
  if (tab.id === 'tab-regions') {
    regions.show();
    grid.load().catch(failed);
  }
  measurer.use(false);
  const chosen = { 'tab-sculpt': sculptor, 'tab-select': selector, 'tab-draw': drawer }[tab.id];
  generator.setSliding(false);
  for (const tool of [sculptor, selector, drawer]) if (tool !== chosen) tool.use(false);
  chosen?.use(true);
  filling = chosen === selector;
  showAreas();
}
for (const [i, t] of tabs.entries()) {
  t.addEventListener('click', () => choose(t));
  t.addEventListener('keydown', (e) => {
    const move = { ArrowRight: 1, ArrowLeft: -1 }[e.key];
    if (!move) return;
    const next = tabs[(i + move + tabs.length) % tabs.length];
    choose(next);
    next.focus();
  });
}

const act = (id, job) => $(id).addEventListener('click', async () => { try { await job(); } catch (err) { failed(err); } });
act('undo', () => undo(false));
act('redo', () => undo(true));
act('use', use);
act('save-new', () => saveNew(''));
act('cancel', cancel);
act('reset', () => view.resetCamera());
act('hand', () => {
  view.hands = !view.hands;
  $('hand').setAttribute('aria-pressed', view.hands);
});
act('top', () => {
  view.setTop(!view.top);
  look.moved(view.top);
});
act('measure', () => {
  if (measurer.on) return choose(tabs.find((t) => t.getAttribute('aria-selected') === 'true'));
  drawer.settle();
  for (const tool of [sculptor, selector, drawer]) tool.use(false);
  generator.setSliding(false);
  measurer.use(true);
});

// Says what the ground is like under the pointer.
let hovering = null;
$('view').addEventListener('pointermove', (e) => {
  hovering ??= requestAnimationFrame(() => {
    hovering = null;
    const at = view?.pointAt(...hover);
    $('here').hidden = !at;
    if (!at) return;
    const [x, y] = at.map((v) => Math.min(view.size - 1, Math.max(0, Math.round(v)))), h = view.heights[y * view.size + x], above = h - view.water;
    $('here').textContent = `East ${x}, north ${y}: ${h.toFixed(1)} m, ${Math.abs(above).toFixed(1)} m ${above < 0 ? 'under' : 'above'} the water, slope ${Math.round(steepness(view.heights, view.size, x, y))}°`;
  });
  hover = [e.offsetX, e.offsetY];
});
$('view').addEventListener('pointerleave', () => { $('here').hidden = true; });
act('open-library', async () => {
  await drawer.settle();
  await creating;
  sendDetails();
  await saver.idle();
  await library.start(map?.id);
});
act('new-map', async () => {
  await drawer.settle();
  await creating;
  if (!map && draft && !confirm('This terrain isn\'t saved. Start again without it?')) return;
  start();
  choose($('tab-generate'));
});

// ---- The side panel and the colours of the page

const folded = () => document.documentElement.classList.contains('folded');
const narrow = matchMedia('(max-width: 760px)');
function fold(on) {
  document.documentElement.classList.toggle('folded', on);
  if (narrow.matches) return; // there it always starts out of the way
  try { localStorage.setItem('terrain-folded', on); } catch { /* until the page closes */ }
}
act('fold', () => { fold(true); $('unfold').focus(); });
act('unfold', () => { fold(false); $('fold').focus(); });
narrow.addEventListener('change', () => { if (narrow.matches) fold(true); });

// The panel's right edge can be dragged. The style sheet holds it within limits.
const grip = $('grip'), panel = $('panel');
function widen(to) {
  const root = document.documentElement.style;
  if (to) root.setProperty('--side', `${Math.round(to)}px`);
  else root.removeProperty('--side');
  const got = panel.offsetWidth;
  if (to) root.setProperty('--side', `${got}px`);
  grip.setAttribute('aria-valuenow', got);
  try {
    if (to) localStorage.setItem('terrain-side', got);
    else localStorage.removeItem('terrain-side');
  } catch { /* until the page closes */ }
}
grip.addEventListener('pointerdown', (e) => {
  if (e.button) return;
  e.preventDefault();
  grip.focus({ focusVisible: false });
  grip.setPointerCapture(e.pointerId);
  const off = panel.offsetWidth - e.clientX;
  const move = (m) => { if (m.pointerId === e.pointerId) widen(m.clientX + off); };
  grip.addEventListener('pointermove', move);
  grip.addEventListener('lostpointercapture', () => grip.removeEventListener('pointermove', move), { once: true });
});
grip.addEventListener('dblclick', () => widen());
grip.addEventListener('keydown', (e) => {
  const step = { ArrowLeft: -20, ArrowRight: 20 }[e.key];
  if (!step && e.key !== 'Home') return;
  e.preventDefault();
  e.stopPropagation();
  widen(step && panel.offsetWidth + step);
});
grip.addEventListener('focus', () => grip.setAttribute('aria-valuenow', panel.offsetWidth));
try { $('theme').value = localStorage.getItem('terrain-theme') ?? ''; } catch { /* as on this device */ }
$('theme').addEventListener('change', () => {
  document.documentElement.style.colorScheme = $('theme').value;
  try { localStorage.setItem('terrain-theme', $('theme').value); } catch { /* until the page closes */ }
});

const tour = new Tour({ choose, unfold: () => { if (folded()) fold(false); } });
const guide = new Guide(tour);

addEventListener('keydown', (e) => {
  if (e.target.matches('input:not([type=range],[type=radio],[type=checkbox]), textarea, select') || document.querySelector('dialog[open]') || walk?.on) return;
  if (measurer.key(e) || sculptor.key(e) || selector.key(e) || drawer.key(e)) return e.preventDefault();
  const key = e.key.toLowerCase();
  if (!e.ctrlKey && !e.metaKey && !e.altKey && !e.repeat) {
    if (key === '?') return guide.open();
    if (key === 'p') return fold(!folded());
    if (key === 't' || key === 'm') return $(key === 't' ? 'top' : 'measure').click();
  }
  if (!(e.ctrlKey || e.metaKey) || e.altKey) return;
  if (key === 'z') undo(e.shiftKey);
  else if (key === 'y') undo(true);
  else return;
  e.preventDefault();
});

// Shows the neighbour that an edge is matched to.
let besideTurn = 0, besideKept = { heights: null };
async function showBeside(next, side, shift) {
  const turn = ++besideTurn;
  if (!next) return view?.setBeside(null);
  try {
    if (besideKept.id !== next.id || besideKept.rev !== next.rev) {
      const { rev, heights } = await api.heights(next.id);
      besideKept = { id: next.id, rev, heights };
    }
    if (turn !== besideTurn) return;
    view.setBeside(besideKept.heights, next.size, ...{ e: [map.size, shift], w: [-next.size, shift], n: [shift, map.size], s: [shift, -next.size] }[side]);
  } catch (err) {
    if (turn === besideTurn) failed(err);
  }
}

const generator = new Generator({ propose, failed: refused, sizes });
const shaper = new Shaper({
  propose, sizes,
  turn: turnMap,
  range: () => [view.low, view.high],
  failed: refused,
  beside: showBeside,
  begin: async () => {
    if (!beginStroke()) return null;
    await ensureSaved();
    await saver.idle();
    return map;
  },
});
const importer = new Importer({
  propose, sizes,
  failed: refused,
  opened: (m) => open(m.id),
  water: (level) => { if (!map) setWater(level); },
  busy: (text) => { generator.stop(); choose($('tab-files')); status(text); },
});
const library = new Library({
  open: (m) => open(m.id),
  changed: (m) => {
    if (m.id !== map?.id) return;
    if (m.trashed) start(); else know(m);
  },
  failed: (err) => { $('library-problem').textContent = err.message; },
});

new Account();

function follow() {
  const q = new URLSearchParams(location.hash.slice(1));
  if (q.has('map')) return open(q.get('map'));
  const p = {};
  if (q.has('kind')) p.kind = q.get('kind');
  for (const k of ['size', 'seed', 'min', 'max', 'feature', 'roughness', 'east', 'north', 'shore', 'count', 'angle']) {
    if (q.has(k) && Number.isFinite(Number(q.get(k)))) p[k] = Number(q.get(k));
  }
  const c = (q.get('curve') ?? '').split(',').map(Number);
  if (c.length === 4 && c.every((v, i) => v >= (c[i - 1] ?? 0) && v <= 1)) p.curve = c;
  if (/^[nesw]{1,4}$/.test(q.get('sides') ?? '')) p.sides = q.get('sides');
  if (q.has('sketch')) p.sketch = q.get('sketch');
  start(p);
}

try {
  view = new TerrainView($('view'), (angle) => {
    drawer?.place();
    measurer?.place();
    minimap?.place();
    look?.place();
    regions?.place();
    $('compass').firstElementChild.setAttribute('transform', `rotate(${angle * 180 / Math.PI})`);
  }, () => {
    minimap?.changed();
    look?.changed();
    measurer?.show();
  });
} catch {
  status('This browser cannot draw the 3D view. It needs WebGL 2.', true);
}
if (view) {
  window.terrainView = view; // for the browser tests
  for (const o of document.querySelectorAll('select[name=size] option')) o.disabled = o.value > view.maxTexture;
  new Touch(view);
  help();
  const fingers = matchMedia('(any-pointer: coarse)');
  view.onTool = (on) => {
    $('hand').hidden = !on || !fingers.matches;
    if (!on || view.top) { view.hands = false; $('hand').setAttribute('aria-pressed', false); }
  };
  sculptor = new Sculptor({ view, begin: beginStroke, finish: finishStroke, areas: () => areas, say: status });
  selector = new Selector({ view, begin: beginStroke, areas: theAreas, changed: areasChanged, ground, say: status });
  drawer = new Drawer({ view, begin: beginStroke, saved: ensureSaved, change: changeLayers, failed, say: status });
  layers = new Layers({
    change: changeLayers, failed, ready: beginStroke,
    edit: (l) => {
      choose($(l.feature ? 'tab-draw' : 'tab-generate'));
      if (l.feature) drawer.select(l.id);
    },
  });
  minimap = new MiniMap(view, $('minimap'));
  measurer = new Measurer(view);
  look = new Look({
    view, minimap, failed, map: () => map, ready: ensureSaved,
    run: async (job) => {
      const { id } = map, next = await saver.run(() => job(id));
      if (map?.id === id) know(next);
    },
    save: async (views) => {
      const { id } = map, next = await saver.run(() => api.setDetails(id, { views }));
      if (map?.id === id) know(next);
    },
  });
  checks = new Checks({ view, map: () => map, failed });
  const readyToGo = async () => {
    if (draft && map) throw new Error('Use or cancel the new terrain first.');
    await ensureSaved();
    await saver.idle();
  };
  grid = new Grid({
    failed, open, map: () => map, say: status, ready: readyToGo, saved: () => saver.idle(),
    work: (words, job) => {
      const over = beginSlow(words);
      return job().finally(over);
    },
  });
  regions = new Regions({
    view, failed, save, know, open,
    fileName: () => cleanFileName(map?.name ?? draft?.name ?? ''),
    map: () => map,
    rev: (id) => revs.get(id),
    size: () => map?.size ?? draft?.size ?? view.size,
    say: status,
    ready: readyToGo,
    run: (job) => {
      const over = beginSlow('Working…');
      return saver.run(job).finally(over);
    },
  });
  walk = new Walk(view, (on) => { if (on) for (const tool of [sculptor, selector]) tool.cancel?.(); });
  generator.attach(view);
  addEventListener('hashchange', follow);
  follow();
}
