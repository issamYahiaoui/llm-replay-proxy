import { expect, test, type Page } from '@playwright/test';

const pages = [
  { name: 'home', path: '/' },
  { name: 'playground', path: '/playground' },
  { name: '404', path: '/no-such/page' },
];

// Every colour a page paints, read from computed styles: text, fills,
// gradients, borders, outlines and decorations.
async function paintedColours(page: Page): Promise<string[]> {
  return page.evaluate(() => {
    const props = [
      'color', 'background-color', 'background-image', 'border-top-color', 'border-right-color',
      'border-bottom-color', 'border-left-color', 'outline-color', 'text-decoration-color',
      'box-shadow', 'caret-color', 'fill', 'stroke',
    ];
    const found = new Set<string>();
    const elements = [document.documentElement, ...Array.from(document.querySelectorAll('*'))];
    for (const el of elements) {
      for (const pseudo of [null, '::before', '::after']) {
        const style = getComputedStyle(el, pseudo);
        for (const prop of props) {
          for (const m of style.getPropertyValue(prop).matchAll(/rgba?\([^)]*\)/g)) found.add(m[0]);
        }
      }
    }
    return [...found];
  });
}

// The design system's one accent (violet: primary button, current nav item, focus ring) is the only hue allowed.
const ACCENT = new Set(['167,139,250', '196,181,253', '109,40,217', '91,33,182']);

const hasHue = (colour: string) => {
  const [r, g, b] = colour.replace(/^rgba?\(|\)$/g, '').split(/[ ,/]+/).map(Number);
  return !(r === g && g === b) && !ACCENT.has(`${r},${g},${b}`);
};

for (const { name, path } of pages) {
  test.describe(`${name} page design`, () => {
    test('is dark by default and paints no colour with a hue', async ({ page }) => {
      await page.goto(path);
      await expect(page.locator('html')).not.toHaveAttribute('data-theme', /.*/);
      await expect(page.locator('body')).toHaveCSS('background-color', 'rgb(10, 10, 10)');
      if (name === 'playground') {
        await expect(page.locator('#status')).toContainText('identical', { timeout: 15_000 });
      }
      expect((await paintedColours(page)).filter(hasHue)).toEqual([]);
    });

    test('has the shared header, fonts and no horizontal scroll', async ({ page }) => {
      await page.setViewportSize({ width: 375, height: 800 });
      await page.goto(path);
      const header = page.locator('header.top');
      await expect(header.locator('.brand')).toHaveText('Tape');
      await expect(header.getByRole('link', { name: 'GitHub' })).toBeVisible();
      await expect(header.getByRole('link', { name: 'All projects' }))
        .toHaveAttribute('href', 'https://agent-stack.mr-issam-yahiaoui.workers.dev');
      // The theme switch is an icon with a label and no text, last in the header.
      const theme = header.getByRole('button', { name: 'Light theme' });
      await expect(theme).toBeVisible();
      await expect(theme).toHaveText('');
      await expect(theme).toHaveAttribute('aria-pressed', 'false');
      expect(await header.locator('.wrap > *').last().evaluate(el => el.classList.contains('theme'))).toBe(true);
      const order = await header.locator('nav a[data-keep]').allTextContents();
      expect(order).toEqual(['All projects', 'GitHub']);
      await expect(page.locator('h1')).toHaveCSS('font-family', /^Outfit/);
      await expect(page.locator('body')).toHaveCSS('font-family', /^"DM Sans"/);
      expect(await page.evaluate(() => document.fonts.check('16px "DM Sans"'))).toBe(true);
      const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
      expect(overflow).toBeLessThanOrEqual(0);
    });
  });
}

test('the theme button switches to light, is remembered, and stays without hue', async ({ page }) => {
  await page.goto('/');
  const icon = () => page.locator('header .theme').evaluate(el => getComputedStyle(el, '::before').maskImage);
  const sun = await icon();
  await page.getByRole('button', { name: 'Light theme' }).click();
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'light');
  await expect(page.getByRole('button', { name: 'Light theme' })).toHaveAttribute('aria-pressed', 'true');
  expect(await icon()).not.toBe(sun);
  await expect(page.locator('body')).toHaveCSS('background-color', 'rgb(255, 255, 255)');
  await page.goto('/playground');
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'light');
  await expect(page.locator('#status')).toContainText('identical', { timeout: 15_000 });
  expect((await paintedColours(page)).filter(hasHue)).toEqual([]);
  await page.getByRole('button', { name: 'Light theme' }).click();
  await page.reload();
  await expect(page.locator('html')).not.toHaveAttribute('data-theme', 'light');
  await expect(page.locator('body')).toHaveCSS('background-color', 'rgb(10, 10, 10)');
});

test('a miss and an input error are shown with a shape and a word', async ({ page }) => {
  await page.goto('/playground');
  await expect(page.locator('#status.state.ok')).toContainText('identical', { timeout: 15_000 });
  await page.getByRole('button', { name: 'Changed prompt: miss with diff' }).click();
  await expect(page.locator('#status.state.fail')).toContainText('no tape matches');
  expect((await paintedColours(page)).filter(hasHue)).toEqual([]);
});

test('a hit hides the diff and a miss hides the answer', async ({ page }) => {
  await page.goto('/playground');
  await expect(page.locator('#status')).toContainText('identical', { timeout: 15_000 });
  await expect(page.locator('#diff-wrap')).toBeHidden();
  await expect(page.locator('#error')).toBeHidden();
  await page.getByRole('button', { name: 'Changed prompt: miss with diff' }).click();
  await expect(page.locator('#diff-wrap')).toBeVisible();
  await expect(page.locator('#answer-wrap')).toBeHidden();
});
