import type {
  APIResponse,
  Response as BrowserResponse,
  Page,
} from '@playwright/test';

import { execFile } from 'node:child_process';
import { readFile } from 'node:fs/promises';
import process from 'node:process';
import { promisify } from 'node:util';

import { expect } from '@playwright/test';

import {
  loginDNS as login,
  readBrowserDependency,
  dnsTest as test,
} from './browser-dependencies';

const execute = promisify(execFile);
async function status(pending: Promise<APIResponse | BrowserResponse>) {
  const response = await pending;
  return response.status();
}
async function body(pending: Promise<APIResponse | BrowserResponse>) {
  const response = await pending;
  return response.json();
}
async function nativeState() {
  const runtime = await readBrowserDependency('dns');
  if (!runtime.nativeDNSFile)
    throw new Error('Missing current native DNS state');
  return JSON.parse(await readFile(runtime.nativeDNSFile, 'utf8'));
}
test.use({
  screenshot: 'off',
  trace: 'off',
  video: 'off',
});

async function save(page: Page, path: string, method = 'POST', status = 200) {
  const pending = page.waitForResponse(
    (r) =>
      new URL(r.url()).pathname === path && r.request().method() === method,
    { timeout: 20_000 },
  );
  await page
    .locator('[role="dialog"]:visible')
    .getByRole('button', { name: /保\s*存|Save/ })
    .click();
  const result = await pending;
  expect(result.status()).toBe(status);
  return result;
}

