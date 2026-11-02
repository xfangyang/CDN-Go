import type { APIResponse, Page } from '@playwright/test';

import { expect, test } from '@playwright/test';

import {
  m404ChooseRoot,
  m404Control,
  m404Data,
  m404Inspect,
  m404Login,
} from './m4-dns-reconcile-helpers';

test.use({ screenshot: 'off', trace: 'off', video: 'off' });

async function closePreview(page: Page) {
  await page
    .locator('[role="dialog"]:visible')
    .getByRole('button', { exact: true, name: /取\s*消/ })
    .click();
  await expect(page.locator('[role="dialog"]:visible')).toHaveCount(0);
}
async function applyPreview(page: Page, expectedStatus = 200) {
  await expect(page.getByTestId('dns-reconcile-confirm')).not.toBeChecked();
  await expect(page.getByTestId('dns-reconcile-apply')).toBeDisabled();
  await page.getByTestId('dns-reconcile-confirm').check();
  const pending = page.waitForResponse(
    (r) =>
      new URL(r.url()).pathname === '/api/admin/v1/dns-reconcile/actions' &&
      r.request().method() === 'POST',
  );
  await page.getByTestId('dns-reconcile-apply').click();
  const response = await pending;
  expect(response.status()).toBe(expectedStatus);
  expect(response.request().postDataJSON().confirmed).toBe(true);
  return response;
}
async function readBody(pending: Promise<APIResponse>) {
  const response = await pending;
  expect(response.status()).toBe(200);
  return response.json();
}

test('M4-04 R-DNS-02/04 and U-062 real API reads classify four categories without writes or default orphan selection', async ({
  page,
}) => {
  await page.setViewportSize({ height: 1200, width: 1440 });
  const errors: string[] = [];
  page.on('pageerror', (error) => errors.push(error.name));
  page.on('console', (message) => {
    if (message.text().includes('Failed to resolve component'))
      errors.push('component-resolution');
  });
  const headers = await m404Login(page);
  const synchronized = await page.request.post(
    '/api/admin/v1/permissions/sync:perms',
    {
      data: {},
      headers,
    },
  );
  expect(synchronized.status()).toBe(200);
  await page.goto('/admin/#/permission/menus');
  await page.getByRole('button', { exact: true, name: '同步菜单' }).click();
  const menus = page.waitForResponse(
    (r) => new URL(r.url()).pathname === '/api/admin/v1/menus/sync',
  );
  await page
    .locator('.ant-popover:visible')
    .getByRole('button', { name: /确\s*定/ })
    .click();
  const menuResponse = await menus;
  expect(menuResponse.status()).toBe(200);
  const data = await m404Data();
  const before = await m404Control(page.request, { operation: 'snapshot' });
  await page.goto('/admin/#/cdn/dns/reconcile');
  await expect(page.getByTestId('dns-reconcile-choose-root')).toBeVisible();
  const result = await m404ChooseRoot(page, data.rootDomainId);
  expect(new Set(result.items.map((row: any) => row.classification))).toEqual(
    new Set(['ORPHAN_CANDIDATE', 'REFERENCED', 'REPAIR_ADD', 'REPAIR_UPDATE']),
  );
  const matching = result.items.find(
    (row: any) => row.fqdn === data.matchingFqdn,
  );
  expect(matching.classification).toBe('REFERENCED');
  expect(matching.allowedAction || '').toBe('');
  const foreign = result.items.find(
    (row: any) => row.fqdn === data.foreignFqdn,
  );
  expect(foreign.blockedReason).toBe('FOREIGN_RECORD');
  expect(foreign.allowedAction || '').toBe('');
  await m404Inspect(page, data.foreignFqdn);
  await expect(page.getByTestId('dns-reconcile-blocked')).toContainText(
    '不能认领或覆盖',
  );
  await expect(page.getByTestId('dns-reconcile-actual')).toHaveValue(
    /FAKE_M404_FOREIGN/,
  );
  await expect(page.getByTestId('dns-reconcile-apply')).toHaveCount(0);
  await expect(page.getByTestId('dns-reconcile-confirm')).toHaveCount(0);
  await closePreview(page);
  await m404Inspect(page, data.orphanFqdn);
  await expect(page.getByTestId('dns-reconcile-confirm')).not.toBeChecked();
  await expect(page.getByTestId('dns-reconcile-apply')).toBeDisabled();
  await expect(page.getByTestId('dns-reconcile-consequence')).toContainText(
    '包括其全部值',
  );
  const actual = JSON.parse(
    await page.getByTestId('dns-reconcile-actual').inputValue(),
  );
  expect(actual).toHaveLength(1);
  expect(actual[0].id).toBe('FAKE_M404_ORPHAN');
  expect(actual[0].values).toEqual(['192.0.2.90']);
  expect(actual[0].zone_id).toBe('FAKE_M404_ZONE');
  await page.screenshot({
    fullPage: true,
    path: '.cache/review/M4-04-final/ui-orphan-full-object.png',
  });
  await closePreview(page);
  const after = await m404Control(page.request, { operation: 'snapshot' });
  expect(after.creates).toBe(before.creates);
  expect(after.updates).toBe(before.updates);
  expect(after.deletes).toBe(before.deletes);
  expect(after.writeAttempts).toBe(before.writeAttempts);
  expect(after.reads).toBeGreaterThan(before.reads);
  expect(errors).toEqual([]);
});

