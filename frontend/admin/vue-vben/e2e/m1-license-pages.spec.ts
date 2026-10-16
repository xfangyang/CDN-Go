import type { Page } from '@playwright/test';

import { expect, test } from '@playwright/test';

import { loginSeller } from './license-helpers';
import { loginStore, waitLicenseLocale } from './license-store-helpers';

test('M1-08 authentication failures show loading, useful retry and real success', async ({
  page,
}) => {
  let releaseCaptcha: () => void = () => {};
  const captchaGate = new Promise<void>((done) => {
    releaseCaptcha = done;
  });
  await page.route('**/license/admin/v1/auth/captcha', async (route) => {
    await captchaGate;
    await route.fulfill({
      json: { reason: 'TEST_ONLY_UNAVAILABLE' },
      status: 503,
    });
  });
  try {
    await page.goto('/seller/login');
    await expect(page.getByTestId('captcha-refresh')).toHaveClass(
      /ant-btn-loading/,
    );
    await expect(page.getByTestId('seller-submit')).toBeDisabled();
  } finally {
    releaseCaptcha();
  }
  await expect(page.getByTestId('captcha-error')).toBeVisible();
  await page.unroute('**/license/admin/v1/auth/captcha');
  await page.getByTestId('captcha-refresh').click();
  await expect(page.getByTestId('seller-captcha')).toBeVisible();
  await expect(page.getByTestId('captcha-error')).toHaveCount(0);
  await page.route(
    '**/license/admin/v1/auth/login',
    (route) =>
      route.fulfill({ json: { reason: 'TEST_ONLY_UNAVAILABLE' }, status: 503 }),
    { times: 1 },
  );
  await page.getByTestId('seller-username').fill('TEST ONLY invalid username');
  await page.getByTestId('seller-password').fill('TestOnly-Invalid1!');
  await page.getByTestId('seller-captcha-value').fill('TEST ONLY');
  await page.getByTestId('seller-submit').click();
  await expect(page.getByTestId('seller-auth-error')).toBeVisible();
  await loginSeller(page, 'test-only-auth-states');

  let releaseStore: () => void = () => {};
  const storeGate = new Promise<void>((done) => {
    releaseStore = done;
  });
  await page.route(
    '**/license/store/v1/auth/login',
    async (route) => {
      await storeGate;
      await route.fulfill({
        json: { reason: 'TEST_ONLY_UNAVAILABLE' },
        status: 503,
      });
    },
    { times: 1 },
  );
  await page.goto('/account/login');
  await page
    .getByTestId('store-email')
    .fill('test-only-invalid@example.invalid');
  await page.getByTestId('store-password').fill('TestOnly-Invalid1!');
  try {
    await page.getByTestId('store-submit').click();
    await expect(page.getByTestId('store-submit')).toHaveClass(
      /ant-btn-loading/,
    );
  } finally {
    releaseStore();
  }
  await expect(page.getByTestId('store-auth-error')).toBeVisible();
  await loginStore(page, 'test-only-store-nav@example.invalid');
  await expect(page.getByTestId('store-list-empty')).toBeVisible();
});

