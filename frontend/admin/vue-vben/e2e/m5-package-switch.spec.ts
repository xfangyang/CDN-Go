import type { Page } from '@playwright/test';

import { execFile } from 'node:child_process';
import { mkdir, readFile } from 'node:fs/promises';
import { dirname } from 'node:path';
import process from 'node:process';
import { promisify } from 'node:util';

import { expect } from '@playwright/test';

import {
  loginDNS,
  readBrowserDependency,
  dnsTest as test,
} from './browser-dependencies';

const execute = promisify(execFile);
const packages = '/api/admin/v1/user-packages';
const orders = '/api/admin/v1/orders';
type Fixture = {
  changeId: string;
  orderId: string;
  packageId: string;
  packageName: string;
};
type Headers = Record<string, string>;

async function seed(repository: string, dependencies: string, output: string) {
  await mkdir(dirname(output), { mode: 0o700, recursive: true });
  try {
    await execute(
      'go',
      [
        '-C',
        'backend',
        'test',
        '-tags=integration,m402_review',
        '-count=1',
        '-run',
        '^TestM512SeedBrowserPackageSwitch$',
        './app/admin/service/internal/data',
      ],
      {
        cwd: repository,
        env: {
          ...process.env,
          CDN_M402_UI_DEPENDENCIES: dependencies,
          CDN_M512_UI_MANIFEST: output,
        },
        maxBuffer: 1024 * 1024,
      },
    );
  } catch (error_) {
    const error = error_ as { code?: number | string };
    throw new Error(
      `Isolated M5-12 seed failed (${error.code ?? 'unknown status'})`,
    );
  }
  return JSON.parse(await readFile(output, 'utf8')) as Fixture;
}

function trackAuthorization(page: Page, origin: string, initial?: string) {
  const headers = { Authorization: `Bearer ${initial}` };
  page.on('request', (request) => {
    const url = new URL(request.url());
    const authorization = request.headers().authorization;
    if (
      url.origin === origin &&
      url.pathname.startsWith('/api/admin/v1/') &&
      authorization
    ) {
      headers.Authorization = authorization;
    }
  });
  return headers;
}

async function read(
  page: Page,
  path: string,
  headers: Headers,
  params?: Record<string, string>,
) {
  const response = await page.request.get(path, { headers, params });
  expect(response.status()).toBe(200);
  return response.json();
}

async function showRecord(page: Page, fixture: Fixture) {
  await page.route(
    (url) => url.pathname === packages,
    (route) => {
      const url = new URL(route.request().url());
      url.searchParams.set(
        'query',
        JSON.stringify({ name__contains: fixture.packageName }),
      );
      return route.continue({ url: url.toString() });
    },
  );
  await page.goto('/admin/#/cdn/user-packages');
  await page
    .locator(
      `tr[rowid="${fixture.packageId}"] [data-testid="sold-package-detail"]:visible`,
    )
    .click();
  const progress = page.getByTestId(
    `admin-package-change-progress-${fixture.changeId}`,
  );
  await expect(progress).toContainText('失败');
  return progress;
}

