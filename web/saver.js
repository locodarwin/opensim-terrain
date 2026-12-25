// Sends changes to the server one at a time, in order, and tries again for as
// long as the server can't be reached.

export class Saver {
  // show(state, message) hears 'saving', 'saved' and 'failed'.
  constructor(show) {
    this.show = show;
    this.waiting = 0;
    this.last = Promise.resolve();
    this.stuck = null; // why nothing more can be saved, if so
  }

  get busy() { return this.waiting > 0; }

  // Runs job after everything before it and gives its result.
  run(job) {
    if (this.stuck) return Promise.reject(this.stuck);
    this.waiting++;
    this.show('saving');
    const result = this.last.then(async () => {
      if (this.stuck) throw this.stuck;
      for (let wait = 1; ; wait = Math.min(wait * 2, 15)) {
        try {
          return await job();
        } catch (err) {
          if (err.status !== 0 && err.status !== 502 && err.status !== 503) throw err;
          this.show('failed', 'Not saved. The server is not answering; trying again…');
          await new Promise((done) => setTimeout(done, wait * 1000));
          this.show('saving');
        }
      }
    });
    this.last = result.then(() => {
      if (--this.waiting === 0) this.show('saved');
    }, (err) => {
      this.waiting--;
      if (err.status === 409) this.stuck = err;
      this.show('failed', err.message);
    });
    return result;
  }

  // Waits for everything so far.
  idle() { return this.last; }

  reset() {
    this.stuck = null;
  }
}
