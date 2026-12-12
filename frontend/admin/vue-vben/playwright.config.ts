import { defineConfig, devices } from '@playwright/test';

const adminURL = process.env.E2E_BASE_URL || 'http://127.0.0.1:15666/admin/';
const userURL = 'http://127.0.0.1:15667/';
const licenseURL = 'http://127.0.0.1:15668/';
const adminTests = [
  '**/m0-02-baseline.spec.ts',
  '**/m0-03-authorization.spec.ts',
  '**/m0-04-contract.spec.ts',
  '**/m0-r1-permissions.spec.ts',
];

export default defineConfig({
  expect: { timeout: 15_000 },
  forbidOnly: true,
  fullyParallel: false,
  globalSetup: './e2e/trusted-master.ts',
  outputDir: '.cache/m0-02/results',
  projects: [
    {
      name: 'master-auth',
      testMatch: [
        '**/m2-auth.spec.ts',
        '**/m2-customers.spec.ts',
        '**/m2-permissions.spec.ts',
        '**/m2-system.spec.ts',
        '**/m2-tasks.spec.ts',
        '**/m2-license.spec.ts',
        '**/m2-portals.spec.ts',
        '**/m2-security.spec.ts',
        '**/m3-nodes.spec.ts',
        '**/m3-node-install.spec.ts',
        '**/m3-agent.spec.ts',
        '**/m3-publish.spec.ts',
        '**/m3-node-lifecycle.spec.ts',
        '**/m3-node-upgrade.spec.ts',
        '**/m3-scoped-settings.spec.ts',
        '**/m3-node-monitor.spec.ts',
        '**/m4-dns.spec.ts',
        '**/m5-package-catalog.spec.ts',
        '**/m5-user-package.spec.ts',
        '**/m5-package-entitlements.spec.ts',
        '**/m5-marketing.spec.ts',
        '**/m5-finance.spec.ts',
        '**/m5-package-purchase.spec.ts',
        '**/m5-user-finance.spec.ts',
        '**/m5-user-packages.spec.ts',
        '**/m5-package-usage.spec.ts',
        '**/m5-package-delete.spec.ts',
        '**/m5-package-change.spec.ts',
        '**/m5-package-switch.spec.ts',
      ],
      use: {
        ...devices['Desktop Chrome'],
        baseURL: 'https://localhost:7794/',
      },
    },
    {
      name: 'license-seller',
      testMatch: [
        '**/m1-license-auth.spec.ts',
        '**/m1-license-admin.spec.ts',
        '**/m1-license-store.spec.ts',
        '**/m1-license-download.spec.ts',
        '**/m1-license-pages.spec.ts',
        '**/m1-license-sessions.spec.ts',
      ],
      use: {
        ...devices['Desktop Chrome'],
        baseURL: 'https://127.0.0.1:7790/',
        // Keep browser download authorization separate from the real master's loopback binding.
        // Only this isolated fixture trusts loopback proxy headers; individual source-IP cases override it.
        extraHTTPHeaders: { 'X-Forwarded-For': '192.0.2.201' },
      },
    },
    {
      name: 'admin',
      testMatch: [...adminTests, '**/m0-07-namespaces.spec.ts'],
      use: { ...devices['Desktop Chrome'], baseURL: adminURL },
    },
    {
      name: 'user',
      testMatch: '**/m0-07-portals.spec.ts',
      use: { ...devices['Desktop Chrome'], baseURL: userURL },
    },
    {
      name: 'license',
      testMatch: '**/m0-07-portals.spec.ts',
      use: { ...devices['Desktop Chrome'], baseURL: licenseURL },
    },
    {
      name: 'embedded-admin',
      testMatch: [...adminTests, '**/m0-08-notification-rule.spec.ts'],
      use: {
        ...devices['Desktop Chrome'],
        baseURL: 'https://localhost:7788/admin/',
      },
    },
    {
      name: 'embedded-portals',
      testMatch: '**/m0-08-embedded.spec.ts',
      use: {
        ...devices['Desktop Chrome'],
        baseURL: 'https://localhost:7788/',
      },
    },
  ],
  reporter: 'list',
  retries: 0,
  testDir: './e2e',
  timeout: 60_000,
  use: {
    // Pin only the disposable M2-08 fixture leaf; general TLS verification stays enabled.
    launchOptions: {
      args: [
        '--ignore-certificate-errors-spki-list=h2xDEZQ0EiVulmTfHANSLfxvt4UO0MjZKBH0aGclo8Y=',
        '--host-resolver-rules=MAP *.cdn.test 127.0.0.1',
      ],
    },
    // Override system PAC/proxies for this entirely local fixture, including .test DNS mapping.
    proxy: {
      bypass: 'localhost,127.0.0.1,[::1],.cdn.test',
      server: 'http://127.0.0.1:9',
    },
    screenshot: 'off',
    trace: 'off',
    video: 'off',
  },
  webServer: {
    command: '../../../scripts/e2e/start.sh',
    gracefulShutdown: { signal: 'SIGTERM', timeout: 10_000 },
    reuseExistingServer: process.env.E2E_REUSE_SERVER === '1',
    timeout: 600_000,
    url: adminURL,
  },
  workers: 1,
});
