import { expect, test } from '@playwright/test';

import { login } from './m2-helpers';

test('M2-07 admin overview uses real permitted data, survives deep links and integrates completed system pages', async ({
  page,
}) => {
  await login(page, 'admin', 'admin');
  await expect(page.getByTestId('admin-overview-success')).toBeVisible();
  await expect(page.getByTestId('overview-accounts')).toBeVisible();
  await expect(page.getByTestId('overview-tasks')).toBeVisible();
  await expect(page.getByTestId('overview-license')).toBeVisible();
  const refreshed = page.waitForResponse(
    (r) => new URL(r.url()).pathname === '/api/admin/v1/overview',
  );
  await page.getByTestId('admin-overview-refresh').click();
  const result = await refreshed;
  expect(result.status()).toBe(200);
  expect(result.headers()['cache-control']).toBe('no-store');
  const body = await result.json();
  expect(body.databaseStatus).toBe('AVAILABLE');
  expect(Number(body.accounts.customers)).toBeGreaterThan(0);
  for (const [path, selector] of [
    ['cdn/customers', 'customer-create'],
    ['cdn/settings', 'section-save'],
    ['cdn/tasks', 'system-task-grid'],
    ['cdn/license', 'license-check'],
  ] as const) {
    await page.goto(`/admin/#/${path}`);
    await expect(page.getByTestId(selector)).toBeVisible();
    await page.reload();
    await expect(page.getByTestId(selector)).toBeVisible();
  }
  await page.goto('/admin/#/analytics');
  await expect(page.getByTestId('admin-overview-success')).toBeVisible();
});

test('M2-07 admin overview loading, empty, failure retry and successful refresh remain explicit', async ({
  page,
}) => {
  await login(page, 'admin', 'admin');
  await expect(page.getByTestId('admin-overview-success')).toBeVisible();
  let release = () => {};
  const hold = new Promise<void>((resolve) => {
    release = resolve;
  });
  await page.route('**/api/admin/v1/overview', async (route) => {
    await hold;
    await route.fulfill({ json: null });
  });
  await page.reload();
  try {
    await expect(page.getByTestId('admin-overview-loading')).toBeVisible();
  } finally {
    release();
  }
  await expect(page.getByTestId('admin-overview-empty')).toBeVisible();
  await page.unroute('**/api/admin/v1/overview');
  let fail = true;
  await page.route('**/api/admin/v1/overview', (route) =>
    fail
      ? route.fulfill({
          json: {
            message: 'test-only-overview-unavailable',
            reason: 'TEST_ONLY_UNAVAILABLE',
          },
          status: 503,
        })
      : route.continue(),
  );
  await page.reload();
  await expect(page.getByTestId('admin-overview-error')).toBeVisible();
  fail = false;
  await page.getByTestId('admin-overview-retry').click();
  await expect(page.getByTestId('admin-overview-success')).toBeVisible();
});

