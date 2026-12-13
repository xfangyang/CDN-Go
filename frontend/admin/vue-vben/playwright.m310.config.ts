import process from 'node:process';

import { defineConfig, devices } from '@playwright/test';

import base from './playwright.config';

// M3-10 install page review. It needs the dedicated fixture started by
// `python3 scripts/tests/m310_install_page_runtime.py serve` (§ M3-10 dataset),
// so it is not part of the default gate's shared master.
export default defineConfig({
  ...base,
  projects: [
    {
      name: 'm310-install',
      testMatch: '**/m3-node-install.spec.ts',
      use: {
        ...devices['Desktop Chrome'],
        baseURL: process.env.E2E_BASE_URL || 'https://localhost:7796/',
      },
    },
  ],
});
