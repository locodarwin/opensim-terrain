// Fingers. One finger does what the left mouse button does; two move and zoom
// the view, whatever tool is on.

export class Touch {
  // This has to be made before the tools, to hear about fingers first.
  constructor(view) {
    this.view = view;
    this.fingers = new Map(); // the ones on the canvas, by id
    const canvas = view.renderer.domElement, frame = canvas.parentElement;
    frame.addEventListener('pointerdown', (e) => {
      if (e.pointerType !== 'touch' || e.target !== canvas) return;
      this.fingers.set(e.pointerId, e);
      if (this.fingers.size !== 2 || view.hands || !view.sculpting) return;
      // A tool has begun something with the first finger. Drop that, and give
      // both fingers to the camera.
      const [first] = this.fingers.values();
      canvas.dispatchEvent(new PointerEvent('pointercancel', first));
      view.hands = true;
      this.lent = true;
      view.controls.enabled = true;
      canvas.dispatchEvent(new PointerEvent('pointerdown', { pointerId: first.pointerId, pointerType: 'touch', clientX: first.clientX, clientY: first.clientY, bubbles: false }));
    }, true);
    frame.addEventListener('pointermove', (e) => { if (this.fingers.has(e.pointerId)) this.fingers.set(e.pointerId, e); }, true);
    for (const type of ['pointerup', 'pointercancel']) {
      addEventListener(type, (e) => {
        if (!e.isTrusted || !this.fingers.delete(e.pointerId) || this.fingers.size || !this.lent) return;
        this.lent = view.hands = false;
      });
    }
  }
}
