// Trees, houses and a figure, to judge sizes by. They are only in the view:
// they are never part of the terrain.

import * as THREE from 'three';
import { steepness } from './figures.js';

export const FIGURE = 1.9; // metres; about as tall as most avatars are

// A number from 0 to 1 that is always the same for a place.
const chance = (x, y, k) => { const v = Math.sin(x * 127.1 + y * 311.7 + k * 74.7) * 43758.5453; return v - Math.floor(v); };

// Says where trees and houses go: a list of { kind, x, y, z, turn, size }. Trees
// keep off steep, high and wet ground, and houses only stand on level ground.
// clear is a place to leave open.
export function scatter(heights, size, water, { trees, houses, clear }, most = 12000) {
  const out = [], top = water + 150;
  if (houses) {
    const every = 64;
    for (let y = every / 2; y < size; y += every) {
      for (let x = every / 2; x < size && out.length < 400; x += every) {
        if (chance(x, y, 1) > 0.5 || clear && Math.hypot(clear[0] - x, clear[1] - y) < 40) continue;
        // The levelest of a few spots.
        let best = null;
        for (let i = 0; i < 6; i++) {
          const px = Math.round(x + (chance(x, y, 10 + i) - 0.5) * every * 0.7), py = Math.round(y + (chance(x, y, 20 + i) - 0.5) * every * 0.7);
          if (px < 10 || py < 10 || px > size - 11 || py > size - 11) continue;
          const at = (i, j) => heights[(py + j) * size + px + i], ends = [at(-6, -5), at(6, -5), at(-6, 5), at(6, 5), at(0, 0)];
          const fall = Math.max(...ends) - Math.min(...ends);
          if (Math.min(...ends) > water + 1 && (!best || fall < best.fall)) best = { fall, x: px, y: py, z: Math.max(...ends) };
        }
        if (best && best.fall < 1.8) out.push({ kind: 'house', x: best.x, y: best.y, z: best.z, turn: Math.floor(chance(x, y, 3) * 4) * Math.PI / 2 + (chance(x, y, 4) - 0.5) * 0.3, size: 1 });
      }
    }
  }
  const homes = out.slice(), free = (x, y) => homes.every((h) => Math.hypot(h.x - x, h.y - y) > 14);
  if (trees) {
    const each = trees === 'many' ? 7 : 14, step = Math.max(each, Math.sqrt(size * size * 0.75 / most));
    for (let j = 0; j * step < size; j++) {
      for (let i = 0; i * step < size; i++) {
        const x = Math.min(size - 1, Math.round((i + chance(i, j, 5)) * step)), y = Math.min(size - 1, Math.round((j + chance(i, j, 6)) * step));
        const h = heights[y * size + x], up = h - water;
        // Woods and clearings, thinner higher up.
        const wood = 0.5 + 0.5 * Math.sin(x / 47 + 2 * Math.sin(y / 71)) * Math.cos(y / 53 + Math.sin(x / 90));
        if (up < 1.6 || h > top || chance(i, j, 7) > 0.18 + wood * 0.9 - up / (top - water) * 0.35 || steepness(heights, size, x, y) > 32) continue;
        if (!free(x, y) || clear && Math.hypot(clear[0] - x, clear[1] - y) < 6) continue;
        out.push({ kind: chance(i, j, 8) < 0.15 + up / (top - water) ? 'pine' : 'leafy', x, y, z: h, turn: chance(i, j, 9) * 6.28, size: 0.7 + chance(i, j, 12) * 0.7 });
        if (out.length >= most) return out;
      }
    }
  }
  return out;
}

// Puts shapes with a colour each together as one.
function join(parts) {
  const all = { position: [], normal: [], paint: [] };
  for (const [shape, colour] of parts) {
    const g = shape.index ? shape.toNonIndexed() : shape, n = g.getAttribute('position').count;
    all.position.push(...g.getAttribute('position').array);
    all.normal.push(...g.getAttribute('normal').array);
    for (let i = 0; i < n; i++) all.paint.push(...colour);
    shape.dispose();
  }
  const g = new THREE.BufferGeometry();
  for (const [name, values] of Object.entries(all)) g.setAttribute(name, new THREE.Float32BufferAttribute(values, 3));
  return g;
}
const box = (w, h, d, x, y, z) => new THREE.BoxGeometry(w, h, d).translate(x, y, z);
const cone = (r, h, y, sides = 7) => new THREE.ConeGeometry(r, h, sides).translate(0, y, 0);

