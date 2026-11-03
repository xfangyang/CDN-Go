import type { APIResponse, Page } from '@playwright/test';

import { writeFile } from 'node:fs/promises';
import process from 'node:process';

import { expect, test } from '@playwright/test';

import {
  m405Action,
  m405Close,
  m405Confirm,
  m405Control,
  m405Data,
  m405Grid,
  m405Login,
  m405Row,
  m405Select,
  m405Visit,
} from './m4-monitor-helpers';

// One-time installation material must never enter traces, videos or screenshots.
test.use({ screenshot: 'off', trace: 'off', video: 'off' });

function responseStatus(response: Pick<APIResponse, 'status'>) {
  return response.status();
}
async function body(response: Pick<APIResponse, 'json' | 'status'>) {
  expect(response.status()).toBe(200);
  return response.json();
}
function writeResponse(page: Page, path: string, method: string) {
  return page.waitForResponse(
    (response) =>
      new URL(response.url()).pathname === path &&
      response.request().method() === method,
  );
}
function input(page: Page, testId: string) {
  return page
    .locator(`input[data-testid="${testId}"], [data-testid="${testId}"] input`)
    .filter({ visible: true });
}
async function field(page: Page, name: string, value: string) {
  await input(page, `monitor-field-${name}`).fill(value);
}
async function saveResource(
  page: Page,
  path: string,
  method: string,
  status = 200,
) {
  await page.getByTestId('monitor-save').click();
  const response = writeResponse(page, path, method);
  await m405Confirm(page);
  const result = await response;
  expect(result.status()).toBe(status);
  return result;
}
async function removeResource(page: Page, kind: string, id: string) {
  await m405Visit(page, kind);
  await expect(m405Row(page, id)).toBeVisible();
  await m405Action(page, id, 'monitor-delete');
  await expect(page.locator('.ant-popover:visible')).toContainText(
    '实际 DNS 回读',
  );
  const response = writeResponse(
    page,
    `/api/admin/v1/monitor-${kind}/${id}`,
    'DELETE',
  );
  await m405Confirm(page);
  expect(responseStatus(await response)).toBe(200);
  await expect(m405Row(page, id)).toHaveCount(0);
}

