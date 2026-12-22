import type { Page } from '@playwright/test';

import { expect, test } from '@playwright/test';

import { login, responseStatus } from './m2-helpers';

function liveHeaders(page: Page) {
  const headers: Record<string, string> = {};
  page.on('request', (r) => {
    const value = r.headers().authorization;
    if (value) headers.Authorization = value;
  });
  return headers;
}
async function taskPage(page: Page, user = 'admin') {
  const headers = liveHeaders(page);
  await login(page, 'admin', user);
  const pending = page.waitForResponse(
    (r) =>
      new URL(r.url()).pathname === '/api/admin/v1/system-tasks' &&
      r.request().method() === 'GET',
  );
  await page.goto('/admin/#/cdn/tasks');
  const result = await pending;
  expect(result.status()).toBe(200);
  const requestHeaders = await result.request().allHeaders();
  headers.Authorization = requestHeaders.authorization || '';
  return headers;
}
async function filterTask(page: Page, value: string) {
  await page.getByLabel('名称', { exact: true }).fill(value);
  await page.getByRole('button', { name: /查\s*询/ }).click();
}

test('M2-05 task page loads real persistent state, shows empty/error/retry/loading and task details', async ({
  page,
}) => {
  await taskPage(page);
  await expect(page.getByTestId('system-task-grid')).toContainText(
    'M2-05 Test-only PENDING',
  );
  await filterTask(page, 'M2-05 Test-only PENDING');
  await page.getByTestId('task-open').first().click();
  await expect(page.getByTestId('task-detail')).toContainText(
    'test-only-m205-pending',
  );
  await expect(page.getByTestId('task-detail')).not.toContainText(
    'test-only-future-not-for-execution',
  );
  await page
    .getByRole('dialog')
    .getByRole('button', { name: /取\s*消/ })
    .click();
  let release = () => {};
  const hold = new Promise<void>((resolve) => {
    release = resolve;
  });
  await page.route('**/api/admin/v1/system-tasks?**', async (route) => {
    await hold;
    await route.continue();
  });
  const afterHold = page.waitForResponse(
    (r) =>
      new URL(r.url()).pathname === '/api/admin/v1/system-tasks' &&
      r.request().method() === 'GET',
  );
  await page.getByRole('button', { name: /查\s*询/ }).click();
  try {
    await expect(page.locator('.vxe-loading:visible')).toBeVisible();
  } finally {
    release();
  }
  expect(await responseStatus(afterHold)).toBe(200);
  await page.unroute('**/api/admin/v1/system-tasks?**');
  await filterTask(page, 'test-only-m205-missing-name');
  await expect(page.getByTestId('system-task-grid')).not.toContainText(
    'M2-05 Test-only PENDING',
  );
  await expect(page.locator('.vxe-table--empty-placeholder')).toBeVisible();
  await page.route('**/api/admin/v1/system-tasks?**', (route) =>
    route.fulfill({
      body: '{"code":503,"reason":"TEST_ONLY_UNAVAILABLE","message":"test-only unavailable"}',
      contentType: 'application/json',
      status: 503,
    }),
  );
  await page.getByRole('button', { name: /查\s*询/ }).click();
  await expect(page.getByTestId('task-list-error')).toBeVisible();
  await page.unroute('**/api/admin/v1/system-tasks?**');
  await page.getByTestId('task-list-error').getByRole('button').click();
  await expect(page.getByTestId('task-list-error')).toHaveCount(0);
});

