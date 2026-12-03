import { defineConfig, devices } from '@playwright/test';

// BASE_URL points the tests at a deployed site (the post-deploy smoke test).
// Without it they run against site/dist, built by `make site`.
const live = process.env.BASE_URL;

export default defineConfig({
  testDir: './tests',
  timeout: 30_000,
  retries: live ? 2 : 0,
  reporter: 'list',
  use: { baseURL: live ?? 'http://127.0.0.1:4173', trace: 'off' },
  projects: [
    { name: 'desktop', use: { ...devices['Desktop Chrome'] } },
    { name: 'phone', use: { ...devices['Pixel 7'] } },
  ],
  webServer: live
    ? undefined
    : { command: 'node serve.mjs', url: 'http://127.0.0.1:4173/playground', reuseExistingServer: !process.env.CI },
});
