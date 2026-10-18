import type { Page } from '@playwright/test';

import { expect, test } from '@playwright/test';

import { readRuntime } from './helpers';
import { login, readTestMail, responseStatus } from './m2-helpers';

// Full navigation refreshes the in-memory session and revokes its previous token.
// Observe the browser's current authenticated requests without persisting credentials.
function liveHeaders(page: Page) {
  const headers: Record<string, string> = {};
  page.on('request', (request) => {
    const value = request.headers().authorization;
    if (value) headers.Authorization = value;
  });
  return headers;
}
async function enter(page: Page, path: string, api: string) {
  const headers = liveHeaders(page);
  const response = page.waitForResponse(
    (r) => new URL(r.url()).pathname === api && r.request().method() === 'GET',
  );
  await page.goto(`/admin/#/${path}`);
  const result = await response;
  expect(result.status()).toBe(200);
  const { authorization } = await result.request().allHeaders();
  expect(Boolean(authorization)).toBe(true);
  headers.Authorization = authorization || '';
  return headers;
}
async function admin(page: Page) {
  await login(page, 'admin', 'admin');
  return enter(page, 'cdn/settings', '/api/admin/v1/settings/sections/site');
}
async function smtp(page: Page, headers: Record<string, string>) {
  const runtime = await readRuntime();
  const [host, port] = runtime.masterSMTPAddress.split(':');
  const response = await page.request.get('/api/admin/v1/settings/mail', {
    headers,
  });
  expect(response.status()).toBe(200);
  const current = await response.json();
  if (!current.configured) {
    expect(
      await responseStatus(
        page.request.put('/api/admin/v1/settings/mail', {
          data: {
            data: {
              from: 'test-only-m204@example.invalid',
              host,
              port: Number(port),
              tlsMode: 'NONE',
            },
            revision: current.revision,
            updateMask: 'host,port,from,tlsMode',
          },
          headers,
        }),
      ),
    ).toBe(200);
  }
}
async function saveSection(page: Page, section: string) {
  const pending = page.waitForResponse(
    (r) =>
      new URL(r.url()).pathname ===
        `/api/admin/v1/settings/sections/${section}` &&
      r.request().method() === 'PUT',
  );
  await page.getByTestId('section-save').click();
  expect(await responseStatus(pending)).toBe(200);
  await expect(page.getByTestId('section-success')).toBeVisible();
}
async function search(page: Page, text: string) {
  await page.getByLabel('标题', { exact: true }).fill(text);
  await page.getByRole('button', { name: /查\s*询/ }).click();
}
async function userList(page: Page, headers: Record<string, string>) {
  const result = await page.request.get(
    '/api/user/v1/messages?page=1&pageSize=100',
    { headers },
  );
  expect(result.status(), await result.text()).toBe(200);
  return result.json();
}