test('M2-05 cancel is confirmed and persisted; terminal states and customer/viewer cancellation are protected', async ({
  browser,
  page,
}) => {
  const headers = await taskPage(page);
  await filterTask(page, 'M2-05 Test-only RETRY');
  await page.getByTestId('task-cancel').first().click();
  await expect(
    page.getByText(
      '确认取消任务？运行中的任务将请求协作停止，已经完成的外部效果不会撤回。',
    ),
  ).toBeVisible();
  await page.getByRole('button', { name: /确\s*定/ }).click();
  await expect(page.getByTestId('system-task-grid')).toContainText(
    /已取消|Cancelled/,
  );
  await expect(page.getByTestId('task-cancel')).toHaveCount(0);
  const result = await page.request.get(
    '/api/admin/v1/system-tasks?page=1&pageSize=100',
    { headers },
  );
  expect(result.status()).toBe(200);
  const data = await result.json();
  const terminal = data.items.find(
    (r: { name: string }) => r.name === 'M2-05 Test-only SUCCEEDED',
  );
  expect(Boolean(terminal)).toBe(true);
  const again = await page.request.post(
    `/api/admin/v1/system-tasks/${terminal.id}/cancel`,
    { data: { revision: terminal.revision }, headers },
  );
  expect(again.status()).toBe(200);
  const againBody = await again.json();
  expect(againBody.status).toBe('SUCCEEDED');
  const viewerContext = await browser.newContext({
    baseURL: 'https://localhost:7794/',
  });
  try {
    const viewerPage = await viewerContext.newPage();
    const viewer = await taskPage(viewerPage, 'm203-viewer');
    await filterTask(viewerPage, 'M2-05 Test-only PENDING');
    await expect(viewerPage.getByTestId('task-cancel')).toHaveCount(0);
    expect(
      await responseStatus(
        viewerPage.request.post(
          `/api/admin/v1/system-tasks/${terminal.id}/cancel`,
          {
            data: { revision: terminal.revision },
            headers: viewer,
          },
        ),
      ),
    ).toBe(403);
    const customer = await login(viewerPage, 'user', 'm205-logs-b');
    expect(
      await responseStatus(
        viewerPage.request.get('/api/user/v1/me', {
          headers: { Authorization: `Bearer ${customer.access_token}` },
        }),
      ),
    ).toBe(200);
    expect(
      await responseStatus(
        viewerPage.request.post(
          `/api/admin/v1/system-tasks/${terminal.id}/cancel`,
          {
            data: { revision: terminal.revision },
            headers: { Authorization: `Bearer ${customer.access_token}` },
          },
        ),
      ),
    ).toBe(401);
  } finally {
    await viewerContext.close();
  }
});

test('M2-05 user sees own real login failures/success and operations; all list/detail owner escapes fail', async ({
  browser,
  page,
}) => {
  await login(page, 'user', 'm205-logs-a', 'Test-only-wrong-password', 400);
  const headers = liveHeaders(page);
  const user = await login(page, 'user', 'm205-logs-a');
  headers.Authorization = `Bearer ${user.access_token}`;
  const subscriptions = await page.request.get(
    '/api/user/v1/me/subscriptions',
    {
      headers,
    },
  );
  expect(subscriptions.status()).toBe(200);
  const subscriptionBody = await subscriptions.json();
  const first = subscriptionBody.items[0];
  const changed = await page.request.put('/api/user/v1/me/subscriptions', {
    data: {
      data: { emailEnabled: true },
      messageType: first.messageType,
      revision: first.revision,
      updateMask: 'emailEnabled',
    },
    headers,
  });
  expect(changed.status()).toBe(200);
  await page.getByTestId('nav-logs').click();
  await expect(page.getByTestId('account-log-grid')).toContainText(
    /登录|Login/,
  );
  const logins = await page.request.get(
    '/api/user/v1/logs/login?page=1&pageSize=100',
    { headers },
  );
  expect(logins.status()).toBe(200);
  const loginBody = await logins.json();
  const records = loginBody.items;
  expect(records.some((r: { success: boolean }) => r.success)).toBe(true);
  expect(records.some((r: { success: boolean }) => !r.success)).toBe(true);
  expect(JSON.stringify(records)).not.toContain('Test-only-wrong-password');
  expect(
    records.every(
      (r: Record<string, unknown>) =>
        r.userId === undefined && r.requestBody === undefined,
    ),
  ).toBe(true);
  await page.getByTestId('logs-operation').click();
  await expect(page.getByTestId('account-log-grid')).toContainText(
    'notificationsubscription',
  );
  const ops = await page.request.get(
    '/api/user/v1/logs/operations?page=1&pageSize=100',
    { headers },
  );
  expect(ops.status()).toBe(200);
  const operationBody = await ops.json();
  const operations = operationBody.items;
  expect(operations.length).toBeGreaterThan(0);
  const otherContext = await browser.newContext({
    baseURL: 'https://localhost:7794/',
  });
  try {
    const otherPage = await otherContext.newPage();
    const b = await login(otherPage, 'user', 'm205-logs-b');
    const other = { Authorization: `Bearer ${b.access_token}` };
    expect(
      await responseStatus(
        otherPage.request.get(`/api/user/v1/logs/login/${records[0].id}`, {
          headers: other,
        }),
      ),
    ).toBe(404);
    expect(
      await responseStatus(
        otherPage.request.get(
          `/api/user/v1/logs/operations/${operations[0].id}`,
          { headers: other },
        ),
      ),
    ).toBe(404);
  } finally {
    await otherContext.close();
  }
  for (const suffix of [
    '?noPaging=true',
    '?pageSize=101',
    `?query=${encodeURIComponent('{"userId":"1"}')}`,
  ])
    expect(
      await responseStatus(
        page.request.get(`/api/user/v1/logs/login${suffix}`, { headers }),
      ),
    ).toBe(400);
});

