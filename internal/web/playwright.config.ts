// Copyright (C) 2026 Techdelight BV

import { defineConfig, devices } from '@playwright/test';

export default defineConfig({
  testDir: './e2e',
  fullyParallel: true,
  forbidOnly: !!process.env.CI,
  retries: process.env.CI ? 2 : 0,
  workers: 2,
  // THE TIMEOUT LIVES HERE, per test — not on the Go wrapper. A broken
  // test is killed after 30s and the suite CONTINUES; the wrapper's only
  // alarm is a generous stuck-process backstop (ci.yml). The first CI
  // runs had it inverted: a 120s whole-suite alarm killed the run mid-
  // flight, destroyed the report, and hid every failure's name.
  timeout: 30_000,
  // `list` names every test and its verdict in the raw CI log, so a
  // failure is diagnosable from the log alone; `html` carries the traces
  // and screenshots as the uploaded artifact.
  reporter: [['list'], ['html', { open: 'never' }]],
  use: {
    baseURL: process.env.DAEDALUS_TEST_URL,
    trace: 'on-first-retry',
    screenshot: 'only-on-failure',
  },
  projects: [
    {
      name: 'desktop-chromium',
      use: { ...devices['Desktop Chrome'], viewport: { width: 1280, height: 720 } },
    },
    {
      name: 'mobile-chrome',
      use: { ...devices['Pixel 5'] },
    },
  ],
});
