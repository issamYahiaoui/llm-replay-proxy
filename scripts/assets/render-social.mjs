// Renders assets/social.png (1280x640) for the GitHub social preview.
// Usage: node scripts/assets/render-social.mjs
// Requires Playwright with Chromium available to Node's module resolution.
import { createRequire } from 'node:module';
import { fileURLToPath } from 'node:url';
import path from 'node:path';

const require = createRequire(import.meta.url);
const { chromium } = require('playwright');

const here = path.dirname(fileURLToPath(import.meta.url));
const out = path.resolve(here, '../../assets/social.png');

const ACCENT = '#E4572E';
const BG = '#0d1117';
const FG = '#e6edf3';
const FONT = '-apple-system, Segoe UI, Helvetica, Arial, sans-serif';

// Same cassette glyph as assets/logo-*.svg (24x24 grid).
const glyph = `
  <rect x="2" y="5" width="20" height="14" rx="2"/>
  <circle cx="8" cy="11" r="2"/>
  <circle cx="16" cy="11" r="2"/>
  <path d="M8 13h8"/>
  <path d="M6 19l1.5-3h9l1.5 3"/>`;

const svg = `
<svg xmlns="http://www.w3.org/2000/svg" width="1280" height="640" viewBox="0 0 1280 640">
  <rect width="1280" height="640" fill="${BG}"/>
  <g transform="translate(112 236) scale(9)" fill="none" stroke="${ACCENT}" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round">${glyph}
  </g>
  <g font-family="${FONT}">
    <text x="420" y="300" font-size="128" font-weight="700" letter-spacing="-1.5" fill="${FG}">Tape</text>
    <rect x="426" y="336" width="96" height="5" rx="2.5" fill="${ACCENT}"/>
    <text x="424" y="396" font-size="34" fill="${FG}">Record real LLM API traffic once,</text>
    <text x="424" y="442" font-size="34" fill="${FG}">replay it byte for byte in tests,</text>
    <text x="424" y="488" font-size="34" fill="${FG}">in any language.</text>
  </g>
</svg>`;

const html = `<!doctype html><html><head><meta charset="utf-8">
<style>html,body{margin:0;padding:0;background:${BG}}svg{display:block}</style>
</head><body>${svg}</body></html>`;

const browser = await chromium.launch();
try {
  const page = await browser.newPage({ viewport: { width: 1280, height: 640 }, deviceScaleFactor: 1 });
  await page.setContent(html, { waitUntil: 'load' });
  await page.screenshot({ path: out, clip: { x: 0, y: 0, width: 1280, height: 640 } });
  console.log(`wrote ${out}`);
} finally {
  await browser.close();
}