test('M2-05 user log page has empty, loading and retry states', async ({
  page,
}) => {
  await login(page, 'user', 'm205-logs-b');
  // Let the grid finish its first (login log) query before switching kinds;
  // a reload during that query does not always show a second loading mask.
  const initial = page.waitForResponse(
    (r) =>
      new URL(r.url()).pathname === '/api/user/v1/logs/login' &&
      r.request().method() === 'GET',
  );
  await page.getByTestId('nav-logs').click();
  expect(await responseStatus(initial)).toBe(200);
  await expect(page.locator('.vxe-loading:visible')).toHaveCount(0);
  let release = () => {};
  const hold = new Promise<void>((resolve) => {
    release = resolve;
  });
  await page.route('**/api/user/v1/logs/operations?**', async (route) => {
    await hold;
    await route.continue();
  });
  const afterHold = page.waitForResponse(
    (r) =>
      new URL(r.url()).pathname === '/api/user/v1/logs/operations' &&
      r.request().method() === 'GET',
  );
  await page.getByTestId('logs-operation').click();
  try {
    await expect(page.locator('.vxe-loading:visible')).toBeVisible();
  } finally {
    release();
  }
  expect(await responseStatus(afterHold)).toBe(200);
  await page.unroute('**/api/user/v1/logs/operations?**');
  await expect(page.locator('.vxe-table--empty-placeholder')).toBeVisible();
  await page.route('**/api/user/v1/logs/operations?**', (route) =>
    route.fulfill({
      body: '{"code":503,"reason":"TEST_ONLY_UNAVAILABLE","message":"test-only unavailable"}',
      contentType: 'application/json',
      status: 503,
    }),
  );
  await page.getByTestId('logs-operation').click();
  await expect(page.getByTestId('account-log-error')).toBeVisible();
  await page.unroute('**/api/user/v1/logs/operations?**');
  await page.getByTestId('account-log-error').getByRole('button').click();
  await expect(page.getByTestId('account-log-error')).toHaveCount(0);
});

test('M2-05 retained admin login and operation logs show real audited requests', async ({
  page,
}) => {
  await login(page, 'admin', 'admin');
  for (const [path, api] of [
    ['login-audit-logs', 'login-audit-logs'],
    ['operation-audit-logs', 'operation-audit-logs'],
  ]) {
    const pending = page.waitForResponse(
      (r) =>
        new URL(r.url()).pathname === `/api/admin/v1/${api}` &&
        r.request().method() === 'GET',
    );
    await page.goto(`/admin/#/log/${path}`);
    expect(await responseStatus(pending)).toBe(200);
    await expect(page.locator('.vxe-table--body-wrapper')).toBeVisible();
  }
});
