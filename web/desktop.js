// The desktop app's own abilities, for a page in its window. They are in
// desktop/src/main.rs.

const invoke = window.__TAURI__?.core.invoke;

export const inApp = Boolean(invoke);

// The app gives its errors as text.
const ask = (command, args) => invoke(command, args).catch((err) => { throw err instanceof Error ? err : new Error(err); });

// Asks where a file goes. Gives the name that was chosen, or null.
export const chooseFile = (name) => ask('choose_file', { name });

// Puts what is at an address, or a Blob, in the file that was chosen.
export async function fillFile(from) {
  if (typeof from === 'string') return ask('fill_from', { address: new URL(from, location.href).href });
  const data = await new Promise((done, failed) => {
    const reader = new FileReader();
    reader.onload = () => done(reader.result);
    reader.onerror = () => failed(reader.error);
    reader.readAsDataURL(from);
  });
  return ask('fill_with', { data: data.slice(data.indexOf(',') + 1) });
}

// Has the window wait for done() before it closes.
export function beforeClosing(done) {
  window.terrainClosing = () => done().finally(() => invoke('close_window'));
}
