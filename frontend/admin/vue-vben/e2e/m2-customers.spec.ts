import type { Page } from '@playwright/test';

import { expect, test } from '@playwright/test';

import { readRuntime } from './helpers';
import { emailCode, login, readTestMail, responseStatus } from './m2-helpers';

async function administrator(page: Page, configure = true) {
  const session = await login(page, 'admin', 'admin');
  const headers = { Authorization: `Bearer ${session.access_token}` };
  if (configure) {
    const runtime = await readRuntime();
    const [host, port] = runtime.masterSMTPAddress.split(':');
    expect(host).toBe('127.0.0.1');
    const current = await page.request.get('/api/admin/v1/settings/mail', {
      headers,
    });
    expect(current.status()).toBe(200);
    const mail = await current.json();
    if (!mail.configured) {
      expect(
        await responseStatus(
          page.request.put('/api/admin/v1/settings/mail', {
            data: {
              data: {
                from: 'test-only-master@example.invalid',
                host,
                port: Number(port),
                tlsMode: 'NONE',
              },
              revision: mail.revision,
              updateMask: 'host,port,tlsMode,from',
            },
            headers,
          }),
        ),
      ).toBe(200);
    }
    const registration = await page.request.get(
      '/api/admin/v1/settings/registration',
      { headers },
    );
    expect(registration.status()).toBe(200);
    const config = await registration.json();
    if (!config.enabled)
      expect(
        await responseStatus(
          page.request.put('/api/admin/v1/settings/registration', {
            data: {
              data: { enabled: true },
              revision: config.revision,
              updateMask: 'enabled',
            },
            headers,
          }),
        ),
      ).toBe(200);
  }
  return headers;
}
async function rowAction(page: Page, text: string, action: string) {
  const row = page
    .locator('.vxe-table--main-wrapper .vxe-body--row')
    .filter({ hasText: text })
    .first();
  await expect(row).toBeVisible();
  const id = await row.getAttribute('rowid');
  expect(Boolean(id)).toBe(true);
  await page
    .locator(`tr[rowid="${id}"] [data-testid="${action}"]:visible`)
    .click();
}
async function saveDrawer(page: Page, path: string) {
  const response = page.waitForResponse(
    (r) =>
      new URL(r.url()).pathname === path &&
      ['POST', 'PUT'].includes(r.request().method()),
  );
  await page
    .getByRole('dialog')
    .getByRole('button', { name: /保\s*存/ })
    .click();
  return response;
}

test('M2-02 real settings configure one SMTP source, queue a test email, and switch the default group', async ({
  page,
}) => {
  const headers = await administrator(page, false);
  const runtime = await readRuntime();
  await page.goto('/admin/#/cdn/registration-settings');
  await expect(page.getByTestId('cdn-settings')).toBeVisible();
  await expect(page.getByTestId('smtp-unconfigured')).toBeVisible();
  const [host, port] = runtime.masterSMTPAddress.split(':');
  await page.getByTestId('smtp-host').fill(host || '');
  await page.getByTestId('smtp-port').fill(port || '');
  await page.getByTestId('smtp-from').fill('test-only-master@example.invalid');
  await page.getByTestId('smtp-tls').click();
  await page.getByTitle('NONE', { exact: true }).click();
  const fake = 'Test-only-SMTP-credential-0042';
  await page.getByTestId('smtp-password').fill(fake);
  const saved = page.waitForResponse(
    (r) =>
      new URL(r.url()).pathname === '/api/admin/v1/settings/mail' &&
      r.request().method() === 'PUT',
  );
  await page.getByTestId('smtp-save').click();
  expect(await responseStatus(saved)).toBe(200);
  await expect(page.getByTestId('smtp-configured')).toBeVisible();
  await expect(page.getByTestId('smtp-password')).toHaveValue('');
  const publicMail = await page.request.get('/api/admin/v1/settings/mail', {
    headers,
  });
  const dto = await publicMail.json();
  expect(JSON.stringify(dto).includes(fake)).toBe(false);
  expect(dto.hasPassword).toBe(true);
  expect(dto.passwordLastFour).toBe('0042');
  const target = 'm202-test-mail@example.invalid';
  const existingMail = await readTestMail(target);
  const count = existingMail.length;
  await page.getByTestId('smtp-test-email').fill(target);
  const queued = page.waitForResponse(
    (r) => new URL(r.url()).pathname === '/api/admin/v1/settings/mail/test',
  );
  await page.getByTestId('smtp-test').click();
  expect(await responseStatus(queued)).toBe(200);
  await expect
    .poll(
      async () => {
        const received = await readTestMail(target);
        return received.length;
      },
      { timeout: 30_000 },
    )
    .toBeGreaterThan(count);
  await page.getByTestId('registration-enabled').click();
  const enabled = page.waitForResponse(
    (r) =>
      new URL(r.url()).pathname === '/api/admin/v1/settings/registration' &&
      r.request().method() === 'PUT',
  );
  await page.getByTestId('registration-save').click();
  expect(await responseStatus(enabled)).toBe(200);
  await page.goto('/admin/#/cdn/user-groups');
  await page.getByTestId('group-create').click();
  await page.getByTestId('group-name').fill('test-only-m202-default');
  expect(
    await responseStatus(saveDrawer(page, '/api/admin/v1/user-groups')),
  ).toBe(200);
  await expect(page.getByRole('dialog')).not.toBeVisible();
  await rowAction(page, 'test-only-m202-default', 'group-set-default');
  const switched = page.waitForResponse(
    (response) =>
      new URL(response.url()).pathname.endsWith('/default') &&
      response.request().method() === 'POST',
  );
  await page.locator('.ant-popconfirm .ant-btn-primary').click();
  expect(await responseStatus(switched)).toBe(200);
  const groups = await page.request.get(
    '/api/admin/v1/user-groups?page=1&pageSize=100',
    { headers },
  );
  expect(groups.status()).toBe(200);
  const groupList = await groups.json();
  expect(
    groupList.items.filter((g: { isDefault: boolean }) => g.isDefault),
  ).toHaveLength(1);
  expect(
    groupList.items.find((g: { isDefault: boolean }) => g.isDefault).name,
  ).toBe('test-only-m202-default');
});