// M5-12 / R-PKG-20. Retry goes through the real BFF and existing order.
// The test holds and aborts individual browser requests to exercise UI states.
test('M5-12 confirms an authorized switch retry without creating another term or order', async ({
  browser,
  page,
}, testInfo) => {
  test.setTimeout(240_000);
  const runtime = await readBrowserDependency('dns');
  if (
    runtime.suite !== 'dns' ||
    !runtime.repository ||
    !runtime.dnsDependencies
  ) {
    throw new Error('Missing current isolated M5-12 runtime');
  }
  const session = await loginDNS(page, 'admin', 'admin');
  const origin = new URL(runtime.masterTLSURL).origin;
  const headers = trackAuthorization(page, origin, session.access_token);
  for (const operation of ['license-runtime/check', 'permissions/sync:perms']) {
    const response = await page.request.post(`/api/admin/v1/${operation}`, {
      data: {},
      headers,
    });
    expect(response.status()).toBe(200);
  }
  const fixture = await seed(
    runtime.repository,
    runtime.dnsDependencies,
    testInfo.outputPath('package-switch-fixture.json'),
  );
  for (const id of [fixture.packageId, fixture.changeId, fixture.orderId]) {
    expect(id).toMatch(/^[1-9]\d*$/);
  }
  expect(fixture.packageName).toMatch(/^FAKE M512 /);
  const path = `${packages}/${fixture.packageId}`;
  const retryPath = `${path}/changes/${fixture.changeId}/retry`;
  const progress = await showRecord(page, fixture);
  const order = await read(page, `${orders}/${fixture.orderId}`, headers);
  expect(order.order.type).toBe('ORDER_TYPE_PACKAGE_CHANGE');
  const orderFilter = {
    query: JSON.stringify({
      type__eq: 'ORDER_TYPE_PACKAGE_CHANGE',
      userId: order.userId,
    }),
  };
  const beforeTerms = await read(page, `${path}/terms`, headers);
  expect(beforeTerms.items).toEqual(
    expect.arrayContaining([
      expect.objectContaining({ orderId: fixture.orderId }),
    ]),
  );
  const beforeOrders = await read(page, orders, headers, orderFilter);
  expect(beforeOrders.total).toMatch(/^[1-9]\d*$/);
  expect(beforeOrders.items).toEqual(
    expect.arrayContaining([
      expect.objectContaining({
        order: expect.objectContaining({ id: fixture.orderId }),
      }),
    ]),
  );
  const beforeChanges = await read(page, `${path}/changes`, headers);
  expect(beforeChanges.items).toEqual(
    expect.arrayContaining([
      expect.objectContaining({
        id: fixture.changeId,
        orderId: fixture.orderId,
        retryable: true,
        status: 'FAILED',
      }),
    ]),
  );

  const viewerContext = await browser.newContext({
    baseURL: runtime.masterTLSURL,
  });
  try {
    const viewer = await viewerContext.newPage();
    const actor = await loginDNS(viewer, 'admin', 'm203-viewer');
    const viewerHeaders = trackAuthorization(
      viewer,
      origin,
      actor.access_token,
    );
    const progress = await showRecord(viewer, fixture);
    await expect(
      progress.getByTestId(`admin-package-change-retry-${fixture.changeId}`),
    ).toHaveCount(0);
    const denied = await viewer.request.post(retryPath, {
      data: { changeId: fixture.changeId, id: fixture.packageId },
      headers: viewerHeaders,
    });
    expect(denied.status()).toBe(403);
  } finally {
    await viewerContext.close();
  }

  const button = progress.getByTestId(
    `admin-package-change-retry-${fixture.changeId}`,
  );
  const popup = page.locator('.ant-popover:visible').filter({
    hasText: fixture.changeId,
  });
  const confirm = popup.getByRole('button', { exact: true, name: '确认重试' });
  let requests = 0;
  page.on('request', (request) => {
    if (
      request.method() === 'POST' &&
      new URL(request.url()).pathname === retryPath
    ) {
      requests++;
    }
  });
  await button.click();
  await expect(popup).toBeVisible();
  expect(requests).toBe(0);
  await popup.getByRole('button', { name: /^取\s*消$/ }).click();
  await expect(popup).toBeHidden();
  expect(requests).toBe(0);

  const matchesRetry = (url: URL) => url.pathname === retryPath;
  await page.route(matchesRetry, (route) => route.abort('failed'), {
    times: 1,
  });
  await button.click();
  await confirm.click();
  const retryError = page.getByTestId('admin-package-change-retry-error');
  await expect(retryError).toContainText('重试请求失败');
  await expect(button).toBeEnabled();

  let release = () => {};
  const hold = new Promise<void>((resolve) => {
    release = resolve;
  });
  await page.route(
    matchesRetry,
    async (route) => {
      await hold;
      await route.continue();
    },
    { times: 1 },
  );
  const posted = page.waitForResponse(
    (response) =>
      response.request().method() === 'POST' &&
      new URL(response.url()).pathname === retryPath,
  );
  const refreshed = Promise.all(
    ['terms', 'changes'].map((section) =>
      page.waitForResponse(
        (response) =>
          response.request().method() === 'GET' &&
          new URL(response.url()).pathname === `${path}/${section}`,
      ),
    ),
  );
  try {
    await button.click();
    await confirm.click();
    await expect(button).toHaveClass(/ant-btn-loading/);
  } finally {
    release();
  }
  const response = await posted;
  expect(response.status()).toBe(200);
  expect(await response.json()).toMatchObject({
    id: fixture.changeId,
    orderId: fixture.orderId,
    status: 'PUBLISHING',
  });
  for (const result of await refreshed) expect(result.status()).toBe(200);
  await expect(
    page.getByText('已提交线路切换重试。', { exact: true }),
  ).toBeVisible();
  await expect(progress).toContainText('发布中');
  await expect(button).toHaveCount(0);
  await expect(retryError).toHaveCount(0);
  expect(requests).toBe(2);

  const afterChanges = await read(page, `${path}/changes`, headers);
  expect(afterChanges.total).toBe(beforeChanges.total);
  expect(afterChanges.items).toEqual(
    expect.arrayContaining([
      expect.objectContaining({
        id: fixture.changeId,
        orderId: fixture.orderId,
        status: 'PUBLISHING',
      }),
    ]),
  );
  expect(await read(page, `${path}/terms`, headers)).toEqual(beforeTerms);
  const afterOrders = await read(page, orders, headers, orderFilter);
  expect(afterOrders.total).toBe(beforeOrders.total);
});
