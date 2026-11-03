import type { Page } from '@playwright/test';

import { readFile, writeFile } from 'node:fs/promises';
import process from 'node:process';

import { expect, test } from '@playwright/test';

import {
  m405Action,
  m405Close,
  m405Control,
  m405Data,
  m405Login,
  m405Row,
  m405Select,
  m405Visit,
} from './m4-monitor-helpers';

test.use({ screenshot: 'off', trace: 'off', video: 'off' });
const final = new URL('../.cache/review/M4-05-final/', import.meta.url);

async function rendered(page: Page) {
  await page.waitForLoadState('networkidle');
  await expect(page.locator('.bg-overlay-content:visible')).toHaveCount(0);
  await expect(page.locator('.ant-notification-notice:visible')).toHaveCount(0);
}

test('M4-05 final capture or retained-data read-only verification without monitor/DNS writes', async ({
  page,
}) => {
  test.setTimeout(120_000);
  await page.setViewportSize({ height: 1200, width: 1440 });
  const headers = await m405Login(page);
  const data = await m405Data();
  const capture = process.env.CDN_M405_REUSE_STAGE === 'capture';
  const result: Record<string, unknown> = {};
  for (const kind of [
    'points',
    'groups',
    'policies',
    'targets',
    'switch-logs',
    'settings',
  ]) {
    const response = await page.request.get(`/api/admin/v1/monitor-${kind}`, {
      headers,
      ...(kind === 'settings'
        ? {}
        : { params: { orderBy: 'id', pageSize: '100' } }),
    });
    expect(response.status()).toBe(200);
    const value = await response.json();
    // Heartbeat eligibility is time-dependent; persistent identity/configuration is not.
    if (kind === 'points')
      for (const row of value.items || []) delete row.valid;
    if (kind === 'groups')
      for (const row of value.items || []) delete row.validPoints;
    result[kind] = value;
    const visibleList = page.waitForResponse(
      (response) =>
        response.request().method() === 'GET' &&
        new URL(response.url()).pathname === `/api/admin/v1/monitor-${kind}`,
    );
    await m405Visit(page, kind);
    const loaded = await visibleList;
    expect(loaded.status()).toBe(200);
    await (kind === 'settings'
      ? expect(page.getByTestId('monitor-gate-state')).toBeVisible()
      : expect(
          page.getByTestId(
            `monitor-${kind === 'switch-logs' ? 'switchLogs' : kind}-grid`,
          ),
        ).toBeVisible());
    if (kind !== 'settings') {
      const displayed = (await loaded.json()) as { items: { id: string }[] };
      if (displayed.items[0])
        await expect(m405Row(page, displayed.items[0].id)).toBeVisible();
    }
    await rendered(page);
    if (capture)
      await page.screenshot({
        animations: 'disabled',
        fullPage: true,
        path: new URL(`ui-${kind}.png`, final).pathname,
      });
  }
  const currentTargets = result.targets as {
    items: { id: string; nodeId: string }[];
  };
  const target = currentTargets.items.find((row) => row.nodeId === data.nodeId);
  if (!target) throw new Error('M405 final primary target missing');
  await m405Visit(page, 'targets');
  await m405Action(page, target.id, 'monitor-state-inspect');
  await expect(page.getByTestId('monitor-state-detail')).toContainText(
    'DNS 阶段 / 回读',
  );
  await rendered(page);
  if (capture)
    await page.screenshot({
      animations: 'disabled',
      fullPage: true,
      path: new URL('ui-target-detail.png', final).pathname,
    });
  await m405Close(page);
  const bandwidth = await page.request.get(
    `/api/admin/v1/monitor-bandwidth/${data.nodeId}`,
    { headers },
  );
  expect(bandwidth.status()).toBe(200);
  result.bandwidth = await bandwidth.json();
  await m405Visit(page, 'bandwidth');
  await m405Select(
    page,
    'monitor-bandwidth-node',
    new RegExp(`\\(${data.nodeId}\\)$`),
  );
  await page.getByRole('button', { exact: true, name: /加\s*载/ }).click();
  await expect(page.getByTestId('monitor-bandwidth-state')).toBeVisible();
  await rendered(page);
  if (capture)
    await page.screenshot({
      animations: 'disabled',
      fullPage: true,
      path: new URL('ui-bandwidth.png', final).pathname,
    });
  const native = await m405Control(page.request, { operation: 'snapshot' });
  result.native = {
    creates: native.creates,
    deletes: native.deletes,
    records: native.records,
    runId: native.runId,
    updates: native.updates,
    writeAttempts: native.writeAttempts,
  };
  const probes = await m405Control(page.request, {
    operation: 'probe-snapshot',
  });
  result.probes = {
    httpRequests: probes.httpRequests,
    httpsRequests: probes.httpsRequests,
    rejectedRequests: probes.rejectedRequests,
    tcpConnections: probes.tcpConnections,
  };
  const path = new URL('ui-final-checkpoint.json', final);
  if (capture) await writeFile(path, JSON.stringify(result, null, 2));
  else expect(result).toEqual(JSON.parse(await readFile(path, 'utf8')));
});
