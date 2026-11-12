import type { Page } from '@playwright/test';

import type { BrowserRuntime } from './browser-dependencies';

import { execFile } from 'node:child_process';
import { readFile, writeFile } from 'node:fs/promises';
import process from 'node:process';
import { promisify } from 'node:util';

import { expect } from '@playwright/test';

import {
  loginDNS,
  readBrowserDependency,
  dnsTest as test,
} from './browser-dependencies';

const execute = promisify(execFile);
const admin = '/api/admin/v1/user-packages';
const owned = '/api/user/v1/user-packages';
const soldPage = '/admin/#/cdn/user-packages';
const fixtureFilter = { name__contains: 'FAKE M502 ' };

type Sold = {
  package: {
    cnameFqdn: string;
    currentMonthStart: string;
    disableReasons?: string[];
    dnsStatus: string;
    expiresAt: string;
    id: string;
    name: string;
    snapshot: { priceMonth: string; trafficQuotaBytes: string; waf?: boolean };
    usedBytes?: string;
  };
  revision: string;
  userId: string;
};

async function clickRowAction(page: Page, id: string, action: string) {
  const row = page.locator(
    `.vxe-table--main-wrapper tr[rowid="${id}"]:visible`,
  );
  await expect(row).toBeVisible();
  await page
    .locator(`tr[rowid="${id}"] [data-testid="sold-package-${action}"]:visible`)
    .click();
}

async function confirm(page: Page, path: string): Promise<Sold> {
  const response = page.waitForResponse(
    (r) =>
      r.request().method() === 'POST' && new URL(r.url()).pathname === path,
    { timeout: 20_000 },
  );
  await page
    .getByRole('dialog')
    .getByRole('button', { name: /确\s*认/ })
    .click();
  const result = await response;
  expect(result.status()).toBe(200);
  await expect(page.getByRole('dialog')).toHaveCount(0);
  return result.json();
}

async function seedPackages(runtime: BrowserRuntime, testName: string) {
  if (!runtime.dnsDependencies || !runtime.repository) {
    throw new Error('Missing owned DNS runtime');
  }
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
        `^${testName}$`,
        './app/admin/service/internal/data',
      ],
      {
        cwd: runtime.repository,
        env: {
          ...process.env,
          CDN_M402_UI_DEPENDENCIES: runtime.dnsDependencies,
        },
        maxBuffer: 1024 * 1024,
      },
    );
  } catch (error) {
    const failure = error as { stderr?: string; stdout?: string } & Error;
    const details = [failure.stdout, failure.stderr]
      .join('\n')
      .replaceAll(/postgres(?:ql)?:\/\/[^@\s]+@/g, 'postgres://[redacted]@')
      .split('\n')
      .slice(-16)
      .join('\n');
    throw new Error(`Isolated package fixture failed:\n${details}`, {
      cause: error,
    });
  }
}

