// The dialog about your own account, if the app has accounts.

import * as api from './api.js';
import { ago, make } from './library.js';

const $ = (id) => document.getElementById(id);

export class Account {
  constructor() {
    this.dialog = $('account');
    const act = (id, type, job) => $(id).addEventListener(type, (e) => {
      e.preventDefault();
      this.say('');
      job().catch((err) => this.say(err.message, true));
    });
    act('open-account', 'click', async () => { await this.load(); this.dialog.showModal(); });
    act('close-account', 'click', async () => this.dialog.close());
    act('sign-out', 'click', async () => { await api.signOut(); location.reload(); });
    act('new-password', 'submit', () => this.password());
    act('new-key', 'submit', () => this.key());
    this.dialog.addEventListener('close', () => { $('key-shown').hidden = true; $('key').textContent = ''; $('new-password').reset(); });
    this.load().catch(() => {});
  }

  say(text, bad = false) {
    $('account-status').textContent = text;
    $('account-status').className = bad ? 'bad' : 'hint';
  }

  async load() {
    const { account } = await api.session();
    $('open-account').hidden = !account;
    if (!account) return;
    $('open-account').textContent = `${account.name}…`;
    $('account-title').textContent = account.name;
    $('new-password').elements.username.value = account.name; // for password managers
    $('keys').replaceChildren(...account.keys.map((k) => {
      const away = make('button', { type: 'button', textContent: 'Remove' });
      away.addEventListener('click', () => {
        if (confirm(`Remove "${k.name}"? Scripts that use it stop working.`)) api.removeKey(k.id).then(() => this.load()).catch((err) => this.say(err.message, true));
      });
      return make('li', {}, make('span', { textContent: k.name }), make('small', { textContent: `made ${ago(k.created)}` }), away);
    }));
  }

  async password() {
    const { old, fresh } = $('new-password').elements;
    await api.setPassword(old.value, fresh.value);
    $('new-password').reset();
    this.say('Your password is changed. Other browsers are signed out.');
  }

  async key() {
    const field = $('new-key').elements.name, { key } = await api.addKey(field.value);
    field.value = '';
    $('key').textContent = key;
    $('key-shown').hidden = false;
    await this.load();
  }
}
