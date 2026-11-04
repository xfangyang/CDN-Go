import type { Page } from '@playwright/test';

import { expect, test } from '@playwright/test';

import {
  m406Action,
  m406Body,
  m406Checkpoint,
  m406Close,
  m406Confirm,
  m406Input,
  m406Login,
  m406Picture,
  m406Remember,
  m406Response,
  m406Row,
  m406Save,
  m406Seed,
  m406Select,
  m406Visit,
} from './m4-l2-helpers';

// Credentials exist only in private runtime metadata. Never capture login or traces.
test.use({ screenshot: 'off', trace: 'off', video: 'off' });
test.describe.configure({ mode: 'serial' });
const browserErrors: string[] = [];
test.beforeEach(({ page }) => {
  browserErrors.length = 0;
  page.on('pageerror', (error) => browserErrors.push(error.name));
  page.on('console', (message) => {
    if (message.text().includes('Failed to resolve component'))
      browserErrors.push('component-resolution');
  });
});
test.afterEach(() => {
  expect(browserErrors).toEqual([]);
});
const configs = '/api/admin/v1/l2-configs';
const conditions = '/api/admin/v1/l2-conditions';
function responseStatus(response: { status: () => number }) {
  return response.status();
}
async function candidate(page: Page, id: string) {
  await page
    .getByTestId('l2-candidates')
    .locator(`tr[data-row-key="${id}"]`)
    .getByRole('checkbox')
    .check();
}
async function addLabel(page: Page, testId: string, label: string, index = 0) {
  const input = page
    .locator(`.ant-select[data-testid="${testId}"] input`)
    .filter({ visible: true })
    .nth(index);
  await input.fill(label);
  await input.press('Enter');
  await input.press('Tab');
}

test('M4-06 real empty/loading/error retry and immutable built in overseas condition', async ({
  page,
}) => {
  test.setTimeout(120_000);
  const headers = await m406Login(page);
  const checkpoint = await m406Checkpoint();
  if (!checkpoint.menusSynced) {
    expect(
      responseStatus(
        await page.request.post('/api/admin/v1/permissions/sync:perms', {
          data: {},
          headers,
        }),
      ),
    ).toBe(200);
    await page.goto('/admin/#/permission/menus');
    await page.getByRole('button', { exact: true, name: '同步菜单' }).click();
    const pending = m406Response(page, '/api/admin/v1/menus/sync', 'POST');
    await m406Confirm(page);
    expect(responseStatus(await pending)).toBe(200);
    await m406Remember('menusSynced', true);
  }
  let release = () => {};
  const gate = new Promise<void>((resolve) => {
    release = resolve;
  });
  const pattern = '**/api/admin/v1/l2-configs?*';
  let intercepted = false;
  await page.route(pattern, async (route) => {
    intercepted = true;
    await gate;
    await route.continue();
  });
  await m406Visit(page);
  await expect.poll(() => intercepted).toBe(true);
  await expect(
    page.getByTestId('l2-configs-grid').locator('.vxe-table--loading'),
  ).toBeVisible();
  const loaded = m406Response(page, configs, 'GET');
  release();
  expect(responseStatus(await loaded)).toBe(200);
  await page.unroute(pattern);
  if (!checkpoint.config) {
    await expect(
      page
        .getByTestId('l2-configs-grid')
        .locator('.vxe-table--main-wrapper .vxe-body--row'),
    ).toHaveCount(0);
    await m406Picture(page, '01-empty');
  }
  await page.route(pattern, (route) =>
    route.fulfill({
      body: '{"message":"FAKE_M406_LIST_FAILURE","reason":"FAKE_M406_LIST_FAILURE"}',
      contentType: 'application/json',
      status: 503,
    }),
  );
  await page.reload();
  await expect(page.getByTestId('l2-configs-error')).toBeVisible();
  await page.unroute(pattern);
  const retry = m406Response(page, configs, 'GET');
  await page.getByTestId('l2-configs-error').getByRole('button').click();
  expect(responseStatus(await retry)).toBe(200);
  await expect(page.getByTestId('l2-configs-error')).toHaveCount(0);
  await m406Visit(page, 'conditions');
  const response = await m406Body(
    await page.request.get(conditions, { headers }),
  );
  const builtin = response.items.find(
    (row: { builtin: boolean }) => row.builtin,
  );
  expect(builtin.expressionJson).toBe(
    '{"version":1,"match":{"is_overseas":true}}',
  );
  await expect(
    m406Row(page, 'conditions', builtin.id).getByTestId('l2-condition-edit'),
  ).toHaveCount(0);
  await expect(
    m406Row(page, 'conditions', builtin.id).getByTestId('l2-condition-delete'),
  ).toHaveCount(0);
  await m406Action(page, 'conditions', builtin.id, 'l2-condition-view');
  await expect(page.getByTestId('l2-builtin-readonly')).toBeVisible();
  await expect(m406Input(page, 'l2-condition-name')).toBeDisabled();
  await expect(
    page
      .locator('[role="dialog"]:visible')
      .getByRole('button', { exact: true, name: /保\s*存/ }),
  ).toHaveCount(0);
  await m406Picture(page, '02-builtin-readonly');
  await m406Close(page);
  await m406Remember('readStatesPassed', true);
});

