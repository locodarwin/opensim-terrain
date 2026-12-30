// Saves files to the person's computer.

import * as api from './api.js';
import { chooseFile, fillFile, inApp } from './desktop.js';

// Only some browsers let a page ask where a file goes, and only over https or
// on the machine itself. Elsewhere the browser puts it where it always does. The
// desktop app has a dialog of its own.
export const asks = inApp || 'showSaveFilePicker' in window;

function link(href, name) {
  const a = document.createElement('a');
  Object.assign(a, { href, download: name });
  document.body.append(a);
  a.click();
  a.remove();
}

// Saves what is at an address, or a Blob, after asking where. from() gives it
// once the file can be made: the question comes first, because browsers only
// allow it right after a click. begun() hears that there is an answer. Gives the
// name that was chosen, or nothing if the browser decides by itself.
export async function saveFile(name, from, begun) {
  if (inApp) {
    const kept = await chooseFile(name);
    if (kept === null) throw new DOMException('No file was chosen.', 'AbortError');
    begun();
    await fillFile(await from());
    return kept;
  }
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
    const what = await from(), url = what instanceof Blob ? URL.createObjectURL(what) : what;
    link(url, name);
    if (url !== what) setTimeout(() => URL.revokeObjectURL(url), 60_000);
    return undefined;
  }
  begun();
  try {
    const what = await from(), body = what instanceof Blob ? what.stream() : (await api.fetchFile(what)).body;
    await body.pipeTo(await file.createWritable());
  } catch (err) {
    // The browser has made an empty file by now. Don't leave that behind.
    if (!(await file.getFile().catch(() => null))?.size) await file.remove?.().catch(() => {});
    throw err;
  }
  return file.name;
}