test('M2-02 R-AUTH-03 real email registration enforces codes and enters the current default group', async ({
  context,
  page,
}) => {
  const headers = await administrator(page);
  const user = await context.newPage();
  const email = 'm202-register@example.invalid';
  const password = 'Test-only-M202-register-password7!';
  await user.goto('/auth/register');
  await expect(user.getByTestId('user-register')).toBeVisible();
  await user.getByTestId('register-username').fill('m202-registered');
  await user.getByTestId('register-email').fill(email);
  await user.getByTestId('register-password').fill(password);
  const existingMail = await readTestMail(email);
  const count = existingMail.length;
  const sent = user.waitForResponse(
    (r) => new URL(r.url()).pathname === '/api/user/v1/registration/code',
  );
  await user.getByTestId('register-send-code').click();
  expect(await responseStatus(sent)).toBe(200);
  const code = await emailCode(email, count);
  await user
    .getByTestId('register-code')
    .fill(code === '000000' ? '111111' : '000000');
  let submitted = user.waitForResponse(
    (r) => new URL(r.url()).pathname === '/api/user/v1/register',
  );
  await user.getByTestId('register-submit').click();
  expect(await responseStatus(submitted)).toBe(400);
  await expect(user.getByTestId('registration-error')).toBeVisible();
  await user.getByTestId('register-code').fill(code);
  submitted = user.waitForResponse(
    (r) => new URL(r.url()).pathname === '/api/user/v1/register',
  );
  await user.getByTestId('register-submit').click();
  expect(await responseStatus(submitted)).toBe(200);
  await expect(user).toHaveURL(/\/auth\/login/);
  const session = await login(user, 'user', email, password);
  await user.goto('/account/profile');
  await expect(user.getByTestId('profile-email')).toHaveText(email);
  await expect(user.getByTestId('profile-verified')).toHaveText('已验证');
  for (const path of [
    '/api/admin/v1/customers',
    '/api/admin/v1/user-groups',
    '/api/admin/v1/settings/mail',
  ])
    expect(
      await responseStatus(
        user.request.get(path, {
          headers: { Authorization: `Bearer ${session.access_token}` },
        }),
      ),
    ).toBe(401);
  const list = await page.request.get(
    '/api/admin/v1/customers?page=1&pageSize=100',
    { headers },
  );
  const customers = await list.json();
  const customer = customers.items.find(
    (c: { email: string }) => c.email === email,
  );
  expect(Boolean(customer)).toBe(true);
  const config = await page.request.get('/api/admin/v1/settings/registration', {
    headers,
  });
  const current = await config.json();
  expect(customer.userGroupId).toBe(current.defaultUserGroupId);
});