test('M4-06 U-065 real area overseas and bigint node labels with narrow update masks', async ({
  page,
}) => {
  test.setTimeout(120_000);
  const headers = await m406Login(page, 'm406-operator');
  const seed = await m406Seed();
  const checkpoint = await m406Checkpoint();
  if (!checkpoint.areaWritten) {
    await page.goto('/admin/#/cdn/areas');
    await expect(page.getByTestId('areas-grid')).toBeVisible();
    const row = page
      .getByTestId('areas-grid')
      .locator(`.vxe-body--row[rowid="${seed.areas.local}"]`);
    await row.getByTestId('area-edit').filter({ visible: true }).click();
    await expect(page.getByTestId('area-is-overseas')).toHaveAttribute(
      'aria-checked',
      'false',
    );
    await page.getByTestId('area-is-overseas').click();
    const response = await m406Save(
      page,
      `/api/admin/v1/areas/${seed.areas.local}`,
      'PUT',
    );
    await m406Remember('areaWritten', true);
    expect(response.request().postDataJSON()).toMatchObject({
      data: { isOverseas: true },
      updateMask: 'isOverseas',
    });
    await expect(page.locator('[role="dialog"]:visible')).toHaveCount(0);
  }
  const area = await m406Body(
    await page.request.get(`/api/admin/v1/areas/${seed.areas.local}`, {
      headers,
    }),
  );
  expect(area.isOverseas).toBe(true);
  if (!checkpoint.nodeWritten) {
    await page.goto('/admin/#/cdn/nodes');
    await expect(page.getByTestId('nodes-grid')).toBeVisible();
    const row = page
      .getByTestId('nodes-grid')
      .locator(`.vxe-body--row[rowid="${seed.nodes.l1}"]`);
    const loadedNode = m406Response(
      page,
      `/api/admin/v1/nodes/${seed.nodes.l1}`,
      'GET',
    );
    await row.getByTestId('node-edit').filter({ visible: true }).click();
    await loadedNode;
    await expect(m406Input(page, 'node-name')).toHaveValue(
      'FAKE_M406_L1_BIGID',
    );
    await addLabel(page, 'node-labels', ' Case ');
    await addLabel(page, 'node-labels', 'case');
    await addLabel(page, 'node-labels', 'Case');
    const response = await m406Save(
      page,
      `/api/admin/v1/nodes/${seed.nodes.l1}`,
      'PUT',
    );
    await m406Remember('nodeWritten', true);
    expect(response.request().postDataJSON()).toMatchObject({
      data: { labels: ['Asia', 'Case', 'case', 'ssd'] },
      updateMask: 'labels',
    });
    await expect(page.locator('[role="dialog"]:visible')).toHaveCount(0);
  }
  let node = await m406Body(
    await page.request.get(`/api/admin/v1/nodes/${seed.nodes.l1}`, { headers }),
  );
  if (!node.labels.includes('case')) {
    // Add only the value dropped before the tag-filter fix. Preserve the saved
    // overseas flag and every existing label; never replay the earlier writes.
    await page.goto('/admin/#/cdn/nodes');
    const row = page
      .getByTestId('nodes-grid')
      .locator(`.vxe-body--row[rowid="${seed.nodes.l1}"]`);
    const loadedNode = m406Response(
      page,
      `/api/admin/v1/nodes/${seed.nodes.l1}`,
      'GET',
    );
    await row.getByTestId('node-edit').filter({ visible: true }).click();
    await loadedNode;
    await expect(m406Input(page, 'node-name')).toHaveValue(
      'FAKE_M406_L1_BIGID',
    );
    await addLabel(page, 'node-labels', 'case');
    const response = await m406Save(
      page,
      `/api/admin/v1/nodes/${seed.nodes.l1}`,
      'PUT',
    );
    await m406Remember('nodeCaseCorrectionWritten', true);
    expect(response.request().postDataJSON().updateMask).toBe('labels');
    await expect(page.locator('[role="dialog"]:visible')).toHaveCount(0);
    node = await m406Body(
      await page.request.get(`/api/admin/v1/nodes/${seed.nodes.l1}`, {
        headers,
      }),
    );
  }
  expect(node.id).toBe('9007199254740993');
  expect(node.labels).toEqual(['Asia', 'Case', 'case', 'ssd']);
  await page.goto('/admin/#/cdn/nodes');
  await expect(page.getByTestId('nodes-grid')).toContainText('Case');
  await m406Picture(page, '03-node-labels');
  await m406Remember('metadataPassed', true);
});

