// Talks to the server.

export class ServerError extends Error {
  constructor(status, message) {
    super(message);
    this.status = status;
  }
}

async function send(method, path, body, options = {}) {
  const init = { method, ...options };
  if (body instanceof Blob || ArrayBuffer.isView(body)) init.body = body;
  else if (body !== undefined) init.body = JSON.stringify(body);
  let res;
  try {
    res = await fetch(path, init);
  } catch (err) {
    if (err.name === 'AbortError') throw err;
    throw new ServerError(0, 'The server is not answering.');
  }
  if (!res.ok) {
    const text = (await res.text()).trim();
    throw new ServerError(res.status, text ? text[0].toUpperCase() + text.slice(1) + (/[.!?]$/.test(text) ? '' : '.') : `The server answered ${res.status}.`);
  }
  return res;
}

const json = async (...a) => (await send(...a)).json();
const query = (o) => new URLSearchParams(o).toString();
const at = (id) => `api/maps/${id}`;

export const listMaps = () => json('GET', 'api/maps');
export const getMap = (id) => json('GET', at(id));
export const createMap = (name, water, source) => json('POST', 'api/maps', { name, water, source });
export const setDetails = (id, details) => json('PATCH', at(id), details);
export const setTexture = (id, n, image) => json('PUT', `${at(id)}/textures/${n}`, image ?? new Blob());
export const textureURL = (id, file) => `${at(id)}/textures/${file}`;
export const trashMap = (id) => json('DELETE', at(id));
export const restoreMap = (id) => json('POST', `${at(id)}/restore`);
export const deleteMap = (id) => send('DELETE', `${at(id)}?forever`);
export const duplicateMap = (id) => json('POST', `${at(id)}/duplicate`);
export const replaceMap = (id, rev, source) => json('POST', `${at(id)}/replace`, { rev, source });
export const addSnapshot = (id, name) => json('POST', `${at(id)}/snapshots`, { name });
export const deleteSnapshot = (id, snapshot) => json('DELETE', `${at(id)}/snapshots/${snapshot}`);
export const copyGround = (id) => json('POST', `${at(id)}/copy`);
export const loss = (id, format) => json('GET', `${at(id)}/loss?${query({ format })}`);
export const check = (id) => json('GET', `${at(id)}/check`);
export const regions = (id, options) => json('GET', `${at(id)}/regions?${query(options)}`);
export const regionsURL = (id, options) => `${at(id)}/regions.zip?${query(options)}`;
export const split = (id, rev, size, name) => json('POST', `${at(id)}/split`, { rev, size, name });
export const parts = (id) => json('GET', `${at(id)}/parts`);
export const syncParts = (id, rev, action, force) => json('POST', `${at(id)}/parts`, { rev, do: action, force });
export const landscape = (name, water, parts) => json('POST', 'api/landscapes', { name, water, parts });
export const upload = (file, signal) => json('POST', `api/uploads?${query({ name: file.name })}`, file, { signal });
export const job = async (name) => (await json('GET', `api/jobs/${name}`)).done;
export const about = () => json('GET', 'api/about');
export const readUpload = (id, how) => json('POST', `api/uploads/${id}`, how);
export const uploadPictureURL = (id) => `api/uploads/${id}/picture.jpg`;
export const dropUpload = (id) => send('DELETE', `api/uploads/${id}`).catch(() => {});

export const listPresets = () => json('GET', 'api/presets');
export const addPreset = (preset) => json('POST', 'api/presets', preset);
export const deletePreset = (id) => send('DELETE', `api/presets/${id}`);
export const sampleURL = (params) => `api/thumb.png?${query(params)}`;

export const setArea = (id, kind, bits) => json('PUT', `${at(id)}/areas/${kind}`, bits);
export const area = async (id, kind) => new Uint8Array(await (await send('GET', `${at(id)}/areas/${kind}`)).arrayBuffer());

