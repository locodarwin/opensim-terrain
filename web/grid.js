// Running regions: sending maps to them, fetching their terrain, and the
// dialog that says where they are.

import * as api from './api.js';
import { regionsIn } from './ini.js';
import { ago, make } from './library.js';

const $ = (id) => document.getElementById(id);
const crowd = (n) => (n === 1 ? '1 person is there now.' : `${n} people are there now.`);

export class Grid {
  // map() gives the open map. ready() makes sure it is saved. work(words, job)
  // shows that something is going on. open(id) opens a map.
  constructor(use) {
    Object.assign(this, use);
    this.sims = [];
    const act = (id, job) => $(id).addEventListener('click', () => job().catch(this.failed));
    act('send-region', () => this.send());
    act('fetch-region', () => this.fetch());
    $('region-list').addEventListener('change', () => this.pick());
    this.dialog = new Sims(this);
  }

  // Asks for the list again.
  async load() {
    const { share, sims } = await api.grid();
    Object.assign(this, { share, sims });
    this.list();
  }

  // Shows the list, with the same region chosen.
  list() {
    const all = this.sims.flatMap((sim) => sim.regions.map((region) => ({ sim, region, key: `${sim.id} ${region.name}` })));
    const size = this.map()?.size;
    if (!all.some((r) => r.key === this.chosen)) this.chosen = (all.find((r) => r.region.size === size) ?? all[0])?.key;
    this.all = all;
    $('grid-empty').hidden = all.length > 0;
    $('grid-rest').hidden = !all.length;
    $('open-sims').textContent = all.length ? 'Simulators…' : 'Add a simulator…';
    $('region-list').replaceChildren(...this.sims.flatMap((sim) => [
      make('li', { className: 'hint', textContent: `${sim.name}, ${sim.address.replace(/^https?:\/\//, '')}` }),
      ...sim.regions.map((region) => {
        const key = `${sim.id} ${region.name}`;
        return make('li', {}, make('label', { className: 'check' },
          make('input', { type: 'radio', name: 'region', value: key, checked: key === this.chosen }),
          make('span', { textContent: region.name }), make('small', { textContent: `${region.size} m` })));
      }),
    ]));
    this.pick();
  }

  get now() { return this.all?.find((r) => r.key === this.chosen); }

  // A region was chosen, or the map is another.
  pick() {
    this.chosen = $('region-list').querySelector(':checked')?.value;
    const { now } = this, map = this.map();
    if (!now) return;
    const { sim, region } = now, fits = map?.size === region.size;
    $('send-region').disabled = Boolean(map) && !fits;
    $('fetch-region').disabled = !sim.folder;
    $('region-fit').textContent = [
      map && !fits ? `This map is ${map.size} m and ${region.name} is ${region.size} m, so it can't go there.` : '',
      sim.folder ? '' : 'Fetching needs a folder that the simulator can reach too.',
    ].filter(Boolean).join(' ');
    const backups = sim.backups.filter((b) => b.region === region.name).reverse();
    $('backups').hidden = !backups.length;
    $('backups-of').textContent = `Backups of ${region.name} (${backups.length})`;
    $('backup-list').replaceChildren(...backups.map((b) => {
      const back = make('button', { type: 'button', textContent: 'Put back' });
      back.addEventListener('click', () => this.putBack(b).catch(this.failed));
      const buttons = make('div', { className: 'pair' }, back);
      if (!b.file) {
        const see = make('button', { type: 'button', textContent: 'Open as a map' });
        see.addEventListener('click', () => this.fetch(b.id).catch(this.failed));
        buttons.append(see);
      }
      return make('li', {}, make('time', { dateTime: b.made, title: new Date(b.made).toLocaleString(), textContent: ago(b.made) }),
        `, before ${b.before} was sent`, ...(b.file ? [make('small', { textContent: `On the simulator's machine: ${b.file}` })] : []), buttons);
    }));
  }