// M1-08 / §17.1: controlled failures are for presentation only. Retry always
// returns to the actual HTTPS service, independent PostgreSQL and Redis.
async function listStates(
  page: Page,
  options: {
    api: string;
    path: string;
    prefix: 'mail' | 'release' | 'seller' | 'store-list';
    realRows?: boolean;
    refresh: string;
  },
) {
  const pattern = `**${options.api}?*`;
  let release: () => void = () => {};
  const gate = new Promise<void>((done) => {
    release = done;
  });
  await page.route(pattern, async (route) => {
    await gate;
    await route.fulfill({ json: { total: '0', items: [] } });
  });
  try {
    await page.goto(options.path);
    await expect(page.locator('.vxe-loading').last()).toBeVisible();
  } finally {
    release();
  }
  await expect(page.getByTestId(`${options.prefix}-empty`)).toBeVisible();
  await page.unroute(pattern);
  await page.route(pattern, (route) =>
    route.fulfill({ json: { reason: 'TEST_ONLY_UNAVAILABLE' }, status: 503 }),
  );
  await page.getByTestId(options.refresh).click();
  await expect(page.getByTestId(`${options.prefix}-error`)).toBeVisible();
  await page.unroute(pattern);
  const real = page.waitForResponse(
    (r) => new URL(r.url()).pathname === options.api,
  );
  await page.getByTestId(`${options.prefix}-error`).getByRole('button').click();
  const response = await real;
  expect(response.status()).toBe(200);
  await expect(page.getByTestId(`${options.prefix}-error`)).toHaveCount(0);
  await expect(page.locator('.vxe-loading').last()).toBeHidden();
  if (options.realRows)
    await expect(page.getByTestId(`${options.prefix}-empty`)).toHaveCount(0);
  await page.reload();
  await expect(page.locator('.vxe-grid').last()).toBeVisible();
}

test('M1-08 public catalog and guide states, real content, safe text and navigation', async ({
  page,
}) => {
  for (const item of [
    {
      api: '/license/store/v1/catalog/site',
      empty: 'portal-empty',
      error: 'portal-error',
      loading: 'portal-loading',
      path: '/',
      retry: 'portal-retry',
      success: 'portal-success',
    },
    {
      api: '/license/store/v1/catalog/packages',
      empty: 'catalog-empty',
      error: 'catalog-error',
      loading: 'catalog-loading',
      path: '/',
      retry: '',
      success: 'catalog-package',
    },
    {
      api: '/license/store/v1/catalog/site',
      empty: 'guide-empty',
      error: 'guide-error',
      loading: 'guide-loading',
      path: '/install-guide',
      retry: '',
      success: 'store-install-guide',
    },
  ]) {
    let release: () => void = () => {};
    const gate = new Promise<void>((done) => {
      release = done;
    });
    await page.route(`**${item.api}`, async (route) => {
      await gate;
      await route.fulfill({ json: {} });
    });
    try {
      await page.goto(item.path);
      await expect(page.getByTestId(item.loading)).toBeVisible();
    } finally {
      release();
    }
    await expect(page.getByTestId(item.empty)).toBeVisible();
    await page.unroute(`**${item.api}`);
    await page.route(`**${item.api}`, (route) =>
      route.fulfill({ json: { reason: 'TEST_ONLY_UNAVAILABLE' }, status: 503 }),
    );
    await page.reload();
    await expect(page.getByTestId(item.error)).toBeVisible();
    await page.unroute(`**${item.api}`);
    await (
      item.retry
        ? page.getByTestId(item.retry)
        : page.getByTestId(item.error).getByRole('button')
    ).click();
    await expect(page.getByTestId(item.success)).toBeVisible();
    await expect(page.getByTestId(item.error)).toHaveCount(0);
  }
  await page.route('**/license/store/v1/catalog/site', (route) =>
    route.fulfill({
      json: {
        installationGuide: '<img src=x onerror="window.TEST_ONLY_XSS=true">',
        title: 'TEST ONLY',
      },
    }),
  );
  await page.reload();
  await expect(page.getByTestId('store-install-guide')).toContainText('<img');
  await expect(
    page.getByTestId('store-install-guide').locator('img'),
  ).toHaveCount(0);
  await page.unroute('**/license/store/v1/catalog/site');
  await page.getByTestId('nav-about').click();
  await expect(page.locator('header a[href^="/seller"]')).toHaveCount(0);
  await expect(page.getByTestId('portal-about')).toContainText('OpenResty');
  await page.getByTestId('toggle-locale').click();
  await expect(page.getByTestId('portal-about')).toContainText(
    'Licensing and store',
  );
  await waitLicenseLocale(page, 'en-US');
  await page.reload();
  await expect(page.getByTestId('portal-about')).toContainText('Controller');
  await page.getByTestId('nav-install-guide').click();
  await expect(page.getByTestId('store-install-guide')).toContainText(
    'TEST ONLY installation instructions',
  );
  await page.getByTestId('guide-downloads').click();
  await expect(page).toHaveURL(/\/account\/login\?redirect=/);
  expect(new URL(page.url()).searchParams.get('redirect')).toBe(
    '/account/downloads',
  );
});

