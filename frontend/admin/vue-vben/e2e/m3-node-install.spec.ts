import type { Page } from '@playwright/test';

import { createHash } from 'node:crypto';
import { readFile, writeFile } from 'node:fs/promises';
import process from 'node:process';

import { expect, test } from '@playwright/test';

import { login } from './m2-helpers';

test.use({
  baseURL: process.env.E2E_BASE_URL || 'https://localhost:7796/',
  screenshot: 'off',
  trace: 'off',
  video: 'off',
});
const catalogPath = '/api/admin/v1/node-releases';
const issuePath = '/api/admin/v1/install-tokens';
const retained = new URL(
  '../.cache/review/M3-10-install-page-final/intent.json',
  import.meta.url,
);

async function open(page: Page) {
  const session = await login(page, 'admin', 'admin');
  const headers = { Authorization: `Bearer ${session.access_token}` };
  const checked = await page.request.post(
    '/api/admin/v1/license-runtime/check',
    { data: {}, headers },
  );
  expect(checked.status()).toBe(200);
  await page.goto('/admin/#/cdn/nodes');
  return headers;
}
async function choose(page: Page, headers: Record<string, string>) {
  const regions = await page.request.get('/api/admin/v1/areas', { headers });
  expect(regions.status()).toBe(200);
  const regionData = await regions.json();
  const area = regionData.items.find(
    (item: { enabled: boolean }) => item.enabled,
  );
  expect(Boolean(area)).toBe(true);
  const available = await page.request.get(catalogPath, { headers });
  expect(available.status()).toBe(200);
  const catalog = await available.json();
  const release = catalog.items[0];
  await page.locator('[data-testid="install-area"].ant-select').click();
  await page.getByTitle(area.name, { exact: true }).click();
  await page.getByTestId('install-release').click();
  await page
    .getByTitle(`${release.version} (${release.channel})`, { exact: true })
    .click();
  return { area, catalog, release };
}
async function issue(page: Page) {
  const pending = page.waitForResponse(
    (r) =>
      new URL(r.url()).pathname === issuePath &&
      r.request().method() === 'POST',
  );
  await page
    .getByRole('dialog')
    .getByRole('button', { exact: true, name: '签发安装令牌' })
    .click();
  return pending;
}
async function close(page: Page) {
  await page
    .getByRole('dialog')
    .last()
    .getByRole('button', { name: /取\s*消/ })
    .click();
}

