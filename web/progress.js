// A bar for things that take a while.

import { job } from './api.js';

const $ = (id) => document.getElementById(id);
const LATER = 500; // milliseconds before it shows, so that quick work doesn't flicker

let now = null;

// Says that something is under way until the function it returns is called.
// With a job's name the bar shows how much of it is done, and with cancel
// there is a button to stop it.
export function begin(text, { name, cancel } = {}) {
  now?.end();
  const mine = now = { end };
  const timers = [setTimeout(show, LATER)];

  function show() {
    $('progress').hidden = false;
    $('progress-text').textContent = text;
    $('progress-bar').removeAttribute('value');
    $('progress-stop').hidden = !cancel;
    $('progress-stop').onclick = () => { end(); cancel(); };
    if (name) ask();
  }

  async function ask() {
    const share = await job(name).catch(() => 0);
    if (now !== mine) return;
    if (share > 0) {
      $('progress-bar').value = share;
      $('progress-text').textContent = `${text} ${Math.floor(share * 100)}%`;
    }
    timers.push(setTimeout(ask, 300));
  }

  function end() {
    timers.forEach(clearTimeout);
    if (now !== mine) return;
    now = null;
    $('progress').hidden = true;
  }
  return end;
}

// A name for a job, that nobody else uses.
export const newName = () => Array.from(crypto.getRandomValues(new Uint8Array(12)), (b) => b.toString(16).padStart(2, '0')).join('');