test('M1-08 remaining seller grids and settings have loading, empty, error, real retry and deep links', async ({
  page,
}) => {
  test.setTimeout(120_000);
  await loginSeller(page, 'test-only-integration-states');
  let releaseOverview: () => void = () => {};
  const overviewGate = new Promise<void>((done) => {
    releaseOverview = done;
  });
  await page.route('**/license/admin/v1/overview', async (route) => {
    await overviewGate;
    await route.fulfill({
      json: {
        active: '0',
        bound: '0',
        customers: '0',
        licenses: '0',
        revoked: '0',
        suspended: '0',
      },
    });
  });
  try {
    await page.reload();
    await expect(page.getByTestId('seller-loading')).toBeVisible();
  } finally {
    releaseOverview();
  }
  await expect(
    page
      .getByTestId('seller-overview-values')
      .locator('.ant-statistic-content-value'),
  ).toHaveCount(6);
  for (const value of await page
    .getByTestId('seller-overview-values')
    .locator('.ant-statistic-content-value')
    .allTextContents())
    expect(value).toBe('0');
  await page.unroute('**/license/admin/v1/overview');
  await page.route('**/license/admin/v1/overview', (route) =>
    route.fulfill({ json: { reason: 'TEST_ONLY_UNAVAILABLE' }, status: 503 }),
  );
  await page.getByTestId('seller-overview-refresh').click();
  await expect(page.getByTestId('seller-error')).toBeVisible();
  await page.unroute('**/license/admin/v1/overview');
  await page.getByTestId('seller-error').getByRole('button').click();
  await expect(page.getByTestId('seller-overview-values')).toBeVisible();
  for (const resource of [
    'payment-wallets',
    'store-packages',
    'store-accounts',
    'orders',
  ])
    await listStates(page, {
      api: `/license/admin/v1/${resource}`,
      path: `/seller/${resource}`,
      prefix: 'seller',
      realRows: resource !== 'orders',
      refresh: 'seller-refresh',
    });
  await listStates(page, {
    api: '/license/admin/v1/store-settings/mail-deliveries',
    path: '/seller/store-settings',
    prefix: 'mail',
    refresh: 'mail-refresh',
  });
  let release: () => void = () => {};
  const gate = new Promise<void>((done) => {
    release = done;
  });
  await page.route('**/license/admin/v1/store-settings', async (route) => {
    await gate;
    await route.continue();
  });
  try {
    await page.reload();
    await expect(page.getByTestId('settings-loading')).toBeVisible();
  } finally {
    release();
  }
  await expect(page.getByTestId('setting-title')).toHaveValue(
    'TEST ONLY License Store',
  );
  await page.unroute('**/license/admin/v1/store-settings');
  await page.route('**/license/admin/v1/store-settings', (route) =>
    route.fulfill({ json: { reason: 'TEST_ONLY_UNAVAILABLE' }, status: 503 }),
  );
  await page.reload();
  await expect(page.getByTestId('settings-error')).toBeVisible();
  await expect(page.getByTestId('save-store-settings')).toBeDisabled();
  await page.unroute('**/license/admin/v1/store-settings');
  await page.getByTestId('settings-error').getByRole('button').click();
  await expect(page.getByTestId('setting-title')).toHaveValue(
    'TEST ONLY License Store',
  );
  await expect(page.getByTestId('settings-error')).toHaveCount(0);
  await page.getByTestId('toggle-locale').click();
  await expect(page.getByTestId('seller-nav-store-settings')).toHaveText(
    'Store and mail settings',
  );
  await waitLicenseLocale(page, 'en-US');
  await expect(page.getByTestId('setting-title')).toHaveValue(
    'TEST ONLY License Store',
  );
  await page.getByTestId('seller-nav-permissions').click();
  await expect(page.locator('.vxe-loading')).toBeHidden();
  const paged = page.waitForResponse(
    (r) =>
      new URL(r.url()).pathname === '/license/admin/v1/permissions' &&
      new URL(r.url()).searchParams.get('page') === '2',
  );
  await page.locator('.vxe-pager--next-btn').click();
  const secondPage = await paged;
  expect(secondPage.status()).toBe(200);
  const content = await secondPage.json();
  expect(content.items.length).toBeGreaterThan(0);
});

