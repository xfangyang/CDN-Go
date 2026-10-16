import { expect, test } from '@playwright/test';

import { loginSession, readRuntime } from './helpers';
import { loginSeller } from './license-helpers';
import { storeHeaders } from './license-store-helpers';

// M1-08 / §14.1: same-origin seller/store sessions remain distinct. Cross-audience
// calls use the real services; only the transient 503 state is injected.
test('M1-08 safe deep links, permission navigation, same-origin sessions and 401/503 recovery', async ({
  browser,
  page,
}) => {
  test.setTimeout(120_000);
  await loginSeller(page, 'test-only-navigation');
  await expect(page.getByTestId('seller-nav-orders')).toBeVisible();
  await expect(page.getByTestId('seller-nav-licenses')).toHaveCount(0);
  await page.goto('/seller/licenses');
  await expect(page.getByTestId('seller-access-denied')).toBeVisible();
  const sellerToken = await page.evaluate(
    () => sessionStorage.getItem('cdn-license:seller:session:v1') || '',
  );
  const sellerHeader = { Authorization: `Bearer ${sellerToken}` };
  expect(!!sellerToken).toBe(true);
  const forbidden = await page.request.get(
    '/license/admin/v1/licenses?page=1&pageSize=10',
    { headers: sellerHeader },
  );
  expect(forbidden.status()).toBe(403);
  await page.goto('/account/downloads');
  await expect(page).toHaveURL(/\/account\/login\?redirect=/);
  expect(
    await page.evaluate(
      () => !!sessionStorage.getItem('cdn-license:seller:session:v1'),
    ),
  ).toBe(true);
  expect(new URL(page.url()).searchParams.get('redirect')).toBe(
    '/account/downloads',
  );
  const signInStore = async (target: RegExp, ready: string) => {
    await page
      .getByTestId('store-email')
      .fill('test-only-store-nav@example.invalid');
    await page.getByTestId('store-password').fill('TestOnly-Store1!');
    await page.getByTestId('store-submit').click();
    await expect(page).toHaveURL(target);
    await expect(page.getByTestId(ready)).toBeVisible();
  };
  const downloads = page.waitForResponse(
    (r) => new URL(r.url()).pathname === '/license/store/v1/releases',
  );
  await signInStore(/\/account\/downloads$/, 'release-page');
  const catalog = await downloads;
  const catalogBody = await catalog.json();
  expect({
    reason: catalogBody.reason || '',
    status: catalog.status(),
  }).toEqual({ reason: '', status: 200 });
  const storeHeader = await storeHeaders(page);
  const bothPresent = () =>
    page.evaluate(
      () =>
        !!sessionStorage.getItem('cdn-license:seller:session:v1') &&
        !!sessionStorage.getItem('cdn-license:store:session:v1'),
    );
  expect(
    await page.evaluate(() => ({
      seller: !!sessionStorage.getItem('cdn-license:seller:session:v1'),
      store: !!sessionStorage.getItem('cdn-license:store:session:v1'),
    })),
  ).toEqual({ seller: true, store: true });
  for (const [path, headers] of [
    ['/license/admin/v1/orders?page=1&pageSize=10', storeHeader],
    ['/license/store/v1/orders?page=1&pageSize=10', sellerHeader],
  ] as const) {
    const denied = await page.request.get(path, { headers });
    expect([401, 403]).toContain(denied.status());
  }
  const runtime = await readRuntime();
  for (const headers of [storeHeader, sellerHeader]) {
    const denied = await page.request.get(
      new URL('/api/admin/v1/me', runtime.apiURL).href,
      { headers },
    );
    expect([401, 403]).toContain(denied.status());
  }
  const main = await browser.newContext({
    baseURL: new URL('/admin/', runtime.apiURL).href,
  });
  try {
    const adminPage = await main.newPage();
    const admin = await loginSession(adminPage);
    for (const path of [
      '/license/admin/v1/auth/me',
      '/license/store/v1/auth/me',
    ]) {
      const denied = await page.request.get(path, {
        headers: { Authorization: `Bearer ${admin.token}` },
      });
      expect([401, 403]).toContain(denied.status());
    }
  } finally {
    await main.close();
  }
  const publicRequests: boolean[] = [];
  page.on('request', (r) => {
    if (new URL(r.url()).pathname.startsWith('/license/store/v1/catalog/'))
      publicRequests.push(!r.headers().authorization);
  });
  await page.goto('/');
  await expect(page.getByTestId('portal-success')).toBeVisible();
  await expect(page.getByTestId('catalog-package')).toBeVisible();
  expect(publicRequests.length).toBeGreaterThan(0);
  expect(publicRequests.every(Boolean)).toBe(true);
  await page.route('**/license/store/v1/auth/me', (route) =>
    route.fulfill({ json: { reason: 'TEST_ONLY_UNAVAILABLE' }, status: 503 }),
  );
  await page.goto('/account/licenses');
  await expect(page.getByTestId('session-error')).toBeVisible();
  expect(await bothPresent()).toBe(true);
  await page.unroute('**/license/store/v1/auth/me');
  const retryIdentity = page.waitForResponse(
    (r) => new URL(r.url()).pathname === '/license/store/v1/auth/me',
  );
  await page.getByTestId('session-error').getByRole('button').click();
  const identity = await retryIdentity;
  const identityBody = await identity.json();
  expect({
    reason: identityBody.reason || '',
    status: identity.status(),
  }).toEqual({ reason: '', status: 200 });
  await expect(page).toHaveURL(/\/account\/licenses$/);
  await expect(page.getByTestId('store-licenses')).toBeVisible();
  const reloadedIdentity = page.waitForResponse(
    (r) => new URL(r.url()).pathname === '/license/store/v1/auth/me',
  );
  await page.reload();
  const reloaded = await reloadedIdentity;
  const reloadedBody = await reloaded.json();
  expect({
    reason: reloadedBody.reason || '',
    status: reloaded.status(),
  }).toEqual({ reason: '', status: 200 });
  await expect(page.getByTestId('store-licenses')).toBeVisible();
  const logout = await page.request.post('/license/store/v1/auth/logout', {
    data: {},
    headers: storeHeader,
  });
  expect(logout.status()).toBe(200);
  await page.goto('/account/licenses');
  await expect(page).toHaveURL(/\/account\/login\?redirect=/);
  await expect(page.getByTestId('store-login')).toBeVisible();
  expect(
    await page.evaluate(
      () =>
        !sessionStorage.getItem('cdn-license:store:session:v1') &&
        !!sessionStorage.getItem('cdn-license:seller:session:v1'),
    ),
  ).toBe(true);
  await signInStore(/\/account\/licenses$/, 'store-licenses');
  const sellerLogout = await page.request.post(
    '/license/admin/v1/auth/logout',
    { data: {}, headers: sellerHeader },
  );
  expect(sellerLogout.status()).toBe(200);
  await page.goto('/seller/orders');
  await expect(page).toHaveURL(/\/seller\/login\?redirect=/);
  await expect(page.getByTestId('seller-login')).toBeVisible();
  expect(
    await page.evaluate(() => ({
      seller: !!sessionStorage.getItem('cdn-license:seller:session:v1'),
      store: !!sessionStorage.getItem('cdn-license:store:session:v1'),
    })),
  ).toEqual({ seller: false, store: true });
  await page.goto('/account/security');
  await expect(page.getByTestId('store-security')).toBeVisible();
});
