import type { APIResponse, Page } from '@playwright/test';

import { execFile } from 'node:child_process';
import { readFile } from 'node:fs/promises';
import process from 'node:process';
import { promisify } from 'node:util';

import { expect, test } from '@playwright/test';

const execute = promisify(execFile);
async function status(pending: Promise<APIResponse>) {
  const response = await pending;
  return response.status();
}
async function readBody(pending: Promise<APIResponse>) {
  const response = await pending;
  return response.json();
}
const runtimeFile = new URL(
  '../.cache/review/M4-03-final/ui/runtime.json',
  import.meta.url,
);
test.use({ screenshot: 'off', trace: 'off', video: 'off' });
async function login(page: Page, portal = 'admin', username = 'admin') {
  const runtime = JSON.parse(await readFile(runtimeFile, 'utf8'));
  await page.goto('/admin/');
  await page.evaluate(() => localStorage.clear());
  await page.context().clearCookies();
  await page.goto('about:blank');
  const captchaResponse = page.waitForResponse(
    (r) => new URL(r.url()).pathname === `/api/${portal}/v1/captcha`,
  );
  await page.goto(portal === 'admin' ? '/admin/#/auth/login' : '/auth/login');
  const captcha = await readBody(captchaResponse);
  const { stdout } = await execute('docker', [
    'exec',
    runtime.redisContainer,
    'redis-cli',
    '--raw',
    'GET',
    `${portal === 'user' ? runtime.userCaptchaPrefix : runtime.captchaPrefix}${captcha.captchaId}`,
  ]);
  expect(stdout.trim()).not.toBe('');
  if (portal === 'admin') {
    await page.locator('input[autocomplete="username"]').fill(username);
    await page
      .locator('input[autocomplete="current-password"]')
      .fill(runtime.password);
    await page
      .getByPlaceholder('请输入验证码', { exact: true })
      .fill(stdout.trim());
  } else {
    await page.getByTestId('user-username').fill(username);
    await page.getByTestId('user-password').fill(runtime.password);
    await page.getByTestId('user-captcha-value').fill(stdout.trim());
  }
  const response = page.waitForResponse(
    (r) =>
      new URL(r.url()).pathname === `/api/${portal}/v1/login` &&
      r.request().method() === 'POST',
  );
  await (
    portal === 'admin'
      ? page.getByRole('button', { exact: true, name: 'login' })
      : page.getByTestId('user-login-submit')
  ).click();
  const result = await response;
  expect(result.status()).toBe(200);
  const body = await result.json();
  expect(body.access_token).toBeTruthy();
  await expect(page).not.toHaveURL(/\/auth\/login/);
  return { Authorization: `Bearer ${body.access_token}` };
}
const listURL = /\/api\/admin\/v1\/line-groups(?:\?|$)/;
const rowWithIP = (page: Page, grid: string, ip: string) =>
  page.getByTestId(grid).locator('tbody tr').filter({ hasText: ip });
async function seedMode(mode: string) {
  await execute(
    'go',
    [
      '-C',
      '../../../backend',
      'test',
      '-tags=integration,m403_review',
      '-count=1',
      '-run',
      `^${mode}$`,
      './app/admin/service/internal/data',
    ],
    {
      env: {
        ...process.env,
        CDN_M403_UI_DEPENDENCIES: new URL(
          '../.cache/review/M4-03-final/ui-dependencies.json',
          import.meta.url,
        ).pathname,
      },
    },
  );
}

test('M4-03 group loading, empty and retry states use the real list', async ({
  page,
}) => {
  await login(page);
  let release!: () => void;
  const gate = new Promise<void>((resolve) => {
    release = resolve;
  });
  let intercepted = false;
  await page.route(listURL, async (route) => {
    intercepted = true;
    await gate;
    await route.continue();
  });
  await page.goto('/admin/#/cdn/line-groups');
  await expect.poll(() => intercepted).toBe(true);
  await expect(
    page.getByTestId('lines-grid').locator('.vxe-table--loading'),
  ).toBeVisible();
  const loaded = page.waitForResponse(listURL);
  release();
  expect(await status(loaded)).toBe(200);
  await page.unroute(listURL);
  await expect(
    page.getByTestId('lines-grid').locator('.vxe-body--row'),
  ).toHaveCount(0);
  await page.route(listURL, (route) =>
    route.fulfill({
      body: JSON.stringify({
        message: 'FAKE_M403 list failure',
        reason: 'FAKE_M403_LIST_FAILURE',
      }),
      contentType: 'application/json',
      status: 503,
    }),
  );
  await page.reload();
  await expect(page.getByTestId('lines-error')).toBeVisible();
  await page.unroute(listURL);
  await page.getByTestId('lines-error').getByRole('button').click();
  await expect(page.getByTestId('lines-error')).toHaveCount(0);
});

