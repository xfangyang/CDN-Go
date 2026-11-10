import type { Locator, Page } from '@playwright/test';

import { readFile, writeFile } from 'node:fs/promises';

import { expect } from '@playwright/test';

import {
  loginDNS,
  readBrowserDependency,
  dnsTest as test,
} from './browser-dependencies';

const admin = '/api/admin/v1';
const groups = `${admin}/package-groups`;
const plans = `${admin}/package-plans`;
const catalog = '/api/user/v1/package-catalog';
const pageURL = '/admin/#/cdn/packages';
const name = 'FAKE M5-01 assigned plan';

type CatalogRow = { id: string; name: string; revision: string };

async function status(pending: Promise<{ status: () => number }>) {
  const response = await pending;
  return response.status();
}

function waitFor(page: Page, method: string, path: string) {
  return page.waitForResponse(
    (r) =>
      new URL(r.url()).pathname === path && r.request().method() === method,
  );
}

async function save(
  page: Page,
  path: string,
  method = 'POST',
): Promise<CatalogRow> {
  const response = waitFor(page, method, path);
  await page
    .getByRole('dialog')
    .getByRole('button', { name: /保\s*存/ })
    .click();
  const saved = await response;
  expect(saved.status()).toBe(200);
  await expect(page.getByRole('dialog')).toHaveCount(0);
  return saved.json();
}

async function select(page: Page, field: string, label: string) {
  await page.getByTestId(field).and(page.locator('.ant-select')).click();
  await page
    .locator('.ant-select-dropdown:visible')
    .getByText(label, { exact: true })
    .click();
}

async function rowAction(page: Page, label: string, action: string) {
  const row = page
    .locator('.vxe-table--main-wrapper .vxe-body--row:visible')
    .filter({ hasText: label });
  await expect(row).toBeVisible();
  const rowID = await row.getAttribute('rowid');
  expect(rowID).toBeTruthy();
  await page
    .locator(`tr[rowid="${rowID}"] [data-testid="${action}"]:visible`)
    .click();
}

async function confirm(page: Page) {
  await page.locator('.ant-popconfirm:visible .ant-btn-primary').click();
}

async function findCustomer(page: Page, control: Locator) {
  const found = page.waitForResponse((r) => {
    const url = new URL(r.url());
    return (
      url.pathname === `${admin}/customers` && url.searchParams.has('query')
    );
  });
  await control.locator('input').fill('m207-overview-a');
  expect(await status(found)).toBe(200);
  return page
    .locator('.ant-select-dropdown:visible')
    .getByText(/\d+ · m207-overview-a/);
}

