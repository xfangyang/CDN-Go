import { defineConfig, devices } from '@playwright/test';

import base from './playwright.config';

export default defineConfig({
  ...base,
  globalSetup: './e2e/m4-lines-trust.ts',
  outputDir: '.cache/review/M4-03-final/playwright-results',
  projects: [
    {
      name: 'master-auth',
      testMatch: '**/m4-lines.spec.ts',
      use: { ...devices['Desktop Chrome'], baseURL: 'https://localhost:7812/' },
    },
  ],
  use: { ...base.use, actionTimeout: 15_000 },
  webServer: undefined,
});
