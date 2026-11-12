import type { Page } from '@playwright/test';

import { execFile } from 'node:child_process';
import { mkdir, readFile } from 'node:fs/promises';
import { dirname } from 'node:path';
import process from 'node:process';
import { promisify } from 'node:util';

import { expect } from '@playwright/test';

import {
  readBrowserDependency,
  scopedMonitorTest as test,
} from './browser-dependencies';
import { login } from './m2-helpers';

const execute = promisify(execFile);
const admin = '/api/admin/v1';
const user = '/api/user/v1';
const adminMonitor = '/admin/#/cdn/package-monitor';
const adminUsage = '/admin/#/cdn/package-usage';
const userUsage = '/packages/usage';

type Package = { id: string; name: string };
type Point = { bodyBytesOut?: string; bytesOut?: string; startAt: string };
type UsageFixture = {
  buyer: string;
  history: Point[];
  l2Node: { ip: string; name: string };
  outsider: string;
  partialNode: { ip: string; name: string };
  partialPackage: Package;
  zeroPackage: Package;
};
type History = { bucketSeconds: number; points?: Point[] };

async function usageBrowserRuntime() {
  const runtime = await readBrowserDependency('scoped-monitor');
  if (!runtime.usageDependencies || !runtime.repository) {
    throw new Error('Missing owned package usage runtime');
  }
  return {
    dependencies: runtime.usageDependencies,
    repository: runtime.repository,
    runtime,
  };
}

async function runUsageFixture(
  repository: string,
  dependencies: string,
  path: string,
  mode: '' | 'refresh' = '',
) {
  try {
    await execute(
      'go',
      [
        '-C',
        'backend',
        'test',
        '-tags=integration',
        '-count=1',
        '-run',
        '^TestM509SeedBrowserPackageUsage$',
        './app/admin/service/internal/server',
      ],
      {
        cwd: repository,
        env: {
          ...process.env,
          CDN_M509_USAGE_DEPENDENCIES: dependencies,
          CDN_M509_USAGE_FIXTURE_JSON: path,
          CDN_M509_USAGE_FIXTURE_MODE: mode,
        },
        maxBuffer: 1024 * 1024,
      },
    );
  } catch (error_) {
    const error = error_ as { code?: number | string };
    throw new Error(
      `Isolated package usage fixture failed (${error.code ?? 'unknown status'})`,
    );
  }
}

function packageAPI(portal: string, id: string, endpoint: 'monitor' | 'usage') {
  return `${portal}/user-packages/${id}/${endpoint}`;
}

function waitFor(page: Page, path: string) {
  return page.waitForResponse(
    (response) =>
      response.request().method() === 'GET' &&
      new URL(response.url()).pathname === path,
  );
}

async function openPackage(page: Page, grid: string, id: string) {
  await page.locator(`[data-testid="${grid}-open-${id}"]:visible`).click();
}

async function select(page: Page, testId: string, name: string) {
  await page.getByTestId(testId).click();
  await page
    .locator('.ant-select-dropdown:visible')
    .getByText(name, { exact: true })
    .click();
}

async function close(page: Page) {
  const drawer = page.getByRole('dialog');
  await drawer.getByRole('button', { name: /^关\s*闭$/ }).click();
  await expect(drawer).toBeHidden();
}

function normalized(points: Point[]) {
  return points
    .map((point) => ({
      bodyBytesOut: point.bodyBytesOut ?? '0',
      bytesOut: point.bytesOut ?? '0',
      startAt: new Date(point.startAt).toISOString(),
    }))
    .sort((left, right) => right.startAt.localeCompare(left.startAt));
}

async function assertHistory(page: Page, testId: string, points: Point[]) {
  const table = page.getByTestId(testId);
  await expect(table).toBeVisible();
  for (const point of points) {
    const row = table.locator('tr').filter({
      has: page.locator(`time[datetime="${point.startAt}"]`),
    });
    await expect(row).toHaveCount(1);
    const cells = row.locator('td');
    await expect(cells.nth(2)).toHaveText(point.bytesOut ?? '0');
    await expect(cells.nth(3)).toHaveText(point.bodyBytesOut ?? '0');
  }
}