test('M3-10 U-038 complete command, actual bootstrap and one-time intent do not allocate a node', async ({
  page,
}) => {
  await page.addInitScript(() => {
    Object.defineProperty(navigator, 'clipboard', {
      value: {
        writeText: async (value: string) => {
          Object.assign(window, {
            m310Copy: {
              command: value.startsWith('bash -c '),
              length: value.length,
            },
          });
        },
      },
    });
  });
  const headers = await open(page);
  const before = await page.request.get('/api/admin/v1/nodes', { headers });
  const beforeData = await before.json();
  const count = beforeData.total;
  const pending = page.waitForResponse(
    (r) => new URL(r.url()).pathname === catalogPath,
  );
  await page.getByTestId('node-install').click();
  const available = await pending;
  expect(available.headers()['cache-control']).toBe('no-store');
  const { area, release } = await choose(page, headers);
  await expect(page.getByTestId('installation-ready')).toBeVisible();
  const response = await issue(page);
  expect(response.status()).toBe(200);
  expect(response.headers()['cache-control']).toBe('no-store');
  const issued = await response.json();
  expect(issued.installationReady).toBe(true);
  expect(issued.data.areaId).toBe(area.id);
  expect(issued.data.releaseVersion).toBe(release.version);
  const command = await page.getByTestId('install-command').inputValue();
  expect(command.startsWith('bash -c ')).toBe(true);
  expect(command.includes(issued.token)).toBe(false);
  expect(command).toContain('read -r -s');
  expect(command).toContain('CDN_AGENT_INSTALL_TOKEN');
  expect(command).toContain('--cacert');
  expect(command).not.toContain('--insecure');
  await page.getByTestId('install-copy-command').click();
  expect(
    await page.evaluate(
      () => (window as unknown as { m310Copy: object }).m310Copy,
    ),
  ).toEqual({ command: true, length: command.length });
  await page.getByTestId('install-copy-token').click();
  expect(
    await page.evaluate(
      () => (window as unknown as { m310Copy: object }).m310Copy,
    ),
  ).toEqual({ command: false, length: issued.token.length });
  const script = await page.request.get(
    `${issued.bootstrap.masterUrl}/agent/install.sh`,
  );
  expect(script.status()).toBe(200);
  const digest = createHash('sha256')
    .update(await script.body())
    .digest('hex');
  expect(digest).toBe(issued.bootstrap.installerSha256);
  const detail = await page.request.get(`${issuePath}/${issued.data.id}`, {
    headers,
  });
  expect(detail.status()).toBe(200);
  const detailText = await detail.text();
  expect(detailText.includes(issued.token)).toBe(false);
  const after = await page.request.get('/api/admin/v1/nodes', { headers });
  const afterData = await after.json();
  expect(afterData.total).toBe(count);
  await close(page);
  await expect(page.getByTestId('install-token')).toHaveCount(0);
  await expect(page.getByTestId('install-command')).toHaveCount(0);
  expect(
    await page.evaluate(
      (token) => JSON.stringify([localStorage, sessionStorage]).includes(token),
      issued.token,
    ),
  ).toBe(false);
  await page.getByTestId('node-install').click();
  await expect(page.getByTestId('install-token')).toHaveCount(0);
  await expect(page.getByTestId('install-command')).toHaveCount(0);
  await close(page);
  await page.getByTestId('token-history').click();
  const historyText = await page
    .getByTestId('install-token-history')
    .textContent();
  expect(historyText?.includes(issued.token)).toBe(false);
  await writeFile(
    retained,
    JSON.stringify({
      areaId: area.id,
      bootstrap: issued.bootstrap,
      id: issued.data.id,
      nodeCount: count,
      releaseVersion: release.version,
    }),
    { mode: 0o600 },
  );
});

test('M3-10 installation loading, empty, unready and timeout retry remain distinct', async ({
  page,
}) => {
  const headers = await open(page);
  let release = () => {};
  const hold = new Promise<void>((resolve) => {
    release = resolve;
  });
  await page.route(
    `**${catalogPath}`,
    async (route) => {
      await hold;
      await route.continue();
    },
    { times: 1 },
  );
  await page.getByTestId('node-install').click();
  await expect(page.getByTestId('install-loading')).toBeVisible();
  release();
  await expect(page.getByTestId('installation-ready')).toBeVisible();
  await close(page);
  await page.route(`**${catalogPath}`, (route) => route.abort('timedout'));
  await page.getByTestId('node-install').click();
  await expect(page.getByTestId('install-error')).toBeVisible();
  await expect(page.getByTestId('install-command')).toHaveCount(0);
  await page.unroute(`**${catalogPath}`);
  await page
    .getByTestId('install-error')
    .getByRole('button', { name: /重\s*试/ })
    .click();
  await expect(page.getByTestId('installation-ready')).toBeVisible();
  await close(page);
  const available = await page.request.get(catalogPath, { headers });
  const catalog = await available.json();
  await page.route(`**${catalogPath}`, (route) =>
    route.fulfill({
      json: {
        ...catalog,
        bootstrap: null,
        installationReady: false,
        reason: 'NODE_RELEASES_EMPTY',
        items: [],
      },
    }),
  );
  await page.getByTestId('node-install').click();
  await expect(page.getByTestId('install-no-releases')).toBeVisible();
  await expect(
    page
      .getByRole('dialog')
      .getByRole('button', { exact: true, name: '签发安装令牌' }),
  ).toHaveCount(0);
  await close(page);
  await page.unroute(`**${catalogPath}`);
  await page.route(`**${catalogPath}`, (route) =>
    route.fulfill({
      json: {
        ...catalog,
        bootstrap: null,
        installationReady: false,
        reason: 'INSTALLATION_COMMUNICATION_UNCONFIGURED',
      },
    }),
  );
  await page.getByTestId('node-install').click();
  await expect(page.getByTestId('installation-not-ready')).toContainText(
    'CDN_MASTER_COMMUNICATION_PUBLIC_URL',
  );
  await expect(page.getByTestId('install-command')).toHaveCount(0);
});