  // Asks who is there, then whether to go on.
  async sure(what) {
    const { sim, region } = this.now;
    const { people } = await api.lookAtRegion(sim.id, region.name);
    return confirm(`Replace the terrain of ${region.name} with ${what}? ${people ? `${crowd(people)} ` : ''}A backup is made first.`);
  }

  took(done) {
    this.sims = this.sims.map((s) => (s.id === done.sim.id ? done.sim : s));
    this.list();
    return done;
  }

  async send() {
    await this.ready();
    const map = this.map(), { sim, region } = this.now;
    if (map.size !== region.size) return this.list();
    if (!await this.sure(`"${map.name}"`)) return;
    const go = (bare) => this.work(`Sending to ${region.name}…`, () => api.sendToRegion(sim.id, region.name, map.id, bare));
    let done;
    try {
      done = await go(false);
    } catch (err) {
      if (!/^No backup could be made/.test(err.message) || !confirm(`${err.message} Send the map without a backup?`)) throw err;
      done = await go(true);
    }
    this.took(done);
    this.say(`${region.name} has this terrain now.${done.checked ? ' It was read back and is the same.' : ''}${done.backup ? ' What was there is under Backups.' : ''}`);
  }

  async fetch(backup) {
    const { sim, region } = this.now;
    await this.saved();
    const map = await this.work(`Fetching from ${region.name}…`, () => api.fetchRegion(sim.id, region.name, backup));
    await this.open(map.id);
    this.say(`Made a new map of ${backup ? 'that backup' : `${region.name} as it is now`}.`);
  }

  async putBack(b) {
    if (!await this.sure(`the backup from ${new Date(b.made).toLocaleString()}`)) return;
    this.took(await this.work(`Putting back ${b.region}…`, () => api.putBackupBack(this.now.sim.id, b.id)));
    this.say(`Put the backup back in ${b.region}.`);
  }
}

// The dialog with the simulators.
class Sims {
  constructor(grid) {
    this.grid = grid;
    this.dialog = $('sims');
    this.form = $('sim');
    this.field = this.form.elements;
    this.rows = $('sim-regions');
    $('open-sims').addEventListener('click', () => this.open());
    $('close-sims').addEventListener('click', () => this.dialog.close());
    $('sim-choice').addEventListener('change', () => this.show($('sim-choice').value));
    $('add-region').addEventListener('click', () => { this.row({ name: '', size: 256 }).querySelector('input').focus(); });
    $('read-regions').addEventListener('click', () => $('region-file').click());
    $('region-file').addEventListener('change', (e) => this.read(e.target).catch((err) => this.problem(err)));
    $('delete-sim').addEventListener('click', () => this.remove().catch((err) => this.problem(err)));
    this.form.addEventListener('change', () => this.way());
    this.form.addEventListener('submit', (e) => { e.preventDefault(); this.save().catch((err) => this.problem(err)); });
  }

  open() {
    this.show(this.grid.now?.sim.id ?? this.grid.sims[0]?.id ?? '');
    this.dialog.showModal();
  }

  show(id) {
    const { sims, share } = this.grid, sim = sims.find((s) => s.id === id), f = this.field;
    this.id = sim?.id ?? '';
    $('sim-choice').replaceChildren(...sims.map((s) => new Option(s.name, s.id)), new Option('A new one', ''));
    $('sim-choice').value = this.id;
    $('sim-choice').parentElement.hidden = !sims.length;
    f.name.value = sim?.name ?? '';
    f.address.value = sim?.address ?? '';
    f.password.value = '';
    f.password.placeholder = sim?.password ? 'Unchanged' : '';
    f.way.value = sim && !sim.folder ? 'link' : 'folder';
    f.folder.value = sim?.folder || share;
    f.app.value = sim?.app || location.origin;
    $('share').textContent = share;
    this.rows.replaceChildren();
    (sim?.regions ?? [{ name: '', size: 256 }]).forEach((r) => this.row(r));
    $('delete-sim').hidden = !sim;
    $('sim-results').replaceChildren();
    $('sim-problem').textContent = '';
    this.way();
  }

