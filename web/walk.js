// Walking and flying over the map as an avatar does.

import { heightAt } from './figures.js';

const $ = (id) => document.getElementById(id);

export const EYES = 1.75; // metres above the ground
export const WALK = 3.2, RUN = 5.1, FLY = 16; // metres a second, as in a viewer
const TURN = 1.6; // radians a second

const KEYS = {
  w: 'ahead', arrowup: 'ahead', s: 'back', arrowdown: 'back', a: 'left', d: 'right', arrowleft: 'turnLeft', arrowright: 'turnRight',
  e: 'up', pageup: 'up', c: 'down', pagedown: 'down', shift: 'fast',
};

// Moves someone for some seconds. who is { x, y, z, turn, flying, fall }: z is
// at the eyes. held says which ways are wanted, each from 0 to 1.
export function move(who, held, seconds, ground, size) {
  const want = (k) => Number(held[k] ?? 0);
  who.turn += (want('turnLeft') - want('turnRight')) * TURN * seconds;
  let ahead = want('ahead') - want('back'), side = want('right') - want('left');
  const much = Math.hypot(ahead, side);
  if (much > 1) { ahead /= much; side /= much; }
  const speed = (who.flying ? FLY : held.fast ? RUN : WALK) * (who.flying && held.fast ? 3 : 1) * seconds, sin = Math.sin(who.turn), cos = Math.cos(who.turn);
  const keep = (v) => Math.min(size - 1, Math.max(0, v));
  who.x = keep(who.x + (side * cos - ahead * sin) * speed);
  who.y = keep(who.y + (side * sin + ahead * cos) * speed);
  const floor = ground(who.x, who.y) + EYES;
  if (who.flying) {
    who.fall = 0;
    who.z = Math.min(5000, Math.max(floor, who.z + (want('up') - want('down')) * speed));
  } else if (who.z > floor + 0.6) { // higher than a step: fall
    who.fall = Math.min(40, (who.fall ?? 0) + 9.8 * seconds);
    who.z = Math.max(floor, who.z - who.fall * seconds);
  } else {
    who.fall = 0;
    who.z += (floor - who.z) * Math.min(1, seconds * 14); // softens bumps
    who.z = Math.max(who.z, floor - 0.5);
  }
}

export class Walk {
  // changed(on) hears when it starts and stops.
  constructor(view, changed) {
    Object.assign(this, { view, changed, held: {}, on: false });
    const pad = this.pad = $('walking');
    $('walk').addEventListener('click', () => (this.on ? this.stop() : this.start()));
    $('walk-done').addEventListener('click', () => this.stop());
    $('walk-fly').addEventListener('click', () => { this.fly(); pad.focus(); });
    pad.addEventListener('keydown', (e) => this.key(e, true));
    pad.addEventListener('keyup', (e) => this.key(e, false));
    pad.addEventListener('blur', () => { this.held = {}; });
    pad.addEventListener('pointerdown', (e) => {
      if (e.target !== pad) return;
      pad.setPointerCapture(e.pointerId);
      this.drag = [e.pointerId, e.clientX, e.clientY];
    });
    pad.addEventListener('pointermove', (e) => {
      if (this.drag?.[0] !== e.pointerId) return;
      const k = 0.0032;
      this.who.turn += (e.clientX - this.drag[1]) * k;
      this.who.tilt = Math.min(1.5, Math.max(-1.5, this.who.tilt + (e.clientY - this.drag[2]) * k));
      this.drag = [e.pointerId, e.clientX, e.clientY];
      this.wake();
    });
    for (const name of ['pointerup', 'pointercancel']) pad.addEventListener(name, (e) => { if (this.drag?.[0] === e.pointerId) this.drag = null; });
    this.sticks();
    pad.addEventListener('wheel', (e) => e.preventDefault(), { passive: false });
  }