test('M4-06 R-L2-01 finite nested DSL, config modes and cross-area full member set', async ({
  page,
}) => {
  test.setTimeout(180_000);
  await m406Login(page, 'm406-operator');
  const seed = await m406Seed();
  const checkpoint = await m406Checkpoint();
  let condition = checkpoint.condition;
  if (!condition) {
    await m406Visit(page, 'conditions');
    await page.getByTestId('l2-condition-create').click();
    await m406Input(page, 'l2-condition-name').fill('FAKE_M406_NESTED');
    await m406Select(page, 'l2-builder-kind', '满足所有规则（AND）');
    await m406Select(page, 'l2-builder-kind', '区域等于', 1);
    await m406Select(
      page,
      'l2-builder-area',
      new RegExp(`\\(${seed.areas.local}\\)$`),
    );
    await page.getByTestId('l2-builder-add').first().click();
    await m406Select(page, 'l2-builder-kind', '满足任一规则（OR）', 2);
    await page.getByTestId('l2-builder-add').nth(1).click();
    await m406Select(page, 'l2-builder-kind', '标签包含任一', 4);
    await addLabel(page, 'l2-builder-labels', 'Case');
    await addLabel(page, 'l2-builder-labels', 'case');
    const response = await m406Save(page, conditions, 'POST');
    condition = await response.json();
    await m406Remember('condition', condition);
    expect(JSON.parse(condition.expressionJson)).toEqual({
      match: {
        all: [
          { area_id: { eq: seed.areas.local } },
          {
            any: [{ is_overseas: true }, { labels: { any: ['Case', 'case'] } }],
          },
        ],
      },
      version: 1,
    });
    await expect(page.locator('[role="dialog"]:visible')).toHaveCount(0);
  }
  if (!checkpoint.conditionRenamed) {
    await m406Visit(page, 'conditions');
    await m406Action(page, 'conditions', condition.id, 'l2-condition-edit');
    await expect(page.getByTestId('l2-builder-node')).toHaveCount(5);
    await m406Input(page, 'l2-condition-name').fill('FAKE_M406_NESTED_RENAMED');
    const response = await m406Save(
      page,
      `${conditions}/${condition.id}`,
      'PUT',
    );
    condition = await response.json();
    await m406Remember('condition', condition);
    await m406Remember('conditionRenamed', true);
    expect(response.request().postDataJSON()).toMatchObject({
      data: { name: 'FAKE_M406_NESTED_RENAMED' },
      updateMask: 'name',
    });
  }
  let config = checkpoint.config;
  if (!config) {
    await m406Visit(page);
    await page.getByTestId('l2-config-create').click();
    await m406Input(page, 'l2-config-name').fill('FAKE_M406_ROUTING');
    await m406Select(
      page,
      'l2-config-area',
      new RegExp(`\\(${seed.areas.local}\\)$`),
    );
    await m406Select(page, 'l2-config-mode', '全部代理请求');
    await m406Select(page, 'l2-config-load-method', '原始 URL 加权哈希');
    const response = await m406Save(page, configs, 'POST');
    config = await response.json();
    await m406Remember('config', config);
    expect(config).toMatchObject({
      areaId: seed.areas.local,
      loadMethod: 'L2_LOAD_METHOD_URL_HASH',
      mode: 'L2_MODE_GLOBAL',
    });
    await expect(page.locator('[role="dialog"]:visible')).toHaveCount(0);
  }
  await m406Visit(page);
  await m406Action(page, 'configs', config.id, 'l2-config-members');
  await expect(page.getByTestId('l2-candidates')).toBeVisible();
  await expect(page.getByTestId('l2-eligibility-hint')).toContainText(
    '不代表 L1 的实时 TCP 探测结果',
  );
  await expect(page.getByTestId('l2-candidates')).not.toContainText(
    '192.0.2.22',
  );
  await expect(page.getByTestId('l2-candidates')).not.toContainText(
    'FAKE_M406_L1_BIGID',
  );
  await expect(page.getByTestId('l2-candidates')).toContainText(
    '控制面条件不满足',
  );
  if (checkpoint.membersWritten) {
    await m406Close(page);
  } else {
    await candidate(page, seed.nodes.l2Local);
    await page.getByTestId('l2-add').click();
    await m406Select(page, 'l2-add-condition', 'FAKE_M406_NESTED_RENAMED');
    for (const id of [
      seed.nodes.l2Local,
      seed.nodes.l2Overseas,
      seed.nodes.l2Disabled,
    ])
      await candidate(page, id);
    await page.getByTestId('l2-add').click();
    await m406Input(page, 'l2-weight').first().fill('7');
    await m406Input(page, 'l2-weight').first().press('Tab');
    await expect(m406Input(page, 'l2-weight').nth(1)).toHaveValue('7');
    const response = await m406Save(
      page,
      `${configs}/${config.id}/members`,
      'PUT',
    );
    await m406Remember('membersWritten', true);
    const saved = await response.json();
    await m406Remember('config', saved.config);
    const members = saved.members.map(
      (row: { configuration: object }) => row.configuration,
    );
    expect(members).toHaveLength(4);
    expect(
      members
        .filter((row: { nodeId: string }) => row.nodeId === seed.nodes.l2Local)
        .map((row: { weight: number }) => row.weight),
    ).toEqual([7, 7]);
    expect(response.request().postDataJSON().members).toHaveLength(4);
  }
  await m406Visit(page);
  await m406Action(page, 'configs', config.id, 'l2-config-members');
  await expect(
    page.getByTestId('l2-members').locator('tr[data-row-key]'),
  ).toHaveCount(4);
  await m406Picture(page, '04-members-main-ip-eligibility');
  await m406Close(page);
  await m406Picture(page, '05-configurations');
  await m406Remember('routingPassed', true);
});