test('M1-08 customer grids, purchase and TOTP expose honest states and retry', async ({
  page,
}) => {
  test.setTimeout(120_000);
  await loginStore(page, 'test-only-store-unbound@example.invalid');
  await listStates(page, {
    api: '/license/store/v1/releases',
    path: '/account/downloads',
    prefix: 'release',
    refresh: 'release-refresh',
  });
  for (const resource of ['orders', 'licenses'])
    await listStates(page, {
      api: `/license/store/v1/${resource}`,
      path: `/account/${resource}`,
      prefix: 'store-list',
      realRows: resource === 'licenses',
      refresh: 'store-refresh',
    });
  let release: () => void = () => {};
  const gate = new Promise<void>((done) => {
    release = done;
  });
  await page.route('**/license/store/v1/catalog/packages', async (route) => {
    await gate;
    await route.fulfill({ json: { total: '0', items: [] } });
  });
  try {
    await page.goto('/account/purchase');
    await expect(page.getByTestId('purchase-loading')).toBeVisible();
  } finally {
    release();
  }
  await expect(page.getByTestId('store-unavailable')).toBeVisible();
  await expect(page.getByTestId('store-create-order')).toBeDisabled();
  await page.unroute('**/license/store/v1/catalog/packages');
  await page.route('**/license/store/v1/catalog/packages', (route) =>
    route.fulfill({ json: { reason: 'TEST_ONLY_UNAVAILABLE' }, status: 503 }),
  );
  await page.reload();
  await expect(page.getByTestId('purchase-error')).toBeVisible();
  await expect(page.getByTestId('store-create-order')).toBeDisabled();
  await page.unroute('**/license/store/v1/catalog/packages');
  await page.getByTestId('purchase-error').getByRole('button').click();
  await expect(page.getByTestId('store-package')).toBeVisible();
  await expect(page.getByTestId('store-create-order')).toBeEnabled();
  await page.goto('/account/security');
  await expect(page.getByTestId('store-totp-qr')).toHaveCount(0);
  await expect(page.getByTestId('store-totp-save')).toBeDisabled();
  let releaseEnroll: () => void = () => {};
  const pending = new Promise<void>((done) => {
    releaseEnroll = done;
  });
  await page.route('**/license/store/v1/auth/totp/enroll', async (route) => {
    await pending;
    await route.fulfill({
      json: { reason: 'TEST_ONLY_UNAVAILABLE' },
      status: 503,
    });
  });
  try {
    await page.getByTestId('store-totp-enroll').click();
    await expect(page.getByTestId('security-loading')).toBeVisible();
  } finally {
    releaseEnroll();
  }
  await expect(page.getByTestId('security-error')).toBeVisible();
  await page.unroute('**/license/store/v1/auth/totp/enroll');
  await page.getByTestId('store-totp-enroll').click();
  await expect(page.getByTestId('store-totp-qr')).toBeVisible();
  await expect(page.getByTestId('security-error')).toHaveCount(0);
  await page.reload();
  await expect(page.getByTestId('store-totp-qr')).toHaveCount(0);
});
