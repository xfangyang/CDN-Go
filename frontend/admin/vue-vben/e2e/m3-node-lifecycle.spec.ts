import type { Page } from '@playwright/test';

import { readFile } from 'node:fs/promises';
import { dirname, join } from 'node:path';
import process from 'node:process';

import { expect, test } from '@playwright/test';

import { readRuntime } from './helpers';
import { login, responseStatus } from './m2-helpers';

interface Fixture {
  areaName: string;
  initializeNodeId: string;
  initializeNodeName: string;
  mappings: { newIp: string; oldIpId: string }[];
  newNodeId: string;
  newNodeName: string;
  oldNodeId: string;
  oldNodeName: string;
}
async function fixture(): Promise<Fixture> {
  const runtime = await readRuntime();
  const path =
    process.env.CDN_M307_UI_FIXTURE ||
    join(dirname(runtime.binaryDirectory), 'test-only-m307-ui.json');
  return JSON.parse(await readFile(path, 'utf8')) as Fixture;
}
async function rowAction(page: Page, nodeName: string, action: string) {
  const row = page
    .locator('.vxe-table--main-wrapper .vxe-body--row')
    .filter({ hasText: nodeName })
    .first();
  await expect(row).toBeVisible();
  const id = await row.getAttribute('rowid');
  expect(Boolean(id)).toBe(true);
  await page
    .locator(`tr[rowid="${id}"] [data-testid="${action}"]:visible`)
    .click();
}
async function closeDrawer(page: Page) {
  await page
    .getByRole('dialog')
    .last()
    .getByRole('button', { name: /取\s*消/ })
    .click();
}

test('M3-07 lifecycle progress shows real loading empty and retry without advancing state', async ({
  page,
}) => {
  const data = await fixture();
  await login(page, 'admin', 'admin');
  await page.goto('/admin/#/cdn/nodes');
  let release = () => {};
  const held = new Promise<void>((resolve) => {
    release = resolve;
  });
  await page.route(
    `**/nodes/${data.newNodeId}/operation`,
    async (route) => {
      await held;
      await route.continue();
    },
    { times: 1 },
  );
  await rowAction(page, data.newNodeName, 'node-operation');
  await expect(page.getByTestId('lifecycle-loading')).toBeVisible();
  release();
  await expect(page.getByTestId('lifecycle-empty')).toBeVisible();
  await page.route(`**/nodes/${data.newNodeId}/operation`, (route) =>
    route.abort('failed'),
  );
  await page.getByTestId('lifecycle-refresh').click();
  await expect(page.getByTestId('lifecycle-load-error')).toBeVisible();
  await page.unroute(`**/nodes/${data.newNodeId}/operation`);
  await page.getByTestId('lifecycle-load-retry').click();
  await expect(page.getByTestId('lifecycle-empty')).toBeVisible();
});

test('M3-07 initialization selects explicit area and type and waits for real Agent configuration', async ({
  page,
}) => {
  const data = await fixture();
  await login(page, 'admin', 'admin');
  await page.goto('/admin/#/cdn/nodes');
  await rowAction(page, data.initializeNodeName, 'node-initialize');
  await page.locator('[data-testid="lifecycle-area"].ant-select').click();
  await page.getByTitle(data.areaName, { exact: true }).last().click();
  await page.locator('[data-testid="lifecycle-type"].ant-select').click();
  await page.getByTitle('L1', { exact: true }).last().click();
  const response = page.waitForResponse(
    (item) =>
      new URL(item.url()).pathname ===
        `/api/admin/v1/nodes/${data.initializeNodeId}/actions` &&
      item.request().method() === 'POST',
  );
  await page
    .getByRole('dialog')
    .last()
    .getByRole('button', { exact: true, name: /提\s*交\s*操\s*作/ })
    .click();
  const submitted = await response;
  expect(submitted.status()).toBe(200);
  const sent = submitted.request().postDataJSON();
  expect(sent.action).toBe('NODE_ACTION_INITIALIZE');
  expect(sent.type).toBe('NODE_TYPE_L1');
  expect(typeof sent.areaId).toBe('string');
  await expect(page.getByTestId('lifecycle-status')).toBeVisible();
  // No Agent process exists for this UI fixture. Accepted work must not appear completed.
  await expect(page.getByTestId('lifecycle-completed')).toHaveCount(0);
});