test('M4-06 R-L2-01 real line selector and reference protected config and condition deletion', async ({
  page,
}) => {
  test.setTimeout(120_000);
  const headers = await m406Login(page, 'm406-operator');
  const seed = await m406Seed();
  const checkpoint = await m406Checkpoint();
  const { condition, config } = checkpoint;
  expect(config?.id && condition?.id).toBeTruthy();
  if (!checkpoint.line) {
    await page.goto('/admin/#/cdn/line-groups');
    await expect(page.getByTestId('lines-grid')).toBeVisible();
    await page.getByTestId('lines-create').click();
    await m406Input(page, 'line-name').fill('FAKE_M406_CROSS_AREA_LINE');
    await m406Select(page, 'line-area', 'FAKE_M406_OVERSEAS');
    await m406Select(page, 'line-l2', new RegExp(`\\(${config.id}\\)$`));
    const response = await m406Save(page, '/api/admin/v1/line-groups', 'POST');
    const line = await response.json();
    await m406Remember('line', line);
    expect(line).toMatchObject({
      areaId: seed.areas.overseas,
      l2ConfigId: config.id,
    });
  }
  const currentCheckpoint = await m406Checkpoint();
  for (const [stage, value, label] of [
    ['lineCleared', '0', '不使用 L2'],
    ['lineRestored', config.id, new RegExp(`\\(${config.id}\\)$`)],
  ] as const) {
    if (currentCheckpoint[stage]) continue;
    await page.goto('/admin/#/cdn/line-groups');
    const lineRow = page
      .getByTestId('lines-grid')
      .locator(`.vxe-body--row[rowid="${currentCheckpoint.line.id}"]`);
    await lineRow.getByTestId('lines-edit').filter({ visible: true }).click();
    await m406Select(page, 'line-l2', label);
    const response = await m406Save(
      page,
      `/api/admin/v1/line-groups/${currentCheckpoint.line.id}`,
      'PUT',
    );
    const saved = await response.json();
    await m406Remember(stage, true);
    await m406Remember('line', saved);
    expect(saved.l2ConfigId).toBe(value);
    expect(response.request().postDataJSON().updateMask).toBe('l2ConfigId');
    await expect(page.locator('[role="dialog"]:visible')).toHaveCount(0);
  }
  await m406Visit(page);
  await m406Action(page, 'configs', config.id, 'l2-config-delete');
  const configDelete = m406Response(page, `${configs}/${config.id}`, 'DELETE');
  await m406Confirm(page);
  expect(responseStatus(await configDelete)).toBe(409);
  await expect(page.getByTestId('l2-configs-error')).toContainText('引用');
  expect(
    responseStatus(
      await page.request.get(`${configs}/${config.id}`, { headers }),
    ),
  ).toBe(200);
  await m406Visit(page, 'conditions');
  await m406Action(page, 'conditions', condition.id, 'l2-condition-delete');
  const conditionDelete = m406Response(
    page,
    `${conditions}/${condition.id}`,
    'DELETE',
  );
  await m406Confirm(page);
  expect(responseStatus(await conditionDelete)).toBe(409);
  await expect(page.getByTestId('l2-conditions-error')).toContainText('引用');
  await m406Picture(page, '06-condition-reference-protection');
  await m406Remember('referencesPassed', true);
});