test('M4-04 R-DNS-03/04/07 real API rejects stale approval, queues repair and managed overwrite, deletes only one orphan and reads back', async ({
  page,
}) => {
  test.setTimeout(180_000);
  const headers = await m404Login(page);
  const data = await m404Data();
  await page.goto('/admin/#/cdn/dns/reconcile');
  const preview = await m404ChooseRoot(page, data.rootDomainId);
  const drift = preview.items.find((row: any) => row.fqdn === data.driftFqdn);
  const before = await m404Control(page.request, { operation: 'snapshot' });
  await m404Inspect(page, data.driftFqdn);
  await m404Control(page.request, {
    operation: 'upsert-native',
    record: {
      ...before.records[drift.providerRecordId],
      content: '192.0.2.98',
    },
  });
  await applyPreview(page, 409);
  await expect(page.getByTestId('dns-reconcile-expired')).toBeVisible();
  await expect(page.getByTestId('dns-reconcile-confirm')).toHaveCount(0);
  await expect(page.getByTestId('dns-reconcile-apply')).toBeDisabled();
  let native = await m404Control(page.request, { operation: 'snapshot' });
  expect(native.updates).toBe(before.updates);
  expect(native.records[drift.providerRecordId].content).toBe('192.0.2.98');
  await closePreview(page);
  await page.getByRole('button', { name: /查\s*询/ }).click();
  await m404Inspect(page, data.missingFqdn);
  await expect(page.getByTestId('dns-reconcile-consequence')).toContainText(
    '已有同名对象时拒绝写入',
  );
  const add = await applyPreview(page);
  expect(add.request().postDataJSON().action).toBe('ADD');
  await expect(page.locator('[role="dialog"]:visible')).toHaveCount(0);
  await expect(
    page.getByText('DNS 操作已加入可靠任务队列', { exact: true }),
  ).toBeVisible();
  await expect
    .poll(
      async () => {
        const records = await readBody(
          page.request.get('/api/admin/v1/dns-records', { headers }),
        );
        const state = records.items.find(
          (row: any) => row.fqdn === data.missingFqdn,
        );
        return (
          !!state &&
          typeof state.desiredGeneration === 'string' &&
          state.desiredGeneration !== '0' &&
          state.desiredGeneration === state.readbackGeneration
        );
      },
      { timeout: 45_000 },
    )
    .toBe(true);
  await page.getByRole('button', { name: /查\s*询/ }).click();
  await m404Inspect(page, data.driftFqdn);
  const update = await applyPreview(page);
  expect(update.request().postDataJSON().action).toBe('UPDATE');
  await expect(page.locator('[role="dialog"]:visible')).toHaveCount(0);
  await expect
    .poll(
      async () => {
        const records = await readBody(
          page.request.get('/api/admin/v1/dns-records', { headers }),
        );
        const state = records.items.find(
          (row: any) => row.fqdn === data.driftFqdn,
        );
        return (
          !!state &&
          typeof state.desiredGeneration === 'string' &&
          state.desiredGeneration !== '0' &&
          state.desiredGeneration === state.readbackGeneration
        );
      },
      { timeout: 45_000 },
    )
    .toBe(true);
  await page.getByRole('button', { name: /查\s*询/ }).click();
  await m404Inspect(page, data.orphanFqdn);
  const removed = await applyPreview(page);
  expect(removed.request().postDataJSON().action).toBe('DELETE');
  const task = await removed.json();
  await expect
    .poll(
      async () => {
        const taskState = await readBody(
          page.request.get(`/api/admin/v1/system-tasks/${task.id}`, {
            headers,
          }),
        );
        return taskState.status;
      },
      { timeout: 45_000 },
    )
    .toBe('SUCCEEDED');
  native = await m404Control(page.request, { operation: 'snapshot' });
  expect(native.creates).toBe(before.creates + 1);
  expect(native.updates).toBe(before.updates + 1);
  expect(native.deletes).toBe(before.deletes + 1);
  expect(native.records.FAKE_M404_ORPHAN).toBeUndefined();
  expect(native.records.FAKE_M404_OTHER_ORPHAN.name).toBe(data.otherOrphanFqdn);
  expect(native.records.FAKE_M404_FOREIGN).toEqual(
    before.records.FAKE_M404_FOREIGN,
  );
  expect(native.records[drift.providerRecordId].content).toBe('192.0.2.40');
  const refreshed = page.waitForResponse(
    (r) => new URL(r.url()).pathname === '/api/admin/v1/dns-reconcile',
  );
  await page.getByRole('button', { name: /查\s*询/ }).click();
  const final = await readBody(refreshed);
  expect(
    final.items.some((row: any) => row.providerRecordId === 'FAKE_M404_ORPHAN'),
  ).toBe(false);
  expect(
    final.items.find((row: any) => row.fqdn === data.driftFqdn).classification,
  ).toBe('REFERENCED');
  await page.screenshot({
    fullPage: true,
    path: '.cache/review/M4-04-final/ui-reconciled.png',
  });
});

