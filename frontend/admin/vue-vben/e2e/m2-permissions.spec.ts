import type { Page } from '@playwright/test';

import { expect, test } from '@playwright/test';

import { login, responseStatus } from './m2-helpers';

type RoleRow = { code: string; id: number; name?: string };
function requiredRole<T extends RoleRow>(rows: T[], code: string): T {
  const role = rows.find((row) => row.code === code);
  if (!role) throw new Error(`Missing test role ${code}`);
  return role;
}

async function enter(page: Page, path: string, api: string) {
  const pending = page.waitForResponse(
    (r) => new URL(r.url()).pathname === api && r.request().method() === 'GET',
  );
  await page.goto(`/admin/#/${path}`);
  const response = await pending;
  expect(response.status()).toBe(200);
  const { authorization } = await response.request().allHeaders();
  expect(Boolean(authorization)).toBe(true);
  if (!authorization)
    throw new Error('The isolated request has no authorization header');
  return { headers: { Authorization: authorization }, response };
}

async function roleAction(page: Page, code: string) {
  const row = page
    .locator('.vxe-table--main-wrapper .vxe-body--row')
    .filter({ hasText: code })
    .first();
  await expect(row).toBeVisible();
  const rowid = await row.getAttribute('rowid');
  expect(Boolean(rowid)).toBe(true);
  await page
    .locator(`tr[rowid="${rowid}"] [data-testid="role-edit"]:visible`)
    .click();
}

test('M2-03 built-in roles show read-only policies, save metadata, and reject all five permission edits', async ({
  page,
}) => {
  await login(page, 'admin', 'admin');
  const { headers, response } = await enter(
    page,
    'permission/roles',
    '/api/admin/v1/roles',
  );
  const listBody = await response.json();
  const before = listBody.items as {
    code: string;
    id: number;
    name: string;
  }[];
  const viewer = requiredRole(before, 'cdn_viewer');
  expect(Boolean(viewer)).toBe(true);
  let release = () => {};
  const hold = new Promise<void>((resolve) => {
    release = resolve;
  });
  await page.route(`**/api/admin/v1/roles/${viewer.id}`, async (route) => {
    if (route.request().method() === 'GET') await hold;
    await route.continue();
  });
  await roleAction(page, 'cdn_viewer');
  const dialog = page.getByRole('dialog');
  try {
    await expect(dialog.getByTestId('role-form-loading')).toBeVisible();
  } finally {
    release();
  }
  await expect(dialog.getByTestId('role-policy-readonly')).toBeVisible();
  await expect(dialog.getByLabel(/角色值/)).toBeDisabled();
  await expect(dialog.locator('.ant-tree-checkbox').first()).toHaveClass(
    /ant-tree-checkbox-disabled/,
  );
  await dialog.getByLabel(/角色名称/).fill('test-only-M203-viewer');
  const saved = page.waitForResponse(
    (r) =>
      new URL(r.url()).pathname === `/api/admin/v1/roles/${viewer.id}` &&
      r.request().method() === 'PUT',
  );
  await dialog.getByRole('button', { name: /确\s*认/ }).click();
  const result = await saved;
  expect(result.status()).toBe(200);
  const sent = result.request().postDataJSON();
  expect(sent.data.permissions).toBeUndefined();
  expect(sent.data.code).toBeUndefined();
  await expect(page.getByRole('dialog')).not.toBeVisible();
  for (const code of [
    'super_admin',
    'cdn_operator',
    'cdn_finance',
    'cdn_viewer',
    'cdn_customer',
  ]) {
    const row = requiredRole(before, code);
    expect(Boolean(row)).toBe(true);
    for (const permissions of [[], [1]]) {
      expect(
        await responseStatus(
          page.request.put(`/api/admin/v1/roles/${row.id}`, {
            data: { data: { permissions }, updateMask: 'permissions' },
            headers,
          }),
        ),
      ).toBe(403);
    }
  }
  const synced = await page.request.post(
    '/api/admin/v1/permissions/sync:perms',
    { data: {}, headers },
  );
  expect(synced.status()).toBe(200);
  const current = await page.request.get('/api/admin/v1/roles', { headers });
  expect(current.status()).toBe(200);
  const currentBody = await current.json();
  const after = currentBody.items as {
    code: string;
    id: number;
    name: string;
  }[];
  for (const row of before)
    expect(after.find((item) => item.code === row.code)?.id).toBe(row.id);
  expect(after.find((row) => row.code === 'cdn_viewer')?.name).toBe(
    'test-only-M203-viewer',
  );
});

