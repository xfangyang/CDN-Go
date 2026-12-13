import { readFile } from 'node:fs/promises';
import process from 'node:process';

import { expect } from '@playwright/test';

import {
  loginScopedMonitor as login,
  readBrowserDependency,
  scopedMonitorTest as test,
} from './browser-dependencies';

test.use({
  screenshot: 'off',
  trace: 'off',
  video: 'off',
});
const endpoint = '/api/admin/v1/node-monitor';
async function fixture() {
  const runtime = await readBrowserDependency('scoped-monitor');
  if (!runtime.monitorManifest)
    throw new Error('Missing current monitor manifest');
  return JSON.parse(await readFile(runtime.monitorManifest, 'utf8'));
}
// Pages show and read wall time in the deployment zone (M0-04 / 6.2(7)),
// never the browser's or the test host's zone.
function localTime(raw: string) {
  return new Intl.DateTimeFormat('sv-SE', {
    day: '2-digit',
    hour: '2-digit',
    hourCycle: 'h23',
    minute: '2-digit',
    month: '2-digit',
    second: '2-digit',
    timeZone: process.env.VITE_GLOB_TIME_ZONE || 'Asia/Shanghai',
    year: 'numeric',
  }).format(new Date(raw));
}
test('M3-11 R-STAT-01/03/07/09 actual ES range, latest revisions and browser chart', async ({
  page,
}, testInfo) => {
  const pageErrors: string[] = [];
  page.on('pageerror', (e) => pageErrors.push(e.name));
  const session = await login(page, 'admin', 'admin');
  const headers = { Authorization: `Bearer ${session.access_token}` };
  for (const path of [
    '/api/admin/v1/license-runtime/check',
    '/api/admin/v1/permissions/sync:perms',
  ]) {
    const result = await page.request.post(path, { data: {}, headers });
    expect(result.status()).toBe(200);
  }
  const f = await fixture();
  const response = await page.request.get(endpoint, {
    headers,
    params: {
      query: JSON.stringify({ end: f.End, id: f.nodeId, start: f.Start }),
    },
  });
  expect(response.status()).toBe(200);
  const data = await response.json();
  expect(data.items).toHaveLength(1);
  expect(data.items[0].businessBytesOut).toBe('3600');
  expect(data.items[0].businessPeakBps).toBe(400);
  expect(data.items[0].networkSentPeakBps).toBe(800);
  expect(data.items[0].latest.cpuPercent).toBe(15);
  expect(data.items[0].online).toBe(false);
  await page.goto('/admin/#/cdn/node-monitor');
  await expect(page.getByTestId('monitor-grid')).toBeVisible();
  await page.getByText('近 5 分钟', { exact: true }).click();
  await page
    .locator('.ant-select-dropdown:visible')
    .getByText('自定义范围', { exact: true })
    .click();
  const inputs = page.locator('.ant-picker-range input');
  await inputs.nth(0).click();
  await inputs.nth(0).fill(localTime(f.Start));
  await inputs.nth(0).press('Tab');
  await inputs.nth(1).click();
  await inputs.nth(1).fill(localTime(f.End));
  await inputs.nth(1).press('Enter');
  const queried = page.waitForResponse(
    (r) =>
      new URL(r.url()).pathname === endpoint &&
      (new URL(r.url()).searchParams.get('query') ?? '').includes('start__eq'),
  );
  await page.getByRole('button', { name: /查\s*询/ }).click();
  const selected = await queried;
  expect(selected.status()).toBe(200);
  const selectedData = await selected.json();
  expect(Date.parse(selectedData.start)).toBe(Date.parse(f.Start));
  const row = page
    .locator('.vxe-table--main-wrapper .vxe-body--row')
    .filter({ hasText: 'TEST ONLY M311 0' })
    .first();
  await expect(row).toContainText(localTime(data.items[0].latest.sampledAt));
  await page
    .locator(`.vxe-table--fixed-right-wrapper [rowid="${f.nodeId}"]`)
    .getByRole('button', { name: '指标趋势' })
    .click();
  await expect(page.getByTestId('monitor-chart')).toBeVisible();
  await expect(
    page
      .getByRole('dialog')
      .getByText(data.items[0].latest.sampledAt, { exact: true })
      .first(),
  ).toBeVisible();
  await expect(
    page.getByTestId('monitor-chart').locator('canvas'),
  ).toBeVisible();
  await expect(page.getByRole('dialog')).toContainText('0.0008');
  await page.getByLabel('监控指标', { exact: true }).click();
  await page
    .locator('.ant-select-dropdown:visible')
    .getByText('已用内存', { exact: true })
    .click();
  await expect(page.getByTestId('monitor-chart-empty')).toBeVisible();
  await page.getByLabel('监控指标', { exact: true }).click();
  await page
    .locator('.ant-select-dropdown:visible')
    .getByText('CPU 最新值', { exact: true })
    .click();
  await expect(
    page.getByTestId('monitor-chart').locator('canvas'),
  ).toBeVisible();
  await page.getByLabel('监控指标', { exact: true }).click();
  await page
    .locator('.ant-select-dropdown:visible')
    .getByText('业务发送带宽', { exact: true })
    .click();
  await expect(
    page.getByTestId('monitor-chart').locator('canvas'),
  ).toBeVisible();
  await expect(page.locator('.ant-select-dropdown:visible')).toHaveCount(0);
  await page.getByTestId('monitor-chart').scrollIntoViewIfNeeded();
  expect(pageErrors).toEqual([]);
  await page
    .getByRole('dialog')
    .screenshot({ path: testInfo.outputPath('monitor-chart.png') });
});
test('M3-11 loading, empty and timeout retry never become zero curves', async ({
  page,
}) => {
  await login(page, 'admin', 'admin');
  const loaded = page.waitForResponse(
    (r) => new URL(r.url()).pathname === endpoint,
  );
  await page.goto('/admin/#/cdn/node-monitor');
  const initial = await loaded;
  expect(initial.status(), `${initial.url()} ${await initial.text()}`).toBe(
    200,
  );
  const row = page
    .locator('.vxe-table--main-wrapper .vxe-body--row')
    .filter({ hasText: 'TEST ONLY M311 1' })
    .first();
  await expect(row).toBeVisible();
  let release = () => {};
  const hold = new Promise<void>((resolve) => {
    release = resolve;
  });
  await page.route(
    `**${endpoint}/9311002/metrics**`,
    async (route) => {
      await hold;
      await route.continue();
    },
    { times: 1 },
  );
  await page
    .locator('.vxe-table--fixed-right-wrapper [rowid="9311002"]')
    .getByRole('button', { name: '指标趋势' })
    .click();
  await expect(page.getByText('正在读取指标…', { exact: true })).toBeVisible();
  release();
  await expect(page.getByTestId('monitor-chart-empty')).toBeVisible();
  await page.route(`**${endpoint}/9311002/metrics**`, (route) =>
    route.abort('timedout'),
  );
  await page
    .locator('[role="dialog"]:visible')
    .getByRole('button', { name: /重\s*试/ })
    .click();
  await expect(page.getByTestId('monitor-detail-error')).toBeVisible();
  await expect(page.getByTestId('monitor-chart')).toHaveCount(0);
  await page.unroute(`**${endpoint}/9311002/metrics**`);
  await page
    .locator('[role="dialog"]:visible')
    .getByRole('button', { name: /重\s*试/ })
    .click();
  await expect(page.getByTestId('monitor-chart-empty')).toBeVisible();
  await expect(page.getByTestId('monitor-detail-error')).toHaveCount(0);
});
for (const [username, portal, status] of [
  ['m203-viewer', 'admin', 200],
  ['m203-operator', 'admin', 200],
  ['m203-finance', 'admin', 403],
  ['m201-customer', 'user', 401],
] as const) {
  test(`M3-11 role isolation ${username}`, async ({ page }) => {
    const session = await login(page, portal, username);
    const headers = { Authorization: `Bearer ${session.access_token}` };
    for (const path of [endpoint, `${endpoint}/9311001/metrics`]) {
      const r = await page.request.get(path, { headers });
      expect(r.status()).toBe(status);
      if (status !== 200) {
        const raw = await r.text();
        expect(raw).not.toContain('192.0.2.111');
        expect(raw).not.toContain('TEST ONLY M311');
      }
    }
    if (status === 200) {
      await page.goto('/admin/#/cdn/node-monitor');
      await expect(page.getByTestId('monitor-grid')).toBeVisible();
    }
    if (portal === 'user') {
      const r = await page.request.get('/api/user/v1/overview', { headers });
      expect(r.status()).toBe(200);
      const raw = await r.text();
      for (const key of [
        'mainIp',
        'nodeCount',
        'networkSentPeakBps',
        '192.0.2.111',
      ])
        expect(raw).not.toContain(key);
      await expect(page.locator('a[href*="node-monitor"]')).toHaveCount(0);
    }
  });
}