test('M4-04 DNS errors retain real provider rejection, retry the original revision and finish only after readback', async ({
  page,
}) => {
  test.setTimeout(90_000);
  const headers = await m404Login(page);
  const data = await m404Data();
  const pending = page.waitForResponse(
    (r) => new URL(r.url()).pathname === '/api/admin/v1/dns-errors',
  );
  await page.goto('/admin/#/cdn/dns/errors');
  const result = await readBody(pending);
  const failure = result.items.find(
    (row: any) => row.task.id === data.failureTaskId,
  );
  expect(failure.retryable).toBe(true);
  expect(failure.task.status).toBe('RETRY');
  expect(Boolean(failure.task.lastError)).toBe(true);
  await expect(
    page.getByTestId('dns-errors-retry').filter({ visible: true }),
  ).toHaveCount(1);
  await page.getByTestId('dns-errors-retry').filter({ visible: true }).click();
  const retry = page.waitForResponse(
    (r) =>
      new URL(r.url()).pathname ===
      `/api/admin/v1/dns-errors/${data.failureTaskId}/retry`,
  );
  await page
    .locator('.ant-popover:visible')
    .getByRole('button', { name: /确\s*定/ })
    .click();
  const response = await retry;
  expect(response.status()).toBe(200);
  expect(response.request().postDataJSON().revision).toBe(
    failure.task.revision,
  );
  await expect(
    page.getByText('DNS 任务已重新入队，等待执行及回读', { exact: true }),
  ).toBeVisible();
  await expect
    .poll(
      async () => {
        const taskState = await readBody(
          page.request.get(`/api/admin/v1/system-tasks/${data.failureTaskId}`, {
            headers,
          }),
        );
        return taskState.status;
      },
      { timeout: 45_000 },
    )
    .toBe('SUCCEEDED');
  const states = await readBody(
    page.request.get('/api/admin/v1/dns-records', { headers }),
  );
  const state = states.items.find(
    (row: any) => row.taskId === data.failureTaskId,
  );
  expect(state.desiredGeneration).toMatch(/^[1-9]\d*$/);
  expect(state.desiredGeneration).toBe(state.readbackGeneration);
  const reloaded = page.waitForResponse(
    (r) => new URL(r.url()).pathname === '/api/admin/v1/dns-errors',
  );
  await page.getByRole('button', { name: /查\s*询/ }).click();
  const finalErrors = await readBody(reloaded);
  expect(finalErrors.items || []).toHaveLength(0);
  await expect(page.getByTestId('dns-errors-retry')).toHaveCount(0);
  await page.screenshot({
    fullPage: true,
    path: '.cache/review/M4-04-final/ui-errors-retried.png',
  });
});

test('M4-04 list loading, actual empty roots, network failure and retry states', async ({
  page,
}) => {
  await m404Login(page);
  const data = await m404Data();
  await page.goto('/admin/#/cdn/dns/reconcile');
  await m404ChooseRoot(page, data.emptyRootDomainId);
  await expect(
    page.locator('.vxe-table--main-wrapper .vxe-body--row'),
  ).toHaveCount(0);
  const path = '**/api/admin/v1/dns-reconcile?*';
  await page.route(path, (route) => route.abort('failed'));
  await page.getByRole('button', { name: /查\s*询/ }).click();
  await expect(page.getByTestId('dns-reconcile-error')).toBeVisible();
  await page.unroute(path);
  await page.getByTestId('dns-reconcile-error').getByRole('button').click();
  await expect(page.getByTestId('dns-reconcile-error')).toHaveCount(0);
  let release = () => {};
  const hold = new Promise<void>((resolve) => {
    release = resolve;
  });
  await page.route(
    path,
    async (route) => {
      await hold;
      await route.continue();
    },
    { times: 1 },
  );
  try {
    const pending = page.waitForRequest(
      (r) => new URL(r.url()).pathname === '/api/admin/v1/dns-reconcile',
    );
    await page.getByRole('button', { name: /查\s*询/ }).click();
    await pending;
    await expect(
      page.locator(
        '.vxe-loading--custom-wrapper.is--visible, .vxe-table--loading.is--visible',
      ),
    ).toHaveCount(1);
  } finally {
    release();
  }
  await expect(
    page.locator(
      '.vxe-loading--custom-wrapper.is--visible, .vxe-table--loading.is--visible',
    ),
  ).toHaveCount(0);
  await page.route('**/api/admin/v1/dns-errors?*', (route) =>
    route.abort('failed'),
  );
  await page.goto('/admin/#/cdn/dns/errors');
  await expect(page.getByTestId('dns-errors-error')).toBeVisible();
  await page.unroute('**/api/admin/v1/dns-errors?*');
  await page.getByTestId('dns-errors-error').getByRole('button').click();
  await expect(page.getByTestId('dns-errors-error')).toHaveCount(0);
});

