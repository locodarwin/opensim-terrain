// The line that says what the mouse does.

let said = 'Drag to turn, right-drag to pan, scroll to zoom', above = false;

// Says what the mouse does now. It is worded for the 3D view: from straight
// above the camera can't turn, so dragging moves the map instead.
export function help(text = said, top = above) {
  said = text;
  above = top;
  document.getElementById('help').textContent = matchMedia('(pointer: coarse)').matches ? fingers(text, top) : top
    ? text.replace('Drag to turn, right-drag to pan', 'Drag to pan').replace(/right-drag to turn(, middle-drag to pan)?/, 'right-drag to pan') : text;
}

// The same for fingers.
function fingers(text, top) {
  const [first] = text.split(/, (?:right|middle)-drag/);
  if (/^Drag to turn/.test(first)) return top ? 'Drag to move, two fingers to zoom' : 'Drag to turn, two fingers to move and zoom';
  return `${first.replace(/^Click/, 'Tap')}, two fingers to move and zoom`;
}