test('M4-06 unreferenced resources require confirmation and delete successfully', async ({
  page,
}) => {
  test.setTimeout(120_000);
  const headers = await m406Login(page, 'm406-operator');
  const seed = await m406Seed();
  const checkpoint = await m406Checkpoint();
  let config = checkpoint.disposableConfig;
  if (!config) {
    await m406Visit(page);
    await page.getByTestId('l2-config-create').click();
    await m406Input(page, 'l2-config-name').fill('FAKE_M406_DELETE_CONFIG');
    await m406Select(
      page,
      'l2-config-area',
      new RegExp(`\\(${seed.areas.overseas}\\)$`),
    );
    const response = await m406Save(page, configs, 'POST');
    config = await response.json();
    await m406Remember('disposableConfig', config);
  }
  if (!checkpoint.disposableConfigDeleted) {
    await m406Visit(page);
    await m406Action(page, 'configs', config.id, 'l2-config-delete');
    await expect(page.locator('.ant-popover:visible')).toContainText(
      '确认删除',
    );
    expect(
      responseStatus(
        await page.request.get(`${configs}/${config.id}`, { headers }),
      ),
    ).toBe(200);
    const pending = m406Response(page, `${configs}/${config.id}`, 'DELETE');
    await m406Confirm(page);
    expect(responseStatus(await pending)).toBe(200);
    await m406Remember('disposableConfigDeleted', true);
  }
  expect(
    responseStatus(
      await page.request.get(`${configs}/${config.id}`, { headers }),
    ),
  ).toBe(404);
  let condition = checkpoint.disposableCondition;
  if (!condition) {
    await m406Visit(page, 'conditions');
    await page.getByTestId('l2-condition-create').click();
    await m406Input(page, 'l2-condition-name').fill(
      'FAKE_M406_DELETE_CONDITION',
    );
    await m406Select(page, 'l2-builder-overseas', '未标记海外（false）');
    const response = await m406Save(page, conditions, 'POST');
    condition = await response.json();
    await m406Remember('disposableCondition', condition);
  }
  if (!checkpoint.disposableConditionDeleted) {
    await m406Visit(page, 'conditions');
    await m406Action(page, 'conditions', condition.id, 'l2-condition-delete');
    const pending = m406Response(
      page,
      `${conditions}/${condition.id}`,
      'DELETE',
    );
    await m406Confirm(page);
    expect(responseStatus(await pending)).toBe(200);
    await m406Remember('disposableConditionDeleted', true);
  }
  expect(
    responseStatus(
      await page.request.get(`${conditions}/${condition.id}`, { headers }),
    ),
  ).toBe(404);
  await m406Remember('deletePassed', true);
});

