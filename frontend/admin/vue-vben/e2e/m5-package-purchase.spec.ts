import type { APIRequestContext, Page } from '@playwright/test';

import { execFile } from 'node:child_process';
import { randomUUID } from 'node:crypto';
import { readFile, writeFile } from 'node:fs/promises';
import process from 'node:process';
import { promisify } from 'node:util';

import { expect } from '@playwright/test';

import {
  loginDNS,
  readBrowserDependency,
  dnsTest as test,
} from './browser-dependencies';
import { pickById } from './helpers';

const execute = promisify(execFile);
const admin = '/api/admin/v1';
const sold = `${admin}/user-packages`;
const plans = `${admin}/package-plans`;
const customers = `${admin}/customers`;
const assignPath = `${sold}/assign`;
const catalogPage = '/admin/#/cdn/packages';
const soldPage = '/admin/#/cdn/user-packages';
const planName = 'FAKE M506 plan';
const packageName = 'FAKE M506 annual assignment';
const customerName = 'm207-overview-b';
const primaryLine = 'm506-primary.example.co.uk';
const days = 2;

type Headers = Record<string, string>;
type Sold = {
  package: {
    cnameFqdn: string;
    dnsStatus: string;
    expiresAt: string;
    id: string;
    name: string;
    planId: string;
  };
  revision: string;
  userId: string;
};
type Order = {
  id: string;
  orderNo: string;
  payableAmount: string;
  status: string;
  type: string;
};
type Result = {
  order: Order;
  package: Sold;
  term: {
    amount: string;
    endsAt: string;
    id: string;
    orderId: string;
    source: string;
    startsAt: string;
    userPackageId: string;
  };
};

function dialog(page: Page) {
  return page.getByRole('dialog');
}

function waitFor(page: Page, method: string, path: string) {
  return page.waitForResponse(
    (response) =>
      response.request().method() === method &&
      new URL(response.url()).pathname === path,
  );
}

async function get<T>(
  request: APIRequestContext,
  path: string,
  headers: Headers,
  query?: Record<string, string>,
): Promise<T> {
  const response = await request.get(path, {
    headers,
    params: query ? { query: JSON.stringify(query) } : undefined,
  });
  expect(response.status()).toBe(200);
  return response.json();
}

async function seedPlan(repository: string, dependencies: string) {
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
        '^TestM506SeedBrowserPackagePlan$',
        './app/admin/service/internal/data',
      ],
      {
        cwd: repository,
        env: { ...process.env, CDN_M402_UI_DEPENDENCIES: dependencies },
        maxBuffer: 1024 * 1024,
      },
    );
  } catch (error) {
    const failure = error as { code?: number | string };
    throw new Error(
      `Isolated M5-06 plan seed failed (${failure.code ?? 'unknown status'})`,
    );
  }
}

async function checkSoldGrid(page: Page, planId: string) {
  const match = (url: URL) =>
    url.pathname === sold &&
    url.searchParams.get('query') === JSON.stringify({ planId });
  await page.goto(soldPage);
  const grid = page.getByTestId('sold-package-grid');
  const error = page.getByTestId('sold-package-load-error');
  await pickById(grid.getByTestId('sold-package-plan-filter'), planId);
  await page.route(match, (route) => route.abort('failed'), { times: 1 });
  await grid.getByRole('button', { name: /查\s*询/ }).click();
  await expect(error).toBeVisible();
  let release = () => {};
  const hold = new Promise<void>((resolve) => {
    release = resolve;
  });
  await page.route(
    match,
    async (route) => {
      await hold;
      await route.continue();
    },
    { times: 1 },
  );
  const pending = waitFor(page, 'GET', sold);
  try {
    await error.getByRole('button', { name: /重\s*试/ }).click();
    await expect(grid.locator('.vxe-loading:visible')).toBeVisible();
  } finally {
    release();
  }
  const response = await pending;
  expect(response.status()).toBe(200);
  const result = await response.json();
  expect(result.items ?? []).toEqual([]);
  await expect(error).toHaveCount(0);
  await expect(grid).toContainText('暂无数据');
}

