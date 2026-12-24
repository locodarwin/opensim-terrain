import { TerrainView } from './view.js';

const $ = (id) => document.getElementById(id);
const form = $('settings');
const field = form.elements;

const heights = { flat: [0, 25], hills: [12, 45], mountains: [8, 190], island: [2, 70] };
const PREVIEW_SIDE = 512; // heights along a side while a setting is being dragged

for (let s = 256; s <= 4096; s += 256) field.size.add(new Option(`${s} × ${s} m`, s));

const randomSeed = () => Math.floor(Math.random() * 1e6);
const feature = () => Math.round(2 ** field.feature.value);
const setFeature = (m) => { field.feature.value = Math.log2(m); };

function setHeights() {
  [field.min.value, field.max.value] = heights[field.kind.value];
}

function showStatus(text, bad = false) {
  $('status').textContent = text;
  $('status').classList.toggle('bad', bad);
}

// Everything needed to make the same map again. It is also kept in the
// address, so a reload or a bookmark brings the map back.
function query() {
  const kind = field.kind.value;
  return new URLSearchParams({
    kind, size: field.size.value, seed: field.seed.value,
    min: kind === 'flat' ? field.max.value : field.min.value, max: field.max.value,
    feature: feature(), roughness: field.roughness.value,
  });
}

function restore() {
  const q = new URLSearchParams(location.hash.slice(1));
  const kind = q.get('kind');
  if (kind in heights) field.kind.value = kind;
  const size = q.get('size');
  field.size.value = [...field.size.options].some((o) => o.value === size) ? size : '256';
  field.seed.value = q.get('seed') ?? randomSeed();
  setHeights();
  if (q.has('min') && kind !== 'flat') field.min.value = q.get('min');
  if (q.has('max')) field.max.value = q.get('max');
  setFeature(Number(q.get('feature')) || field.size.value / 2);
  field.roughness.value = q.get('roughness') ?? 0.5;
}

function showLabels() {
  const flat = field.kind.value === 'flat';
  form.classList.toggle('flat', flat);
  $('max-label').textContent = flat ? 'Height' : 'Highest point';
  field.featureOut.value = `${feature()} m`;
  field.roughnessOut.value = `${Math.round(field.roughness.value * 100)}%`;
  field.waterOut.value = `${field.water.value} m`;
}

function fileName() {
  return `${field.kind.value}-${field.size.value}-${field.seed.value}.r32`;
}

let view;
let current = null; // the full map on screen: { bytes, name }
let request = null;
let settle = 0;

async function load(step) {
  request?.abort();
  const mine = request = new AbortController();
  const size = Number(field.size.value);
  const name = fileName();
  const q = query();
  history.replaceState(null, '', `#${q}`);
  if (step > 1) q.set('step', step);
  try {
    const res = await fetch(`api/terrain.r32?${q}`, { signal: mine.signal });
    if (!res.ok) throw new Error((await res.text()).trim());
    const bytes = await res.arrayBuffer();
    if (mine.signal.aborted) return;
    // .r32 is little-endian, as is every platform a current browser runs on.
    const map = new Float32Array(bytes);
    let low = Infinity, high = -Infinity;
    for (const h of map) { if (h < low) low = h; if (h > high) high = h; }
    view.setMap(map, size, step, low, high);
    if (step > 1) return;
    current = { bytes, name };
    $('download').disabled = false;
    $('command').textContent = `terrain load ${name}`;
    showStatus(`${size} × ${size} m, heights ${low.toFixed(1)} to ${high.toFixed(1)} m`);
  } catch (err) {
    if (err.name === 'AbortError') return;
    showStatus(err instanceof TypeError ? 'The server is not answering.' : `Could not make this map: ${err.message}`, true);
  }
}

// Shows a rough map at once, then the full one when the settings stop moving.
function changed() {
  showLabels();
  clearTimeout(settle);
  request?.abort();
  current = null;
  $('download').disabled = true;
  const problem = !form.checkValidity() ? 'Check the highlighted setting.'
    : field.kind.value !== 'flat' && Number(field.min.value) > Number(field.max.value)
      ? 'The lowest point is above the highest point.' : '';
  if (problem) return showStatus(problem, true);
  showStatus('Generating…');
  const step = Math.max(1, field.size.value / PREVIEW_SIDE);
  const quick = 2 ** Math.ceil(Math.log2(step));
  if (quick > 1) load(quick);
  settle = setTimeout(() => load(1), quick > 1 ? 350 : 30);
}

let sizeBefore;
form.addEventListener('submit', (e) => e.preventDefault());
form.addEventListener('input', ({ target }) => {
  if (target === field.water) {
    view.setWater(Number(target.value));
    return showLabels();
  }
  if (target.name === 'kind') setHeights();
  if (target === field.size) {
    setFeature(feature() * target.value / sizeBefore); // the same shapes, scaled up
    sizeBefore = target.value;
  }
  changed();
});
$('shuffle').addEventListener('click', () => { field.seed.value = randomSeed(); changed(); });
$('reset').addEventListener('click', () => view.resetCamera());
$('download').addEventListener('click', () => {
  const a = document.createElement('a');
  a.href = URL.createObjectURL(new Blob([current.bytes], { type: 'application/octet-stream' }));
  a.download = current.name;
  a.click();
  setTimeout(() => URL.revokeObjectURL(a.href), 60_000);
});

restore();
sizeBefore = field.size.value;
showLabels();
try {
  view = new TerrainView($('view'), (angle) => {
    $('compass').firstElementChild.setAttribute('transform', `rotate(${angle * 180 / Math.PI})`);
  });
} catch {
  showStatus('This browser cannot draw the 3D view. It needs WebGL 2.', true);
}
if (view) {
  window.terrainView = view; // for the browser tests
  for (const o of field.size.options) o.disabled = o.value > view.maxTexture;
  changed();
}
