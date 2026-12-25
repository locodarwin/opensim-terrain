// Runs before the page is drawn, so that it doesn't start in the wrong colours
// or with the panel where it isn't wanted.
(() => {
  const read = (key) => { try { return localStorage.getItem(key); } catch { return null; } };
  const theme = read('terrain-theme'), root = document.documentElement;
  if (theme === 'light' || theme === 'dark') root.style.colorScheme = theme;
  root.classList.toggle('folded', matchMedia('(max-width: 760px)').matches || read('terrain-folded') === 'true');
})();
