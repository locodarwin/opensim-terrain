// Runs before the page is drawn, so that it doesn't start in the wrong colours
// or with the panel in the way or at another width than it was given.
(() => {
  const read = (key) => { try { return localStorage.getItem(key); } catch { return null; } };
  const theme = read('terrain-theme'), root = document.documentElement;
  if (theme === 'light' || theme === 'dark') root.style.colorScheme = theme;
  const side = Number(read('terrain-side'));
  if (side > 0) root.style.setProperty('--side', `${side}px`);
  root.classList.toggle('folded', matchMedia('(max-width: 760px)').matches || read('terrain-folded') === 'true');
})();