test('M3-07 U-045 explicit replacement mapping submits exact bigint identities and displays durable progress', async ({
  page,
}) => {
  const data = await fixture();
  await login(page, 'admin', 'admin');
  await page.goto('/admin/#/cdn/nodes');
  await rowAction(page, data.newNodeName, 'node-replace');
  await expect(page.getByTestId('lifecycle-mapping-help')).toBeVisible();
  await page.locator('[data-testid="lifecycle-area"].ant-select').click();
  await page.getByTitle(data.areaName, { exact: true }).last().click();
  await page.locator('[data-testid="lifecycle-type"].ant-select').click();
  await page.getByTitle('L1', { exact: true }).last().click();
  await page.locator('[data-testid="lifecycle-old-node"].ant-select').click();
  await page.getByTitle(new RegExp(data.oldNodeName)).click();
  await expect(
    page
      .getByRole('dialog')
      .last()
      .getByRole('rowheader', { exact: true, name: '主 IP 固定映射' }),
  ).toBeVisible();
  for (const mapping of data.mappings) {
    await page
      .locator(`[data-testid="lifecycle-map-${mapping.oldIpId}"].ant-select`)
      .click();
    await page.getByTitle(mapping.newIp, { exact: true }).click();
  }
  const response = page.waitForResponse(
    (item) =>
      new URL(item.url()).pathname ===
        `/api/admin/v1/nodes/${data.newNodeId}/actions` &&
      item.request().method() === 'POST',
  );
  await page
    .getByRole('dialog')
    .last()
    .getByRole('button', { exact: true, name: /提\s*交\s*操\s*作/ })
    .click();
  const submitted = await response;
  expect(submitted.status()).toBe(200);
  const sent = submitted.request().postDataJSON();
  expect(sent.action).toBe('NODE_ACTION_REPLACE');
  expect(sent.oldNodeId).toBe(data.oldNodeId);
  expect(typeof sent.oldRevision).toBe('string');
  expect(typeof sent.revision).toBe('string');
  expect(sent.type).toBe('NODE_TYPE_L1');
  expect(
    sent.ipMappings
      .map((mapping: { oldNodeIpId: string }) => mapping.oldNodeIpId)
      .sort(),
  ).toEqual(data.mappings.map((mapping) => mapping.oldIpId).sort());
  await expect(page.getByTestId('lifecycle-status')).toBeVisible();
  await expect(page.getByTestId('lifecycle-phase')).not.toHaveText('');
  await expect(page.getByTestId('installation-command')).toHaveCount(0);
});

test('M3-07 delete requires explicit confirmation and server errors remain visible', async ({
  page,
}) => {
  const data = await fixture();
  await login(page, 'admin', 'admin');
  await page.goto('/admin/#/cdn/nodes');
  // Fault injection proves UI failure handling only; the real lifecycle protocol is tested above.
  await page.route(`**/nodes/${data.newNodeId}/actions`, (route) =>
    route.fulfill({
      body: JSON.stringify({
        code: 409,
        message: 'TEST ONLY pending lifecycle operation',
        reason: 'NODE_OPERATION_ACTIVE',
      }),
      contentType: 'application/json',
      status: 409,
    }),
  );
  await rowAction(page, data.newNodeName, 'node-delete');
  await expect(page.locator('.ant-popconfirm')).toBeVisible();
  await page.locator('.ant-popconfirm .ant-btn-primary').click();
  await expect(page.getByTestId('nodes-error')).toBeVisible();
});