test('M4-06 real stale revisions prevent config and member overwrites until explicit reload', async ({
  page,
}) => {
  test.setTimeout(120_000);
  const headers = await m406Login(page, 'm406-operator');
  const checkpoint = await m406Checkpoint();
  const id = checkpoint.config.id as string;
  if (!checkpoint.staleConfigPassed) {
    await m406Visit(page);
    const loaded = m406Response(page, `${configs}/${id}`, 'GET');
    await m406Action(page, 'configs', id, 'l2-config-edit');
    const original = await m406Body(await loaded);
    await m406Input(page, 'l2-config-name').fill(
      'FAKE_M406_MUST_NOT_OVERWRITE',
    );
    const latest = await m406Body(
      await page.request.put(`${configs}/${id}`, {
        data: {
          data: { mode: 'L2_MODE_CACHE_ONLY' },
          revision: original.revision,
          updateMask: 'mode',
        },
        headers,
      }),
    );
    await m406Remember('config', latest);
    await m406Remember('staleConfigBump', true);
    await m406Save(page, `${configs}/${id}`, 'PUT', 409);
    await expect(page.getByTestId('l2-config-error')).toContainText('重新加载');
    await expect(
      page
        .locator('[role="dialog"]:visible')
        .getByRole('button', { exact: true, name: /保\s*存/ }),
    ).toHaveCount(0);
    const current = await m406Body(
      await page.request.get(`${configs}/${id}`, { headers }),
    );
    expect(current.name).toBe('FAKE_M406_ROUTING');
    expect(current.mode).toBe('L2_MODE_CACHE_ONLY');
    await page.getByTestId('l2-config-error').getByRole('button').click();
    await expect(m406Input(page, 'l2-config-name')).toHaveValue(
      'FAKE_M406_ROUTING',
    );
    await m406Close(page);
    await m406Remember('staleConfigPassed', true);
  }
  if (!checkpoint.staleMembersPassed) {
    await m406Visit(page);
    const loaded = m406Response(page, `${configs}/${id}/configuration`, 'GET');
    await m406Action(page, 'configs', id, 'l2-config-members');
    const original = await m406Body(await loaded);
    await expect(page.getByTestId('l2-members')).toBeVisible();
    await m406Input(page, 'l2-weight').first().fill('9');
    await m406Input(page, 'l2-weight').first().press('Tab');
    const latest = await m406Body(
      await page.request.put(`${configs}/${id}`, {
        data: {
          data: { loadMethod: 'L2_LOAD_METHOD_ROUND_ROBIN' },
          revision: original.config.revision,
          updateMask: 'loadMethod',
        },
        headers,
      }),
    );
    await m406Remember('config', latest);
    await m406Remember('staleMembersBump', true);
    await m406Save(page, `${configs}/${id}/members`, 'PUT', 409);
    await expect(page.getByTestId('l2-members-error')).toContainText(
      '重新加载',
    );
    await expect(m406Input(page, 'l2-weight').first()).toBeDisabled();
    const current = await m406Body(
      await page.request.get(`${configs}/${id}/configuration`, { headers }),
    );
    expect(current.members[0].configuration.weight).toBe(7);
    await m406Picture(page, '07-stale-members-reload-required');
    await page.getByTestId('l2-members-error').getByRole('button').click();
    await expect(m406Input(page, 'l2-weight').first()).toHaveValue('7');
    await m406Close(page);
    await m406Remember('staleMembersPassed', true);
  }
});

