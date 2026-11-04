import type { Page } from '@playwright/test';

import { readFile, writeFile } from 'node:fs/promises';
import { join } from 'node:path';
import process from 'node:process';

import { expect, test } from '@playwright/test';

import {
  m406Action,
  m406Body,
  m406Checkpoint,
  m406Close,
  m406Input,
  m406Login,
  m406Picture,
  m406Response,
  m406Seed,
  m406Visit,
} from './m4-l2-helpers';
import { m406Final } from './m4-l2-paths';

test.use({ screenshot: 'off', trace: 'off', video: 'off' });
function pick(value: Record<string, any>, keys: string[]) {
  return Object.fromEntries(keys.map((key) => [key, value[key] ?? null]));
}
function byId(a: { id: string }, b: { id: string }) {
  const left = BigInt(a.id);
  const right = BigInt(b.id);
  if (left < right) return -1;
  if (left > right) return 1;
  return 0;
}
async function facts(page: Page) {
  const headers = await m406Login(page);
  const checkpoint = await m406Checkpoint();
  for (const key of [
    'readStatesPassed',
    'metadataPassed',
    'routingPassed',
    'referencesPassed',
    'deletePassed',
    'staleConfigPassed',
    'staleMembersPassed',
    'permissionsPassed',
  ])
    expect(checkpoint[key], `M406 primary checkpoint ${key}`).toBe(true);
  const seed = await m406Seed();
  const read = async (path: string) =>
    m406Body(await page.request.get(`/api/admin/v1/${path}`, { headers }));
  const [configuration, condition, line, local, overseas, ...nodes] =
    await Promise.all([
      read(`l2-configs/${checkpoint.config.id}/configuration`),
      read(`l2-conditions/${checkpoint.condition.id}`),
      read(`line-groups/${checkpoint.line.id}`),
      read(`areas/${seed.areas.local}`),
      read(`areas/${seed.areas.overseas}`),
      ...Object.values(seed.nodes).map((id) => read(`nodes/${id}`)),
    ]);
  const configKeys = [
    'id',
    'name',
    'areaId',
    'mode',
    'loadMethod',
    'revision',
    'memberCount',
    'lineGroupCount',
  ];
  const conditionKeys = [
    'id',
    'name',
    'builtin',
    'expressionJson',
    'revision',
    'memberCount',
  ];
  const value = {
    areas: [local, overseas]
      .map((row) =>
        pick(row, [
          'id',
          'name',
          'enabled',
          'isOverseas',
          'l2ProbePort',
          'sort',
          'revision',
        ]),
      )
      .sort(byId),
    candidates: configuration.candidates.map((row: Record<string, any>) =>
      pick(row, ['nodeId', 'nodeName', 'mainIp', 'areaId', 'available']),
    ),
    condition: pick(condition, conditionKeys),
    conditions: configuration.conditions
      .map((row: Record<string, any>) => pick(row, conditionKeys))
      .sort(byId),
    config: pick(configuration.config, configKeys),
    line: pick(line, [
      'id',
      'name',
      'areaId',
      'l2ConfigId',
      'resolveLabel',
      'sort',
      'remark',
      'revision',
      'validationStatus',
      'rootDomainCount',
      'memberStats',
    ]),
    members: configuration.members
      .map((row: Record<string, any>) =>
        pick(row, [
          'id',
          'configuration',
          'mainIp',
          'nodeName',
          'available',
          'revision',
        ]),
      )
      .sort(byId),
    nodes: nodes
      .map((row) => ({
        ...pick(row, [
          'id',
          'name',
          'areaId',
          'mainIp',
          'type',
          'status',
          'labels',
          'revision',
        ]),
        additionalIps: (row.additionalIps || [])
          .map((ip: Record<string, any>) =>
            pick(ip, [
              'id',
              'nodeId',
              'ip',
              'enabled',
              'sort',
              'remark',
              'revision',
            ]),
          )
          .sort(byId),
      }))
      .sort(byId),
    schema: 1,
  };
  expect(value.config.id).toBe(checkpoint.config.id);
  expect(value.members).toHaveLength(4);
  expect(value.condition.expressionJson).toBe(
    checkpoint.condition.expressionJson,
  );
  expect(value.line.areaId).toBe(seed.areas.overseas);
  expect(value.line.l2ConfigId).toBe(checkpoint.config.id);
  const l1 = value.nodes.find((row) => row.id === seed.nodes.l1);
  expect(l1?.labels).toEqual(['Asia', 'Case', 'case', 'ssd']);
  return { checkpoint, headers, value };
}