test('M3-07 viewer progress access cannot become a lifecycle mutation', async ({
  page,
}) => {
  const data = await fixture();
  const session = await login(page, 'admin', 'm203-viewer');
  await page.goto('/admin/#/cdn/nodes');
  const original = await page.request.get(
    `/api/admin/v1/nodes/${data.newNodeId}/operation`,
    { headers: { Authorization: `Bearer ${session.access_token}` } },
  );
  expect(original.status()).toBe(200);
  const operation = await original.json();
  // Force only the stopped-task presentation state to prove that permission, not status, hides resume.
  await page.route(`**/nodes/${data.newNodeId}/operation`, (route) =>
    route.fulfill({
      body: JSON.stringify({
        ...operation,
        status: 'WAITING',
        taskStatus: 'CANCELLED',
      }),
      contentType: 'application/json',
      status: 200,
    }),
  );

  await rowAction(page, data.newNodeName, 'node-operation');
  await expect(page.getByTestId('lifecycle-status')).toBeVisible();
  await expect(page.getByTestId('lifecycle-resume')).toHaveCount(0);
  await closeDrawer(page);
  for (const action of ['initialize', 'replace', 'enable', 'disable', 'delete'])
    await expect(page.getByTestId(`node-${action}`)).toHaveCount(0);
  expect(
    await responseStatus(
      page.request.post(`/api/admin/v1/nodes/${data.newNodeId}/actions`, {
        data: { action: 'NODE_ACTION_DELETE', revision: '1' },
        headers: { Authorization: `Bearer ${session.access_token}` },
      }),
    ),
  ).toBe(403);
  expect(
    await responseStatus(
      page.request.post(
        `/api/admin/v1/nodes/${data.newNodeId}/operation/${operation.id}/resume`,
        {
          data: {},
          headers: { Authorization: `Bearer ${session.access_token}` },
        },
      ),
    ),
  ).toBe(403);
});

// This case is read-only and can be selected alone against the retained final dataset.
test('M3-07 retained dataset reuses lifecycle progress without registration or reseeding', async ({
  page,
}) => {
  const data = await fixture();
  const session = await login(page, 'admin', 'admin');
  const headers = { Authorization: `Bearer ${session.access_token}` };
  for (const nodeId of [data.newNodeId, data.initializeNodeId]) {
    const result = await page.request.get(
      `/api/admin/v1/nodes/${nodeId}/operation`,
      { headers },
    );
    expect(result.status()).toBe(200);
    const operation = await result.json();
    expect(operation.nodeId).toBe(nodeId);
    expect(operation.id).toMatch(/^[1-9]\d*$/);
    expect(['PENDING', 'WAITING', 'DONE']).toContain(operation.status);
  }
  await page.goto('/admin/#/cdn/nodes');
  await rowAction(page, data.newNodeName, 'node-operation');
  await expect(page.getByTestId('lifecycle-status')).toBeVisible();
  await expect(page.getByTestId('lifecycle-phase')).not.toHaveText('');
});

// Fault injection exercises the UI contract only. Real same-operation resume is covered by the backend integration tests.
test('M3-07 resume UI confirms original operation and handles retry without changing retained data', async ({
  page,
}) => {
  const data = await fixture();
  const session = await login(page, 'admin', 'admin');
  const original = await page.request.get(
    `/api/admin/v1/nodes/${data.newNodeId}/operation`,
    { headers: { Authorization: `Bearer ${session.access_token}` } },
  );
  expect(original.status()).toBe(200);
  const operation = await original.json();
  expect(operation.id).toMatch(/^[1-9]\d*$/);
  let taskStatus = 'FAILED';
  await page.route(`**/nodes/${data.newNodeId}/operation`, (route) =>
    route.fulfill({
      body: JSON.stringify({ ...operation, status: 'WAITING', taskStatus }),
      contentType: 'application/json',
      status: 200,
    }),
  );
  let attempts = 0;
  const resumePath = `/api/admin/v1/nodes/${data.newNodeId}/operation/${operation.id}/resume`;
  await page.route(`**${resumePath}`, async (route) => {
    expect(route.request().method()).toBe('POST');
    expect(new URL(route.request().url()).pathname).toBe(resumePath);
    attempts++;
    if (attempts === 1)
      await route.fulfill({
        body: JSON.stringify({
          code: 409,
          message: 'TEST ONLY controlled resume rejection',
          reason: 'NODE_LIFECYCLE_BUSY',
        }),
        contentType: 'application/json',
        status: 409,
      });
    else {
      taskStatus = 'PENDING';
      await route.fulfill({
        body: JSON.stringify({ ...operation, status: 'WAITING', taskStatus }),
        contentType: 'application/json',
        status: 200,
      });
    }
  });
  await page.goto('/admin/#/cdn/nodes');
  await rowAction(page, data.newNodeName, 'node-operation');
  await expect(page.getByTestId('lifecycle-resume')).toBeVisible();
  await page.getByTestId('lifecycle-resume').click();
  await expect(page.locator('.ant-popconfirm')).toBeVisible();
  expect(attempts).toBe(0);
  await page.locator('.ant-popconfirm .ant-btn-primary').click();
  await expect(page.getByTestId('lifecycle-resume-error')).toBeVisible();
  await page.getByTestId('lifecycle-resume').click();
  await page.locator('.ant-popconfirm .ant-btn-primary').click();
  await expect(page.getByTestId('lifecycle-resume')).toHaveCount(0);
  await expect(page.getByTestId('lifecycle-resume-error')).toHaveCount(0);
  expect(attempts).toBe(2);
});