test('M2-04 seven setting sections persist approved fields, handle load/revision failures, and keep secrets write-only', async ({
  page,
}) => {
  const headers = await admin(page);
  let release = () => {};
  const hold = new Promise<void>((resolve) => {
    release = resolve;
  });
  await page.route('**/api/admin/v1/settings/sections/site', async (route) => {
    if (route.request().method() === 'GET') await hold;
    await route.continue();
  });
  const loaded = page.waitForResponse(
    (r) =>
      new URL(r.url()).pathname === '/api/admin/v1/settings/sections/site' &&
      r.request().method() === 'GET',
  );
  await page.reload();
  try {
    await expect(page.getByTestId('section-loading')).toBeVisible();
  } finally {
    release();
  }
  expect(await responseStatus(loaded)).toBe(200);
  await page.unroute('**/api/admin/v1/settings/sections/site');
  await expect(page.getByTestId('setting-name')).toBeVisible();
  const beforeResponse = await page.request.get(
    '/api/admin/v1/settings/sections/site',
    { headers },
  );
  expect(beforeResponse.status()).toBe(200);
  const before = await beforeResponse.json();
  await page.getByTestId('setting-name').fill('test-only-M204-site');
  await saveSection(page, 'site');
  const stale = await page.request.put('/api/admin/v1/settings/sections/site', {
    data: {
      data: { values: { name: 'test-only-stale' } },
      revision: before.revision,
      updateMask: 'name',
    },
    headers,
  });
  expect(stale.status()).toBe(409);
  const staleBody = await stale.json();
  expect(staleBody.reason).toBe('CONFLICT_REVISION');
  await page.getByRole('tab', { exact: true, name: '数据保留' }).click();
  await expect(page.getByTestId('setting-accessLogDays')).toHaveValue('');
  await page.getByTestId('setting-accessLogDays').fill('30');
  await saveSection(page, 'retention');
  await page.getByRole('tab', { exact: true, name: '用户相关' }).click();
  await expect(page.getByTestId('registration-save')).toBeVisible();
  await page.getByRole('tab', { exact: true, name: '发信配置' }).click();
  await expect(page.getByTestId('smtp-save')).toBeVisible();
  await page.getByRole('tab', { exact: true, name: '短信配置' }).click();
  await page.getByTestId('setting-provider').fill('test-only-unavailable');
  const fake = 'test-only-SMS-credential-0284';
  await page.getByTestId('setting-secret').fill(fake);
  await saveSection(page, 'sms');
  await expect(page.getByTestId('setting-secret')).toHaveValue('');
  await expect(page.getByTestId('section-secret-set')).toContainText('0284');
  const publicSMS = await page.request.get(
    '/api/admin/v1/settings/sections/sms',
    { headers },
  );
  expect(publicSMS.status()).toBe(200);
  expect(JSON.stringify(await publicSMS.json()).includes(fake)).toBe(false);
  await page.getByRole('tab', { exact: true, name: '通知模板' }).click();
  await page
    .getByTestId('setting-PACKAGE_EXPIRY-subject')
    .fill('Test-only template');
  await page
    .getByTestId('setting-PACKAGE_EXPIRY-content')
    .fill('Test-only template body');
  await saveSection(page, 'notification');
  await page.getByRole('tab', { exact: true, name: '其它配置' }).click();
  await page.getByTestId('setting-attackQpsThreshold').fill('123');
  await saveSection(page, 'misc');
  let fail = true;
  await page.route('**/api/admin/v1/settings/sections/site', async (route) => {
    if (fail && route.request().method() === 'GET') {
      fail = false;
      await route.fulfill({
        body: JSON.stringify({
          code: 503,
          message: 'test-only read failure',
          reason: 'TEST_ONLY_READ_FAILURE',
        }),
        contentType: 'application/json',
        status: 503,
      });
    } else await route.continue();
  });
  await page.getByRole('tab', { exact: true, name: '站点配置' }).click();
  await expect(page.getByTestId('section-load-error')).toBeVisible();
  await page.getByTestId('section-load-error').getByRole('button').click();
  await expect(page.getByTestId('setting-name')).toHaveValue(
    'test-only-M204-site',
  );
});

test('M2-04 announcement editor persists rich text, hides unpublished items, sanitizes popups and rejects unsafe links', async ({
  context,
  page,
}) => {
  let headers = await admin(page);
  headers = await enter(
    page,
    'cdn/announcements',
    '/api/admin/v1/announcements',
  );
  await search(page, 'test-only-M204-announcement');
  await expect(page.getByTestId('announcements-grid')).toContainText(
    '暂无数据',
  );
  await page.getByTestId('announcement-create').click();
  await expect(page.getByTestId('announcement-form')).toBeVisible();
  await page
    .getByTestId('announcement-title')
    .fill('test-only-M204-announcement');
  await page.getByTestId('announcement-link').fill('/account/profile');
  await page
    .locator('.ProseMirror[contenteditable="true"]')
    .fill('Test-only rich announcement');
  await expect(page.getByTestId('announcement-title')).toHaveValue(
    'test-only-M204-announcement',
  );
  await page.getByTestId('announcement-visible').click();
  await page.getByTestId('announcement-popup').click();
  const pending = page.waitForResponse(
    (r) =>
      new URL(r.url()).pathname === '/api/admin/v1/announcements' &&
      r.request().method() === 'POST',
  );
  await page
    .getByRole('dialog')
    .getByRole('button', { name: /确\s*认/ })
    .click();
  const response = await pending;
  expect(response.status()).toBe(200);
  const created = await response.json();
  await expect(page.getByRole('dialog')).not.toBeVisible();
  expect(created.content.includes('Test-only rich announcement')).toBe(true);
  const unsafe = await page.request.put(
    `/api/admin/v1/announcements/${created.id}`,
    {
      data: {
        data: { link: 'javascript:alert(1)' },
        revision: created.revision,
        updateMask: 'link',
      },
      headers,
    },
  );
  expect(unsafe.status()).toBe(400);
  const current = await page.request.put(
    `/api/admin/v1/announcements/${created.id}`,
    {
      data: {
        data: {
          content:
            '<p>Test-only safe body</p><img src="x" onerror="window.__M204XSS=true"><script>window.__M204XSS=true</script>',
        },
        revision: created.revision,
        updateMask: 'content',
      },
      headers,
    },
  );
  expect(current.status()).toBe(200);
  const hidden = await page.request.post('/api/admin/v1/announcements', {
    data: {
      data: {
        content: '<p>Hidden body</p>',
        style: 'INFO',
        title: 'test-only-M204-hidden',
        visible: false,
      },
    },
    headers,
  });
  expect(hidden.status()).toBe(200);
  const hiddenBody = await hidden.json();
  const userPage = await context.newPage();
  const userHeaders = liveHeaders(userPage);
  const user = await login(userPage, 'user', 'm204-messages-a');
  expect(Boolean(user.access_token)).toBe(true);
  await userPage.goto('/announcements');
  await expect(userPage.getByTestId('announcement-body')).toContainText(
    'Test-only safe body',
  );
  await expect(userPage.getByTestId('announcement-link')).toHaveAttribute(
    'href',
    '/account/profile',
  );
  expect(
    await userPage.evaluate(() =>
      Boolean((window as { __M204XSS?: boolean } & Window).__M204XSS),
    ),
  ).toBe(false);
  await expect(
    userPage.getByTestId('announcement-body').locator('script,[onerror]'),
  ).toHaveCount(0);
  await userPage.getByRole('button', { name: /关\s*闭/ }).click();
  await expect(userPage.getByTestId('user-announcements')).not.toContainText(
    'test-only-M204-hidden',
  );
  const denied = await userPage.request.get(
    `/api/user/v1/announcements/${hiddenBody.id}`,
    { headers: userHeaders },
  );
  expect(denied.status(), await denied.text()).toBe(404);
});