async function openDetail(page: Page, id: string) {
  await page
    .locator(`tr[rowid="${id}"] [data-testid="sold-package-detail"]:visible`)
    .click();
  await expect(dialog(page)).toBeVisible();
}

async function showExtensionReview(page: Page, checkInvalid = false) {
  const drawer = dialog(page);
  await drawer.getByTestId('package-extend-open').click();
  const input = drawer.getByTestId('package-extend-days');
  const review = drawer.getByRole('button', { name: '核对信息' });
  if (checkInvalid) {
    await input.fill('1.5');
    await review.click();
    await expect(drawer.getByTestId('package-extend-error')).toContainText(
      '请输入正整数天数',
    );
    await expect(drawer.getByTestId('package-extend-review')).toHaveCount(0);
  }
  await input.fill(String(days));
  await review.click();
  await expect(drawer.getByTestId('package-extend-review')).toContainText(
    '每天固定 24 小时',
  );
}

async function loseReplyAndReplay(
  page: Page,
  path: string,
  confirmName: string,
  errorId: string,
  beforeRetry?: () => Promise<void>,
) {
  let first: { key: string; result: Result; status: number } | undefined;
  await page.route(
    (url) => url.pathname === path,
    async (route) => {
      const key = route.request().headers()['idempotency-key'] ?? '';
      try {
        const committed = await route.fetch();
        first = {
          key,
          result: await committed.json(),
          status: committed.status(),
        };
      } finally {
        await route.abort('failed');
      }
    },
    { times: 1 },
  );
  const button = dialog(page).getByRole('button', { name: confirmName });
  await button.click();
  await expect(dialog(page).getByTestId(errorId)).toContainText(
    '未能确认操作结果',
  );
  if (!first?.key)
    throw new Error('First request did not reach the main server');
  expect(first.status).toBe(200);

  await beforeRetry?.();
  const pending = waitFor(page, 'POST', path);
  await button.click();
  const response = await pending;
  expect(response.status()).toBe(200);
  expect(await response.request().headerValue('idempotency-key')).toBe(
    first.key,
  );
  const result = (await response.json()) as Result;
  expect(result).toEqual(first.result);
  return { request: response.request().postDataJSON(), result };
}

async function checkCustomerCheckout(
  request: APIRequestContext,
  headers: Headers,
  planId: string,
  monthPrice: string,
) {
  const purchases = '/api/user/v1/package-purchases';
  const selection = {
    category: 'MARKETING_CATEGORY_NEW',
    period: 'PACKAGE_BILLING_PERIOD_MONTH',
    planId,
  };
  const quoted = await request.post(`${purchases}/quote`, {
    data: selection,
    headers,
  });
  expect(quoted.status()).toBe(200);
  const { confirmation, currency, payableAmount } = (await quoted.json()) as {
    confirmation: string;
    currency: string;
    payableAmount: string;
  };
  expect(confirmation).toBeTruthy();
  expect(currency).toBe('USDT');
  expect(payableAmount).toMatch(/^\d+\.\d{6}$/);
  expect(Number(payableAmount)).toBe(Number(monthPrice));
  const checkout = await request.post(`${purchases}/checkout`, {
    data: { confirmation, selection },
    headers: { ...headers, 'Idempotency-Key': randomUUID() },
  });
  expect(checkout.status()).toBe(409);
  const { reason } = await checkout.json();
  expect(reason).toBe('FINANCE_ERROR_REASON_INSUFFICIENT_BALANCE');
  return { payableAmount, reason, status: checkout.status() };
}

async function expectResult(page: Page, result: Result, message: string) {
  const summary = dialog(page).getByTestId('package-purchase-result');
  await expect(summary).toContainText(message);
  await expect(summary).toContainText(result.order.orderNo);
  await expect(summary).toContainText(result.package.package.name);
  await expect(summary).toContainText(result.package.package.cnameFqdn);
  await expect(summary.locator('time')).toHaveAttribute(
    'datetime',
    result.package.package.expiresAt,
  );
}