function wallTime(instant: number, timeZone: string) {
  return new Intl.DateTimeFormat('sv-SE', {
    day: '2-digit',
    hour: '2-digit',
    hourCycle: 'h23',
    minute: '2-digit',
    month: '2-digit',
    second: '2-digit',
    timeZone,
    year: 'numeric',
  }).format(instant);
}

// M5-09 / U-082 and U-083, R-USE-01, R-STAT-09, §6.4 and §6.6. Synthetic data is
// ingested into the fixture services; browser routing only exercises load failures.
test('M5-09 package monitor and usage preserve zero and owner scope', async ({
  browser,
}, testInfo) => {
  test.setTimeout(240_000);
  const { dependencies, repository, runtime } = await usageBrowserRuntime();
  const adminContext = await browser.newContext({
    baseURL: runtime.masterTLSURL,
  });
  const buyerContext = await browser.newContext({
    baseURL: runtime.masterTLSURL,
  });
  const outsiderContext = await browser.newContext({
    baseURL: runtime.masterTLSURL,
  });
  try {
    const page = await adminContext.newPage();
    const errors: string[] = [];
    page.on('pageerror', (error) => errors.push(error.name));
    const operator = await login(
      page,
      'admin',
      'admin',
      undefined,
      200,
      runtime,
    );
    const adminHeaders = { Authorization: `Bearer ${operator.access_token}` };
    for (const operation of [
      'license-runtime/check',
      'permissions/sync:perms',
    ]) {
      const response = await page.request.post(`${admin}/${operation}`, {
        data: {},
        headers: adminHeaders,
      });
      expect(response.status()).toBe(200);
    }
    await page.goto('/admin/#/permission/menus');
    await page.getByRole('button', { exact: true, name: '同步菜单' }).click();
    const menuSync = page.waitForResponse(
      (response) =>
        response.request().method() === 'POST' &&
        new URL(response.url()).pathname === `${admin}/menus/sync`,
    );
    await page
      .locator('.ant-popover:visible')
      .getByRole('button', { name: /确\s*定/ })
      .click();
    const menuSyncResponse = await menuSync;
    expect(menuSyncResponse.status()).toBe(200);

    const path = testInfo.outputPath('usage-fixture.json');
    await mkdir(dirname(path), { mode: 0o700, recursive: true });
    await runUsageFixture(repository, dependencies, path);
    const fixture: UsageFixture = JSON.parse(await readFile(path, 'utf8'));
    expect(fixture.history).toHaveLength(2);
    expect(fixture.zeroPackage.id).toMatch(/^[1-9]\d*$/);
    expect(fixture.partialPackage.id).toMatch(/^[1-9]\d*$/);
    const refresh = () =>
      runUsageFixture(repository, dependencies, path, 'refresh');
    const full = fixture.zeroPackage.id;
    const partial = fixture.partialPackage.id;
    const fullPath = packageAPI(admin, full, 'monitor');
    const partialPath = packageAPI(admin, partial, 'monitor');
    const matchFull = (url: URL) => url.pathname === fullPath;
    await page.route(matchFull, (route) => route.abort('failed'), { times: 1 });
    await page.goto('/admin/#/cdn/user-packages');
    await page.getByRole('menuitem', { exact: true, name: '套餐监控' }).click();
    await expect(page).toHaveURL(
      new URL(adminMonitor, runtime.masterTLSURL).href,
    );
    await openPackage(page, 'package-monitor-grid', full);
    const loadError = page.getByTestId('package-monitor-error');
    await expect(loadError).toBeVisible();
    let release = () => {};
    const hold = new Promise<void>((resolve) => {
      release = resolve;
    });
    await page.route(
      matchFull,
      async (route) => {
        await hold;
        await route.continue();
      },
      { times: 1 },
    );
    const complete = waitFor(page, fullPath);
    try {
      await loadError.getByRole('button').click();
      await expect(page.getByTestId('package-monitor-loading')).toBeVisible();
      await refresh();
    } finally {
      release();
    }
    const completeResponse = await complete;
    expect(completeResponse.status()).toBe(200);
    const completeBody = await completeResponse.json();
    expect(completeBody.summary).toMatchObject({
      bandwidthBps: 0,
      connections: '0',
    });
    expect(completeBody.nodes).toHaveLength(2);
    expect(completeBody.nodes).not.toContainEqual(
      expect.objectContaining(fixture.l2Node),
    );
    await expect(page.getByTestId('package-monitor-connections')).toHaveText(
      '0',
    );
    await expect(page.getByTestId('package-monitor-bandwidth')).toHaveText('0');
    const nodeTable = page.getByTestId('package-monitor-nodes');
    await expect(nodeTable).toContainText(fixture.partialNode.name);
    await expect(nodeTable).not.toContainText(fixture.l2Node.name);
    await expect(nodeTable).not.toContainText(fixture.l2Node.ip);
    await close(page);

    const incomplete = waitFor(page, partialPath);
    await openPackage(page, 'package-monitor-grid', partial);
    const partialResponse = await incomplete;
    expect(partialResponse.status()).toBe(200);
    const partialBody = await partialResponse.json();
    expect(partialBody.summary.bandwidthBps).toBeUndefined();
    expect(partialBody.summary.connections).toBeUndefined();
    await expect(page.getByTestId('package-monitor-connections')).toHaveText(
      '暂无数据',
    );
    await expect(page.getByTestId('package-monitor-bandwidth')).toHaveText(
      '暂无数据',
    );
    await expect(nodeTable).toContainText(fixture.partialNode.name);
    await expect(nodeTable).toContainText(fixture.partialNode.ip);
    await close(page);

    await page.getByRole('menuitem', { exact: true, name: '用量查询' }).click();
    await expect(page).toHaveURL(
      new URL(adminUsage, runtime.masterTLSURL).href,
    );
    await openPackage(page, 'package-usage-grid', full);
    await select(page, 'package-usage-preset', '近 7 天');
    const adminPath = packageAPI(admin, full, 'usage');
    await page.route(
      (url) => url.pathname === adminPath,
      (route) => route.abort('failed'),
      { times: 1 },
    );
    await page.getByTestId('package-usage-search').click();
    const historyError = page.getByTestId('package-usage-error');
    await expect(historyError).toBeVisible();
    const historical = waitFor(page, adminPath);
    await historyError.getByRole('button').click();
    const adminHistory = await historical;
    expect(adminHistory.status()).toBe(200);
    const adminResult: History = await adminHistory.json();
    expect(adminResult.bucketSeconds).toBe(60);
    expect(normalized(adminResult.points ?? [])).toEqual(
      normalized(fixture.history),
    );
    await assertHistory(page, 'package-usage-table', adminResult.points ?? []);

    const activeAdminHeaders = {
      Authorization:
        (await adminHistory.request().headerValue('authorization')) ?? '',
    };
    const zone = await page.request.get(`${admin}/package-usage/time-zone`, {
      headers: activeAdminHeaders,
    });
    expect(zone.status()).toBe(200);
    const { timeZone } = await zone.json();
    const earliest = Math.min(
      ...fixture.history.map((point) => Date.parse(point.startAt)),
    );
    const emptyStart = earliest - 2 * 3_600_000;
    const emptyEnd = earliest - 3_600_000;
    await select(page, 'package-usage-preset', '自定义');
    const inputs = page.getByRole('dialog').locator('.ant-picker-range input');
    await inputs.nth(0).click();
    await inputs.nth(0).fill(wallTime(emptyStart, timeZone));
    await inputs.nth(0).press('Enter');
    await inputs.nth(1).click();
    await inputs.nth(1).fill(wallTime(emptyEnd, timeZone));
    await inputs.nth(1).press('Enter');
    const empty = waitFor(page, adminPath);
    await page.getByTestId('package-usage-search').click();
    const emptyResponse = await empty;
    expect(emptyResponse.status()).toBe(200);
    const emptyQuery = new URL(emptyResponse.url()).searchParams;
    expect(Date.parse(emptyQuery.get('startAt') ?? '')).toBe(emptyStart);
    expect(Date.parse(emptyQuery.get('endAt') ?? '')).toBe(emptyEnd);
    const emptyBody = await emptyResponse.json();
    expect(emptyBody.points ?? []).toEqual([]);
    await expect(page.getByTestId('package-usage-empty')).toBeVisible();

    const buyerPage = await buyerContext.newPage();
    buyerPage.on('pageerror', (error) => errors.push(error.name));
    await login(buyerPage, 'user', fixture.buyer, undefined, 200, runtime);
    await buyerPage.getByTestId('nav-package-usage').click();
    await expect(buyerPage).toHaveURL(
      new URL(userUsage, runtime.masterTLSURL).href,
    );
    await expect(
      buyerPage.getByTestId('my-package-usage-select'),
    ).toBeVisible();
    await refresh();
    const myMonitor = waitFor(buyerPage, packageAPI(user, full, 'monitor'));
    await select(
      buyerPage,
      'my-package-usage-select',
      `${fixture.zeroPackage.name} (#${full})`,
    );
    const monitor = await myMonitor;
    expect(monitor.status()).toBe(200);
    const publicSummary = await monitor.json();
    expect(publicSummary).toMatchObject({ bandwidthBps: 0, connections: '0' });
    const topologyKeys = ['ip', 'nodeCount', 'nodeIds', 'nodes', 'topology'];
    expect(topologyKeys.some((key) => Object.hasOwn(publicSummary, key))).toBe(
      false,
    );
    const buyerMonitor = buyerPage.getByTestId('my-package-monitor');
    await expect(buyerMonitor).toBeVisible();
    await expect(buyerMonitor).not.toContainText(fixture.partialNode.ip);
    await expect(buyerMonitor).not.toContainText(fixture.l2Node.ip);
    await expect(
      buyerPage.getByTestId('my-package-monitor-connections'),
    ).toHaveText('0');
    await expect(
      buyerPage.getByTestId('my-package-monitor-bandwidth'),
    ).toHaveText('0');
    await select(buyerPage, 'my-package-usage-preset', '近 7 天');
    const ownHistory = waitFor(buyerPage, packageAPI(user, full, 'usage'));
    await buyerPage.getByTestId('my-package-usage-search').click();
    const buyerHistory = await ownHistory;
    expect(buyerHistory.status()).toBe(200);
    const ownResult: History = await buyerHistory.json();
    expect(normalized(ownResult.points ?? [])).toEqual(
      normalized(fixture.history),
    );
    await assertHistory(
      buyerPage,
      'my-package-history-table',
      ownResult.points ?? [],
    );
    const ownHeaders = {
      Authorization:
        (await buyerHistory.request().headerValue('authorization')) ?? '',
    };
    const range = new URL(buyerHistory.url()).searchParams;
    expect(Date.parse(range.get('endAt') ?? '')).toBeGreaterThan(
      Date.parse(range.get('startAt') ?? ''),
    );
    const wrongPortal = await buyerPage.request.get(fullPath, {
      headers: ownHeaders,
    });
    expect(wrongPortal.status()).toBe(401);

    const outsiderPage = await outsiderContext.newPage();
    const outsider = await login(
      outsiderPage,
      'user',
      fixture.outsider,
      undefined,
      200,
      runtime,
    );
    const outsiderHeaders = {
      Authorization: `Bearer ${outsider.access_token}`,
    };
    for (const endpoint of ['monitor', 'usage'] as const) {
      const denied = await outsiderPage.request.get(
        packageAPI(user, full, endpoint),
        {
          headers: outsiderHeaders,
          params: endpoint === 'usage' ? Object.fromEntries(range) : undefined,
        },
      );
      expect(denied.status()).toBe(404);
    }
    expect(errors).toEqual([]);
  } finally {
    await outsiderContext.close();
    await buyerContext.close();
    await adminContext.close();
  }
});