test('M2-03 role management recovers from error, shows a real empty result, and creates a custom permission role', async ({
  page,
}) => {
  await login(page, 'admin', 'admin');
  let fail = true;
  await page.route(/\/api\/admin\/v1\/roles(?:\?.*)?$/, async (route) => {
    if (fail && route.request().method() === 'GET') {
      fail = false;
      await route.fulfill({
        body: JSON.stringify({
          code: 503,
          message: 'test-only temporary policy failure',
          reason: 'AUTHZ_UNAVAILABLE',
        }),
        contentType: 'application/json',
        status: 503,
      });
    } else await route.continue();
  });
  await page.goto('/admin/#/permission/roles');
  await expect(page.getByTestId('roles-error')).toBeVisible();
  const recovered = page.waitForResponse(
    (r) =>
      new URL(r.url()).pathname === '/api/admin/v1/roles' &&
      r.request().method() === 'GET' &&
      r.status() === 200,
  );
  await page.getByTestId('roles-retry').click();
  await recovered;
  await expect(page.getByTestId('roles-error')).not.toBeVisible();
  const filtered = page.waitForResponse(
    (r) =>
      new URL(r.url()).pathname === '/api/admin/v1/roles' &&
      (new URL(r.url()).searchParams.get('query') ?? '').includes(
        'test-only-m203-missing',
      ),
  );
  await page
    .getByLabel('角色值', { exact: true })
    .fill('test-only-m203-missing');
  await page.getByRole('button', { name: /查\s*询/ }).click();
  const empty = await filtered;
  expect(empty.status()).toBe(200);
  const emptyBody = await empty.json();
  expect(emptyBody.items).toEqual([]);
  await expect(
    page
      .getByTestId('roles-grid')
      .getByText('暂无数据', { exact: true })
      .filter({ visible: true }),
  ).toBeVisible();
  await page.getByTestId('role-create').click();
  const dialog = page.getByRole('dialog');
  await dialog.getByLabel(/角色名称/).fill('test-only-M203-custom');
  await dialog.getByLabel(/角色值/).fill('test-only-m203-custom');
  await expect(dialog.getByTestId('role-policy-readonly')).not.toBeVisible();
  await dialog.locator('.ant-dropdown-trigger').click();
  await page.getByRole('menuitem', { exact: true, name: '展开全部' }).click();
  const permission = dialog
    .locator('.ant-tree-treenode')
    .filter({ hasText: '查询客户' })
    .first();
  await expect(permission).toBeVisible();
  await permission.locator('.ant-tree-checkbox').click();
  const created = page.waitForResponse(
    (r) =>
      new URL(r.url()).pathname === '/api/admin/v1/roles' &&
      r.request().method() === 'POST',
  );
  await dialog.getByRole('button', { name: /确\s*认/ }).click();
  const result = await created;
  expect(result.status()).toBe(200);
  expect(
    result.request().postDataJSON().data.permissions.length,
  ).toBeGreaterThan(0);
  await expect(page.getByRole('dialog')).not.toBeVisible();
});

test('M2-03 operator manages business but cannot access administrator accounts, RBAC or settings', async ({
  page,
}) => {
  await login(page, 'admin', 'm203-operator');
  const { headers } = await enter(
    page,
    'cdn/customers',
    '/api/admin/v1/customers',
  );
  await expect(page.getByTestId('customer-create')).toBeVisible();
  expect(
    await responseStatus(
      page.request.post('/api/admin/v1/user-groups', {
        data: { data: { name: 'test-only-M203-operator-group' } },
        headers,
      }),
    ),
  ).toBe(200);
  for (const path of [
    'roles',
    'permissions',
    'users',
    'access-keys',
    'settings/registration',
  ])
    expect(
      await responseStatus(
        page.request.get(`/api/admin/v1/${path}`, { headers }),
      ),
    ).toBe(403);
  await expect(
    page.getByRole('menuitem').filter({ hasText: '角色管理' }),
  ).not.toBeVisible();
});

test('M2-03 viewer reads business, hides write controls, and cannot elevate through the profile DTO', async ({
  page,
}) => {
  await login(page, 'admin', 'm203-viewer');
  const { headers } = await enter(
    page,
    'cdn/customers',
    '/api/admin/v1/customers',
  );
  await expect(page.getByTestId('customer-create')).not.toBeVisible();
  await expect(page.getByTestId('customer-edit')).not.toBeVisible();
  expect(
    await responseStatus(
      page.request.post('/api/admin/v1/user-groups', {
        data: { data: { name: 'test-only-must-not-exist' } },
        headers,
      }),
    ),
  ).toBe(403);
  expect(
    await responseStatus(
      page.request.post('/api/admin/v1/file/upload', {
        data: 'test-only-not-multipart',
        headers,
      }),
    ),
  ).toBe(403);
  expect(
    await responseStatus(
      page.request.put('/api/admin/v1/me', {
        data: { data: { roleIds: [1] }, updateMask: 'roleIds' },
        headers,
      }),
    ),
  ).toBe(403);
  expect(
    await responseStatus(page.request.get('/api/admin/v1/roles', { headers })),
  ).toBe(403);
  expect(
    await responseStatus(
      page.request.get('/api/admin/v1/mfa/status', { headers }),
    ),
  ).toBe(200);
});