test('M2-04 durable internal delivery reaches isolated customer inboxes and read actions cannot cross owners', async ({
  context,
  page,
}) => {
  const headers = await admin(page);
  const customers = await page.request.get(
    '/api/admin/v1/customers?page=1&pageSize=100',
    { headers },
  );
  expect(customers.status()).toBe(200);
  const customerBody = await customers.json();
  const accounts = customerBody.items as {
    userId: string;
    username: string;
  }[];
  const a = accounts.find((row) => row.username === 'm204-messages-a');
  const b = accounts.find((row) => row.username === 'm204-messages-b');
  expect(Boolean(a && b)).toBe(true);
  const userPage = await context.newPage();
  const userHeaders = liveHeaders(userPage);
  const user = await login(userPage, 'user', 'm204-messages-a');
  expect(Boolean(user.access_token)).toBe(true);
  await userPage.goto('/messages');
  await expect(userPage.getByTestId('user-messages')).toBeVisible();
  for (const [target, title] of [
    [a?.userId, 'test-only-M204-message-A'],
    [b?.userId, 'test-only-M204-message-B'],
  ] as const) {
    expect(
      await responseStatus(
        page.request.post('/api/admin/v1/internal-message/send', {
          data: {
            content: '<p>Test-only owned body</p>',
            recipientUserId: Number(target),
            title,
            type: 'NOTIFICATION',
          },
          headers,
        }),
      ),
    ).toBe(200);
  }
  await expect
    .poll(
      async () => {
        const list = await userList(userPage, userHeaders);
        return (list.items as { title: string }[]).some(
          (row) => row.title === 'test-only-M204-message-A',
        );
      },
      { timeout: 30_000 },
    )
    .toBe(true);
  const first = await userList(userPage, userHeaders);
  const message = first.items.find(
    (row: { title: string }) => row.title === 'test-only-M204-message-A',
  );
  expect(Boolean(message)).toBe(true);
  expect(
    first.items.some(
      (row: { title: string }) => row.title === 'test-only-M204-message-B',
    ),
  ).toBe(false);
  await userPage.reload();
  await expect(userPage.getByTestId('user-messages')).toContainText(
    'test-only-M204-message-A',
  );
  const row = userPage
    .locator('.vxe-table--main-wrapper .vxe-body--row')
    .filter({ hasText: 'test-only-M204-message-A' })
    .first();
  await row.getByTestId('user-record-open').click();
  await expect(userPage.getByTestId('user-message-body')).toContainText(
    'Test-only owned body',
  );
  await userPage.getByTestId('message-mark-read').click();
  await expect(userPage.getByTestId('message-read-status')).toHaveText('已读');
  await userPage.goto('/messages');
  await userPage.getByTestId('messages-read-all').click();
  const readAll = userPage.waitForResponse(
    (r) =>
      new URL(r.url()).pathname === '/api/user/v1/messages/read-all' &&
      r.request().method() === 'POST',
  );
  await userPage.locator('.ant-popconfirm .ant-btn-primary').click();
  expect(await responseStatus(readAll)).toBe(200);
  const list = await userList(userPage, userHeaders);
  expect(list.items.length).toBeGreaterThan(0);
  expect(
    list.items.every((item: { readAt?: string }) => Boolean(item.readAt)),
  ).toBe(true);
  const otherPage = await context.newPage();
  const otherHeaders = liveHeaders(otherPage);
  const other = await login(otherPage, 'user', 'm204-messages-b');
  expect(Boolean(other.access_token)).toBe(true);
  await expect(otherPage.getByTestId('user-security')).toBeVisible();
  for (const [method, path] of [
    ['GET', `/api/user/v1/messages/${message.id}`],
    ['POST', `/api/user/v1/messages/${message.id}/read`],
  ] as const) {
    const rejected = await otherPage.request.fetch(path, {
      data: method === 'POST' ? {} : undefined,
      headers: otherHeaders,
      method,
    });
    expect(rejected.status()).toBe(404);
  }
  expect(
    await responseStatus(
      otherPage.request.get('/api/user/v1/messages?noPaging=true', {
        headers: otherHeaders,
      }),
    ),
  ).toBe(400);
  expect(
    await responseStatus(
      otherPage.request.get('/api/user/v1/messages', {
        headers: otherHeaders,
        params: { query: JSON.stringify({ userId: a?.userId }) },
      }),
    ),
  ).toBe(400);
  await enter(page, 'cdn/messages', '/api/admin/v1/customer-messages');
  await expect(page.getByTestId('message-grid')).toContainText(
    'test-only-M204-message-A',
  );
});