test('M2-02 U-026 admin-created email stays unverified; self binding and admin replacement revoke old credentials', async ({
  context,
  page,
}) => {
  const headers = await administrator(page);
  const user = await context.newPage();
  const runtime = await readRuntime();
  const email = 'm202-manual@example.invalid';
  await page.goto('/admin/#/cdn/customers');
  await page.getByTestId('customer-create').click();
  await page.getByTestId('customer-username').fill('m202-manual');
  await page.getByTestId('customer-email').fill(email);
  await page.getByTestId('customer-password').fill(runtime.password);
  expect(
    await responseStatus(saveDrawer(page, '/api/admin/v1/customers')),
  ).toBe(200);
  await expect(page.getByRole('dialog')).not.toBeVisible();
  await login(user, 'user', email, undefined, 400);
  await login(user, 'user', 'm202-manual');
  await user.goto('/account/profile');
  await expect(user.getByTestId('profile-verified')).toHaveText('待验证');
  await user.getByTestId('binding-email').fill(email);
  await user.getByTestId('binding-password').fill(runtime.password);
  const existingMail = await readTestMail(email);
  const count = existingMail.length;
  const sent = user.waitForResponse(
    (r) => new URL(r.url()).pathname === '/api/user/v1/me/email/code',
  );
  await user.getByTestId('binding-send-code').click();
  expect(await responseStatus(sent)).toBe(200);
  await user.getByTestId('binding-code').fill(await emailCode(email, count));
  const bound = user.waitForResponse(
    (r) => new URL(r.url()).pathname === '/api/user/v1/me/email',
  );
  await user.getByTestId('binding-submit').click();
  await user.locator('.ant-modal-confirm .ant-btn-primary').click();
  expect(await responseStatus(bound)).toBe(200);
  await expect(user).toHaveURL(/\/auth\/login/);
  const session = await login(user, 'user', email);
  await user.goto('/account/profile');
  await expect(user.getByTestId('profile-verified')).toHaveText('已验证');
  const detail = page.waitForResponse(
    (response) =>
      new URL(response.url()).pathname.startsWith('/api/admin/v1/customers/') &&
      response.request().method() === 'GET',
  );
  await rowAction(page, 'm202-manual', 'customer-edit');
  expect(await responseStatus(detail)).toBe(200);
  await expect(page.getByTestId('customer-form')).toBeVisible();
  await page
    .getByTestId('customer-email')
    .fill('m202-admin-replaced@example.invalid');
  const changed = page.waitForResponse(
    (r) =>
      new URL(r.url()).pathname.startsWith('/api/admin/v1/customers/') &&
      r.request().method() === 'PUT',
  );
  await page
    .getByRole('dialog')
    .getByRole('button', { name: /保\s*存/ })
    .click();
  await page.locator('.ant-modal-confirm .ant-btn-primary').click();
  expect(await responseStatus(changed)).toBe(200);
  expect(
    await responseStatus(
      user.request.get('/api/user/v1/me', {
        headers: { Authorization: `Bearer ${session.access_token}` },
      }),
    ),
  ).toBe(401);
  expect(
    await responseStatus(
      user.request.post('/api/user/v1/refresh-token', {
        data: { grant_type: 'refresh_token' },
      }),
    ),
  ).toBe(401);
  await login(user, 'user', email, undefined, 400);
  await login(
    user,
    'user',
    'm202-admin-replaced@example.invalid',
    undefined,
    400,
  );
  const data = await page.request.get(
    '/api/admin/v1/customers?page=1&pageSize=100',
    { headers },
  );
  const rows = await data.json();
  expect(
    rows.items.find((r: { username: string }) => r.username === 'm202-manual')
      .emailVerified,
  ).toBe(false);
});

test('M2-02 R-AUTH-04 real mail reset invalidates prior sessions and preserves email ownership', async ({
  context,
  page,
}) => {
  await administrator(page);
  const user = await context.newPage();
  const old = await login(user, 'user', 'm202-recovery');
  const email = 'm202-recovery@example.invalid';
  const existingMail = await readTestMail(email);
  const count = existingMail.length;
  await user.goto('/auth/forgot-password');
  await user.getByTestId('forgot-email').fill(email);
  const sent = user.waitForResponse(
    (r) => new URL(r.url()).pathname === '/api/user/v1/forgot-password',
  );
  await user.getByTestId('forgot-submit').click();
  expect(await responseStatus(sent)).toBe(200);
  await expect(user.getByTestId('forgot-sent')).toBeVisible();
  const code = await emailCode(email, count);
  await user.goto('/auth/reset-password');
  await user.getByTestId('reset-email').fill(email);
  await user.getByTestId('reset-code').fill(code);
  await user
    .getByTestId('reset-password')
    .fill('Test-only-M202-reset-password8!');
  const reset = user.waitForResponse(
    (r) => new URL(r.url()).pathname === '/api/user/v1/reset-password',
  );
  await user.getByTestId('reset-submit').click();
  expect(await responseStatus(reset)).toBe(200);
  await expect(user).toHaveURL(/\/auth\/login/);
  expect(
    await responseStatus(
      user.request.get('/api/user/v1/me', {
        headers: { Authorization: `Bearer ${old.access_token}` },
      }),
    ),
  ).toBe(401);
  expect(
    await responseStatus(
      user.request.post('/api/user/v1/refresh-token', {
        data: { grant_type: 'refresh_token' },
      }),
    ),
  ).toBe(401);
  await login(user, 'user', email, 'Test-only-M202-reset-password8!');
  await user.goto('/account/profile');
  await expect(user.getByTestId('profile-verified')).toHaveText('已验证');
});

