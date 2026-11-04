import { createHash, X509Certificate } from 'node:crypto';
import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import process from 'node:process';

import { defineConfig, devices } from '@playwright/test';

import { m406Final } from './e2e/m4-l2-paths';
import base from './playwright.config';

const leaf = new X509Certificate(
  readFileSync(join(m406Final, 'ui/master-tls/test-only-cert.pem')),
);
const spki = createHash('sha256')
  .update(leaf.publicKey.export({ format: 'der', type: 'spki' }))
  .digest('base64');

export default defineConfig({
  ...base,
  fullyParallel: false,
  globalSetup: './e2e/m4-l2-trust.ts',
  maxFailures: 1,
  outputDir: join(m406Final, 'playwright-results'),
  projects: [
    {
      name: 'm406-master',
      testMatch: process.env.CDN_M406_REUSE_STAGE
        ? '**/m4-l2-reuse.spec.ts'
        : '**/m4-l2.spec.ts',
      use: {
        ...devices['Desktop Chrome'],
        baseURL: 'https://localhost:7852/',
        viewport: { height: 1100, width: 1600 },
      },
    },
  ],
  use: {
    ...base.use,
    actionTimeout: 15_000,
    launchOptions: { args: [`--ignore-certificate-errors-spki-list=${spki}`] },
    screenshot: 'off',
    trace: 'off',
    video: 'off',
  },
  webServer: undefined,
  workers: 1,
});
