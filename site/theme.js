// Dark by default for every visitor. ink.js wires the theme button and stores
// the choice; this runs in <head> so a saved light theme applies before paint.
(() => {
  try {
    if (localStorage.theme === 'light') document.documentElement.dataset.theme = 'light';
  } catch {
    // Storage is blocked: every page opens dark.
  }
})();
