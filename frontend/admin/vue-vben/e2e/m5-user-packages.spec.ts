import type { APIRequestContext, Page } from '@playwright/test';

import { execFile } from 'node:child_process';
import { createHash, randomUUID } from 'node:crypto';
import process from 'node:process';
import { promisify } from 'node:util';

import { expect } from '@playwright/test';

import {
  loginDNS,
  readBrowserDependency,
  dnsTest as test,
} from './browser-dependencies';

const execute = promisify(execFile);
const admin = '/api/admin/v1';
const user = '/api/user/v1';
const mine = `${user}/user-packages`;
const quotePath = `${user}/package-purchases/quote`;
const checkoutPath = `${user}/package-purchases/checkout`;
const planName = 'FAKE M509 plan';
const packageName = 'FAKE M509 purchase';
const renamedPackage = 'FAKE M509 renamed';
const buyer = 'm205-logs-a';
const trafficName = 'FAKE M509 traffic';
const upgradeName = 'FAKE M509 upgrade';

type Headers = Record<string, string>;
type Revision = { id: string; revision: string };
type SoldPackage = {
  cnameFqdn: string;
  expiresAt: string;
  id: string;
  name: string;
};
type Receipt = {
  entitlementId?: string;
  order: { orderNo: string; payableAmount: string; status: string };
  package: SoldPackage;
};

async function get<T>(
  request: APIRequestContext,
  path: string,
  headers: Headers,
  params?: Record<string, number | string>,
): Promise<T> {
  const response = await request.get(path, { headers, params });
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
        '^TestM509SeedBrowserPackagePlan$',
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
      `Isolated M5-09 plan seed failed (${failure.code ?? 'unknown status'})`,
    );
  }
}

function waitFor(page: Page, method: string, path: string) {
  return page.waitForResponse(
    (response) =>
      response.request().method() === method &&
      new URL(response.url()).pathname === path,
  );
}

async function select(page: Page, testId: string, label: RegExp) {
  await page.getByTestId(testId).click();
  await page.locator('.ant-select-dropdown:visible').getByText(label).click();
}

async function confirm(page: Page, amount: string) {
  await expect(page.getByTestId('user-purchase-payable')).toHaveText(
    `${amount} USDT`,
  );
  const pending = waitFor(page, 'POST', checkoutPath);
  await page.getByTestId('user-purchase-confirm').click();
  const response = await pending;
  expect(response.status()).toBe(200);
  expect(await response.request().headerValue('idempotency-key')).toBeTruthy();
  const receipt: Receipt = await response.json();
  expect(receipt.order.status).toBe('ORDER_STATUS_PAID');
  await expect(page.getByTestId('user-purchase-success')).toBeVisible();
  await expect(page.getByRole('dialog')).toContainText(receipt.order.orderNo);
  return receipt;
}

async function close(page: Page) {
  await page.keyboard.press('Escape');
  await expect(page.getByRole('dialog')).toHaveCount(0);
}