test('M4-06 retained dataset capture/verify uses only reads and refreshes eight safe final views', async ({
  browser,
  page,
}) => {
  test.setTimeout(180_000);
  const stage = process.env.CDN_M406_REUSE_STAGE;
  if (stage !== 'capture' && stage !== 'verify')
    throw new Error('M406 reuse stage must be capture or verify');
  const writes: string[] = [];
  const errors: string[] = [];
  page.on('request', (request) => {
    const path = new URL(request.url()).pathname;
    if (
      /^\/api\/admin\/v1\/(?:l2-configs|l2-conditions|areas|nodes|line-groups)(?:\/|$)/.test(
        path,
      ) &&
      request.method() !== 'GET'
    )
      writes.push(`${request.method()} ${path}`);
  });
  page.on('pageerror', (error) => errors.push(error.name));
  page.on('console', (message) => {
    if (message.text().includes('Failed to resolve component'))
      errors.push('component-resolution');
  });
  const { checkpoint, value } = await facts(page);
  const snapshot = join(m406Final, 'ui-readonly-facts.json');
  if (stage === 'capture') {
    // Resume a read-only capture without ever replacing an existing baseline.
    let existing: string | undefined;
    try {
      existing = await readFile(snapshot, 'utf8');
    } catch (error) {
      if ((error as NodeJS.ErrnoException).code !== 'ENOENT') throw error;
    }
    if (existing) expect(value).toEqual(JSON.parse(existing));
    else
      await writeFile(snapshot, `${JSON.stringify(value, null, 2)}\n`, {
        flag: 'wx',
        mode: 0o600,
      });
  } else {
    const captured = JSON.parse(await readFile(snapshot, 'utf8'));
    expect(value).toEqual(captured);
  }
  await m406Visit(page);
  await expect(page.getByTestId('l2-configs-grid')).toContainText(
    'FAKE_M406_ROUTING',
  );
  await m406Picture(page, 'final-01-configurations');
  await m406Action(page, 'configs', checkpoint.config.id, 'l2-config-members');
  await expect(
    page.getByTestId('l2-members').locator('tr[data-row-key]'),
  ).toHaveCount(4);
  await m406Picture(page, 'final-02-full-members');
  await m406Close(page);
  await m406Visit(page, 'conditions');
  await m406Action(
    page,
    'conditions',
    checkpoint.condition.id,
    'l2-condition-view',
  );
  await expect(page.getByTestId('l2-builder-node')).toHaveCount(5);
  await m406Picture(page, 'final-03-nested-condition');
  await m406Close(page);
  const builtin = value.conditions.find(
    (row: Record<string, any>) => row.builtin,
  );
  await m406Action(page, 'conditions', builtin.id, 'l2-condition-view');
  await expect(page.getByTestId('l2-builtin-readonly')).toBeVisible();
  await m406Picture(page, 'final-04-builtin-readonly');
  await m406Close(page);
  await m406Visit(page);
  const grid = page.getByTestId('l2-configs-grid');
  await expect(grid).toContainText('FAKE_M406_ROUTING');
  const search = grid.getByRole('textbox', { exact: true, name: '名称' });
  await search.fill('FAKE_M406_NO_MATCH_FINAL');
  const filtered = page.waitForResponse((response) => {
    const url = new URL(response.url());
    return (
      url.pathname === '/api/admin/v1/l2-configs' &&
      response.request().method() === 'GET' &&
      (url.searchParams.get('query') || '').includes('FAKE_M406_NO_MATCH_FINAL')
    );
  });
  await grid.getByRole('button', { name: /查\s*询/ }).click();
  const filteredResponse = await filtered;
  expect(
    JSON.parse(
      new URL(filteredResponse.url()).searchParams.get('query') || '{}',
    ),
  ).toEqual({ name__contains: 'FAKE_M406_NO_MATCH_FINAL' });
  const filteredData = await filteredResponse.json();
  expect(filteredData.items).toEqual([]);
  await expect(
    grid.locator('.vxe-table--main-wrapper .vxe-body--row'),
  ).toHaveCount(0);
  await m406Picture(page, 'final-05-filtered-empty');
  await search.fill('');
  const restored = m406Response(page, '/api/admin/v1/l2-configs', 'GET');
  await grid.getByRole('button', { name: /查\s*询/ }).click();
  const restoredResponse = await restored;
  expect(restoredResponse.status()).toBe(200);
  await expect(grid).toContainText('FAKE_M406_ROUTING');
  await page.goto('/admin/#/cdn/nodes');
  await expect(page.getByTestId('nodes-grid')).toContainText('Case');
  await m406Picture(page, 'final-06-node-labels');
  await page.goto('/admin/#/cdn/line-groups');
  const lineRow = page
    .getByTestId('lines-grid')
    .locator(`.vxe-body--row[rowid="${checkpoint.line.id}"]`);
  await lineRow.getByTestId('lines-edit').filter({ visible: true }).click();
  await expect(
    page.locator('.ant-select[data-testid="line-l2"]'),
  ).toContainText('FAKE_M406_ROUTING');
  await m406Picture(page, 'final-07-cross-area-line');
  await m406Close(page);
  const context = await browser.newContext({
    baseURL: 'https://localhost:7852/',
    proxy: {
      bypass: 'localhost,127.0.0.1,[::1]',
      server: 'http://127.0.0.1:9',
    },
    viewport: { height: 1100, width: 1600 },
  });
  const viewer = await context.newPage();
  try {
    await m406Login(viewer, 'm406-viewer');
    await m406Visit(viewer);
    await m406Action(
      viewer,
      'configs',
      checkpoint.config.id,
      'l2-config-members',
    );
    await expect(m406Input(viewer, 'l2-weight').first()).toBeDisabled();
    await expect(viewer.getByTestId('l2-add')).toHaveCount(0);
    await m406Picture(viewer, 'final-08-viewer-members');
  } finally {
    await context.close();
  }
  expect(writes).toEqual([]);
  expect(errors).toEqual([]);
  await writeFile(
    join(m406Final, `ui-reuse-${stage}.json`),
    `${JSON.stringify({ businessWrites: 0, conditionId: checkpoint.condition.id, configId: checkpoint.config.id, lineId: checkpoint.line.id, matched: true, schema: 1, screenshots: 8, stage }, null, 2)}\n`,
    { mode: 0o600 },
  );
});