// R-PKG-02/03/06 and U-068: real BFF, isolated PG/Redis and task, local
// provider protocol, plus both portals' permission and ownership boundaries.
test('M5-02 sold package snapshot, ownership and operations', async ({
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
    throw new Error('Missing owned DNS runtime');
  }
  const errors: string[] = [];
  page.on('pageerror', (error) => errors.push(error.name));
  const session = await loginDNS(page, 'admin', 'admin');
  const headers = { Authorization: `Bearer ${session.access_token}` };
  for (const path of ['license-runtime/check', 'permissions/sync:perms']) {
    const result = await page.request.post(`/api/admin/v1/${path}`, {
      data: {},
      headers,
    });
    expect(result.status()).toBe(200);
  }

  await page.route(`**${admin}*`, (route) => route.abort('failed'));
  await page.goto(soldPage);
  const loadError = page.getByTestId('sold-package-load-error');
  await expect(loadError).toBeVisible();
  await page.unroute(`**${admin}*`);
  await page.route(
    (url) => url.pathname === admin,
    (route) => {
      const url = new URL(route.request().url());
      const query = JSON.parse(url.searchParams.get('query') || '{}');
      url.searchParams.set(
        'query',
        JSON.stringify({ ...query, ...fixtureFilter }),
      );
      return route.continue({ url: url.toString() });
    },
  );
  let release = () => {};
  const hold = new Promise<void>((resolve) => {
    release = resolve;
  });
  await page.route(
    `**${admin}*`,
    async (route) => {
      await hold;
      await route.fallback();
    },
    { times: 1 },
  );
  await loadError.getByRole('button').click();
  try {
    await expect(page.locator('.vxe-loading:visible')).toBeVisible();
  } finally {
    release();
  }
  await expect(loadError).toHaveCount(0);
  await expect(page.getByTestId('sold-package-grid')).toContainText(
    /暂无数据|No data/,
  );

  await seedPackages(runtime, 'TestM502SeedBrowserPackages');

  let all: Sold[] = [];
  await expect
    .poll(
      async () => {
        const response = await page.request.get(admin, {
          headers,
          params: { query: JSON.stringify(fixtureFilter) },
        });
        expect(response.status()).toBe(200);
        const result = await response.json();
        all = result.items ?? [];
        return all.filter(
          (row) => row.package.dnsStatus === 'USER_PACKAGE_DNS_STATUS_READY',
        ).length;
      },
      { timeout: 50_000 },
    )
    .toBe(2);
  const before = all.find((row) => row.package.name === 'FAKE M502 sold A');
  const second = all.find((row) => row.package.name === 'FAKE M502 sold B');
  if (!before || !second) throw new Error('Missing sold package fixtures');
  expect(before.package.snapshot).toMatchObject({
    priceMonth: '7.25',
    trafficQuotaBytes: '9007199254740993',
  });
  const id = before.package.id;

  await page.reload();
  await expect(page.getByTestId('sold-package-grid')).toContainText(
    before.package.cnameFqdn,
  );
  await clickRowAction(page, id, 'detail');
  const dialog = page.getByRole('dialog');
  await expect(
    dialog.getByText('9007199254740993', { exact: true }),
  ).toBeVisible();
  await expect(dialog.getByText('7.25', { exact: true })).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(dialog).toHaveCount(0);

  await clickRowAction(page, id, 'disable');
  await dialog.getByRole('button', { name: /确\s*认/ }).click();
  await expect(dialog.getByTestId('sold-package-drawer-error')).toBeVisible();
  await dialog
    .getByTestId('sold-package-stop-note')
    .fill('FAKE scheduled maintenance');
  const disabled = await confirm(page, `${admin}/${id}/disable`);
  expect(disabled.package.disableReasons).toContain(
    'USER_PACKAGE_DISABLE_REASON_ADMIN',
  );
  expect(disabled.package.dnsStatus).toBe(before.package.dnsStatus);
  await clickRowAction(page, id, 'enable');
  const enabled = await confirm(page, `${admin}/${id}/enable`);
  expect(enabled.package.disableReasons ?? []).toEqual([]);

  await clickRowAction(page, id, 'sync');
  const quota = dialog
    .getByTestId('sold-package-sync-fields')
    .getByRole('checkbox', { name: '月流量额度（字节）' });
  await expect(quota).toBeVisible();
  await quota.check({ timeout: 8000 });
  await expect(quota).toBeChecked();
  const synced = await confirm(page, `${admin}/${id}/sync`);
  expect(synced.package.snapshot).toMatchObject({
    priceMonth: '7.25',
    trafficQuotaBytes: '12345',
  });
  expect(synced.package.snapshot.waf ?? false).toBe(false);
  expect(synced.package.expiresAt).toBe(before.package.expiresAt);
  expect(synced.package.cnameFqdn).toBe(before.package.cnameFqdn);

  const customer = await browser.newContext({ baseURL: runtime.masterTLSURL });
  try {
    const user = await customer.newPage();
    const first = await loginDNS(user, 'user', 'm207-overview-a');
    const firstHeaders = { Authorization: `Bearer ${first.access_token}` };
    const list = await user.request.get(owned, {
      headers: firstHeaders,
      params: { query: JSON.stringify(fixtureFilter) },
    });
    expect(list.status()).toBe(200);
    const result = await list.json();
    const rows = result.items;
    expect(rows.map((row: { id: string }) => row.id)).toEqual([id]);
    expect(rows[0]).not.toHaveProperty('dnsAccountId');
    expect(rows[0]).not.toHaveProperty('lineGroupId');
    const other = await user.request.get(`${owned}/${second.package.id}`, {
      headers: firstHeaders,
    });
    expect(other.status()).toBe(404);
    const adminRoute = await user.request.get(`${admin}/${id}`, {
      headers: firstHeaders,
    });
    expect(adminRoute.status()).toBe(401);
  } finally {
    await customer.close();
  }
  const view = await browser.newContext({ baseURL: runtime.masterTLSURL });
  try {
    const viewer = await view.newPage();
    const auth = await loginDNS(viewer, 'admin', 'm203-viewer');
    const viewHeaders = { Authorization: `Bearer ${auth.access_token}` };
    await viewer.goto(soldPage);
    await expect(viewer.getByTestId('sold-package-grid')).toContainText(
      before.package.cnameFqdn,
    );
    await expect(viewer.getByTestId('sold-package-disable')).toHaveCount(0);
    await expect(viewer.getByTestId('sold-package-sync')).toHaveCount(0);
    const denied = await viewer.request.post(`${admin}/${id}/disable`, {
      data: { id, note: 'FAKE forbidden write', revision: synced.revision },
      headers: viewHeaders,
    });
    expect(denied.status()).toBe(403);
  } finally {
    await view.close();
  }

  const native = JSON.parse(await readFile(runtime.nativeDNSFile, 'utf8')) as {
    records: Record<string, { content: string; name: string; type: string }>;
  };
  const names = [
    'm502-primary.example.co.uk',
    before.package.cnameFqdn,
    second.package.cnameFqdn,
  ];
  const records = Object.values(native.records)
    .filter((record) => names.includes(record.name))
    .map(({ content, name, type }) => ({ content, name, type }));
  expect(records).toHaveLength(3);
  expect(records.filter((record) => record.type === 'A')).toEqual([
    { content: '192.0.2.92', name: names[0], type: 'A' },
  ]);
  expect(
    records
      .filter((record) => record.type === 'CNAME')
      .map((record) => record.content),
  ).toEqual([names[0], names[0]]);
  expect(errors).toEqual([]);
  await writeFile(
    testInfo.outputPath('user-package-facts.json'),
    `${JSON.stringify(
      {
        after: synced.package,
        authorization: {
          otherPackage: 404,
          userAdminRoute: 401,
          viewerWrite: 403,
        },
        before: before.package,
        disableReasons: disabled.package.disableReasons,
        records,
      },
      null,
      2,
    )}\n`,
    { mode: 0o600 },
  );
});