test('M2-07 user overview, navigation, deep links and account switching expose only the current user', async ({
  page,
}) => {
  const unexpected: string[] = [];
  page.on('request', (r) => {
    if (new URL(r.url()).pathname.startsWith('/api/admin/'))
      unexpected.push(new URL(r.url()).pathname);
  });
  await page.goto('/');
  await expect(page.getByTestId('user-login')).toBeVisible();
  await login(page, 'user', 'm207-overview-a');
  const response = page.waitForResponse(
    (r) => new URL(r.url()).pathname === '/api/user/v1/overview',
  );
  await page.getByTestId('nav-home').click();
  const result = await response;
  expect(result.status()).toBe(200);
  expect(result.headers()['cache-control']).toBe('no-store');
  const body = await result.json();
  expect(body.account.username).toBe('m207-overview-a');
  for (const key of [
    'license',
    'nodeLimit',
    'nodeCount',
    'nodes',
    'boundIp',
    'centerUrl',
    'deploymentId',
    'version',
    'tasks',
    'databaseStatus',
  ])
    expect(Object.hasOwn(body, key), key).toBe(false);
  await expect(page.getByTestId('portal-success')).toContainText(
    'm207-overview-a',
  );
  await expect(
    page.getByTestId('user-navigation').getByRole('link'),
  ).toHaveCount(22);
  await expect(page.getByTestId('nav-package-usage')).toBeVisible();
  // M6-slice S7: the default customer role can see its sites and certificates.
  await expect(page.getByTestId('nav-my-sites')).toBeVisible();
  await expect(page.getByTestId('nav-my-certificates')).toBeVisible();
  await expect(page.getByTestId('nav-my-cache-tasks')).toBeVisible(); // M6-08
  await expect(page.getByTestId('nav-my-dns-apis')).toBeVisible(); // M6-06
  await expect(page.getByTestId('nav-my-streams')).toBeVisible(); // M6-09
  await expect(page.getByTestId('nav-my-cc')).toBeVisible(); // M7-01
  await expect(page.getByTestId('nav-my-acl')).toBeVisible(); // M7-06
  await expect(page.getByTestId('nav-my-bans')).toBeVisible(); // M7-07
  await expect(page.getByTestId('nav-my-waf')).toBeVisible(); // M7-09
  for (const [nav, visible] of [
    ['announcements', 'user-announcements'],
    ['profile', 'user-profile'],
    ['messages', 'user-messages'],
    ['subscriptions', 'subscription-email-MESSAGE_TYPE_PACKAGE_EXPIRY'],
    ['logs', 'account-log-grid'],
  ] as const) {
    await page.getByTestId(`nav-${nav}`).click();
    await expect(page.getByTestId(visible)).toBeVisible();
  }
  await page.reload();
  await expect(page.getByTestId('account-log-grid')).toBeVisible();
  await page.getByTestId('user-logout').click();
  await expect(page.getByTestId('user-login')).toBeVisible();
  await login(page, 'user', 'm207-overview-b');
  await page.getByTestId('nav-home').click();
  await expect(page.getByTestId('portal-success')).toContainText(
    'm207-overview-b',
  );
  await expect(page.getByTestId('portal-success')).not.toContainText(
    'm207-overview-a',
  );
  expect(unexpected).toEqual([]);
});

test('M2-07 user navigation retries a real failure and ignores leaked admin menu entries', async ({
  page,
}) => {
  await login(page, 'user', 'm207-overview-a');
  let fail = true;
  await page.route('**/api/user/v1/portal/navigation', async (route) => {
    if (fail)
      return route.fulfill({
        json: { reason: 'TEST_ONLY_MENU_FAILURE' },
        status: 503,
      });
    const response = await route.fetch();
    const value = await response.json();
    value.items.push({
      key: 'roles',
      path: '/admin/#/permission/roles',
      permission: 'role:view',
    });
    await route.fulfill({ json: value, response });
  });
  await page.reload();
  await expect(page.getByTestId('user-navigation-error')).toBeVisible();
  await expect(page.getByTestId('user-navigation')).toHaveCount(0);
  fail = false;
  await page.getByTestId('user-navigation-retry').click();
  await expect(page.getByTestId('user-navigation')).toBeVisible();
  await expect(
    page.getByRole('link', { exact: true, name: 'roles' }),
  ).toHaveCount(0);
  await expect(page.locator('a[href*="/admin/"]')).toHaveCount(0);
  await page.getByTestId('nav-home').click();
  await expect(page.getByTestId('portal-success')).toContainText(
    'm207-overview-a',
  );
});

test('M2-07 user session expiry clears overview and redirects to sign-in without retrying indefinitely', async ({
  page,
}) => {
  await login(page, 'user', 'm207-overview-b');
  await page.getByTestId('nav-home').click();
  await expect(page.getByTestId('portal-success')).toBeVisible();
  let attempts = 0;
  await page.route('**/api/user/v1/overview', (route) => {
    attempts++;
    return route.fulfill({
      json: { reason: 'TEST_ONLY_SESSION_EXPIRED' },
      status: 401,
    });
  });
  await page.route('**/api/user/v1/refresh-token', (route) =>
    route.fulfill({
      json: { reason: 'TEST_ONLY_SESSION_EXPIRED' },
      status: 401,
    }),
  );
  await page.getByTestId('portal-refresh').click();
  await expect(page.getByTestId('user-login')).toBeVisible();
  await expect(page.getByTestId('portal-success')).toHaveCount(0);
  expect(attempts).toBe(1);
});