test('M2-03 finance opens its own security page and has no customer or system administration capability', async ({
  page,
}) => {
  await login(page, 'admin', 'm203-finance');
  // M2-07 adds a safe overview; finance still has no business/customer aggregates.
  await expect(page).toHaveURL(/#\/analytics/);
  await expect(page.getByTestId('admin-overview-success')).toBeVisible();
  await expect(page.getByTestId('overview-accounts')).toHaveCount(0);
  await expect(page.getByTestId('overview-tasks')).toHaveCount(0);
  const { headers } = await enter(page, 'profile', '/api/admin/v1/me');
  for (const path of [
    'customers',
    'user-groups',
    'roles',
    'access-keys',
    'configs',
    'dashboard/overview',
  ])
    expect(
      await responseStatus(
        page.request.get(`/api/admin/v1/${path}`, { headers }),
      ),
    ).toBe(403);
  expect(
    await responseStatus(
      page.request.get('/api/admin/v1/mfa/status', { headers }),
    ),
  ).toBe(200);
  await expect(page.getByRole('tab', { name: '活跃会话' })).not.toBeVisible();
});

test('M2-03 account role changes revoke old access and refresh proofs and take effect after a new login', async ({
  browser,
  page,
}) => {
  await login(page, 'admin', 'admin');
  const { headers, response } = await enter(
    page,
    'permission/roles',
    '/api/admin/v1/roles',
  );
  const roleBody = await response.json();
  const roles = roleBody.items as { code: string; id: number }[];
  const roleID = (code: string) => requiredRole(roles, code).id;
  const users = await page.request.get('/api/admin/v1/users', {
    headers,
    params: { query: JSON.stringify({ username: 'm203-viewer' }) },
  });
  expect(users.status()).toBe(200);
  const userBody = await users.json();
  const target = userBody.items.find(
    (row: { username: string }) => row.username === 'm203-viewer',
  );
  expect(Boolean(target)).toBe(true);
  const context = await browser.newContext({
    baseURL: 'https://127.0.0.1:7794/',
    ignoreHTTPSErrors: true,
  });
  const viewer = await context.newPage();
  try {
    await login(viewer, 'admin', 'm203-viewer');
    const current = await enter(
      viewer,
      'cdn/customers',
      '/api/admin/v1/customers',
    );
    expect(
      await responseStatus(
        page.request.put(`/api/admin/v1/users/${target.id}`, {
          data: {
            data: { roleIds: [roleID('cdn_operator')] },
            updateMask: 'roleIds',
          },
          headers,
        }),
      ),
    ).toBe(200);
    expect(
      await responseStatus(
        viewer.request.get('/api/admin/v1/customers', {
          headers: current.headers,
        }),
      ),
    ).toBe(401);
    const refusedRefresh = viewer.waitForResponse(
      (r) => new URL(r.url()).pathname === '/api/admin/v1/refresh-token',
    );
    await viewer.reload();
    const refreshResponse = await refusedRefresh;
    expect([401, 403]).toContain(refreshResponse.status());
    await expect(viewer).toHaveURL(/\/auth\/login/);
    await login(viewer, 'admin', 'm203-viewer');
    await enter(viewer, 'cdn/customers', '/api/admin/v1/customers');
    await expect(viewer.getByTestId('customer-create')).toBeVisible();
  } finally {
    expect(
      await responseStatus(
        page.request.put(`/api/admin/v1/users/${target.id}`, {
          data: {
            data: { roleIds: [roleID('cdn_viewer')] },
            updateMask: 'roleIds',
          },
          headers,
        }),
      ),
    ).toBe(200);
    await context.close();
  }
});

test('M2-03 reserved role codes and customer administrator-role injection are rejected', async ({
  page,
}) => {
  await login(page, 'admin', 'admin');
  const { headers, response } = await enter(
    page,
    'permission/roles',
    '/api/admin/v1/roles',
  );
  const roleBody = await response.json();
  const roles = roleBody.items as { code: string; id: number }[];
  for (const code of [
    'sys:machine',
    'platform:admin',
    'cdn_viewer',
    'super_admin',
  ])
    expect(
      await responseStatus(
        page.request.post('/api/admin/v1/roles', {
          data: { data: { code, name: 'test-only-reserved' } },
          headers,
        }),
      ),
    ).toBe(403);
  // M2-07 adds fixture accounts; identify the intended customer independently of pagination.
  const users = await page.request.get('/api/admin/v1/users', {
    headers,
    params: {
      page: 1,
      pageSize: 20,
      query: JSON.stringify({ username__contains: 'm201-customer' }),
    },
  });
  expect(users.status()).toBe(200);
  const userBody = await users.json();
  const customer = userBody.items.find(
    (row: { username: string }) => row.username === 'm201-customer',
  );
  expect(Boolean(customer)).toBe(true);
  const superID = requiredRole(roles, 'super_admin').id;
  expect(
    await responseStatus(
      page.request.put(`/api/admin/v1/users/${customer.id}`, {
        data: {
          data: { roleIds: [superID], userType: 'ADMIN' },
          updateMask: 'roleIds,userType',
        },
        headers,
      }),
    ),
  ).toBe(400);
});