  way() {
    const folder = this.field.way.value === 'folder';
    $('by-folder').hidden = !folder;
    $('by-link').hidden = folder;
    this.field.folder.required = folder;
    this.field.app.required = !folder;
  }

  row({ name, size, location: at }) {
    const sizes = Array.from({ length: 16 }, (_, i) => new Option(`${(i + 1) * 256} m`, (i + 1) * 256));
    const box = make('input', { value: name, maxLength: 200, required: true, placeholder: 'Exactly as in OpenSim' }), choice = make('select', {}, ...sizes);
    box.setAttribute('aria-label', 'Name of the region');
    choice.setAttribute('aria-label', 'Size of the region');
    choice.value = size;
    const away = make('button', { type: 'button', textContent: '×', title: 'Remove' });
    away.setAttribute('aria-label', 'Remove this region');
    const li = make('li', {}, box, choice, away);
    if (at) li.dataset.at = at;
    away.addEventListener('click', () => li.remove());
    this.rows.append(li);
    return li;
  }

  get regions() {
    return [...this.rows.children].map((li) => ({
      name: li.querySelector('input').value.trim(), size: Number(li.querySelector('select').value),
      ...(li.dataset.at ? { location: li.dataset.at.split(',').map(Number) } : {}),
    }));
  }

  // Adds the regions in Regions.ini files, or corrects those that are there.
  async read(input) {
    const found = (await Promise.all([...input.files].map((f) => f.text()))).flatMap(regionsIn);
    input.value = '';
    if (!found.length) throw new Error('There are no regions in that file. OpenSim keeps them in bin/Regions/Regions.ini.');
    const all = new Map(this.regions.filter((r) => r.name).map((r) => [r.name, r]));
    for (const r of found) all.set(r.name, r);
    this.rows.replaceChildren();
    all.forEach((r) => this.row(r));
    $('sim-problem').textContent = '';
  }

  async save() {
    const f = this.field, folder = f.way.value === 'folder', { regions } = this;
    $('sim-problem').textContent = '';
    if (!regions.length) throw new Error('Add at least one region.');
    const body = {
      name: f.name.value || f.address.value, address: f.address.value, folder: folder ? f.folder.value : '', app: f.app.value, regions,
      ...(f.password.value || !this.id ? { password: f.password.value } : {}),
    };
    const sim = this.id ? await api.setSim(this.id, body) : await api.addSim(body);
    await this.grid.load();
    this.show(sim.id);
    const line = (text, bad) => make('li', { className: bad ? 'warn' : '', textContent: text });
    $('sim-results').replaceChildren(line('Saved. Asking the simulator…'));
    const got = await api.testSim(sim.id);
    await this.grid.load();
    if (this.id !== sim.id) return;
    this.show(sim.id);
    $('sim-results').replaceChildren(
      ...(got.problem ? [line(`Saved, but it can't be used yet: ${got.problem}.`, true)] : []),
      ...got.regions.map((r) => (r.problem ? line(`${r.name}: ${r.problem}.`, true)
        : line(`${r.name} answers. It is ${r.size} m${r.people === null ? '' : r.people ? `, and ${crowd(r.people).replace(' now.', '')}` : ', and nobody is there'}.`))),
      ...(got.version ? [line(got.version)] : []),
    );
    $('sim-results').scrollIntoView({ block: 'nearest' });
  }

  async remove() {
    const sim = this.grid.sims.find((s) => s.id === this.id), kept = sim.backups.filter((b) => !b.file).length;
    if (!confirm(`Take ${sim.name} off the list?${kept ? ` The ${kept === 1 ? 'backup' : `${kept} backups`} of its regions kept here will be deleted.` : ''} The simulator itself isn't touched.`)) return;
    await api.deleteSim(sim.id);
    await this.grid.load();
    this.show(this.grid.sims[0]?.id ?? '');
  }

  problem(err) { $('sim-problem').textContent = err.message; }
}