test('M4-04 real viewer and portal authorization allow reads and deny all DNS mutations', async ({
  browser,
}) => {
  const data = await m404Data();
  for (const [username, portal, forbidden] of [
    ['m404-viewer', 'admin', 403],
    ['m404-finance', 'admin', 403],
    ['m404-customer', 'user', 401],
  ] as const) {
    const context = await browser.newContext({
      baseURL: 'https://localhost:7822/',
      proxy: {
        bypass: 'localhost,127.0.0.1,[::1]',
        server: 'http://127.0.0.1:9',
      },
    });
    const page = await context.newPage();
    try {
      const headers = await m404Login(page, username, portal);
      const query = encodeURIComponent(
        JSON.stringify({ root_domain_id: data.rootDomainId }),
      );
      for (const path of [
        `/api/admin/v1/dns-reconcile?query=${query}`,
        '/api/admin/v1/dns-errors',
      ]) {
        const response = await page.request.get(path, { headers });
        expect(response.status()).toBe(
          username === 'm404-viewer' ? 200 : forbidden,
        );
      }
      for (const path of [
        '/api/admin/v1/dns-reconcile/actions',
        '/api/admin/v1/dns-errors/1/retry',
      ]) {
        const response = await page.request.post(path, { data: {}, headers });
        expect(response.status()).toBe(forbidden);
      }
      if (username === 'm404-viewer') {
        await page.goto('/admin/#/cdn/dns/reconcile');
        await m404ChooseRoot(page, data.rootDomainId);
        await expect(page.getByTestId('dns-reconcile-readonly')).toBeVisible();
        await m404Inspect(page, data.otherOrphanFqdn);
        await expect(page.getByTestId('dns-reconcile-apply')).toHaveCount(0);
        await expect(page.getByTestId('dns-reconcile-confirm')).toHaveCount(0);
        await closePreview(page);
        await page.goto('/admin/#/cdn/dns/errors');
        await expect(page.getByTestId('dns-errors-grid')).toBeVisible();
        await expect(page.getByTestId('dns-errors-retry')).toHaveCount(0);
      }
    } finally {
      await context.close();
    }
  }
});

test('M4-04 license read-only presentation hides mutation controls while real read APIs remain available', async ({
  page,
}) => {
  // Presentation-only injection. Backend license enforcement is exercised by
  // the directed service/PG tests; this case does not alter a real grant.
  await page.route('**/api/admin/v1/license-runtime', async (route) => {
    const response = await route.fetch();
    const value = await response.json();
    await route.fulfill({
      json: { ...value, runtime: { ...value.runtime, writable: false } },
      response,
    });
  });
  let mutations = 0;
  page.on('request', (request) => {
    if (
      request.method() === 'POST' &&
      /\/dns-(?:reconcile\/actions|errors\/\d+\/retry)$/.test(
        new URL(request.url()).pathname,
      )
    )
      mutations++;
  });
  await m404Login(page);
  const data = await m404Data();
  await page.goto('/admin/#/cdn/dns/reconcile');
  await m404ChooseRoot(page, data.rootDomainId);
  await expect(page.getByTestId('dns-reconcile-readonly')).toBeVisible();
  await m404Inspect(page, data.otherOrphanFqdn);
  await expect(page.getByTestId('dns-reconcile-apply')).toHaveCount(0);
  await expect(page.getByTestId('dns-reconcile-confirm')).toHaveCount(0);
  await closePreview(page);
  await page.goto('/admin/#/cdn/dns/errors');
  await expect(page.getByTestId('dns-errors-readonly')).toBeVisible();
  await expect(page.getByTestId('dns-errors-retry')).toHaveCount(0);
  expect(mutations).toBe(0);
});