// U-078 and R-PKG-10: the form sends exact bytes and the reviewed revision to
// the real admin API. A concurrent disable requires review of fresh details.
test('M5-07 adjust monthly usage with confirmation and revision recovery', async ({
  browser,
  page,
}) => {
  test.setTimeout(240_000);
  const runtime = await readBrowserDependency('dns');
  const session = await loginDNS(page, 'admin', 'admin');
  const headers = { Authorization: `Bearer ${session.access_token}` };
  for (const path of ['license-runtime/check', 'permissions/sync:perms']) {
    const result = await page.request.post(`/api/admin/v1/${path}`, {
      data: {},
      headers,
    });
    expect(result.status()).toBe(200);
  }
  await seedPackages(runtime, 'TestM507SeedBrowserPackage');
  const name = 'FAKE M507 sold';
  const query = JSON.stringify({ name__contains: name });
  let candidates: Sold[] = [];
  await expect
    .poll(
      async () => {
        const response = await page.request.get(admin, {
          headers,
          params: { query },
        });
        expect(response.status()).toBe(200);
        const result = await response.json();
        candidates = result.items ?? [];
        const candidate = candidates.find((item) => item.package.name === name);
        return candidate?.package.dnsStatus;
      },
      { timeout: 50_000 },
    )
    .toBe('USER_PACKAGE_DNS_STATUS_READY');
  const record = candidates.find((item) => item.package.name === name);
  if (!record) throw new Error('Missing M5-07 package fixture');
  const { id } = record.package;
  const detailPath = `${admin}/${id}`;
  const adjustPath = `${detailPath}/adjust-usage`;
  const adminStop = 'USER_PACKAGE_DISABLE_REASON_ADMIN';
  const exhausted = 'USER_PACKAGE_DISABLE_REASON_TRAFFIC_EXHAUSTED';
  const exactBytes = '9007199254740993';
  const adjustmentReason = 'FAKE usage review';
  expect(record.package.snapshot.trafficQuotaBytes).toBe(exactBytes);
  await page.route(
    (url) => url.pathname === admin,
    (route) => {
      const url = new URL(route.request().url());
      url.searchParams.set('query', query);
      return route.continue({ url: url.toString() });
    },
  );

  const errors: string[] = [];
  let adjustmentPosts = 0;
  page.on('pageerror', (error) => errors.push(error.name));
  page.on('request', (request) => {
    if (
      request.method() === 'POST' &&
      new URL(request.url()).pathname === adjustPath
    ) {
      adjustmentPosts++;
    }
  });
  await page.goto(soldPage);
  const waitForDetails = () =>
    page.waitForResponse(
      (response) =>
        response.request().method() === 'GET' &&
        new URL(response.url()).pathname === detailPath,
    );
  const initial = waitForDetails();
  await clickRowAction(page, id, 'detail');
  const initialResponse = await initial;
  expect(initialResponse.status()).toBe(200);
  const before: Sold = await initialResponse.json();

  const dialog = page.getByRole('dialog');
  const current = dialog.getByTestId('sold-package-used-bytes');
  const open = dialog.getByTestId('package-usage-open');
  const target = dialog.getByTestId('package-usage-target');
  const reason = dialog.getByTestId('package-usage-reason');
  const prepare = dialog.getByTestId('package-usage-prepare');
  const review = dialog.getByTestId('package-usage-review');
  const confirmUsage = dialog.getByTestId('package-usage-confirm');
  const errorAlert = dialog.getByTestId('package-usage-error');
  await expect(current).toHaveText('0');
  await expect(dialog.getByTestId('sold-package-month-start')).toHaveAttribute(
    'datetime',
    before.package.currentMonthStart,
  );
  await open.click();
  await target.fill('9223372036854775808');
  await reason.fill(adjustmentReason);
  await prepare.click();
  await expect(errorAlert).toContainText('9223372036854775807');
  await expect(review).toHaveCount(0);
  await target.fill(exactBytes);
  await reason.fill('字'.repeat(513));
  await prepare.click();
  await expect(errorAlert).toContainText('512');
  await expect(review).toHaveCount(0);
  await reason.fill(`  ${adjustmentReason}  `);
  await prepare.click();
  await expect(review).toContainText(exactBytes);
  await expect(review).toContainText(adjustmentReason);
  expect(adjustmentPosts).toBe(0);

  const disable = await page.request.post(`${detailPath}/disable`, {
    data: {
      id,
      note: 'FAKE independent admin stop',
      revision: before.revision,
    },
    headers,
  });
  expect(disable.status()).toBe(200);
  const disabled: Sold = await disable.json();
  expect(disabled.package.disableReasons).toContain(adminStop);
  const waitForAdjustment = () =>
    page.waitForResponse(
      (response) =>
        response.request().method() === 'POST' &&
        new URL(response.url()).pathname === adjustPath,
    );
  const rejected = waitForAdjustment();
  await confirmUsage.click();
  const conflict = await rejected;
  expect(conflict.status()).toBe(409);
  expect(await conflict.json()).toMatchObject({
    reason: 'USER_PACKAGE_CONFLICT_REVISION',
  });
  await expect(errorAlert).toBeVisible();
  await expect(confirmUsage).toBeDisabled();
  const reload = waitForDetails();
  await errorAlert.getByRole('button').click();
  const reloaded = await reload;
  expect(reloaded.status()).toBe(200);
  const fresh: Sold = await reloaded.json();
  expect(fresh.revision).not.toBe(before.revision);
  await expect(target).toHaveValue('');
  await expect(current).toHaveText('0');
  await target.fill(exactBytes);
  await reason.fill(`  ${adjustmentReason}  `);
  await prepare.click();
  await expect(review).toContainText(exactBytes);

  const saved = waitForAdjustment();
  const refresh = waitForDetails();
  await confirmUsage.click();
  const adjustedResponse = await saved;
  expect(adjustedResponse.status()).toBe(200);
  expect(adjustedResponse.request().postDataJSON()).toMatchObject({
    reason: adjustmentReason,
    revision: fresh.revision,
    targetUsedBytes: exactBytes,
  });
  const adjusted: Sold = await adjustedResponse.json();
  expect(adjusted.package.usedBytes).toBe(exactBytes);
  expect(adjusted.package.disableReasons).toEqual(
    expect.arrayContaining([adminStop, exhausted]),
  );
  const refreshed = await refresh;
  expect(refreshed.status()).toBe(200);
  await expect(current).toHaveText(exactBytes);
  await expect(dialog.getByText('流量耗尽', { exact: true })).toBeVisible();

  // The independently disabled package can still have its usage reduced.
  await open.click();
  await target.fill('0');
  await reason.fill('FAKE restore monthly allowance');
  await prepare.click();
  const recovery = waitForAdjustment();
  await confirmUsage.click();
  const recoveredResponse = await recovery;
  expect(recoveredResponse.status()).toBe(200);
  const recovered: Sold = await recoveredResponse.json();
  expect(recovered.package.usedBytes ?? '0').toBe('0');
  expect(recovered.package.disableReasons).toEqual([adminStop]);
  await expect(current).toHaveText('0');
  await expect(dialog.getByText('人工停用', { exact: true })).toBeVisible();
  await expect(dialog.getByText('流量耗尽', { exact: true })).toHaveCount(0);
  expect(errors).toEqual([]);

  const view = await browser.newContext({ baseURL: runtime.masterTLSURL });
  try {
    const viewer = await view.newPage();
    const auth = await loginDNS(viewer, 'admin', 'm203-viewer');
    await viewer.goto(soldPage);
    await clickRowAction(viewer, id, 'detail');
    const details = viewer.getByRole('dialog');
    await expect(details.getByTestId('sold-package-used-bytes')).toHaveText(
      '0',
    );
    await expect(details.getByTestId('package-usage-open')).toHaveCount(0);
    const denied = await viewer.request.post(adjustPath, {
      data: {
        id,
        reason: 'FAKE unauthorized adjustment',
        revision: recovered.revision,
        targetUsedBytes: '1',
      },
      headers: { Authorization: `Bearer ${auth.access_token}` },
    });
    expect(denied.status()).toBe(403);
  } finally {
    await view.close();
  }
});
