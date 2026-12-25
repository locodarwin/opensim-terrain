// Asks for new terrain while settings are being changed: a rough version at
// once, then the full one when the settings stop moving.

const PREVIEW_SIDE = 512; // heights along a side of a rough version

export class Asker {
  // ask(step) asks with the latest settings, and settles when they are shown
  // or have been overtaken.
  constructor(ask) { this.ask = ask; }

  changed(size) {
    this.stop();
    const quick = 2 ** Math.ceil(Math.log2(Math.max(1, size / PREVIEW_SIDE)));
    this.show(quick);
    if (quick > 1) this.settle = setTimeout(() => this.ask(1), 350);
  }

  // One request at a time: while a setting is dragged, the latest value is
  // asked for when the one before has arrived.
  async show(step) {
    this.again = step;
    if (this.asking) return;
    this.asking = true;
    while (this.again) {
      const now = this.again;
      this.again = false;
      await this.ask(now);
    }
    this.asking = false;
  }

  stop() {
    clearTimeout(this.settle);
    this.again = false;
  }
}