// M3-07 regression: delayed replies for an earlier DONE operation must not complete a newly accepted action.
// All operation/action replies in this case are injected; the retained database is read-only.
test('M3-07 delayed old DONE replies cannot complete a newly accepted operation', async ({
  page,
}) => {
  const data = await fixture();
  const session = await login(page, 'admin', 'admin');
  const response = await page.request.get(
    `/api/admin/v1/nodes/${data.newNodeId}/operation`,
    { headers: { Authorization: `Bearer ${session.access_token}` } },
  );
  expect(response.status()).toBe(200);
  const actual = await response.json();
  const oldOperation = {
    ...actual,
    action: 'NODE_ACTION_ENABLE',
    id: '9007199254742993',
    phase: 'DONE',
    status: 'DONE',
    taskStatus: 'SUCCEEDED',
  };
  const newOperation = {
    ...actual,
    action: 'NODE_ACTION_DELETE',
    id: '9007199254742994',
    phase: 'WITHDRAW_DNS',
    status: 'WAITING',
    taskStatus: 'RETRY',
  };
  let calls = 0;
  let releaseOld = () => {};
  const heldOld = new Promise<void>((resolve) => {
    releaseOld = resolve;
  });
  await page.route(`**/nodes/${data.newNodeId}/operation`, async (route) => {
    const sequence = ++calls;
    if (sequence === 2) await heldOld;
    // The first fetch for the expected new operation also returns a stale snapshot.
    // Its mismatched identity must keep the page loading and the poll active.
    await route.fulfill({
      body: JSON.stringify(sequence <= 3 ? oldOperation : newOperation),
      contentType: 'application/json',
      status: 200,
    });
  });
  await page.route(`**/nodes/${data.newNodeId}/actions`, (route) =>
    route.fulfill({
      body: JSON.stringify(newOperation),
      contentType: 'application/json',
      status: 200,
    }),
  );
  await page.goto('/admin/#/cdn/nodes');
  await rowAction(page, data.newNodeName, 'node-operation');
  await expect(page.getByTestId('lifecycle-completed')).toBeVisible();
  await page.getByTestId('lifecycle-refresh').click();
  await expect.poll(() => calls).toBe(2);
  await closeDrawer(page);
  await rowAction(page, data.newNodeName, 'node-delete');
  await page.locator('.ant-popconfirm .ant-btn-primary').click();
  await expect.poll(() => calls).toBeGreaterThanOrEqual(3);
  await expect(page.getByTestId('lifecycle-loading')).toBeVisible();
  releaseOld();
  await expect(page.getByTestId('lifecycle-completed')).toHaveCount(0);
  await expect(page.getByTestId('lifecycle-status')).toHaveText('等待条件满足');
  await expect(page.getByTestId('lifecycle-phase')).toHaveText(
    '撤除全部 IP 的 DNS 并确认',
  );
});
