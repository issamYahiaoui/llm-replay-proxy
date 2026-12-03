import { expect, test } from '@playwright/test';

// Spacing and alignment, measured with getBoundingClientRect: one left and one
// right edge per page, an 88px gap between sections, 12px from a heading to its
// intro, 24px from the intro to the content, and 16px insets inside blocks.
const pages = ['/', '/playground', '/no-such/page'];
const widths = [375, 768, 1440];

for (const path of pages) {
  for (const width of widths) {
    test(`${path} lines up at ${width}px`, async ({ page }) => {
      await page.setViewportSize({ width, height: 900 });
      await page.goto(path);
      if (path === '/playground') await expect(page.locator('#status')).toContainText('identical', { timeout: 15_000 });
      if (path === '/') await expect(page.locator('#numbers-table td.num').first()).toBeVisible();
      await page.evaluate(() => document.fonts.ready);
      const misses = await page.evaluate(() => {
        const out: string[] = [];
        const box = (el: Element) => el.getBoundingClientRect();
        const near = (a: number, b: number) => Math.abs(a - b) <= 0.5;
        const textBox = (el: Node) => {
          const range = document.createRange();
          range.selectNodeContents(el);
          const rects = [...range.getClientRects()].filter(r => r.width > 0);
          return { left: Math.min(...rects.map(r => r.left)), right: Math.max(...rects.map(r => r.right)) };
        };
        const main = document.querySelector('main.wrap')!;
        const style = getComputedStyle(main);
        const left = box(main).left + parseFloat(style.paddingLeft);
        const right = box(main).right - parseFloat(style.paddingRight);

        if (!near(textBox(document.querySelector('.brand')!).left, left)) out.push('brand is off the left edge');
        const theme = box(document.querySelector('header .theme')!);
        if (!near(theme.left + (theme.width - 20) / 2 + 20, right)) out.push('theme icon is off the right edge');
        const centre = theme.top + theme.height / 2;
        for (const a of document.querySelectorAll('header .brand, header nav a')) {
          const b = box(a);
          if (b.width && !near(b.top + b.height / 2, centre)) out.push(`header item ${a.textContent} is off the centre line`);
        }
        for (const el of document.querySelectorAll('main h1, main > section > .section-head > *, main > section > .block, main > section > .media')) {
          if (!near(box(el).left, left)) out.push(`${el.tagName} "${el.textContent?.slice(0, 20)}" is off the left edge`);
        }
        const sections = [...main.children].filter(el => box(el).height > 0);
        sections.forEach((el, i) => {
          if (i && el.tagName === 'SECTION' && !near(box(el).top - box(sections[i - 1]).bottom, 88)) out.push(`section ${i} is not 88px after the last`);
        });
        for (const head of document.querySelectorAll('main .section-head')) {
          const kids = [...head.children].filter(el => box(el).height > 0);
          kids.slice(1).forEach((el, i) => { if (!near(box(el).top - box(kids[i]).bottom, 12)) out.push('section head gap is not 12px'); });
          const next = head.nextElementSibling;
          if (next && !near(box(next).top - box(head).bottom, 24)) out.push('content is not 24px below its intro');
        }
        for (const block of document.querySelectorAll('.block')) {
          const b = box(block);
          if (!b.width) continue;
          const caption = block.querySelector('figcaption');
          const title = caption?.firstChild;
          if (title && !near(textBox(title).left - b.left - 1, 16)) out.push(`block caption is ${textBox(title).left - b.left - 1}px in`);
          const copy = block.querySelector('.copy');
          if (copy && !near(b.right - 1 - textBox(copy).right, 16)) out.push('Copy is not 16px in');
        }
        if (document.documentElement.scrollWidth > document.documentElement.clientWidth) out.push('page scrolls sideways');
        return out;
      });
      expect(misses).toEqual([]);
    });
  }
}