  // The stick for fingers: how far it is pushed is how fast to go.
  sticks() {
    const stick = $('stick'), knob = stick.firstElementChild;
    const push = (e) => {
      const r = stick.getBoundingClientRect(), half = r.width / 2;
      let x = (e.clientX - r.left - half) / half, y = (r.top + half - e.clientY) / half;
      const much = Math.hypot(x, y);
      if (much > 1) { x /= much; y /= much; }
      knob.style.transform = `translate(${x * half * 0.6}px, ${-y * half * 0.6}px)`;
      Object.assign(this.held, { ahead: Math.max(0, y), back: Math.max(0, -y), right: Math.max(0, x), left: Math.max(0, -x), fast: much > 0.95 && !this.who.flying });
      this.wake();
    };
    const rest = () => { knob.style.transform = ''; Object.assign(this.held, { ahead: 0, back: 0, right: 0, left: 0, fast: false }); };
    stick.addEventListener('pointerdown', (e) => { stick.setPointerCapture(e.pointerId); push(e); });
    stick.addEventListener('pointermove', (e) => { if (stick.hasPointerCapture(e.pointerId)) push(e); });
    for (const type of ['pointerup', 'pointercancel']) stick.addEventListener(type, rest);
    for (const b of $('lifts').children) {
      const { lift } = b.dataset;
      b.addEventListener('pointerdown', (e) => {
        b.setPointerCapture(e.pointerId);
        if (lift === 'up' && !this.who.flying) this.fly(true);
        this.held[lift] = 1;
        this.wake();
      });
      for (const type of ['pointerup', 'pointercancel']) b.addEventListener(type, () => { this.held[lift] = 0; });
    }
  }

  start() {
    const { view } = this;
    if (this.on || !view.heights) return;
    this.on = true;
    const { target } = view.controls, keep = (v) => Math.min(view.size - 1, Math.max(0, v)), x = keep(target.x), y = keep(-target.z);
    this.who = { x, y, z: this.ground(x, y) + EYES, turn: view.top ? 0 : view.controls.getAzimuthalAngle(), tilt: 0, flying: false };
    this.held = {};
    this.pad.hidden = false;
    this.pad.focus();
    this.changed(true);
    this.say();
    this.wake();
  }

  stop() {
    if (!this.on) return;
    this.on = false;
    cancelAnimationFrame(this.next);
    this.next = null;
    this.pad.hidden = true;
    this.view.stand(null);
    this.changed(false);
    $('walk').focus();
  }

  ground(x, y) { return heightAt(this.view.heights, Math.sqrt(this.view.heights.length), x / this.view.texel, y / this.view.texel); }

  fly(on = !this.who.flying) {
    this.who.flying = on;
    if (on) this.who.z += 3;
    this.wake();
  }

  key(e, down) {
    if (e.ctrlKey || e.metaKey || e.altKey) return;
    const key = e.key.toLowerCase(), way = KEYS[key];
    if (e.target !== this.pad && key !== 'escape') return; // its buttons
    if (down && key === 'escape') this.stop();
    else if (down && key === 'f') { if (!e.repeat) this.fly(); }
    else if (way) {
      if (down && way === 'up' && !this.who.flying) this.fly(true);
      this.held[way] = down;
      this.wake();
    } else if (key === 'tab') return;
    e.preventDefault();
    e.stopPropagation();
  }

  // Keeps going while something moves.
  wake() {
    if (this.next || !this.on) return;
    let last = performance.now();
    const step = (now) => {
      this.next = null;
      const { who, held } = this, was = [who.x, who.y, who.z, who.turn].join();
      move(who, held, Math.min(0.1, Math.max(0, now - last) / 1000), (x, y) => this.ground(x, y), this.view.size);
      last = now;
      this.view.stand({ at: [who.x, who.y, who.z], turn: who.turn, tilt: who.tilt });
      this.say();
      if (Object.values(held).some(Boolean) || was !== [who.x, who.y, who.z, who.turn].join()) this.next = requestAnimationFrame(step);
    };
    this.next = requestAnimationFrame(step);
  }

  say() {
    const { who } = this, up = this.ground(who.x, who.y);
    $('walk-fly').setAttribute('aria-pressed', who.flying);
    $('walk-at').textContent = `${who.flying ? 'Flying' : 'Walking'} at east ${Math.round(who.x)}, north ${Math.round(who.y)}, on ground at ${up.toFixed(1)} m${who.flying ? `, ${Math.max(0, who.z - EYES - up).toFixed(0)} m up` : ''}`;
  }
}