test('M4-06 viewer has read-only L2 pages; finance and customer have no admin L2 authority', async ({
  browser,
  page,
}) => {
  test.setTimeout(120_000);
  const checkpoint = await m406Checkpoint();
  const headers = await m406Login(page, 'm406-viewer');
  await m406Visit(page);
  await expect(page.getByTestId('l2-config-create')).toHaveCount(0);
  await expect(page.getByTestId('l2-config-edit')).toHaveCount(0);
  await expect(page.getByTestId('l2-config-delete')).toHaveCount(0);
  await m406Action(page, 'configs', checkpoint.config.id, 'l2-config-members');
  await expect(page.getByTestId('l2-add')).toHaveCount(0);
  await expect(m406Input(page, 'l2-weight').first()).toBeDisabled();
  await m406Picture(page, '08-viewer-members');
  await m406Close(page);
  const denied = await page.request.post(configs, {
    data: { data: { name: 'FAKE_M406_FORBIDDEN' } },
    headers,
  });
  expect(denied.status()).toBe(403);
  const financeContext = await browser.newContext({
    baseURL: 'https://localhost:7852/',
    proxy: {
      bypass: 'localhost,127.0.0.1,[::1]',
      server: 'http://127.0.0.1:9',
    },
  });
  const finance = await financeContext.newPage();
  try {
    const financeHeaders = await m406Login(finance, 'm406-finance');
    expect(
      responseStatus(
        await finance.request.get(configs, { headers: financeHeaders }),
      ),
    ).toBe(403);
    await finance.goto('/admin/#/cdn/l2');
    await expect(finance.getByTestId('l2-tabs')).toHaveCount(0);
  } finally {
    await financeContext.close();
  }
  const customerContext = await browser.newContext({
    baseURL: 'https://localhost:7852/',
    proxy: {
      bypass: 'localhost,127.0.0.1,[::1]',
      server: 'http://127.0.0.1:9',
    },
  });
  const customer = await customerContext.newPage();
  try {
    const customerHeaders = await m406Login(customer, 'm406-customer', 'user');
    expect(
      responseStatus(
        await customer.request.get(configs, { headers: customerHeaders }),
      ),
    ).toBe(401);
  } finally {
    await customerContext.close();
  }
  await m406Remember('permissionsPassed', true);
});