test('M4-02 real identity, encrypted account CRUD, exact zone, worker readback and U-057 ownership', async ({
  page,
}, testInfo) => {
  const runtime = await readBrowserDependency('dns');
  test.setTimeout(180_000);
  const errors: string[] = [];
  page.on('pageerror', (e) => errors.push(e.name));
  page.on('console', (message) => {
    if (message.text().includes('Failed to resolve component'))
      errors.push('component-resolution');
  });
  const session = await login(page, 'admin', 'admin');
  const headers = { Authorization: `Bearer ${session.access_token}` };
  for (const path of [
    '/api/admin/v1/license-runtime/check',
    '/api/admin/v1/permissions/sync:perms',
  ])
    expect(await status(page.request.post(path, { data: {}, headers }))).toBe(
      200,
    );
  await page.goto('/admin/#/cdn/dns/accounts');
  await expect(page.getByTestId('dns-account-grid')).toBeVisible();
  await page.getByTestId('dns-account-create').click();
  await page.getByTestId('dns-name').fill('FAKE M402 UI');
  await page.getByTestId('dns-ttl').fill('600');
  await page
    .getByTestId('dns-key-api_token')
    .fill('FAKE_M402_BROWSER_TOKEN_1234');
  const created = await save(page, '/api/admin/v1/dns-accounts');
  const account = await created.json();
  expect(typeof account.id).toBe('string');
  expect(account.credentialsJson).toBeUndefined();
  expect(account.credentialsSet).toBe(true);
  expect(account.credentialsLastFour.api_token).toBe('1234');
  await expect(page.locator('[role="dialog"]:visible')).toHaveCount(0);
  const connection = page.waitForResponse((r) =>
    r.url().includes('/test-connection'),
  );
  await page
    .getByTestId('dns-test-connection')
    .filter({ visible: true })
    .first()
    .click();
  expect(await status(connection)).toBe(200);
  await page
    .getByTestId('dns-account-edit')
    .filter({ visible: true })
    .first()
    .click();
  await expect(
    page
      .locator('[role="dialog"]:visible')
      .getByRole('button', { name: /保\s*存|Save/ }),
  ).toBeVisible();
  await page.getByTestId('dns-remark').fill('FAKE metadata only');
  const updated = await save(
    page,
    `/api/admin/v1/dns-accounts/${account.id}`,
    'PUT',
  );
  expect(updated.request().postDataJSON().data.credentialsJson).toBeUndefined();
  await page.goto('/admin/#/cdn/dns/root-domains');
  await page.getByTestId('dns-root-create').click();
  await page.getByTestId('dns-domain').fill('missing.example.invalid');
  await page.getByTestId('dns-account').last().click();
  await page
    .locator('.ant-select-dropdown:visible')
    .getByText('FAKE M402 UI (cloudflare)', { exact: true })
    .click();
  await save(page, '/api/admin/v1/root-domains', 'POST', 503);
  await expect(page.getByTestId('dns-drawer-error')).toBeVisible();
  await page.getByTestId('dns-domain').fill('EXAMPLE.TEST.');
  const root = await body(save(page, '/api/admin/v1/root-domains'));
  expect(root.domain).toBe('example.test');
  expect(root.zoneId).toBe('FAKE_M402_ZONE');
  expect(
    await status(
      page.request.delete(`/api/admin/v1/dns-accounts/${account.id}`, {
        headers,
      }),
    ),
  ).toBe(409);
  // The trusted fixture producer enqueues desired state. The actual task process performs effects.
  await execute(
    'go',
    [
      '-C',
      'backend',
      'test',
      '-tags=integration,m402_review',
      '-count=1',
      '-run',
      '^TestM402SeedBrowserDesired$',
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
  await expect
    .poll(
      async () => {
        const response = await page.request.get('/api/admin/v1/dns-records', {
          headers,
        });
        const body = await response.json();
        return body.items?.filter(
          (r: { intentGeneration: string; readbackGeneration: string }) =>
            r.intentGeneration !== '0' || r.readbackGeneration !== '0',
        ).length;
      },
      { timeout: 45_000 },
    )
    .toBe(3);
  await page.goto('/admin/#/cdn/dns/records');
  await expect(page.getByTestId('dns-records-grid')).toBeVisible();
  await page
    .getByTestId('dns-ownership-open')
    .filter({ visible: true })
    .first()
    .click();
  const native = await nativeState();
  const record = Object.values(native.records).find(
    (r: any) => r.name === 'unknown.example.test',
  ) as { id: string };
  expect(Boolean(record)).toBe(true);
  await page.getByTestId('dns-ownership-id').fill(record.id);
  await page.getByTestId('dns-ownership-preview').click();
  await expect(page.getByTestId('dns-ownership-object')).toContainText(
    '当前完整原生对象',
  );
  const before = await nativeState();
  await page.getByTestId('dns-ownership-confirm').check();
  await expect(page.getByTestId('dns-ownership-confirm')).toBeChecked();
  const confirmed = page.waitForResponse(
    (r) => r.url().endsWith('/ownership/confirm'),
    { timeout: 20_000 },
  );
  await page
    .locator('[role="dialog"]:visible')
    .getByRole('button', { exact: true, name: '确认创建归属并恢复' })
    .click();
  expect(await status(confirmed)).toBe(200);
  await expect(page.locator('[role="dialog"]:visible')).toHaveCount(0);
  const final = await body(
    page.request.get('/api/admin/v1/dns-records', { headers }),
  );
  expect(final.items).toHaveLength(3);
  for (const row of final.items)
    expect(row.desiredGeneration).toBe(row.readbackGeneration);
  await expect
    .poll(
      async () => {
        const current = await body(
          page.request.get('/api/admin/v1/dns-records', { headers }),
        );
        return current.items.every(
          (row: { taskStatus: string }) => row.taskStatus === 'SUCCEEDED',
        );
      },
      { timeout: 90_000 },
    )
    .toBe(true);
  const after = await nativeState();
  expect(after.creates).toBe(3);
  expect(after.updates).toBe(before.updates);
  expect(after.deletes).toBe(0);
  expect(
    await status(
      page.request.delete(`/api/admin/v1/root-domains/${root.id}`, { headers }),
    ),
  ).toBe(409);
  await page.getByRole('textbox').first().fill('unknown.example.test');
  await page.getByRole('button', { name: /查\s*询/ }).click();
  await expect(
    page.locator('.vxe-table--main-wrapper .vxe-body--row'),
  ).toHaveCount(1);
  expect(errors).toEqual([]);
  await page.screenshot({
    fullPage: true,
    path: testInfo.outputPath('dns-readback.png'),
  });
});

// In the default gate the real workflow above produces this run's original state.
// This second pass reads those exact objects/counters; it never imports historical data.
test('M4-02 retained UI reuse keeps all original readback generations and native effects', async ({
  page,
}, testInfo) => {
  await login(page, 'admin', 'admin');
  const loaded = page.waitForResponse(
    (r) => new URL(r.url()).pathname === '/api/admin/v1/dns-records',
  );
  await page.goto('/admin/#/cdn/dns/records');
  const responseBody = await body(loaded);
  const rows = responseBody.items;
  expect(rows).toHaveLength(3);
  for (const row of rows) {
    expect(row.desiredGeneration).toBe(row.readbackGeneration);
    expect(row.taskStatus).toBe('SUCCEEDED');
  }
  await expect(page.getByTestId('dns-ownership-open')).toHaveCount(0);
  await page
    .getByRole('textbox', { exact: true, name: '完整记录名' })
    .fill('unknown.example.test');
  await page.getByRole('button', { name: /查\s*询/ }).click();
  const row = page.locator('.vxe-table--main-wrapper .vxe-body--row');
  await expect(row).toHaveCount(1);
  await expect(row).toContainText('已回读确认');
  await expect(row).toContainText('SUCCEEDED');
  await page
    .locator('.vxe-table--main-wrapper .vxe-table--body-wrapper')
    .evaluate((element) => {
      element.scrollLeft = element.scrollWidth;
    });
  const native = await nativeState();
  expect(native.creates).toBe(3);
  expect(native.updates).toBe(0);
  expect(native.deletes).toBe(0);
  await page.screenshot({
    fullPage: true,
    path: testInfo.outputPath('dns-readback.png'),
  });
});

test('M4-02 list loading, network failure retry and actual empty filtering', async ({
  page,
}) => {
  await login(page, 'admin', 'admin');
  const path = '**/api/admin/v1/dns-accounts*';
  await page.route(path, (route) => route.abort('failed'));
  await page.goto('/admin/#/cdn/dns/accounts');
  await expect(page.getByTestId('dns-account-error')).toBeVisible();
  await page.unroute(path);
  await page.getByTestId('dns-account-error').getByRole('button').click();
  await expect(
    page.locator('.vxe-table--main-wrapper .vxe-body--row'),
  ).toHaveCount(1);
  await page
    .getByRole('textbox', { exact: true, name: '名称' })
    .fill('FAKE M402 no match');
  await page.getByRole('button', { name: /查\s*询/ }).click();
  await expect(
    page.locator('.vxe-table--main-wrapper .vxe-body--row'),
  ).toHaveCount(0);
  let release = () => {};
  const hold = new Promise<void>((resolve) => {
    release = resolve;
  });
  await page.route(
    path,
    async (route) => {
      await hold;
      await route.continue();
    },
    { times: 1 },
  );
  try {
    await page.getByRole('textbox', { exact: true, name: '名称' }).fill('');
    const requested = page.waitForRequest(
      (r) => new URL(r.url()).pathname === '/api/admin/v1/dns-accounts',
    );
    await page.getByRole('button', { name: /查\s*询/ }).click();
    await requested;
    await expect(
      page.locator(
        '.vxe-loading--custom-wrapper.is--visible, .vxe-table--loading.is--visible',
      ),
    ).toHaveCount(1);
  } finally {
    release();
  }
  await expect(
    page.locator('.vxe-table--main-wrapper .vxe-body--row'),
  ).toHaveCount(1);
});

test('M4-02 viewer can inspect but cannot mutate, user token cannot cross admin portal', async ({
  page,
}) => {
  for (const [username, portal, expectedStatus] of [
    ['m203-viewer', 'admin', 403],
    ['m203-finance', 'admin', 403],
    ['m201-customer', 'user', 401],
  ] as const) {
    await page.context().clearCookies();
    await page.goto('about:blank');
    await page.goto('/admin/');
    await page.evaluate(() => {
      localStorage.clear();
      sessionStorage.clear();
    });
    const session = await login(page, portal, username);
    const headers = { Authorization: `Bearer ${session.access_token}` };
    for (const path of [
      '/api/admin/v1/dns-accounts',
      '/api/admin/v1/root-domains',
      '/api/admin/v1/dns-records/1/ownership/confirm',
    ])
      expect(await status(page.request.post(path, { data: {}, headers }))).toBe(
        expectedStatus,
      );
    if (username === 'm203-viewer') {
      expect(
        await status(
          page.request.get('/api/admin/v1/dns-accounts', { headers }),
        ),
      ).toBe(200);
      await page.goto('/admin/#/cdn/dns/accounts');
      await expect(page.getByTestId('dns-account-grid')).toBeVisible();
      await expect(page.getByTestId('dns-account-create')).toHaveCount(0);
      await expect(page.getByTestId('dns-account-edit')).toHaveCount(0);
    }
  }
});