test('M2-02 list empty and read-error retry states; populated group deletion is rejected', async ({
  page,
}) => {
  await administrator(page);
  await page.goto('/admin/#/cdn/user-groups');
  await page.route(
    '**/api/admin/v1/user-groups?*',
    async (route) => {
      await route.fulfill({
        body: JSON.stringify({
          code: 500,
          message: 'Test-only read failure',
          reason: 'TEST_ONLY_READ_FAILURE',
        }),
        contentType: 'application/json',
        status: 500,
      });
    },
    { times: 1 },
  );
  await page.reload();
  await expect(page.getByTestId('groups-error')).toBeVisible();
  await page.getByTestId('groups-error').getByRole('button').click();
  await expect(page.getByTestId('groups-error')).toHaveCount(0);
  await page
    .getByLabel('名称', { exact: true })
    .fill('test-only-never-created-group');
  const empty = page.waitForResponse(
    (r) =>
      new URL(r.url()).pathname === '/api/admin/v1/user-groups' &&
      (new URL(r.url()).searchParams.get('query') || '').includes(
        'test-only-never-created-group',
      ),
  );
  await page
    .getByRole('button', { exact: true, name: /搜\s*索|查\s*询/ })
    .click();
  const result = await empty;
  expect(result.status()).toBe(200);
  const emptyResult = await result.json();
  expect(emptyResult.items).toHaveLength(0);
  await expect(
    page
      .locator('main')
      .getByText('暂无数据', { exact: true })
      .filter({ visible: true }),
  ).toBeVisible();
  // Reload restores a rotated session; use the actual successful page request's principal.
  const currentHeaders = await result.request().allHeaders();
  const authorization = currentHeaders.authorization;
  expect(Boolean(authorization)).toBe(true);
  const headers = { Authorization: authorization || '' };
  const groups = await page.request.get(
    '/api/admin/v1/user-groups?page=1&pageSize=100',
    { headers },
  );
  expect(groups.status()).toBe(200);
  const rows = await groups.json();
  const defaultGroup = rows.items.find(
    (g: { isDefault: boolean }) => g.isDefault,
  );
  expect(
    await responseStatus(
      page.request.delete(`/api/admin/v1/user-groups/${defaultGroup.id}`, {
        headers,
      }),
    ),
  ).toBe(409);
});

test('M2-02 registration closed and configuration/profile read failures recover through real retry', async ({
  context,
  page,
}) => {
  const headers = await administrator(page);
  const config = await page.request.get('/api/admin/v1/settings/registration', {
    headers,
  });
  const current = await config.json();
  expect(
    await responseStatus(
      page.request.put('/api/admin/v1/settings/registration', {
        data: {
          data: { enabled: false },
          revision: current.revision,
          updateMask: 'enabled',
        },
        headers,
      }),
    ),
  ).toBe(200);
  const user = await context.newPage();
  await user.goto('/auth/register');
  await expect(user.getByTestId('registration-closed')).toBeVisible();
  await expect(user.getByTestId('register-submit')).toHaveCount(0);
  const latest = await page.request.get('/api/admin/v1/settings/registration', {
    headers,
  });
  const disabled = await latest.json();
  expect(
    await responseStatus(
      page.request.put('/api/admin/v1/settings/registration', {
        data: {
          data: { enabled: true },
          revision: disabled.revision,
          updateMask: 'enabled',
        },
        headers,
      }),
    ),
  ).toBe(200);
  await user.route(
    '**/api/user/v1/registration',
    async (route) => {
      await route.fulfill({
        body: JSON.stringify({
          code: 500,
          message: 'Test-only read failure',
          reason: 'TEST_ONLY_READ_FAILURE',
        }),
        contentType: 'application/json',
        status: 500,
      });
    },
    { times: 1 },
  );
  await user.reload();
  await expect(user.getByTestId('registration-load-error')).toBeVisible();
  await user.getByTestId('registration-retry').click();
  await expect(user.getByTestId('register-submit')).toBeVisible();
  await login(user, 'user', 'm202-profile');
  await user.route(
    '**/api/user/v1/me/profile',
    async (route) => {
      await route.fulfill({
        body: JSON.stringify({
          code: 500,
          message: 'Test-only read failure',
          reason: 'TEST_ONLY_READ_FAILURE',
        }),
        contentType: 'application/json',
        status: 500,
      });
    },
    { times: 1 },
  );
  await user.goto('/account/profile');
  await expect(user.getByTestId('profile-error')).toBeVisible();
  await user.getByTestId('profile-retry').click();
  await expect(user.getByTestId('profile-email')).toHaveText(
    'm202-profile@example.invalid',
  );
});