const shapes = {
  pine: () => join([[new THREE.CylinderGeometry(0.2, 0.3, 2.4, 6).translate(0, 1, 0), [0.40, 0.29, 0.20]],
    [cone(2.5, 4.4, 3.9), [0.20, 0.32, 0.17]], [cone(2.0, 3.8, 6.1), [0.22, 0.35, 0.19]], [cone(1.3, 3.2, 8.3), [0.25, 0.38, 0.21]]]),
  leafy: () => join([[new THREE.CylinderGeometry(0.22, 0.36, 3.4, 6).translate(0, 1.5, 0), [0.42, 0.33, 0.24]],
    [new THREE.IcosahedronGeometry(2.6, 1).scale(1, 0.85, 1).translate(0.2, 5.0, 0), [0.34, 0.45, 0.19]],
    [new THREE.IcosahedronGeometry(1.8, 1).translate(-1.3, 4.0, 0.9), [0.31, 0.42, 0.17]]]),
  house: () => join([[box(10, 6, 8, 0, 1.4, 0), [0.86, 0.80, 0.70]], // it goes 1.6 m into the ground
    [new THREE.CylinderGeometry(0.01, 5.6, 3, 4, 1).rotateY(Math.PI / 4).scale(1.42, 1, 1.14).translate(0, 5.9, 0), [0.58, 0.30, 0.23]],
    [box(1.1, 2.1, 0.1, 0, 1.05, 4.03), [0.35, 0.25, 0.18]], [box(1.4, 1.2, 0.1, -3, 1.7, 4.03), [0.45, 0.58, 0.66]], [box(1.4, 1.2, 0.1, 3, 1.7, 4.03), [0.45, 0.58, 0.66]],
    [box(0.1, 1.2, 1.4, 5.03, 1.7, 0), [0.45, 0.58, 0.66]], [box(0.1, 1.2, 1.4, -5.03, 1.7, 0), [0.45, 0.58, 0.66]]]),
  figure: () => join([[box(0.15, 0.84, 0.17, -0.1, 0.42, 0), [0.24, 0.30, 0.45]], [box(0.15, 0.84, 0.17, 0.1, 0.42, 0), [0.24, 0.30, 0.45]],
    [box(0.42, 0.62, 0.23, 0, 1.15, 0), [0.85, 0.38, 0.18]], [box(0.11, 0.62, 0.13, -0.28, 1.14, 0), [0.85, 0.38, 0.18]], [box(0.11, 0.62, 0.13, 0.28, 1.14, 0), [0.85, 0.38, 0.18]],
    [box(0.1, 0.1, 0.1, 0, 1.51, 0), [0.85, 0.68, 0.56]], [new THREE.IcosahedronGeometry(0.16, 1).scale(0.85, 1.1, 0.95).translate(0, 1.724, 0), [0.85, 0.68, 0.56]]]),
};

export class Things {
  constructor(scene, material) {
    this.scene = scene;
    this.material = material;
    this.meshes = {};
  }

  // Puts out a list of things of some kinds, taking what was there away.
  place(kinds, list) {
    const m = new THREE.Matrix4(), q = new THREE.Quaternion(), up = new THREE.Vector3(0, 1, 0);
    for (const kind of kinds) {
      const mine = list.filter((t) => t.kind === kind);
      let mesh = this.meshes[kind];
      if (mesh && (mine.length > mesh.instanceMatrix.count || !mine.length)) {
        this.scene.remove(mesh);
        mesh.geometry.dispose();
        mesh.dispose();
        mesh = this.meshes[kind] = null;
      }
      if (!mine.length) continue;
      if (!mesh) {
        mesh = this.meshes[kind] = new THREE.InstancedMesh(shapes[kind](), this.material, mine.length);
        mesh.frustumCulled = false;
        this.scene.add(mesh);
      }
      mine.forEach((t, i) => mesh.setMatrixAt(i, m.compose(new THREE.Vector3(t.x, t.z, -t.y), q.setFromAxisAngle(up, t.turn), new THREE.Vector3(t.size, t.size, t.size))));
      mesh.count = mine.length;
      mesh.instanceMatrix.needsUpdate = true;
    }
  }

  count(kind) { return this.meshes[kind]?.count ?? 0; }
}
