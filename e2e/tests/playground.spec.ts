import { expect, test } from '@playwright/test';

test.beforeEach(async ({ page }) => {
  await page.goto('/playground');
  await expect(page.locator('body[data-ready="true"]')).toBeAttached({ timeout: 15_000 });
});

test('the default example replays the stream chunk by chunk', async ({ page }) => {
  const status = page.locator('#status');
  await expect(status).toContainText('byte for byte identical to the tape', { timeout: 10_000 });
  await expect(status).toContainText('HTTP 200');
  await expect(page.locator('#chunks li')).toHaveCount(16);
  await expect(page.locator('#answer')).toHaveText(
    'Tape records the stream once and replays every chunk exactly as it arrived.',
  );
  await expect(page.locator('#tapes > details')).toHaveCount(3);
  // Each chunk is a shared block; the tapes are folding JSON trees with a copy button.
  await expect(page.locator('#chunks li > figure.block')).toHaveCount(16);
  await expect(page.locator('#tapes .block .tree')).toHaveCount(3);
  await expect(page.locator('#tapes .block .copy')).toHaveCount(3);
  await expect(page.locator('#report').locator('xpath=ancestor::figure[contains(@class,"block")]').locator('.copy')).toHaveText('Copy');
  await expect(page.getByText('recorded tapes')).toBeVisible();
});

test('an edited prompt misses with a diff against the nearest tape', async ({ page }) => {
  await expect(page.locator('#status')).toContainText('identical', { timeout: 10_000 });
  const body = page.locator('#body');
  await body.fill((await body.inputValue()).replace('What does Tape do?', 'Is Tape free?'));
  await body.press('Control+Enter');
  await expect(page.locator('#status')).toContainText('HTTP 404: no tape matches POST /v1/chat/completions');
  await expect(page.locator('#diff .t-del')).toContainText('"content": "What does Tape do?"');
  await expect(page.locator('#diff .t-add')).toContainText('"content": "Is Tape free?"');
  await expect(page.locator('#report')).toContainText('result: FAILED');
});

test('presets and invalid input work from the keyboard', async ({ page }) => {
  await expect(page.locator('#status')).toContainText('identical', { timeout: 10_000 });
  await page.getByRole('button', { name: 'Anthropic stream' }).focus();
  await page.keyboard.press('Enter');
  await expect(page.locator('#status')).toContainText('post-v1-messages', { timeout: 10_000 });
  await page.locator('#path').fill('v1/messages');
  await page.locator('#path').press('Enter');
  await expect(page.getByRole('alert')).toHaveText(/path must start with \//);
});
