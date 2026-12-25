// Reads OpenSim's Regions.ini: the regions in it, with their sizes.
export function regionsIn(text) {
  const out = [];
  let now = null;
  for (const raw of text.split(/\r?\n/)) {
    const line = raw.trim(), section = /^\[(.+)\]$/.exec(line);
    if (section) {
      out.push(now = { name: section[1].trim(), size: 256 });
      continue;
    }
    const set = /^([A-Za-z]+)\s*=\s*"?([^";]*)/.exec(line);
    if (!now || !set) continue;
    const value = set[2].trim(), number = parseInt(value, 10);
    if (/^SizeX$/i.test(set[1]) && number >= 256 && number <= 4096 && number % 256 === 0) now.size = number;
    if (/^Location$/i.test(set[1]) && /^\d+\s*,\s*\d+$/.test(value)) now.location = value.split(',').map(Number);
  }
  return out;
}
