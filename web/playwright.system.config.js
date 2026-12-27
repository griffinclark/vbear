import { defineConfig } from '@playwright/test';

export default defineConfig({
  testDir: './tests/system',
  workers: 1,
  timeout: 180_000,
  expect: { timeout: 10_000 },
  reporter: 'list',
  use: {
    channel: process.env.VBEAR_TEST_CHROME_CHANNEL || (process.platform === 'darwin' ? 'chrome' : undefined),
    viewport: { width: 1440, height: 960 },
    colorScheme: 'light', reducedMotion: 'reduce',
  },
});