// R-PKG-01, R-PKG-04, U-066/U-067 via deployed portals and the real API and task.
test('M5-01 catalog edits, eligibility and group protection without DNS publication', async ({
  browser,
  page,
}, testInfo) => {
  test.setTimeout(180_000);
  const runtime = await readBrowserDependency('dns');
  if (!runtime.nativeDNSFile) throw new Error('Missing isolated DNS state');
  const nativeBefore = await readFile(runtime.nativeDNSFile, 'utf8');
  const errors: string[] = [];
  page.on('pageerror', (e) => errors.push(e.name));
  const session = await loginDNS(page, 'admin', 'admin');
  const headers = { Authorization: `Bearer ${session.access_token}` };
  async function create(path: string, data: object) {
    const result = await page.request.post(`${admin}/${path}`, {
      data: { data },
      headers,
    });
    expect(result.status(), path).toBe(200);
    return (await result.json()) as CatalogRow;
  }
  for (const path of ['license-runtime/check', 'permissions/sync:perms']) {
    const result = await page.request.post(`${admin}/${path}`, {
      data: {},
      headers,
    });
    expect(result.status()).toBe(200);
  }
  const area = await create('areas', { enabled: true, name: 'FAKE M501 area' });
  const line = await create('line-groups', {
    areaId: area.id,
    name: 'FAKE M501 line',
  });
  const dns = await create('dns-accounts', {
    credentialsJson: JSON.stringify({
      credentials: { api_token: 'FAKE_M402_M501_BROWSER' },
    }),
    name: 'FAKE M501 DNS',
    provider: 'cloudflare',
    ttl: 600,
  });
  const root = await create('root-domains', {
    dnsAccountId: dns.id,
    domain: 'example.co.uk',
  });

  await page.route(`**${plans}*`, (route) => route.abort('failed'));
  await page.goto(pageURL);
  const loadError = page.getByTestId('package-load-error');
  await expect(loadError).toBeVisible();
  await page.unroute(`**${plans}*`);
  let release = () => {};
  const hold = new Promise<void>((resolve) => {
    release = resolve;
  });
  await page.route(
    `**${plans}*`,
    async (route) => {
      await hold;
      await route.continue();
    },
    { times: 1 },
  );
  const retried = waitFor(page, 'GET', plans);
  try {
    await loadError.getByRole('button').click();
    await expect(
      page.locator(
        '.vxe-loading--custom-wrapper.is--visible, .vxe-table--loading.is--visible',
      ),
    ).toHaveCount(1);
  } finally {
    release();
  }
  expect(await status(retried)).toBe(200);
  await expect(loadError).toHaveCount(0);
  await expect(
    page.locator('.vxe-table--main-wrapper .vxe-body--row:visible'),
  ).toHaveCount(0);

  const openGroups = () => page.getByRole('tab', { name: '套餐分组' }).click();
  const openPlans = () => page.getByRole('tab', { name: '基础方案' }).click();
  await openGroups();
  await page.getByTestId('package-groups-create').click();
  await page.getByTestId('package-name').fill('FAKE M501 group draft');
  let group = await save(page, groups);
  await rowAction(page, group.name, 'package-edit');
  await page.getByTestId('package-name').fill('FAKE M501 group');
  group = await save(page, `${groups}/${group.id}`, 'PUT');
  await page.getByTestId('package-groups-create').click();
  await page.getByTestId('package-name').fill('FAKE M501 empty group');
  const empty = await save(page, groups);
  await rowAction(page, empty.name, 'package-group-delete');
  const deleted = waitFor(page, 'DELETE', `${groups}/${empty.id}`);
  await confirm(page);
  expect(await status(deleted)).toBe(200);

  await openPlans();
  await page.getByTestId('package-plans-create').click();
  await page.getByTestId('package-name').fill(name);
  await select(page, 'package-groupId', group.name);
  await select(page, 'package-areaId', area.name);
  await select(page, 'package-lineGroupId', line.name);
  await select(page, 'package-rootDomainId', 'example.co.uk');
  await select(page, 'package-scope', '专属');
  await page.getByTestId('package-priceMonth').fill('99999999999999.000001');
  await page.getByTestId('package-trafficQuotaBytes').fill('9007199254740993');
  const plan = await save(page, plans);
  const planPath = `${plans}/${plan.id}`;
  await rowAction(page, name, 'package-edit');
  await page.getByTestId('package-priceQuarter').fill('0');
  await save(page, planPath, 'PUT');
  const enabled = waitFor(page, 'POST', `${planPath}/enable`);
  await rowAction(page, name, 'package-enable');
  expect(await status(enabled)).toBe(200);

  const firstContext = await browser.newContext({
    baseURL: runtime.masterTLSURL,
  });
  const secondContext = await browser.newContext({
    baseURL: runtime.masterTLSURL,
  });
  try {
    const first = await firstContext.newPage();
    const second = await secondContext.newPage();
    const firstLogin = await loginDNS(first, 'user', 'm207-overview-a');
    const secondLogin = await loginDNS(second, 'user', 'm207-overview-b');
    const firstHeaders = { Authorization: `Bearer ${firstLogin.access_token}` };
    const secondHeaders = {
      Authorization: `Bearer ${secondLogin.access_token}`,
    };
    const offerPath = `${catalog}/${plan.id}`;
    const firstOffer = () =>
      first.request.get(offerPath, { headers: firstHeaders });
    expect(await status(firstOffer())).toBe(404);

    await rowAction(page, name, 'package-assignments');
    const assignee = page
      .getByTestId('package-assignment-customer')
      .and(page.locator('.ant-select'));
    const option = await findCustomer(page, assignee);
    await option.click();
    const granted = waitFor(page, 'POST', `${planPath}/grant-assignment`);
    await page.getByTestId('package-grant').click();
    expect(await status(granted)).toBe(200);
    await expect(page.getByTestId('package-revoke')).toBeVisible();
    await page
      .getByRole('dialog')
      .getByRole('button', { name: /^取\s*消$/ })
      .click();
    const response = await firstOffer();
    expect(response.status()).toBe(200);
    const offer = await response.json();
    expect(offer).toMatchObject({
      groupName: group.name,
      id: plan.id,
      priceMonth: '99999999999999.000001',
      priceQuarter: '0',
      trafficQuotaBytes: '9007199254740993',
    });
    for (const key of ['areaId', 'lineGroupId', 'rootDomainId', 'userId']) {
      expect(offer).not.toHaveProperty(key);
    }
    const other = await second.request.get(offerPath, {
      headers: secondHeaders,
    });
    expect(other.status()).toBe(404);
    const otherList = await second.request.get(catalog, {
      headers: secondHeaders,
    });
    expect(otherList.status()).toBe(200);
    const list = await otherList.json();
    expect(list.total ?? '0').toBe('0');

    await rowAction(page, name, 'package-disable');
    const stopped = waitFor(page, 'POST', `${planPath}/disable`);
    await confirm(page);
    expect(await status(stopped)).toBe(200);
    expect(await status(firstOffer())).toBe(404);
    await openGroups();
    await rowAction(page, group.name, 'package-group-delete');
    const protectedGroup = waitFor(page, 'DELETE', `${groups}/${group.id}`);
    await confirm(page);
    expect(await status(protectedGroup)).toBe(409);
    await expect(page.getByTestId('package-action-error')).toBeVisible();

    await openPlans();
    const restored = waitFor(page, 'POST', `${planPath}/enable`);
    await rowAction(page, name, 'package-enable');
    expect(await status(restored)).toBe(200);
    expect(await status(firstOffer())).toBe(200);
    await rowAction(page, name, 'package-assignments');
    await page.getByTestId('package-revoke').click();
    const revoked = waitFor(page, 'POST', `${planPath}/revoke-assignment`);
    await confirm(page);
    expect(await status(revoked)).toBe(200);
    expect(await status(firstOffer())).toBe(404);
    await expect(page.getByTestId('package-revoke')).toHaveCount(0);
    await page
      .getByRole('dialog')
      .getByRole('button', { name: /^取\s*消$/ })
      .click();

    // The existing message ledger uses the same owner picker and customer query.
    await page.goto('/admin/#/cdn/messages');
    const owner = await findCustomer(
      page,
      page.locator('.ant-select[name="userId"]'),
    );
    await expect(owner).toBeVisible();
    const nativeAfter = await readFile(runtime.nativeDNSFile, 'utf8');
    expect(nativeAfter).toBe(nativeBefore);
    expect(errors).toEqual([]);
    await writeFile(
      testInfo.outputPath('catalog-facts.json'),
      `${JSON.stringify(
        {
          fixture: {
            area: area.name,
            domain: 'example.co.uk',
            group: group.name,
            line: line.name,
            rootId: root.id,
          },
          nativeDNSWrites: 0,
          offerAfterGrant: offer,
          transitions: {
            afterGrant: 200,
            beforeGrant: 404,
            groupInUse: 409,
            otherCustomer: 404,
            restored: 200,
            revoked: 404,
            stopped: 404,
          },
        },
        null,
        2,
      )}\n`,
      { mode: 0o600 },
    );
  } finally {
    await firstContext.close();
    await secondContext.close();
  }
});

test('M5-01 viewer reads the catalog and cannot change it', async ({
  page,
}) => {
  const session = await loginDNS(page, 'admin', 'm203-viewer');
  const headers = { Authorization: `Bearer ${session.access_token}` };
  const response = await page.request.get(plans, { headers });
  expect(response.status()).toBe(200);
  const denied = await page.request.post(groups, {
    data: { data: { name: 'FAKE denied group' } },
    headers,
  });
  expect(denied.status()).toBe(403);
  await page.goto(pageURL);
  await expect(page.getByTestId('package-plans-grid')).toBeVisible();
  await expect(page.getByTestId('package-plans-create')).toHaveCount(0);
  await expect(page.getByTestId('package-edit')).toHaveCount(0);
});
