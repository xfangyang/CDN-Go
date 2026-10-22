import type { Page } from '@playwright/test';

import { Buffer } from 'node:buffer';
import { createHash, createHmac, randomBytes } from 'node:crypto';
import { readFile } from 'node:fs/promises';
import { dirname, join } from 'node:path';
import process from 'node:process';

import { expect, test } from '@playwright/test';

import { readRuntime } from './helpers';
import { login } from './m2-helpers';

test.use({
  baseURL: process.env.E2E_BASE_URL || 'https://localhost:7794/',
  screenshot: 'off',
  trace: 'off',
  video: 'off',
});
interface Fixture {
  emptyNodeId: string;
  emptyNodeName: string;
  oldNodeId: string;
  oldNodeName: string;
  upgradeNodeId: string;
  upgradeNodeName: string;
}
async function fixture(): Promise<Fixture> {
  const r = await readRuntime();
  return JSON.parse(
    await readFile(
      process.env.CDN_M308_UI_FIXTURE ||
        join(dirname(r.binaryDirectory), 'test-only-m308-ui.json'),
      'utf8',
    ),
  );
}
async function heartbeat(page: Page, id: string, version = '1.9.0') {
  const runtime = await readRuntime();
  const path = '/agent/v1/heartbeat';
  const body = JSON.stringify({
    agent_version: version,
    metrics: {
      cpu_percent: 1,
      disk_total_bytes: '100',
      disk_used_bytes: '50',
      memory_total_bytes: '100',
      memory_used_bytes: '50',
    },
    openresty_version: '1.27.1.2',
    supported_schema_versions: [1],
  });
  const stamp = String(Math.floor(Date.now() / 1000));
  const nonce = randomBytes(16).toString('hex');
  // This obvious fake credential belongs only to the explicitly created TEST ONLY UI nodes.
  const signature = createHmac('sha256', Buffer.alloc(32, 0x54))
    .update(
      [
        'POST',
        path,
        stamp,
        nonce,
        createHash('sha256').update(body).digest('hex'),
      ].join('\n'),
    )
    .digest('hex');
  const response = await page.request.post(
    new URL(path, runtime.masterCommunicationURL).toString(),
    {
      data: body,
      headers: {
        'Content-Type': 'application/json',
        'X-Node-Id': id,
        'X-Nonce': nonce,
        'X-Signature': signature,
        'X-Timestamp': stamp,
      },
    },
  );
  expect(response.status()).toBe(200);
}
async function row(page: Page, name: string) {
  const result = page
    .locator('.vxe-table--main-wrapper .vxe-body--row')
    .filter({ hasText: name })
    .first();
  await expect(result).toBeVisible();
  return result;
}
async function openUpgrade(page: Page, name: string) {
  const target = await row(page, name);
  await target.locator('.vxe-cell--checkbox').click();
  await page.getByTestId('node-upgrade').click();
  await expect(page.getByTestId('upgrade-fixed-targets')).toBeVisible();
  await page.locator('[data-testid="upgrade-version"].ant-select').click();
  await page.getByTitle('1.10.0 / 1.9.0', { exact: true }).last().click();
}
async function confirm(page: Page) {
  await page.getByTestId('upgrade-submit').click();
  await page
    .locator('.ant-popover:visible')
    .getByRole('button', { name: /确\s*定|OK/ })
    .click();
}
test('M3-08 progress uses real loading empty and error retry', async ({
  page,
}) => {
  const f = await fixture();
  await login(page, 'admin', 'admin');
  await page.goto('/admin/#/cdn/nodes');
  let release = () => {};
  const hold = new Promise<void>((resolve) => {
    release = resolve;
  });
  await page.route(
    '**/node-upgrades?**',
    async (route) => {
      await hold;
      await route.continue();
    },
    { times: 1 },
  );
  const target = await row(page, f.emptyNodeName);
  const id = await target.getAttribute('rowid');
  await page
    .locator(`tr[rowid="${id}"] [data-testid="node-upgrade-progress"]:visible`)
    .click();
  await expect(page.getByTestId('upgrade-loading')).toBeVisible();
  release();
  await expect(page.getByTestId('upgrade-empty')).toBeVisible();
  await page.route('**/node-upgrades?**', (route) => route.abort('failed'));
  await expect(page.getByTestId('upgrade-load-error')).toBeVisible({
    timeout: 10_000,
  });
  await page.unroute('**/node-upgrades?**');
  await page.getByTestId('upgrade-retry').click();
  await expect(page.getByTestId('upgrade-empty')).toBeVisible();
});
test('M3-08 U-046 rejects a real ineligible source without creating a plan', async ({
  page,
}) => {
  const f = await fixture();
  await login(page, 'admin', 'admin');
  await heartbeat(page, f.oldNodeId, '1.8.0');
  await page.goto('/admin/#/cdn/nodes');
  await openUpgrade(page, f.oldNodeName);
  await expect(page.getByTestId('upgrade-edge-unsupported')).toBeVisible();
  const response = page.waitForResponse(
    (r) =>
      new URL(r.url()).pathname === '/api/admin/v1/node-upgrades' &&
      r.request().method() === 'POST',
  );
  await confirm(page);
  const rejected = await response;
  expect(rejected.status()).toBe(409);
  await expect(page.getByTestId('upgrade-error')).toBeVisible();
});
test('M3-08 fixed bigint target submits once and displays durable queued progress', async ({
  page,
}) => {
  const f = await fixture();
  await login(page, 'admin', 'admin');
  await heartbeat(page, f.upgradeNodeId);
  await page.goto('/admin/#/cdn/nodes');
  await openUpgrade(page, f.upgradeNodeName);
  await expect(page.getByTestId('upgrade-fixed-targets')).toHaveText(
    f.upgradeNodeId,
  );
  const response = page.waitForResponse(
    (r) =>
      new URL(r.url()).pathname === '/api/admin/v1/node-upgrades' &&
      r.request().method() === 'POST',
  );
  await confirm(page);
  const submitted = await response;
  expect(submitted.status()).toBe(200);
  const input = submitted.request().postDataJSON();
  expect(input.nodeIds).toEqual([f.upgradeNodeId]);
  expect(input.version).toBe('1.10.0');
  expect(input.requestId).toMatch(/^[\da-f-]{36}$/);
  await expect(page.getByTestId('upgrade-targets')).toContainText(
    f.upgradeNodeId,
  );
  // No actual Agent exists in this UI fixture; a queue claim must not be shown as a completed upgrade.
  await expect(page.getByTestId('upgrade-batch-status')).not.toHaveText(
    '升级完成',
  );
});
test('M3-08 viewer can inspect progress but cannot submit an upgrade', async ({
  page,
}) => {
  const f = await fixture();
  const session = await login(page, 'admin', 'm203-viewer');
  await page.goto('/admin/#/cdn/nodes');
  await expect(page.getByTestId('node-upgrade')).toHaveCount(0);
  const target = await row(page, f.upgradeNodeName);
  const id = await target.getAttribute('rowid');
  await page
    .locator(`tr[rowid="${id}"] [data-testid="node-upgrade-progress"]:visible`)
    .click();
  await expect(page.getByTestId('upgrade-targets')).toContainText(
    f.upgradeNodeId,
  );
  const response = await page.request.post('/api/admin/v1/node-upgrades', {
    data: {
      nodeIds: [f.upgradeNodeId],
      requestId: '11111111-1111-4111-8111-111111111111',
      version: '1.10.0',
    },
    headers: { Authorization: `Bearer ${session.access_token}` },
  });
  expect(response.status()).toBe(403);
});