test('M2-04 U-028 saves unavailable preferences and serializes rapid checkbox changes without stale overwrite', async ({
  page,
}) => {
  const headers = liveHeaders(page);
  const session = await login(page, 'user', 'm204-subscriptions');
  expect(Boolean(session.access_token)).toBe(true);
  let fail = true;
  await page.route('**/api/user/v1/me/subscriptions', async (route) => {
    if (fail && route.request().method() === 'GET') {
      fail = false;
      await route.fulfill({
        body: JSON.stringify({
          code: 503,
          message: 'test-only read failure',
          reason: 'TEST_ONLY_READ_FAILURE',
        }),
        contentType: 'application/json',
        status: 503,
      });
    } else await route.continue();
  });
  await page.goto('/account/subscriptions');
  await expect(page.getByTestId('subscriptions-error')).toBeVisible();
  await page.getByTestId('subscriptions-error').getByRole('button').click();
  const selector = 'MESSAGE_TYPE_PACKAGE_EXPIRY';
  await expect(
    page.getByTestId(`subscription-email-${selector}`),
  ).not.toBeChecked();
  let release = () => {};
  const hold = new Promise<void>((resolve) => {
    release = resolve;
  });
  let first = true;
  await page.unroute('**/api/user/v1/me/subscriptions');
  await page.route('**/api/user/v1/me/subscriptions', async (route) => {
    if (route.request().method() === 'PUT' && first) {
      first = false;
      await hold;
    }
    await route.continue();
  });
  const started = page.waitForRequest(
    (r) =>
      new URL(r.url()).pathname === '/api/user/v1/me/subscriptions' &&
      r.method() === 'PUT',
  );
  await page.getByTestId(`subscription-email-${selector}`).check();
  await started;
  await page.getByTestId(`subscription-email-${selector}`).uncheck();
  const firstResult = page.waitForResponse(
    (r) =>
      new URL(r.url()).pathname === '/api/user/v1/me/subscriptions' &&
      r.request().method() === 'PUT' &&
      r.request().postDataJSON().data.emailEnabled === true,
  );
  const final = page.waitForResponse(
    (r) =>
      new URL(r.url()).pathname === '/api/user/v1/me/subscriptions' &&
      r.request().method() === 'PUT' &&
      r.request().postDataJSON().data.emailEnabled === false,
  );
  release();
  const initial = await firstResult;
  expect(initial.status(), await initial.text()).toBe(200);
  expect(await responseStatus(final)).toBe(200);
  await expect(
    page.getByTestId(`subscription-email-${selector}`),
  ).not.toBeChecked();
  const saved = page.waitForResponse(
    (r) =>
      new URL(r.url()).pathname === '/api/user/v1/me/subscriptions' &&
      r.request().method() === 'PUT',
  );
  await page.getByTestId(`subscription-email-${selector}`).check();
  expect(await responseStatus(saved)).toBe(200);
  await expect(page.getByTestId(`delivery-email-${selector}`)).toContainText(
    '联系人尚未验证',
  );
  const smsSaved = page.waitForResponse(
    (r) =>
      new URL(r.url()).pathname === '/api/user/v1/me/subscriptions' &&
      r.request().method() === 'PUT',
  );
  await page.getByTestId(`subscription-sms-${selector}`).check();
  expect(await responseStatus(smsSaved)).toBe(200);
  await expect(page.getByTestId('subscriptions-saved')).toContainText(
    '订阅意愿已保存',
  );
  const result = await page.request.get('/api/user/v1/me/subscriptions', {
    headers,
  });
  expect(result.status()).toBe(200);
  const resultBody = await result.json();
  const preference = resultBody.items.find(
    (row: { messageType: string }) => row.messageType === selector,
  );
  expect(preference.emailEnabled).toBe(true);
  expect(preference.emailDeliverable).toBe(false);
  expect(preference.smsEnabled).toBe(true);
  expect(preference.smsDeliverable).toBe(false);
  await page.reload();
  await expect(
    page.getByTestId(`subscription-email-${selector}`),
  ).toBeChecked();
});

