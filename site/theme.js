// Dark by default for every visitor. The theme button switches to light by
// setting data-theme="light" on <html>, and the choice is remembered.
(() => {
  'use strict';
  const root = document.documentElement;
  const key = 'tape-theme';
  const saved = () => { try { return localStorage.getItem(key); } catch { return null; } };
  const save = v => { try { localStorage.setItem(key, v); } catch { /* storage blocked: the choice lasts for this page only */ } };
  if (saved() === 'light') root.dataset.theme = 'light';
  const label = button => {
    const next = root.dataset.theme === 'light' ? 'dark' : 'light';
    button.textContent = next === 'light' ? 'Light' : 'Dark';
    button.setAttribute('aria-label', `Switch to ${next} theme`);
  };
  document.addEventListener('DOMContentLoaded', () => {
    const button = document.getElementById('theme');
    if (!button) return;
    label(button);
    button.addEventListener('click', () => {
      if (root.dataset.theme === 'light') { delete root.dataset.theme; save('dark'); } else { root.dataset.theme = 'light'; save('light'); }
      label(button);
    });
  });
})();
