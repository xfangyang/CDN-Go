import { createHash, X509Certificate } from 'node:crypto';
import { readFileSync } from 'node:fs';
import process from 'node:process';

import { defineConfig, devices } from '@playwright/test';

import base from './playwright.config';

const leaf = new X509Certificate(
  readFileSync(
    new URL(
      '.cache/review/M4-05-final/ui/master-tls/test-only-cert.pem',
      import.meta.url,
    ),
  ),
);
const spki = createHash('sha256')
  .update(leaf.publicKey.export({ format: 'der', type: 'spki' }))
  .digest('base64');

export default defineConfig({
  ...base,
  globalSetup: './e2e/m4-monitor-trust.ts',
  maxFailures: 1,
  outputDir: '.cache/review/M4-05-final/playwright-results',
  projects: [
    {
      name: 'm405-master',
      testMatch: process.env.CDN_M405_REUSE_STAGE
        ? '**/m4-monitor-reuse.spec.ts'
        : '**/m4-monitor.spec.ts',
      use: { ...devices['Desktop Chrome'], baseURL: 'https://localhost:7832/' },
    },
  ],
  use: {
    ...base.use,
    actionTimeout: 15_000,
    launchOptions: {
      args: [`--ignore-certificate-errors-spki-list=${spki}`],
    },
  },
  webServer: undefined,
});