test('M4-05 R-MON-01..06 U-063 real reads, synchronized menus, explicit unset and separate desired/applied/pending evidence', async ({
  page,
}) => {
  test.setTimeout(120_000);
  const headers = await m405Login(page);
  const data = await m405Data();
  const errors: string[] = [];
  let monitorWrites = 0;
  page.on('request', (request) => {
    if (
      new URL(request.url()).pathname.startsWith('/api/admin/v1/monitor-') &&
      request.method() !== 'GET'
    )
      monitorWrites++;
  });
  page.on('pageerror', (error) => errors.push(error.name));
  page.on('console', (message) => {
    if (message.text().includes('Failed to resolve component'))
      errors.push('component-resolution');
  });
  const synced = await page.request.post(
    '/api/admin/v1/permissions/sync:perms',
    { data: {}, headers },
  );
  expect(synced.status()).toBe(200);
  await page.goto('/admin/#/permission/menus');
  await page.getByRole('button', { exact: true, name: '同步菜单' }).click();
  const menu = writeResponse(page, '/api/admin/v1/menus/sync', 'POST');
  await m405Confirm(page);
  expect(responseStatus(await menu)).toBe(200);
  const before = await m405Control(page.request, { operation: 'snapshot' });
  for (const kind of [
    'points',
    'groups',
    'policies',
    'targets',
    'switch-logs',
  ]) {
    const pending = page.waitForResponse(
      (response) =>
        new URL(response.url()).pathname === `/api/admin/v1/monitor-${kind}`,
    );
    await m405Visit(page, kind);
    const response = await pending;
    expect(response.status()).toBe(200);
    await expect(
      page.getByTestId(
        `monitor-${kind === 'switch-logs' ? 'switchLogs' : kind}-grid`,
      ),
    ).toBeVisible();
  }
  const targets = await body(
    await page.request.get('/api/admin/v1/monitor-targets', { headers }),
  );
  expect(data.targetExpectations.length > 0).toBe(true);
  for (const expected of data.targetExpectations) {
    const target = targets.items.find(
      (item: { id: string }) => item.id === expected.id,
    );
    expect(typeof target.id).toBe('string');
    expect(target).toMatchObject(expected);
    await m405Visit(page, 'targets');
    await m405Action(page, target.id, 'monitor-state-inspect');
    await expect(page.getByTestId('monitor-state-detail')).toContainText(
      '当前判定期望',
    );
    await expect(page.getByTestId('monitor-state-detail')).toContainText(
      '已应用路由状态',
    );
    await expect(page.getByTestId('monitor-state-detail')).toContainText(
      '待收敛',
    );
    await m405Close(page);
  }
  await m405Visit(page, 'targets');
  await m405Select(page, 'monitor-state-filter', '有效结果不足（计数冻结）');
  const filteredTargets = page.waitForResponse(
    (response) =>
      new URL(response.url()).pathname === '/api/admin/v1/monitor-targets',
  );
  await page.getByRole('button', { name: /查\s*询/ }).click();
  expect(responseStatus(await filteredTargets)).toBe(200);
  await m405Visit(page, 'settings');
  await expect(page.getByTestId('monitor-gate-state')).toHaveText('未配置');
  await m405Visit(page, 'bandwidth');
  await expect(page.getByTestId('monitor-bandwidth-empty')).toBeVisible();
  await m405Select(
    page,
    'monitor-bandwidth-node',
    new RegExp(`\\(${data.nodeId}\\)$`),
  );
  await page.getByRole('button', { exact: true, name: /加\s*载/ }).click();
  await expect(
    page.getByTestId('monitor-bandwidth-unconfigured'),
  ).toBeVisible();
  await page.getByTestId('monitor-bandwidth-edit').click();
  await expect(input(page, 'monitor-bandwidth-threshold')).toHaveValue('');
  await m405Close(page);
  for (const kind of ['groups', 'points', 'policies']) {
    await m405Visit(page, kind);
    await m405Grid(page).getByTestId('monitor-create').click();
    await expect(page.getByTestId('monitor-save')).toBeVisible();
    await expect(
      page.locator('input[data-testid="monitor-field-name"]'),
    ).toBeVisible();
    if (kind === 'groups')
      await expect(input(page, 'monitor-field-failureRatio')).toHaveValue('');
    if (kind === 'points') {
      await expect(
        page.locator(
          '.ant-select[data-testid="monitor-field-enabled"] .ant-select-selection-item',
        ),
      ).toHaveCount(0);
      for (const key of [
        'heartbeatIntervalSeconds',
        'pollIntervalSeconds',
        'requestTimeoutMs',
        'concurrency',
      ])
        await expect(input(page, `monitor-field-${key}`)).toHaveValue('');
    }
    if (kind === 'policies') {
      await m405Select(page, 'monitor-field-scope', '单个 IP');
      await m405Select(
        page,
        'monitor-field-nodeId',
        new RegExp(`\\(${data.nodeId}\\)$`),
      );
      await m405Select(page, 'monitor-field-nodeIpId', /^主 IP \(/);
      await m405Select(
        page,
        'monitor-field-nodeId',
        new RegExp(`\\(${data.crudNodeId}\\)$`),
      );
      await expect(
        page.locator(
          '.ant-select[data-testid="monitor-field-nodeIpId"] .ant-select-selection-item',
        ),
      ).toHaveCount(0);
      await m405Select(page, 'monitor-field-protocol', 'HTTP');
      await expect(
        page.locator('input[data-testid="monitor-field-path"]'),
      ).toBeVisible();
      await expect(input(page, 'monitor-field-port')).toHaveValue('');
    }
    await m405Close(page);
  }
  await m405Visit(page, 'points');
  await m405Action(page, data.unregisteredPointId, 'monitor-installation');
  await expect(page.getByTestId('monitor-install-readiness')).toBeVisible();
  await expect(
    page.locator(
      '.ant-select[data-testid="monitor-install-version"] .ant-select-selection-item',
    ),
  ).toHaveCount(0);
  await expect(input(page, 'monitor-install-lifetime')).toHaveValue('');
  await m405Close(page);
  expect(monitorWrites).toBe(0);
  const after = await m405Control(page.request, { operation: 'snapshot' });
  for (const key of ['creates', 'updates', 'deletes', 'writeAttempts'])
    expect(after[key]).toBe(before[key]);
  expect(errors).toEqual([]);
});

test('M4-05 U-063 full point/group/policy forms use exact revision, reject stale edits and confirm scoped withdrawal', async ({
  page,
}) => {
  test.setTimeout(180_000);
  const headers = await m405Login(page);
  const data = await m405Data();
  const name = 'FAKE M405 browser CRUD';
  await m405Visit(page, 'groups');
  await m405Grid(page).getByTestId('monitor-create').click();
  await expect(page.getByTestId('monitor-save')).toBeVisible();
  await field(page, 'name', `${name} group`);
  await field(page, 'minimumValidPoints', '1');
  await field(page, 'failureRatio', '0.5');
  const group = await body(
    await saveResource(page, '/api/admin/v1/monitor-groups', 'POST'),
  );
  expect(typeof group.id).toBe('string');
  await expect(page.locator('[role="dialog"]:visible')).toHaveCount(0);
  await m405Action(page, group.id, 'monitor-edit');
  await field(page, 'failureRatio', '0.75');
  const groupUpdate = await saveResource(
    page,
    `/api/admin/v1/monitor-groups/${group.id}`,
    'PUT',
  );
  expect(groupUpdate.request().postDataJSON().updateMask).toBe('failureRatio');
  await expect(page.locator('[role="dialog"]:visible')).toHaveCount(0);

  await m405Visit(page, 'points');
  await m405Grid(page).getByTestId('monitor-create').click();
  await expect(page.getByTestId('monitor-save')).toBeVisible();
  for (const key of [
    'heartbeatIntervalSeconds',
    'pollIntervalSeconds',
    'requestTimeoutMs',
    'concurrency',
  ]) {
    await expect(input(page, `monitor-field-${key}`)).toHaveValue('');
  }
  await field(page, 'name', `${name} point`);
  await field(page, 'regionLabel', 'TEST ONLY');
  await m405Select(page, 'monitor-field-enabled', '已启用');
  await m405Select(
    page,
    'monitor-field-groupIds',
    new RegExp(`\\(${group.id}\\)$`),
  );
  for (const [key, value] of [
    ['heartbeatIntervalSeconds', '10'],
    ['pollIntervalSeconds', '5'],
    ['requestTimeoutMs', '2000'],
    ['concurrency', '2'],
  ] as const)
    await field(page, key, value);
  const point = await body(
    await saveResource(page, '/api/admin/v1/monitor-points', 'POST'),
  );
  await expect(page.locator('[role="dialog"]:visible')).toHaveCount(0);
  await m405Action(page, point.id, 'monitor-edit');
  await expect(
    page.locator('input[data-testid="monitor-field-name"]'),
  ).toHaveValue(`${name} point`);
  const concurrent = await body(
    await page.request.put(`/api/admin/v1/monitor-points/${point.id}`, {
      data: {
        data: { name: `${name} concurrent` },
        id: point.id,
        revision: point.revision,
        updateMask: 'name',
      },
      headers,
    }),
  );
  await field(page, 'regionLabel', 'FAKE STALE EDIT');
  await saveResource(
    page,
    `/api/admin/v1/monitor-points/${point.id}`,
    'PUT',
    409,
  );
  await expect(page.getByTestId('monitor-edit-error')).toBeVisible();
  const preserved = await body(
    await page.request.get(`/api/admin/v1/monitor-points/${point.id}`, {
      headers,
    }),
  );
  expect(preserved.regionLabel).toBe('TEST ONLY');
  await m405Close(page);
  await m405Action(page, point.id, 'monitor-edit');
  await expect(
    page.locator('input[data-testid="monitor-field-name"]'),
  ).toHaveValue(`${name} concurrent`);
  await field(page, 'regionLabel', 'FAKE CURRENT EDIT');
  const current = await saveResource(
    page,
    `/api/admin/v1/monitor-points/${point.id}`,
    'PUT',
  );
  expect(current.request().postDataJSON()).toMatchObject({
    data: { regionLabel: 'FAKE CURRENT EDIT' },
    revision: concurrent.revision,
    updateMask: 'regionLabel',
  });
  await expect(page.locator('[role="dialog"]:visible')).toHaveCount(0);

  await m405Visit(page, 'policies');
  await m405Grid(page).getByTestId('monitor-create').click();
  await expect(page.getByTestId('monitor-save')).toBeVisible();
  await field(page, 'name', `${name} policy`);
  await m405Select(page, 'monitor-field-scope', '节点');
  await m405Select(
    page,
    'monitor-field-nodeId',
    new RegExp(`\\(${data.crudNodeId}\\)$`),
  );
  await m405Select(page, 'monitor-field-enabled', '已启用');
  await m405Select(page, 'monitor-field-protocol', 'HTTP');
  await field(page, 'port', '7841');
  await field(page, 'path', '/m405-health');
  await field(page, 'host', 'm405-probe.test');
  await field(page, 'expectedStatus', '200');
  await field(page, 'timeoutMs', '1000');
  await field(page, 'intervalSeconds', '30');
  await field(page, 'consecutiveThreshold', '2');
  await m405Select(
    page,
    'monitor-field-action',
    '记录并按配置通知（不写 DNS）',
  );
  await m405Select(
    page,
    'monitor-field-groupIds',
    new RegExp(`\\(${group.id}\\)$`),
  );
  const policy = await body(
    await saveResource(page, '/api/admin/v1/monitor-policies', 'POST'),
  );
  expect(policy.nodeId).toBe(data.crudNodeId);
  expect(policy.nodeIpId).toBe('0');
  await expect(page.locator('[role="dialog"]:visible')).toHaveCount(0);
  await m405Action(page, policy.id, 'monitor-edit');
  await m405Select(page, 'monitor-field-protocol', 'TCP');
  await field(page, 'port', '7843');
  await expect(page.getByTestId('monitor-field-path')).not.toBeVisible();
  const tcp = await saveResource(
    page,
    `/api/admin/v1/monitor-policies/${policy.id}`,
    'PUT',
  );
  expect(tcp.request().postDataJSON().data).toMatchObject({
    expectedStatus: 0,
    host: '',
    path: '',
    port: 7843,
    protocol: 'TCP',
  });
  await expect(page.locator('[role="dialog"]:visible')).toHaveCount(0);
  await m405Action(page, policy.id, 'monitor-edit');
  await m405Select(page, 'monitor-field-protocol', 'PING');
  await expect(page.getByTestId('monitor-field-port')).not.toBeVisible();
  const ping = await saveResource(
    page,
    `/api/admin/v1/monitor-policies/${policy.id}`,
    'PUT',
  );
  expect(ping.request().postDataJSON().data).toMatchObject({
    port: 0,
    protocol: 'PING',
  });
  await expect(page.locator('[role="dialog"]:visible')).toHaveCount(0);
  await m405Action(page, policy.id, 'monitor-edit');
  await m405Select(page, 'monitor-field-protocol', 'HTTPS');
  await field(page, 'port', '7842');
  await field(page, 'path', '/m405-health');
  await field(page, 'host', 'm405-probe.test');
  await field(page, 'expectedStatus', '200');
  const https = await saveResource(
    page,
    `/api/admin/v1/monitor-policies/${policy.id}`,
    'PUT',
  );
  expect(https.request().postDataJSON().data).toMatchObject({
    expectedStatus: 200,
    host: 'm405-probe.test',
    path: '/m405-health',
    port: 7842,
    protocol: 'HTTPS',
  });
  await expect(page.locator('[role="dialog"]:visible')).toHaveCount(0);
  await m405Action(page, policy.id, 'monitor-edit');
  await m405Select(page, 'monitor-field-enabled', '已停用');
  const disabled = await saveResource(
    page,
    `/api/admin/v1/monitor-policies/${policy.id}`,
    'PUT',
  );
  expect(disabled.request().postDataJSON()).toMatchObject({
    data: { enabled: false },
    updateMask: 'enabled',
  });
  await expect(page.locator('[role="dialog"]:visible')).toHaveCount(0);
  await removeResource(page, 'policies', policy.id);
  await removeResource(page, 'points', point.id);
  await removeResource(page, 'groups', group.id);
  await writeFile(
    new URL(
      '../.cache/review/M4-05-final/ui-crud-receipt.json',
      import.meta.url,
    ),
    JSON.stringify({
      groupId: group.id,
      pointId: point.id,
      policyId: policy.id,
      protocols: ['HTTP', 'TCP', 'PING', 'HTTPS'],
      removed: true,
      staleRejected: true,
    }),
  );
});

test('M4-05 U-064 real installation preview has no issuance; explicit material appears once and clears on close', async ({
  page,
}) => {
  test.setTimeout(120_000);
  const headers = await m405Login(page);
  const data = await m405Data();
  let issued = false;
  let posts = 0;
  page.on('request', (request) => {
    if (
      new URL(request.url()).pathname ===
        `/api/admin/v1/monitor-points/${data.unregisteredPointId}/installation` &&
      request.method() === 'POST'
    )
      posts++;
  });
  try {
    await m405Visit(page, 'points');
    const preview = writeResponse(
      page,
      `/api/admin/v1/monitor-points/${data.unregisteredPointId}/installation`,
      'GET',
    );
    await m405Action(page, data.unregisteredPointId, 'monitor-installation');
    const initial = await body(await preview);
    expect(
      typeof initial.installToken === 'string' &&
        initial.installToken.length > 0,
    ).toBe(false);
    await expect(page.getByTestId('monitor-install-once')).not.toBeVisible();
    await expect(page.getByText(/普通卸载只移除本安装拥有/)).toBeVisible();
    expect(posts).toBe(0);
    expect(initial.ready).toBe(true);
    expect(initial.availableVersions.length > 0).toBe(true);
    await m405Select(
      page,
      'monitor-install-version',
      initial.availableVersions[0],
    );
    await input(page, 'monitor-install-lifetime').fill('600');
    const pending = writeResponse(
      page,
      `/api/admin/v1/monitor-points/${data.unregisteredPointId}/installation`,
      'POST',
    );
    await page.getByTestId('monitor-install-issue').dblclick();
    const response = await pending;
    expect(response.status()).toBe(200);
    const material = await response.json();
    issued = true;
    expect(posts).toBe(1);
    expect(
      typeof material.installToken === 'string' &&
        material.installToken.length >= 32,
    ).toBe(true);
    expect(
      typeof material.command === 'string' &&
        !material.command.includes(material.installToken),
    ).toBe(true);
    await expect(page.getByTestId('monitor-install-once')).toBeVisible();
    expect(
      await page
        .locator(
          'input[data-testid="monitor-install-token"], [data-testid="monitor-install-token"] input',
        )
        .evaluate((element) => (element as HTMLInputElement).value.length > 0),
    ).toBe(true);
    await m405Close(page);
    const queried = await body(
      await page.request.get(
        `/api/admin/v1/monitor-points/${data.unregisteredPointId}/installation`,
        { headers },
      ),
    );
    expect(
      typeof queried.installToken === 'string' &&
        queried.installToken.length > 0,
    ).toBe(false);
    await m405Action(page, data.unregisteredPointId, 'monitor-installation');
    await expect(page.getByTestId('monitor-install-once')).not.toBeVisible();
    expect(
      await page
        .locator(
          'input[data-testid="monitor-install-token"], [data-testid="monitor-install-token"] input',
        )
        .evaluate(
          (element) => (element as HTMLInputElement).value.length === 0,
        ),
    ).toBe(true);
    await m405Close(page);
    expect(issued).toBe(true);
  } finally {
    // Blank the page before Playwright creates error-context artifacts, even on failure.
    await page.goto('about:blank');
  }
});

test('M4-05 U-063 explicit deployment gate, notification form and independent node bandwidth threshold', async ({
  page,
}) => {
  test.setTimeout(120_000);
  const headers = await m405Login(page);
  const data = await m405Data();
  const resume = process.env.CDN_M405_UI_RESUME_STAGE;
  if (resume && resume !== 'bandwidth-clear')
    throw new Error('M405 explicit known continuation stage required');
  if (resume === 'bandwidth-clear') {
    // Earlier accepted writes are verified through real reads, never replayed.
    const retained = await body(
      await page.request.get('/api/admin/v1/monitor-settings', { headers }),
    );
    expect(retained.dnsAutoSwitchEnabled).toBe(false);
    expect(retained.notifications || []).toEqual([]);
  } else {
    await m405Visit(page, 'settings');
    await page.getByTestId('monitor-gate-edit').click();
    await m405Select(page, 'monitor-gate-value', '已停用');
    await page.getByTestId('monitor-gate-save').click();
    await expect(page.locator('.ant-popover:visible')).toContainText(
      '新有效结果',
    );
    const gateResponse = writeResponse(
      page,
      '/api/admin/v1/monitor-settings',
      'PUT',
    );
    await m405Confirm(page);
    const gate = await gateResponse;
    expect(gate.status()).toBe(200);
    expect(gate.request().postDataJSON()).toMatchObject({
      data: { dnsAutoSwitchEnabled: false },
      updateMask: 'dnsAutoSwitchEnabled',
    });
    await expect(page.getByTestId('monitor-gate-state')).toHaveText('已停用');
    await page.getByTestId('monitor-notify-add').click();
    await m405Select(page, 'monitor-notify-event', '可用性故障');
    await m405Select(page, 'monitor-notify-admins', /^admin \(/);
    await m405Select(page, 'monitor-notify-channels', '邮件');
    await page
      .getByTestId('monitor-notify-subject')
      .fill('TEST ONLY M405 notice');
    await page
      .getByTestId('monitor-notify-content')
      .fill('FAKE local validation; no live recipient');
    const notification = writeResponse(
      page,
      '/api/admin/v1/monitor-settings',
      'PUT',
    );
    await page.getByTestId('monitor-notify-save').click();
    expect(responseStatus(await notification)).toBe(200);
    await expect(
      page.getByText('通知配置已保存，送达结果以可靠通知任务为准'),
    ).toBeVisible();
    await page.getByTestId('monitor-notify-delete').click();
    const deleted = writeResponse(
      page,
      '/api/admin/v1/monitor-settings',
      'PUT',
    );
    await m405Confirm(page);
    expect(responseStatus(await deleted)).toBe(200);
  }
  await m405Visit(page, 'bandwidth');
  await m405Select(
    page,
    'monitor-bandwidth-node',
    new RegExp(`\\(${data.nodeId}\\)$`),
  );
  await page.getByRole('button', { exact: true, name: /加\s*载/ }).click();
  if (resume === 'bandwidth-clear') {
    const retained = await body(
      await page.request.get(`/api/admin/v1/monitor-bandwidth/${data.nodeId}`, {
        headers,
      }),
    );
    expect(retained.nodeId).toBe(data.nodeId);
    expect(retained.consecutiveThreshold).toBe(3);
    await writeFile(
      new URL(
        '../.cache/review/M4-05-final/ui-bandwidth-continuation.json',
        import.meta.url,
      ),
      JSON.stringify({
        acceptedWritesSource: 'ui-browser-remaining-final.log',
        deploymentGate: false,
        nodeId: data.nodeId,
        notifications: 0,
        retainedThreshold: 3,
      }),
    );
  } else {
    await page.getByTestId('monitor-bandwidth-edit').click();
    await expect(input(page, 'monitor-bandwidth-threshold')).toHaveValue('');
    await input(page, 'monitor-bandwidth-threshold').fill('3');
    await page.getByTestId('monitor-bandwidth-save').click();
    const bandwidth = writeResponse(
      page,
      `/api/admin/v1/monitor-bandwidth/${data.nodeId}`,
      'PUT',
    );
    await m405Confirm(page);
    const response = await bandwidth;
    expect(response.status()).toBe(200);
    expect(new URL(response.url()).pathname).toBe(
      `/api/admin/v1/monitor-bandwidth/${data.nodeId}`,
    );
    expect(response.request().postDataJSON()).toMatchObject({
      data: { consecutiveThreshold: 3 },
      updateMask: 'consecutiveThreshold',
    });
    await expect(page.locator('[role="dialog"]:visible')).toHaveCount(0);
  }
  await page.getByTestId('monitor-bandwidth-clear').click();
  const clear = writeResponse(
    page,
    `/api/admin/v1/monitor-bandwidth/${data.nodeId}`,
    'PUT',
  );
  await m405Confirm(page);
  expect(responseStatus(await clear)).toBe(200);
  await expect(
    page.getByTestId('monitor-bandwidth-unconfigured'),
  ).toBeVisible();
  await page.getByTestId('monitor-bandwidth-edit').click();
  await expect(input(page, 'monitor-bandwidth-threshold')).toHaveValue('');
  await m405Close(page);
  const policies = await body(
    await page.request.get('/api/admin/v1/monitor-policies', { headers }),
  );
  expect(
    policies.items.every((item: { id: string }) => typeof item.id === 'string'),
  ).toBe(true);
});

test('M4-05 UI-only loading, empty, error retry and license readonly response branches', async ({
  page,
}) => {
  test.setTimeout(120_000);
  await m405Login(page);
  let stage = 'loading';
  let release: (() => void) | undefined;
  await page.route('**/api/admin/v1/monitor-points?*', async (route) => {
    if (stage === 'loading')
      await new Promise<void>((resolve) => {
        release = resolve;
      });
    await (stage === 'error'
      ? route.fulfill({
          json: { message: 'TEST_ONLY_M405_UI_ERROR' },
          status: 503,
        })
      : route.fulfill({ json: { total: '0', items: [] }, status: 200 }));
  });
  await m405Visit(page, 'points');
  await expect(page.locator('.vxe-loading')).toBeVisible();
  stage = 'empty';
  release?.();
  await expect(page.locator('.vxe-table--empty-placeholder')).toBeVisible();
  stage = 'error';
  await page.getByRole('button', { name: /查\s*询/ }).click();
  await expect(page.getByTestId('monitor-list-error')).toBeVisible();
  stage = 'empty';
  await page
    .getByTestId('monitor-list-error')
    .getByRole('button', { name: /重\s*试/ })
    .click();
  await expect(page.getByTestId('monitor-list-error')).toHaveCount(0);
  await page.unroute('**/api/admin/v1/monitor-points?*');
  await page.route('**/api/admin/v1/license-runtime', async (route) => {
    const response = await route.fetch();
    const value = await response.json();
    value.runtime = { ...value.runtime, writable: false };
    await route.fulfill({ json: value, response });
  });
  await page.reload();
  await expect(page.getByTestId('monitor-readonly')).toBeVisible();
  await expect(page.getByTestId('monitor-create')).toHaveCount(0);
  await expect(page.getByTestId('monitor-edit')).toHaveCount(0);
  await expect(page.getByTestId('monitor-delete')).toHaveCount(0);
  const data = await m405Data();
  await m405Action(page, data.unregisteredPointId, 'monitor-installation');
  await expect(page.getByTestId('monitor-install-readiness')).toBeVisible();
  await expect(page.getByTestId('monitor-install-issue')).toHaveCount(0);
  await m405Close(page);
  await m405Visit(page, 'settings');
  await expect(page.getByTestId('monitor-settings-readonly')).toBeVisible();
  await expect(page.getByTestId('monitor-gate-edit')).toHaveCount(0);
  await expect(page.getByTestId('monitor-notify-add')).toHaveCount(0);
  await m405Visit(page, 'bandwidth');
  await m405Select(
    page,
    'monitor-bandwidth-node',
    new RegExp(`\\(${data.nodeId}\\)$`),
  );
  await page.getByRole('button', { exact: true, name: /加\s*载/ }).click();
  await expect(page.getByTestId('monitor-bandwidth-state')).toBeVisible();
  await expect(page.getByTestId('monitor-bandwidth-edit')).toHaveCount(0);
  await expect(page.getByTestId('monitor-bandwidth-clear')).toHaveCount(0);
});

test('M4-05 real viewer/operator/finance/customer permissions agree with menus and write controls', async ({
  browser,
}) => {
  test.setTimeout(120_000);
  const data = await m405Data();
  for (const username of [
    'm405-viewer',
    'm405-operator',
    'm405-finance',
    'm405-customer',
  ]) {
    const context = await browser.newContext({
      baseURL: 'https://localhost:7832/',
      proxy: {
        bypass: 'localhost,127.0.0.1,[::1]',
        server: 'http://127.0.0.1:9',
      },
    });
    const page = await context.newPage();
    try {
      const headers = await m405Login(
        page,
        username,
        username === 'm405-customer' ? 'user' : 'admin',
      );
      const response = await page.request.get('/api/admin/v1/monitor-points', {
        headers,
      });
      if (username === 'm405-customer') {
        expect(response.status()).toBe(401);
        continue;
      }
      if (username === 'm405-finance') {
        expect(response.status()).toBe(403);
        await page.goto('/admin/#/cdn/monitor/points');
        await expect(page.getByTestId('monitor-points-grid')).toHaveCount(0);
        continue;
      }
      expect(response.status()).toBe(200);
      await m405Visit(page, 'points');
      if (username === 'm405-viewer') {
        await expect(page.getByTestId('monitor-readonly')).toBeVisible();
        await expect(page.getByTestId('monitor-create')).toHaveCount(0);
        const denied = await page.request.post('/api/admin/v1/monitor-points', {
          data: { data: {} },
          headers,
        });
        expect(denied.status()).toBe(403);
        const deniedToken = await page.request.post(
          `/api/admin/v1/monitor-points/${data.unregisteredPointId}/installation`,
          {
            data: {
              id: data.unregisteredPointId,
              revision: '1',
              validForSeconds: 600,
              version: '1.0.0-test-only',
            },
            headers,
          },
        );
        expect(deniedToken.status()).toBe(403);
      } else {
        await expect(page.getByTestId('monitor-create')).toBeVisible();
        await m405Visit(page, 'settings');
        await expect(
          page.getByTestId('monitor-settings-readonly'),
        ).toBeVisible();
        await expect(page.getByTestId('monitor-gate-edit')).toHaveCount(0);
        const setting = await page.request.put(
          '/api/admin/v1/monitor-settings',
          {
            data: {
              data: { dnsAutoSwitchEnabled: true },
              revision: '1',
              updateMask: 'dnsAutoSwitchEnabled',
            },
            headers,
          },
        );
        expect(setting.status()).toBe(403);
      }
    } finally {
      await context.close();
    }
  }
});
