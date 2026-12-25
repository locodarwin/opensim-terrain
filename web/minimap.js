// A small map in the corner that shows where the camera is, and moves it.

const SIDE = 160;

export class MiniMap {
  constructor(view, canvas) {
    Object.assign(this, { view, canvas });
    canvas.width = canvas.height = SIDE;
    this.pen = canvas.getContext('2d');
    this.picture = new ImageData(SIDE, SIDE);
    const go = (e) => {
      if (!(e.buttons & 1)) return;
      const r = canvas.getBoundingClientRect(), k = view.size / r.width;
      view.lookAt((e.clientX - r.left) * k, view.size - (e.clientY - r.top) * k);
    };
    canvas.addEventListener('pointerdown', (e) => { canvas.setPointerCapture(e.pointerId); go(e); });
    canvas.addEventListener('pointermove', go);
    canvas.addEventListener('keydown', (e) => {
      const step = { ArrowLeft: [-1, 0], ArrowRight: [1, 0], ArrowUp: [0, 1], ArrowDown: [0, -1] }[e.key];
      if (!step) return;
      e.preventDefault();
      const { target } = view.controls;
      view.lookAt(target.x + step[0] * view.size / 20, -target.z + step[1] * view.size / 20);
    });
  }

  show(on) {
    this.canvas.hidden = !on;
    this.changed();
  }

  // The ground is different; draws it when nothing has changed for a moment.
  changed() {
    clearTimeout(this.timer);
    if (!this.canvas.hidden) this.timer = setTimeout(() => this.paint(), 120);
  }

  paint() {
    const { view, picture: { data } } = this, { heights, water } = view;
    if (!heights) return;
    const side = Math.sqrt(heights.length), step = side / SIDE, high = Math.max(1, view.high - water), deep = Math.max(1, water - view.low);
    const shade = 0.7 / (step * view.texel);
    for (let y = 0, i = 0; y < SIDE; y++) {
      const row = Math.min(side - 1, Math.floor((SIDE - 0.5 - y) * step)) * side, south = Math.max(0, row - side * Math.ceil(step));
      for (let x = 0; x < SIDE; x++, i += 4) {
        const at = Math.floor((x + 0.5) * step), h = heights[row + at], west = Math.max(0, at - Math.ceil(step));
        const light = Math.min(1.35, Math.max(0.55, 1 + (h - heights[row + west] + h - heights[south + at]) * shade));
        const t = h < water ? Math.min(1, (water - h) / deep) : Math.min(1, (h - water) / high);
        const [a, b] = h < water ? [[96, 156, 186], [24, 66, 106]] : [[112, 138, 66], [196, 184, 158]];
        for (let k = 0; k < 3; k++) data[i + k] = (a[k] + (b[k] - a[k]) * t) * (h < water ? 1 : light);
        data[i + 3] = 255;
      }
    }
    this.place();
  }

  // Marks where the camera is and what it looks at.
  place() {
    const { pen, view, canvas } = this;
    if (canvas.hidden || !view.size) return;
    pen.putImageData(this.picture, 0, 0);
    const k = SIDE / view.size, { target } = view.controls, eye = view.camera.position, { standing } = view;
    const at = (x, z) => [x * k, SIDE + z * k];
    const [tx, ty] = standing ? at(eye.x, eye.z) : at(target.x, target.z), [ex, ey] = at(eye.x, eye.z), dx = tx - ex, dy = ty - ey, far = Math.hypot(dx, dy);
    pen.lineWidth = 1.5;
    if (view.top && !standing) {
      const [w, h] = view.span().map((v) => v * k);
      for (const [style, grow] of [['#000a', 1], ['#fff', 0]]) {
        pen.strokeStyle = style;
        pen.strokeRect(tx - w / 2 - grow, ty - h / 2 - grow, w + 2 * grow, h + 2 * grow);
      }
      return;
    }
    const wide = Math.atan(Math.tan(view.camera.fov * Math.PI / 360) * view.camera.aspect), a = far > 0.5 ? Math.atan2(dy, dx) : -Math.PI / 2 - (standing ? standing.turn : view.controls.getAzimuthalAngle()), reach = Math.min(SIDE * 0.55, Math.max(far, 26));
    pen.beginPath();
    pen.moveTo(ex, ey);
    pen.arc(ex, ey, reach, a - wide, a + wide);
    pen.closePath();
    pen.fillStyle = '#fff3';
    pen.strokeStyle = '#fffc';
    pen.fill();
    pen.stroke();
    pen.beginPath();
    pen.arc(tx, ty, 3.5, 0, 7);
    pen.fillStyle = '#ffd84a';
    pen.strokeStyle = '#000b';
    pen.fill();
    pen.stroke();
  }
}