test('M3-10 expired and late one-time responses cannot leak into a reopened drawer', async ({
  page,
}) => {
  const headers = await open(page);
  const available = await page.request.get(catalogPath, { headers });
  const catalog = await available.json();
  const release = catalog.items[0];
  const response = () => ({
    bootstrap: catalog.bootstrap,
    data: {
      areaId: '1',
      expiresAt: new Date(Date.now() + 2500).toISOString(),
      files: release.files,
      id: '9310010',
      releaseVersion: release.version,
    },
    installationReady: true,
    token: 'TEST_ONLY_M310_EXPIRING_TOKEN',
  });
  await page.route(`**${issuePath}`, (route) =>
    route.fulfill({ json: response() }),
  );
  await page.getByTestId('node-install').click();
  await choose(page, headers);
  const issuedResponse = await issue(page);
  expect(issuedResponse.status()).toBe(200);
  await expect(page.getByTestId('install-command')).toBeVisible();
  await expect(page.getByTestId('install-expired')).toBeVisible({
    timeout: 8000,
  });
  await expect(page.getByTestId('install-token')).toHaveCount(0);
  await expect(page.getByTestId('install-command')).toHaveCount(0);
  await close(page);
  await page.unroute(`**${issuePath}`);
  let deliver = () => {};
  const held = new Promise<void>((resolve) => {
    deliver = resolve;
  });
  await page.route(`**${issuePath}`, async (route) => {
    await held;
    await route.fulfill({ json: response() });
  });
  await page.getByTestId('node-install').click();
  await choose(page, headers);
  const requested = page.waitForRequest(
    (r) => new URL(r.url()).pathname === issuePath && r.method() === 'POST',
  );
  await page
    .getByRole('dialog')
    .getByRole('button', { exact: true, name: '签发安装令牌' })
    .click();
  await requested;
  await close(page);
  await page.getByTestId('node-install').click();
  deliver();
  await expect(page.getByTestId('installation-ready')).toBeVisible();
  await expect(page.getByTestId('install-token')).toHaveCount(0);
  await expect(page.getByTestId('install-command')).toHaveCount(0);
});

test('M3-10 retained page dataset reuses the same intent, trust and node count', async ({
  page,
}) => {
  const saved = JSON.parse(await readFile(retained, 'utf8'));
  const headers = await open(page);
  const available = await page.request.get(catalogPath, { headers });
  expect(available.status()).toBe(200);
  const catalog = await available.json();
  expect(catalog.installationReady).toBe(true);
  expect(catalog.bootstrap).toEqual(saved.bootstrap);
  const detail = await page.request.get(`${issuePath}/${saved.id}`, {
    headers,
  });
  expect(detail.status()).toBe(200);
  const intent = await detail.json();
  expect(intent.releaseVersion).toBe(saved.releaseVersion);
  expect(intent.areaId).toBe(saved.areaId);
  expect(intent.token).toBeUndefined();
  const nodes = await page.request.get('/api/admin/v1/nodes', { headers });
  const nodeData = await nodes.json();
  expect(nodeData.total).toBe(saved.nodeCount);
  await page.getByTestId('node-install').click();
  await expect(page.getByTestId('installation-ready')).toBeVisible();
  await expect(page.getByTestId('install-token')).toHaveCount(0);
});