function expectZeroOrder(result: Result) {
  expect(result.order).toMatchObject({
    status: 'ORDER_STATUS_PAID',
    type: 'ORDER_TYPE_ADMIN_ASSIGN',
  });
  expect(result.order.payableAmount).toMatch(/^0(?:\.0+)?$/);
  expect(result.term).toMatchObject({
    endsAt: result.package.package.expiresAt,
    orderId: result.order.id,
    source: 'USER_PACKAGE_TERM_SOURCE_ADMIN',
    userPackageId: result.package.package.id,
  });
  expect(result.term.amount).toMatch(/^0(?:\.0+)?$/);
}

test.use({
  actionTimeout: 25_000,
  screenshot: 'off',
  trace: 'off',
  video: 'off',
});

// R-PKG-02/05, R-FIN-05/08, U-075/U-076. Both writes use the real master
// and isolated PostgreSQL; the task process publishes through the test DNS provider.
test('M5-06 assign an unpriced period and manually extend the same package', async ({
  browser,
  page,
}, testInfo) => {
  test.setTimeout(240_000);
  const runtime = await readBrowserDependency('dns');
  if (
    !runtime.dnsDependencies ||
    !runtime.nativeDNSFile ||
    !runtime.repository
  ) {
    throw new Error('Missing owned DNS browser fixture');
  }
  const errors: string[] = [];
  page.on('pageerror', (error) => errors.push(error.name));
  const session = await loginDNS(page, 'admin', 'admin');
  const headers = { Authorization: `Bearer ${session.access_token}` };
  for (const path of ['license-runtime/check', 'permissions/sync:perms']) {
    const response = await page.request.post(`${admin}/${path}`, {
      data: {},
      headers,
    });
    expect(response.status()).toBe(200);
  }
  await seedPlan(runtime.repository, runtime.dnsDependencies);
  const planList = await get<{
    items: {
      enabled: boolean;
      id: string;
      priceMonth?: string;
      priceYear?: string;
    }[];
  }>(page.request, plans, headers, { name__exact: planName });
  expect(planList.items).toHaveLength(1);
  const [plan] = planList.items;
  if (!plan?.priceMonth) throw new Error('Missing M5-06 monthly price');
  expect(plan.enabled).toBe(true);
  expect(plan.priceYear).toBeUndefined();

  const customerList = await get<{ items: { userId: string }[] }>(
    page.request,
    customers,
    headers,
    { username__exact: customerName },
  );
  expect(customerList.items).toHaveLength(1);
  const userId = customerList.items[0]?.userId ?? '';
  expect(userId).toMatch(/^[1-9]\d*$/);
  const balancePath = `${admin}/balances/${userId}`;
  const ledgerPath = `${admin}/balance-transactions`;
  const orderPath = `${admin}/orders`;
  const balance = await get<{ amount: string }>(
    page.request,
    balancePath,
    headers,
  );
  expect(balance.amount).toMatch(/^0(?:\.0+)?$/);
  const ledger = await get(page.request, ledgerPath, headers, { userId });
  const orders = await get<{ items?: { order: Order }[] }>(
    page.request,
    orderPath,
    headers,
    { userId },
  );
  const orderIds = new Set((orders.items ?? []).map(({ order }) => order.id));
  await checkSoldGrid(page, plan.id);

  await page.goto(catalogPage);
  await page.route(
    (url) => url.pathname === customers,
    (route) => route.abort('failed'),
    { times: 1 },
  );
  await page
    .locator(
      `tr[rowid="${plan.id}"] [data-testid="package-plan-assign-open"]:visible`,
    )
    .click();
  const drawer = dialog(page);
  const customerError = drawer.getByTestId('package-assign-customer-error');
  await expect(customerError).toBeVisible();
  await customerError.getByRole('button', { name: /重\s*试/ }).click();
  await expect(customerError).toHaveCount(0);

  const customer = drawer.getByTestId('package-assign-customer');
  const dropdown = page.locator('.ant-select-dropdown:visible');
  await customer.click();
  await customer.getByRole('combobox').fill('FAKE M506 absent username');
  await expect(dropdown).toContainText('未找到匹配的客户');
  await customer.getByRole('combobox').fill(customerName);
  await dropdown
    .getByText(`${customerName} (#${userId})`, { exact: true })
    .click();
  await drawer.getByTestId('package-assign-period').click();
  await expect(dropdown.getByText('月付', { exact: true })).toBeVisible();
  await expect(
    dropdown.getByText('季付（未公开销售）', { exact: true }),
  ).toBeVisible();
  await dropdown.getByText('年付（未公开销售）', { exact: true }).click();
  await drawer.getByTestId('package-assign-name').fill(packageName);

  let writes = 0;
  page.on('request', (request) => {
    if (
      request.method() === 'POST' &&
      new URL(request.url()).pathname === assignPath
    ) {
      writes++;
    }
  });
  await drawer.getByRole('button', { name: '核对信息' }).click();
  const confirmation = drawer.getByTestId('package-assign-review');
  await expect(confirmation).toContainText(planName);
  await expect(confirmation).toContainText(customerName);
  await expect(confirmation).toContainText('年付（未公开销售）');
  expect(writes).toBe(0);
  const assignment = await loseReplyAndReplay(
    page,
    assignPath,
    '确认分配',
    'package-assign-error',
  );
  expect(assignment.request).toEqual({
    name: packageName,
    period: 'PACKAGE_BILLING_PERIOD_YEAR',
    planId: plan.id,
    userId,
  });
  const assigned = assignment.result;
  expectZeroOrder(assigned);
  const first = assigned.package.package;
  expect(first).toMatchObject({
    dnsStatus: 'USER_PACKAGE_DNS_STATUS_PENDING',
    name: packageName,
    planId: plan.id,
  });
  expect(assigned.package.userId).toBe(userId);
  await expectResult(page, assigned, '套餐已分配');
  await expect(drawer.getByTestId('package-purchase-result')).toContainText(
    '解析中',
  );
  await page.keyboard.press('Escape');
  await expect(drawer).toHaveCount(0);

  const itemPath = `${sold}/${first.id}`;
  const extendPath = `${itemPath}/extend`;
  await expect
    .poll(
      async () => {
        const current = await get<Sold>(page.request, itemPath, headers);
        return current.package.dnsStatus;
      },
      { timeout: 50_000 },
    )
    .toBe('USER_PACKAGE_DNS_STATUS_READY');
  await page.goto(soldPage);
  await page.reload();
  await expect(page.getByTestId('sold-package-grid')).toContainText(
    packageName,
  );
  const detailResponse = waitFor(page, 'GET', itemPath);
  await openDetail(page, first.id);
  const opened = await detailResponse;
  expect(opened.status()).toBe(200);
  const detail = (await opened.json()) as Sold;
  // A full reload can rotate the portal's access token.
  const authorization = await opened.request().headerValue('authorization');
  if (!authorization) throw new Error('Missing current administrator session');
  headers.Authorization = authorization;
  const expiry = drawer
    .getByRole('row', { name: /^到期时间/ })
    .getByRole('time');
  await expect(expiry).toHaveAttribute('datetime', first.expiresAt);
  await showExtensionReview(page, true);
  const extension = await loseReplyAndReplay(
    page,
    extendPath,
    '确认续期',
    'package-extend-error',
    async () => {
      await page.keyboard.press('Escape');
      await expect(drawer).toHaveCount(0);
      await openDetail(page, first.id);
      await expect(expiry).not.toHaveAttribute('datetime', first.expiresAt);
      await showExtensionReview(page);
    },
  );
  expect(extension.request).toMatchObject({ days, revision: detail.revision });
  const extended = extension.result;
  expectZeroOrder(extended);
  expect(extended.order.id).not.toBe(assigned.order.id);
  expect(extended.term.id).not.toBe(assigned.term.id);
  expect(extended.term.startsAt).toBe(first.expiresAt);
  const updated = extended.package.package;
  expect(updated.id).toBe(first.id);
  expect(updated.cnameFqdn).toBe(first.cnameFqdn);
  expect(Date.parse(updated.expiresAt) - Date.parse(first.expiresAt)).toBe(
    days * 24 * 60 * 60 * 1000,
  );
  await expectResult(page, extended, '套餐已续期');

  const viewerContext = await browser.newContext({
    baseURL: runtime.masterTLSURL,
  });
  const userContext = await browser.newContext({
    baseURL: runtime.masterTLSURL,
  });
  let checkout: Awaited<ReturnType<typeof checkCustomerCheckout>>;
  try {
    const viewer = await viewerContext.newPage();
    const view = await loginDNS(viewer, 'admin', 'm203-viewer');
    await viewer.goto(catalogPage);
    await expect(viewer.getByTestId('package-plans-grid')).toContainText(
      planName,
    );
    await expect(viewer.getByTestId('package-plan-assign-open')).toHaveCount(0);
    await viewer.goto(soldPage);
    await expect(viewer.getByTestId('sold-package-grid')).toContainText(
      packageName,
    );
    await expect(viewer.getByTestId('package-assign-open')).toHaveCount(0);
    await openDetail(viewer, first.id);
    await expect(dialog(viewer)).toContainText(first.cnameFqdn);
    await expect(dialog(viewer).getByTestId('package-extend-open')).toHaveCount(
      0,
    );
    const user = await userContext.newPage();
    const auth = await loginDNS(user, 'user', customerName);
    checkout = await checkCustomerCheckout(
      user.request,
      { Authorization: `Bearer ${auth.access_token}` },
      plan.id,
      plan.priceMonth,
    );
    for (const [actor, token, status] of [
      [viewer, view.access_token, 403],
      [user, auth.access_token, 401],
    ] as const) {
      for (const [path, data] of [
        [assignPath, assignment.request],
        [extendPath, { days, revision: extended.package.revision }],
      ] as const) {
        const denied = await actor.request.post(path, {
          data,
          headers: {
            Authorization: `Bearer ${token}`,
            'Idempotency-Key': randomUUID(),
          },
        });
        expect(denied.status()).toBe(status);
      }
    }
  } finally {
    await userContext.close();
    await viewerContext.close();
  }

  const instances = await get<{ items: Sold[] }>(page.request, sold, headers, {
    planId: plan.id,
  });
  expect(instances.items.map(({ package: row }) => row.id)).toEqual([first.id]);
  const newOrders = await get<{ items?: { order: Order }[] }>(
    page.request,
    orderPath,
    headers,
    { userId },
  );
  const newOrderIds = (newOrders.items ?? [])
    .map(({ order }) => order.id)
    .filter((id) => !orderIds.has(id))
    .sort();
  expect(newOrderIds).toEqual([assigned.order.id, extended.order.id].sort());
  expect(await get(page.request, balancePath, headers)).toEqual(balance);
  expect(await get(page.request, ledgerPath, headers, { userId })).toEqual(
    ledger,
  );

  const native = JSON.parse(await readFile(runtime.nativeDNSFile, 'utf8')) as {
    records: Record<string, { content: string; name: string; type: string }>;
  };
  const records = Object.values(native.records)
    .filter(({ name }) => name === primaryLine || name === first.cnameFqdn)
    .map(({ content, name, type }) => ({ content, name, type }));
  expect(records).toHaveLength(2);
  expect(records).toEqual(
    expect.arrayContaining([
      { content: '192.0.2.96', name: primaryLine, type: 'A' },
      { content: primaryLine, name: first.cnameFqdn, type: 'CNAME' },
    ]),
  );
  expect(errors).toEqual([]);
  const facts = {
    assigned: { orderNo: assigned.order.orderNo, term: assigned.term },
    checkout,
    extended: { orderNo: extended.order.orderNo, term: extended.term },
    package: {
      cname: first.cnameFqdn,
      id: first.id,
      name: first.name,
      planId: plan.id,
    },
    records,
  };
  await writeFile(
    testInfo.outputPath('package-purchase-facts.json'),
    `${JSON.stringify(facts, null, 2)}\n`,
    { mode: 0o600 },
  );
});