export const listStamps = () => json('GET', 'api/stamps');
export const addStamp = (file, name, data) => json('POST', `api/stamps?${query({ file, name })}`, data);
export const deleteStamp = (id) => send('DELETE', `api/stamps/${id}`);
export const stampValues = async (id) => new Float32Array(await (await send('GET', `api/stamps/${id}`)).arrayBuffer());

export const thumbURL = (m) => `${at(m.id)}/thumb.png?${query({ rev: m.rev, water: m.water })}`;
export const downloadURL = (id, format, name) => `${at(id)}/download?${query({ format, name })}`;
export const pictureURL = (id, options) => `${at(id)}/picture?${query(options)}`;
export const modelURL = (id, options) => `${at(id)}/model?${query(options)}`;
export const projectURL = (id) => `${at(id)}/project`;
export const fetchFile = (url) => send('GET', url);

// Heights come as .r32, which is little-endian, as is every platform a current
// browser runs on.
export async function heights(id, snapshot = '') {
  const res = await send('GET', `${at(id)}/heights?${query({ snapshot })}`);
  return { rev: Number(res.headers.get('X-Rev')), heights: new Float32Array(await res.arrayBuffer()) };
}

export async function preview(source, step, { signal, name } = {}) {
  const res = await send('POST', name ? `api/preview?${query({ job: name })}` : 'api/preview', { source, step }, { signal });
  return { limited: Number(res.headers.get('X-Limited')), heights: new Float32Array(await res.arrayBuffer()) };
}

// A patch is a count, tile numbers, then each tile's heights.
export const TILE = 64;

export function editMap(id, rev, label, tiles, data) {
  const head = new Uint32Array([tiles.length, ...tiles]);
  return json('POST', `${at(id)}/edit?${query({ rev, label })}`, new Blob([head, data]));
}

export async function undo(id, rev, redo) {
  const { about, ...patch } = await patched(await send('POST', `${at(id)}/undo?${query(redo ? { rev, redo: '' } : { rev })}`));
  return { map: about, ...patch };
}

// Draws, moves, hides or deletes a layer. With { try: true } it only shows what
// that would do. Gives { map, drawn, tiles, data }.
export async function changeLayers(id, change) {
  const { about, ...patch } = await patched(await send('POST', `${at(id)}/layers`, change));
  return { ...about, ...patch };
}

// Reads the length of some details, the details, then a patch.
async function patched(res) {
  const all = await res.arrayBuffer();
  const n = new DataView(all).getUint32(0, true);
  const about = JSON.parse(new TextDecoder().decode(new Uint8Array(all, 4, n)));
  const patch = all.slice(4 + n);
  const count = new Uint32Array(patch, 0, 1)[0];
  return { about, tiles: new Uint32Array(patch, 4, count), data: new Float32Array(patch, 4 + 4 * count) };
}
const sim = (id) => `api/grid/${id}`;
const region = (id, name) => `${sim(id)}/regions/${encodeURIComponent(name)}`;
export const grid = () => json('GET', 'api/grid');
export const addSim = (body) => json('POST', 'api/grid', body);
export const setSim = (id, body) => json('PUT', sim(id), body);
export const deleteSim = (id) => send('DELETE', sim(id));
export const testSim = (id) => json('POST', `${sim(id)}/test`);
export const lookAtRegion = (id, name) => json('GET', region(id, name));
export const sendToRegion = (id, name, map, withoutBackup) => json('POST', `${region(id, name)}/send`, { map, withoutBackup });
export const fetchRegion = (id, name, backup) => json('POST', `${region(id, name)}/fetch`, { backup });
export const putBackupBack = (id, backup) => json('POST', `${sim(id)}/backups/${backup}`);
export const session = () => json('GET', 'api/session');
export const signOut = () => send('DELETE', 'api/session');
export const setPassword = (old, next) => send('POST', 'api/session/password', { old, new: next });
export const addKey = (name) => json('POST', 'api/session/keys', { name });
export const removeKey = (id) => send('DELETE', `api/session/keys/${id}`);