test('M2-04 explicit test mail bypasses business subscriptions and exposes only safe task results', async ({
  context,
  page,
}) => {
  const headers = await admin(page);
  await smtp(page, headers);
  const target = 'm204-subscriptions@example.invalid';
  const previousMail = await readTestMail(target);
  const count = previousMail.length;
  await page.getByRole('tab', { exact: true, name: '发信配置' }).click();
  await page.getByTestId('smtp-test-email').fill(target);
  const queued = page.waitForResponse(
    (r) => new URL(r.url()).pathname === '/api/admin/v1/settings/mail/test',
  );
  await page.getByTestId('smtp-test').click();
  expect(await responseStatus(queued)).toBe(200);
  await expect
    .poll(
      async () => {
        const messages = await readTestMail(target);
        return messages.length;
      },
      { timeout: 30_000 },
    )
    .toBeGreaterThan(count);
  const taskHeaders = await enter(
    page,
    'cdn/notifications',
    '/api/admin/v1/notification-tasks',
  );
  await expect(page.getByTestId('notification-grid')).toContainText(
    'CDN-Go SMTP test',
  );
  await expect
    .poll(
      async () => {
        const response = await page.request.get(
          '/api/admin/v1/notification-tasks?page=1&pageSize=100',
          { headers: taskHeaders },
        );
        expect(response.status()).toBe(200);
        const body = await response.json();
        return body.items.some(
          (row: { messageType: string; status: string }) =>
            row.messageType === 'SMTP_TEST' && row.status === 'SUCCEEDED',
        );
      },
      { timeout: 30_000 },
    )
    .toBe(true);
  await page.getByTestId('system-record-open').first().click();
  await expect(page.getByTestId('system-record-detail')).toBeVisible();
  await expect(page.getByTestId('system-record-detail')).not.toContainText(
    'test-only-SMS-credential',
  );
  const userPage = await context.newPage();
  const customer = await login(userPage, 'user', 'm204-subscriptions');
  const profile = await userPage.request.get('/api/user/v1/me/profile', {
    headers: { Authorization: `Bearer ${customer.access_token}` },
  });
  expect(profile.status()).toBe(200);
  const profileBody = await profile.json();
  expect(profileBody.emailVerified).toBe(false);
});

test('M2-04 new module permissions keep viewer writes and cross-portal access denied', async ({
  page,
}) => {
  await login(page, 'admin', 'm203-viewer');
  const headers = await enter(
    page,
    'cdn/announcements',
    '/api/admin/v1/announcements',
  );
  await expect(page.getByTestId('announcement-create')).toHaveCount(0);
  await expect(page.getByTestId('announcement-edit')).toHaveCount(0);
  expect(
    await responseStatus(
      page.request.post('/api/admin/v1/announcements', {
        data: {
          data: {
            content: 'test-only',
            style: 'INFO',
            title: 'test-only-denied',
          },
        },
        headers,
      }),
    ),
  ).toBe(403);
  expect(
    await responseStatus(
      page.request.get('/api/admin/v1/settings/sections/site', { headers }),
    ),
  ).toBe(403);
  expect(
    await responseStatus(
      page.request.get('/api/user/v1/me/subscriptions', { headers }),
    ),
  ).toBe(401);
});