test('M4-03 unbound members, weights and fallback conflict', async ({
  page,
}) => {
  test.setTimeout(180_000);
  const errors: string[] = [];
  page.on('pageerror', (e) => errors.push(e.name));
  page.on('console', (message) => {
    if (message.text().includes('Failed to resolve component'))
      errors.push('component-resolution');
  });
  const headers = await login(page);
  for (const path of [
    '/api/admin/v1/license-runtime/check',
    '/api/admin/v1/permissions/sync:perms',
  ])
    expect(await status(page.request.post(path, { data: {}, headers }))).toBe(
      200,
    );
  await page.goto('/admin/#/cdn/line-groups');
  const existing = await readBody(
    page.request.get('/api/admin/v1/line-groups', { headers }),
  );
  if (existing.items.length === 0) {
    await page.getByTestId('lines-create').click();
    await page.getByTestId('line-name').fill('FAKE M403 browser group');
    await page.getByTestId('line-label').fill('m403-ui');
    await page.getByTestId('line-area').last().click();
    await page.getByTitle('FAKE_M403 UI area', { exact: true }).click();
    const created = page.waitForResponse(
      (r) =>
        new URL(r.url()).pathname === '/api/admin/v1/line-groups' &&
        r.request().method() === 'POST',
    );
    await page.getByRole('button', { name: /^保\s*存$/ }).click();
    expect(await status(created)).toBe(200);
  } else {
    // Reuse the group whose creation already passed before a locator failure.
    // Never reset data or repeat writes against a completed retained candidate.
    expect(existing.items).toHaveLength(1);
    expect(existing.items[0].resolveLabel).toBe('m403-ui');
    expect(existing.items[0].name).toBe('FAKE M403 browser group');
  }
  await page.getByTestId('lines-configure').click();
  await expect(page.getByTestId('line-validation')).toContainText(
    '未绑定根域名',
  );
  await expect(
    page.getByTestId('line-members').locator('tbody tr[data-row-key]'),
  ).toHaveCount(0);
  for (const ip of ['192.0.2.120', '192.0.2.121', '192.0.2.122'])
    await rowWithIP(page, 'line-candidates', ip).getByRole('checkbox').check();
  await page.getByTestId('line-add').click();
  await expect(
    page.getByTestId('line-members').locator('tbody tr[data-row-key]'),
  ).toHaveCount(3);
  await rowWithIP(page, 'line-members', '192.0.2.121')
    .getByRole('checkbox')
    .check();
  await page.getByRole('button', { name: /^备\s*用$/ }).click();
  await page.getByRole('button', { exact: true, name: '设为备用默认' }).click();
  await page.getByLabel('权重', { exact: true }).fill('10');
  await page.getByRole('button', { exact: true, name: '设置权重' }).click();
  await page.getByTestId('line-dns-line').click();
  await page
    .getByTestId('line-dns-line')
    .getByRole('combobox')
    .fill('CN_TELECOM');
  await page.getByTitle('CN_TELECOM', { exact: true }).click();
  await rowWithIP(page, 'line-candidates', '192.0.2.121')
    .getByRole('checkbox')
    .check();
  await page.getByTestId('line-add').click();
  await rowWithIP(page, 'line-members', '192.0.2.121')
    .getByRole('checkbox')
    .check();
  await page.getByRole('button', { exact: true, name: '设为备用默认' }).click();
  const rejected = page.waitForResponse(
    (r) =>
      /\/line-groups\/\d+\/members$/.test(new URL(r.url()).pathname) &&
      r.request().method() === 'PUT',
  );
  await page.getByRole('button', { name: /^保\s*存$/ }).click();
  expect(await status(rejected)).toBe(400);
  await expect(page.getByTestId('line-members-error')).toBeVisible();
  await page.getByLabel('权重', { exact: true }).fill('10');
  await page.getByRole('button', { exact: true, name: '设置权重' }).click();
  const saved = page.waitForResponse(
    (r) =>
      /\/line-groups\/\d+\/members$/.test(new URL(r.url()).pathname) &&
      r.request().method() === 'PUT',
  );
  await page.getByRole('button', { name: /^保\s*存$/ }).click();
  const first = await saved;
  expect(first.status()).toBe(200);
  const state = await first.json();
  expect(state.members).toHaveLength(4);
  expect(state.targets).toHaveLength(0);
  expect(state.group.validationStatus).toBe(
    'LINE_VALIDATION_STATUS_PENDING_ROOT',
  );
  expect(errors).toEqual([]);
});

