// The library: every saved map, with search, tags and the trash.

import * as api from './api.js';

const $ = (id) => document.getElementById(id);

export function make(tag, props = {}, ...children) {
  const e = Object.assign(document.createElement(tag), props);
  e.append(...children);
  return e;
}

export function ago(time) {
  const s = (Date.now() - new Date(time)) / 1000;
  const f = new Intl.RelativeTimeFormat(undefined, { numeric: 'auto' });
  if (s < 60) return 'just now';
  if (s < 3600) return f.format(-Math.round(s / 60), 'minute');
  if (s < 86400) return f.format(-Math.round(s / 3600), 'hour');
  if (s < 86400 * 30) return f.format(-Math.round(s / 86400), 'day');
  return new Date(time).toLocaleDateString();
}

export class Library {
  // open(map) shows a map. changed(map) hears of renames and deletions.
  constructor({ open, changed, failed }) {
    Object.assign(this, { open, changed, failed });
    this.dialog = $('library');
    this.maps = [];
    this.tags = new Set();
    for (const id of ['search', 'sort', 'show-trash']) $(id).addEventListener('input', () => this.show());
    $('close-library').addEventListener('click', () => this.dialog.close());
    this.dialog.addEventListener('click', (e) => { if (e.target === this.dialog) this.dialog.close(); });
  }

  async start(current) {
    this.current = current;
    try {
      this.maps = await api.listMaps();
      this.show();
    } catch (err) {
      this.failed(err);
    }
    if (!this.dialog.open) this.dialog.showModal();
  }

  show() {
    $('library-problem').textContent = '';
    const trash = $('show-trash').checked;
    const here = this.maps.filter((m) => Boolean(m.trashed) === trash);
    const trashed = this.maps.filter((m) => m.trashed).length;
    $('trash-label').textContent = trashed ? `Trash (${trashed})` : 'Trash';

    const all = [...new Set(here.flatMap((m) => m.tags))].sort();
    for (const t of this.tags) if (!all.includes(t)) this.tags.delete(t);
    $('tag-filter').replaceChildren(...all.map((t) => {
      const b = make('button', { type: 'button', className: 'tag', textContent: t });
      b.setAttribute('aria-pressed', this.tags.has(t));
      b.addEventListener('click', () => {
        if (!this.tags.delete(t)) this.tags.add(t);
        this.show();
      });
      return b;
    }));

    const words = $('search').value.toLowerCase().split(/\s+/).filter(Boolean);
    const found = here.filter((m) => {
      const text = `${m.name} ${m.notes} ${m.tags.join(' ')} ${m.size}`.toLowerCase();
      return words.every((w) => text.includes(w)) && [...this.tags].every((t) => m.tags.includes(t));
    });
    const by = {
      updated: (a, b) => b.updated.localeCompare(a.updated),
      created: (a, b) => b.created.localeCompare(a.created),
      name: (a, b) => a.name.localeCompare(b.name, undefined, { numeric: true }),
      size: (a, b) => b.size - a.size || a.name.localeCompare(b.name),
    }[$('sort').value];
    $('maps').replaceChildren(...found.sort(by).map((m) => this.card(m)));
    $('no-maps').hidden = found.length > 0;
    $('no-maps').textContent = here.length ? 'No maps match.' : trash ? 'The trash is empty.' : 'No saved maps yet.';
  }

  card(m) {
    const button = (textContent, act) => {
      const b = make('button', { type: 'button', textContent });
      b.setAttribute('aria-label', `${textContent}: ${m.name}`);
      b.addEventListener('click', async () => {
        try { await act(b); } catch (err) { this.failed(err); }
      });
      return b;
    };
    const update = (next) => {
      this.maps = this.maps.map((o) => (o.id === next.id ? next : o));
      this.changed(next);
      this.show();
    };
    const picture = make('img', { src: api.thumbURL(m), alt: '', width: 256, height: 256, loading: 'lazy' });
    const title = make('h2', { textContent: m.name });
    const li = make('li');
    if (m.id === this.current) li.className = 'current';
    const about = `${m.size} m, ${m.trashed ? `deleted for good in ${m.daysLeft} day${m.daysLeft === 1 ? '' : 's'}` : ago(m.updated)}`;
    if (m.trashed) {
      li.append(picture, title, make('p', { textContent: about }), make('div', { className: 'pair' },
        button('Restore', async () => update(await api.restoreMap(m.id))),
        button('Delete for good', async () => {
          if (!confirm(`Delete "${m.name}" for good? This can't be undone.`)) return;
          await api.deleteMap(m.id);
          this.maps = this.maps.filter((o) => o.id !== m.id);
          this.show();
        })));
      return li;
    }
    const openIt = make('button', { type: 'button', className: 'open' }, picture);
    openIt.setAttribute('aria-label', `Open ${m.name}`);
    openIt.addEventListener('click', () => { this.dialog.close(); this.open(m); });
    li.append(openIt, title, make('p', { textContent: [about, ...m.tags].join(' · ') }), make('div', { className: 'pair' },
      button('Rename', () => {
        const input = make('input', { value: m.name, maxLength: 120 });
        input.setAttribute('aria-label', 'New name');
        title.replaceWith(input);
        input.select();
        let done = false;
        const finish = async (save) => {
          if (done) return;
          done = true;
          if (!save || !input.value.trim() || input.value === m.name) return this.show();
          try { update(await api.setDetails(m.id, { name: input.value })); } catch (err) { this.failed(err); this.show(); }
        };
        input.addEventListener('blur', () => finish(true));
        input.addEventListener('keydown', (e) => {
          if (e.key === 'Enter') finish(true);
          if (e.key === 'Escape') { e.preventDefault(); finish(false); }
        });
      }),
      button('Duplicate', async () => { this.maps.push(await api.duplicateMap(m.id)); this.show(); }),
      button('Delete', async () => update(await api.trashMap(m.id)))));
    return li;
  }
}