// R-PKG-02/05/09/14/15, R-FIN-04, U-074, U-076, and §6.4.
test('M5-09 customer reviews and purchases packages and entitlements', async ({
  browser,
  page,
}) => {
  test.setTimeout(240_000);
  const runtime = await readBrowserDependency('dns');
  if (!runtime.dnsDependencies || !runtime.repository) {
    throw new Error('Missing owned DNS runtime');
  }
  const operator = await loginDNS(page, 'admin', 'admin');
  const headers = { Authorization: `Bearer ${operator.access_token}` };
  for (const path of ['license-runtime/check', 'permissions/sync:perms']) {
    const response = await page.request.post(`${admin}/${path}`, {
      data: {},
      headers,
    });
    expect(response.status()).toBe(200);
  }
  await seedPlan(runtime.repository, runtime.dnsDependencies);
  const plans = await get<{ items: ({ groupId: string } & Revision)[] }>(
    page.request,
    `${admin}/package-plans`,
    headers,
    { query: JSON.stringify({ name__contains: planName }) },
  );
  const plan = plans.items[0];
  if (!plan) throw new Error('Missing M5-09 plan');
  const customers = await get<{
    items: { userId: string; username: string }[];
  }>(page.request, `${admin}/customers`, headers, { page: 1, pageSize: 100 });
  const buyerId = customers.items.find(
    (item) => item.username === buyer,
  )?.userId;
  if (!buyerId) throw new Error('Missing M5-09 buyer');
  const credit = await page.request.post(
    `${admin}/balances/${buyerId}/adjust`,
    {
      data: { amount: '100.000000', reason: 'FAKE M509 synthetic funds' },
      headers: { ...headers, 'Idempotency-Key': randomUUID() },
    },
  );
  expect(credit.status()).toBe(200);
  for (const [collection, data] of [
    [
      'upgrade-packs',
      {
        name: upgradeName,
        quantity: '4096',
        type: 'UPGRADE_PACK_TYPE_TRAFFIC',
      },
    ],
    [
      'traffic-packs',
      {
        name: trafficName,
        trafficBytes: '9007199254740993',
        validDays: 31,
      },
    ],
  ] as const) {
    const created = await page.request.post(`${admin}/${collection}`, {
      data: { data: { ...data, planIds: [plan.id], price: '1.000001' } },
      headers,
    });
    expect(created.status()).toBe(200);
    const pack: Revision = await created.json();
    const enabled = await page.request.post(
      `${admin}/${collection}/${pack.id}/enable`,
      { data: { revision: pack.revision }, headers },
    );
    expect(enabled.status()).toBe(200);
  }

  const customer = await browser.newContext({ baseURL: runtime.masterTLSURL });
  const other = await browser.newContext({ baseURL: runtime.masterTLSURL });
  try {
    const client = await customer.newPage();
    const errors: string[] = [];
    client.on('pageerror', (error) => errors.push(error.name));
    const session = await loginDNS(client, 'user', buyer);
    const ownHeaders = { Authorization: `Bearer ${session.access_token}` };
    client.on('request', (request) => {
      const url = new URL(request.url());
      const token = request.headers().authorization;
      if (url.pathname.startsWith(`${user}/`) && token) {
        ownHeaders.Authorization = token;
      }
    });
    const listRoute = (url: URL) => url.pathname === mine;
    await client.route(listRoute, (route) => route.abort('failed'), {
      times: 1,
    });
    await client.goto('/packages/mine');
    const listError = client.getByTestId('user-my-packages-error');
    await expect(listError).toBeVisible();
    let release = () => {};
    const hold = new Promise<void>((resolve) => {
      release = resolve;
    });
    await client.route(
      listRoute,
      async (route) => {
        await hold;
        await route.continue();
      },
      { times: 1 },
    );
    try {
      await listError.getByRole('button').click();
      await expect(
        client.getByTestId('user-my-packages-loading'),
      ).toBeVisible();
    } finally {
      release();
    }
    await expect(client.getByTestId('user-my-packages-empty')).toBeVisible();

    await client.goto('/packages/buy');
    const offer = client.getByTestId(`user-package-offer-${plan.id}`);
    await expect(offer).toContainText(planName);
    await offer.getByTestId('user-package-buy').click();
    await select(client, 'user-purchase-choice', /月付/);
    await client.getByTestId('user-purchase-name').fill(packageName);
    const coupon = client.getByTestId('user-purchase-coupon');
    await coupon.fill('FAKE-M509-UNAVAILABLE');
    const getQuote = client.getByTestId('user-purchase-quote-request');
    await getQuote.click();
    await expect(client.getByTestId('user-purchase-error')).toContainText(
      '优惠码无效',
    );
    await coupon.clear();
    const initialQuote = waitFor(client, 'POST', quotePath);
    await getQuote.click();
    const quoted = await initialQuote;
    expect(quoted.status()).toBe(200);
    await expect(client.getByTestId('user-purchase-payable')).toHaveText(
      '7.25 USDT',
    );
    const updated = await page.request.put(
      `${admin}/package-plans/${plan.id}`,
      {
        data: {
          data: { priceMonth: '8.250001' },
          revision: plan.revision,
          updateMask: 'priceMonth',
        },
        headers,
      },
    );
    expect(updated.status()).toBe(200);
    let posts = 0;
    client.on('request', (request) => {
      if (
        request.method() === 'POST' &&
        new URL(request.url()).pathname === checkoutPath
      )
        posts++;
    });
    const rejected = waitFor(client, 'POST', checkoutPath);
    await client.getByTestId('user-purchase-confirm').click();
    const conflict = await rejected;
    expect(conflict.status()).toBe(409);
    const failure = await conflict.json();
    expect(failure.reason).toBe('PACKAGE_PURCHASE_ERROR_REASON_PRICE_CHANGED');
    await expect(
      client.getByTestId('user-purchase-price-changed'),
    ).toBeVisible();
    await expect(client.getByTestId('user-purchase-payable')).toHaveText(
      '8.250001 USDT',
    );
    expect(posts).toBe(1);

    let lostKey = '';
    let lostBody = '';
    let committedStatus = 0;
    await client.route(
      (url) => url.pathname === checkoutPath,
      async (route) => {
        lostKey = route.request().headers()['idempotency-key'] ?? '';
        lostBody = createHash('sha256')
          .update(route.request().postData() ?? '')
          .digest('hex');
        const committed = await route.fetch();
        committedStatus = committed.status();
        await route.abort('failed');
      },
      { times: 1 },
    );
    await client.getByTestId('user-purchase-confirm').click();
    await expect(client.getByTestId('user-purchase-error')).toContainText(
      '结果待确认',
    );
    expect(committedStatus).toBe(200);
    expect(lostKey).not.toBe('');
    expect(await conflict.request().headerValue('idempotency-key')).not.toBe(
      lostKey,
    );
    await close(client);
    await client.getByTestId('user-purchase-resume').click();
    const replay = waitFor(client, 'POST', checkoutPath);
    const opened = await confirm(client, '8.250001');
    const replayed = await replay;
    expect(await replayed.request().headerValue('idempotency-key')).toBe(
      lostKey,
    );
    expect(
      createHash('sha256')
        .update(replayed.request().postData() ?? '')
        .digest('hex'),
    ).toBe(lostBody);
    expect(opened.package.name).toBe(packageName);
    const owned = await get<{ items: SoldPackage[] }>(
      client.request,
      mine,
      ownHeaders,
    );
    expect(owned.items.map((item) => item.id)).toEqual([opened.package.id]);
    const infrastructure = ['dnsAccountId', 'lineGroupId', 'lineFqdn', 'nodes'];
    expect(
      infrastructure.some((key) => Object.hasOwn(opened.package, key)),
    ).toBe(false);
    await close(client);

    const groupPath = `${admin}/package-groups/${plan.groupId}`;
    const group = await get<Revision>(page.request, groupPath, headers);
    const hidden = await page.request.put(groupPath, {
      data: {
        data: { visible: false },
        revision: group.revision,
        updateMask: 'visible',
      },
      headers,
    });
    expect(hidden.status()).toBe(200);
    await client.goto('/packages/mine');
    const details = client.getByTestId(
      `user-package-open-${opened.package.id}`,
    );
    await details.click();
    await expect(client.getByTestId('user-package-detail')).toContainText(
      opened.package.cnameFqdn,
    );
    await expect(client.getByTestId('user-package-reset')).toBeVisible();
    await client.getByTestId('user-package-renew').click();
    await select(client, 'user-purchase-choice', /月付/);
    await getQuote.click();
    const renewed = await confirm(client, '8.250001');
    expect(renewed.package.id).toBe(opened.package.id);
    expect(renewed.package.cnameFqdn).toBe(opened.package.cnameFqdn);
    expect(Date.parse(renewed.package.expiresAt)).toBeGreaterThan(
      Date.parse(opened.package.expiresAt),
    );
    await close(client);

    await details.click();
    await client.getByTestId('user-package-rename').click();
    const nameInput = client.getByTestId('user-package-rename-name');
    await expect(nameInput).toHaveValue(packageName);
    await nameInput.fill(`  ${renamedPackage}  `);
    const renamePath = `${mine}/${opened.package.id}/rename`;
    const changed = waitFor(client, 'POST', renamePath);
    await client.getByTestId('user-package-rename-save').click();
    const rename = await changed;
    expect(rename.status()).toBe(200);
    expect(await rename.json()).toMatchObject({
      cnameFqdn: renewed.package.cnameFqdn,
      expiresAt: renewed.package.expiresAt,
      id: renewed.package.id,
      name: renamedPackage,
    });
    await expect(client.getByTestId('user-package-detail')).toContainText(
      renamedPackage,
    );
    await client.getByTestId('user-package-upgrade').click();
    await select(client, 'user-purchase-choice', /FAKE M509 upgrade/);
    await getQuote.click();
    const upgrade = await confirm(client, '1.000001');
    expect(upgrade.entitlementId).toBeTruthy();
    await close(client);
    await details.click();
    await expect(
      client.getByTestId('user-package-owned-upgrades'),
    ).toContainText(upgradeName);
    await close(client);

    // The page selects the first package by itself, so both lists are requested
    // on load; watch for them before navigating.
    const packPath = `${mine}/${opened.package.id}`;
    const offerList = waitFor(client, 'GET', `${packPath}/traffic-pack-offers`);
    const ownedList = waitFor(client, 'GET', `${packPath}/owned-traffic-packs`);
    await client.goto('/packages/traffic');
    await expect(
      client.getByTestId('user-traffic-package-select'),
    ).toContainText(renamedPackage);
    for (const list of await Promise.all([offerList, ownedList])) {
      expect(list.status()).toBe(200);
      const query = new URL(list.url()).searchParams;
      expect(query.get('paging.page')).toBe('1');
      expect(query.get('paging.pageSize')).toBe('10');
    }
    await expect(client.getByTestId('user-traffic-empty')).toBeVisible();
    await client.getByTestId('user-traffic-buy').click();
    await select(client, 'user-purchase-choice', /FAKE M509 traffic/);
    await getQuote.click();
    const traffic = await confirm(client, '1.000001');
    expect(traffic.entitlementId).toBeTruthy();
    await close(client);
    const packs = client.getByTestId('user-traffic-owned');
    await expect(packs).toContainText(trafficName);
    await expect(packs).toContainText('9007199254740993');
    const balance = await get<{ amount: string }>(
      page.request,
      `${admin}/balances/${buyerId}`,
      headers,
    );
    expect(balance.amount).toBe('81.499996');
    expect(errors).toEqual([]);

    const outsider = await other.newPage();
    const outsiderAuth = await loginDNS(outsider, 'user', 'm205-logs-b');
    const outsiderHeaders = {
      Authorization: `Bearer ${outsiderAuth.access_token}`,
    };
    for (const path of [
      packPath,
      `${packPath}/purchase-options`,
      `${packPath}/upgrade-pack-offers`,
      `${packPath}/traffic-pack-offers`,
      `${packPath}/owned-upgrade-packs`,
      `${packPath}/owned-traffic-packs`,
    ]) {
      const denied = await outsider.request.get(path, {
        headers: outsiderHeaders,
      });
      expect(denied.status()).toBe(404);
    }
    const deniedRename = await outsider.request.post(renamePath, {
      data: { name: 'FAKE unauthorized rename' },
      headers: outsiderHeaders,
    });
    expect(deniedRename.status()).toBe(404);
    const adminDenied = await client.request.get(
      `${admin}/user-packages/${opened.package.id}`,
      {
        headers: ownHeaders,
      },
    );
    expect(adminDenied.status()).toBe(401);
  } finally {
    await customer.close();
    await other.close();
  }
});