test('M4-03 frozen rows preserve edits to other nodes', async ({ page }) => {
  test.setTimeout(120_000);
  const headers = await login(page);
  const groups = await readBody(
    page.request.get('/api/admin/v1/line-groups', { headers }),
  );
  const group = groups.items.find(
    (row: { resolveLabel: string }) => row.resolveLabel === 'm403-ui',
  );
  expect(group).toBeTruthy();
  const before = await readBody(
    page.request.get(`/api/admin/v1/line-groups/${group.id}/configuration`, {
      headers,
    }),
  );
  expect(before.members).toHaveLength(4);
  if (!before.members.some((member: { frozen: boolean }) => member.frozen))
    await seedMode('TestM403FreezeBrowserNode');
  await page.goto('/admin/#/cdn/line-groups');
  await page.getByTestId('lines-configure').click();
  await expect(
    page.getByText(
      '禁用或生命周期进行中的节点成员不可新增、修改或移除；请先启用节点。其他节点成员仍可编辑。',
    ),
  ).toBeVisible();
  await expect(page.getByTestId('line-dns-line')).toContainText('DEFAULT');
  await expect(
    rowWithIP(page, 'line-members', '192.0.2.121').getByRole('checkbox'),
  ).toBeDisabled();
  await rowWithIP(page, 'line-members', '192.0.2.120')
    .getByRole('checkbox')
    .check();
  await page.getByLabel('权重', { exact: true }).fill('20');
  await page.getByRole('button', { exact: true, name: '设置权重' }).click();
  const updated = page.waitForResponse(
    (r) =>
      /\/line-groups\/\d+\/members$/.test(new URL(r.url()).pathname) &&
      r.request().method() === 'PUT',
  );
  await page.getByRole('button', { name: /^保\s*存$/ }).click();
  expect(await status(updated)).toBe(200);
  const updatedGroups = await readBody(
    page.request.get('/api/admin/v1/line-groups', { headers }),
  );
  const updatedGroup = updatedGroups.items.find(
    (row: { resolveLabel: string }) => row.resolveLabel === 'm403-ui',
  );
  expect(
    await status(
      page.request.delete(
        `/api/admin/v1/line-groups/${updatedGroup.id}?revision=${updatedGroup.revision}`,
        { headers },
      ),
    ),
  ).toBe(409);
  await seedMode('TestM403RetainedBrowserBusiness');
  await page.screenshot({
    fullPage: true,
    path: '.cache/review/M4-03-final/lines-final.png',
  });
});

test('M4-03 retained UI reuse is read-only', async ({ page }) => {
  const errors: string[] = [];
  page.on('pageerror', (error) => errors.push(error.name));
  page.on('console', (message) => {
    if (message.text().includes('Failed to resolve component'))
      errors.push('component-resolution');
  });
  const headers = await login(page);
  const groups = await readBody(
    page.request.get('/api/admin/v1/line-groups', { headers }),
  );
  expect(groups.items).toHaveLength(1);
  const group = groups.items[0];
  expect(group.resolveLabel).toBe('m403-ui');
  const config = await readBody(
    page.request.get(`/api/admin/v1/line-groups/${group.id}/configuration`, {
      headers,
    }),
  );
  expect(config.members).toHaveLength(4);
  expect(config.targets).toHaveLength(0);
  expect(config.group.validationStatus).toBe(
    'LINE_VALIDATION_STATUS_PENDING_ROOT',
  );
  expect(
    config.members.filter((member: { frozen: boolean }) => member.frozen),
  ).toHaveLength(2);
  await page.goto('/admin/#/cdn/line-groups');
  await page.getByTestId('lines-configure').click();
  await expect(page.getByTestId('line-validation')).toContainText(
    '未绑定根域名',
  );
  await expect(
    rowWithIP(page, 'line-members', '192.0.2.121').getByRole('checkbox'),
  ).toBeDisabled();
  await expect(
    rowWithIP(page, 'line-members', '192.0.2.120').getByRole('spinbutton'),
  ).toHaveValue('20');
  await expect(
    rowWithIP(page, 'line-members', '192.0.2.121').getByRole('spinbutton'),
  ).toHaveValue('10');
  const lineSelect = page.getByTestId('line-dns-line');
  await lineSelect.getByRole('combobox').fill('CN_TELECOM');
  await page.getByTitle('CN_TELECOM', { exact: true }).click();
  await expect(
    page.getByTestId('line-members').locator('tbody tr[data-row-key]'),
  ).toHaveCount(1);
  await expect(
    rowWithIP(page, 'line-members', '192.0.2.121').getByRole('spinbutton'),
  ).toHaveValue('10');
  await lineSelect.getByRole('combobox').fill('DEFAULT');
  await page.getByTitle('DEFAULT', { exact: true }).click();
  await seedMode('TestM403RetainedBrowserBusiness');
  expect(errors).toEqual([]);
  await page.screenshot({
    fullPage: true,
    path: '.cache/review/M4-03-final/lines-members-final.png',
  });
});

test('M4-03 viewer reads, finance and customer are denied, writes require permission', async ({
  page,
}) => {
  test.setTimeout(120_000);
  for (const [username, portal, read, write] of [
    ['m203-viewer', 'admin', 200, 403],
    ['m203-finance', 'admin', 403, 403],
    ['m201-customer', 'user', 401, 401],
  ] as const) {
    const headers = await login(page, portal, username);
    expect(
      await status(page.request.get('/api/admin/v1/line-groups', { headers })),
    ).toBe(read);
    expect(
      await status(
        page.request.post('/api/admin/v1/line-groups', {
          data: { data: { name: 'FAKE_M403 forbidden' } },
          headers,
        }),
      ),
    ).toBe(write);
    if (read === 200) {
      await page.goto('/admin/#/cdn/line-groups');
      await expect(page.getByTestId('lines-grid')).toBeVisible();
      await expect(page.getByTestId('lines-create')).toHaveCount(0);
    }
  }
});
