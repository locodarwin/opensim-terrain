// Saves files to the person's computer.

import * as api from './api.js';

// Only some browsers let a page ask where a file goes, and only over https or
// on the machine itself. Elsewhere the browser puts it where it always does.
export const asks = 'showSaveFilePicker' in window;

function link(href, name) {
  const a = document.createElement('a');
  Object.assign(a, { href, download: name });
  document.body.append(a);
  a.click();
  a.remove();
}

// Saves what is at an address, after asking where. from() gives the address
// once the file can be made: the question comes first, because browsers only
// allow it right after a click. begun() hears that there is an answer. Gives the
// name that was chosen, or nothing if the browser decides by itself.
export async function saveFile(name, from, begun) {
  let file;
  if (asks) {
    const kind = name.slice(name.lastIndexOf('.'));
    try {
      file = await window.showSaveFilePicker({ id: 'opensim-terrain', suggestedName: name, types: [{ accept: { 'application/octet-stream': [kind] } }] });
    } catch (err) {
      if (err.name !== 'SecurityError') throw err; // not allowed here, inside a frame for one
    }
  }
  if (!file) {
    link(await from(), name);
    return undefined;
  }
  begun();
  try {
    const { body } = await api.fetchFile(await from());
    await body.pipeTo(await file.createWritable());
  } catch (err) {
    // The browser has made an empty file by now. Don't leave that behind.
    if (!(await file.getFile().catch(() => null))?.size) await file.remove?.().catch(() => {});
    throw err;
  }
  return file.name;
}
