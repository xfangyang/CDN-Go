import type { Page } from '@playwright/test';

import { execFileSync } from 'node:child_process';

import { expect, test } from '@playwright/test';

import { readRuntime } from './helpers';
import { login } from './m2-helpers';

async function sql(statement: string, database = 'cdn_go_e2e') {
  const runtime = await readRuntime();
  if (!/^cdn-go-e2e-[\da-f]{24}-postgres$/.test(runtime.postgresContainer))
    throw new Error('Missing isolated database container');
  return execFileSync(
    'docker',
    [
      'exec',
      '-i',
      runtime.postgresContainer,
      'psql',
      '-U',
      'e2e',
      '-d',
      database,
      '-At',
      '-v',
      'ON_ERROR_STOP=1',
    ],
    { encoding: 'utf8', input: statement },
  ).trim();
}
async function licensePage(page: Page) {
  const result = await login(page, 'admin', 'admin');
  await page.goto('/admin/#/cdn/license');
  await expect(page.getByTestId('master-license')).toBeVisible();
  return { Authorization: `Bearer ${result.access_token}` };
}
function quote(value: string) {
  return `'${value.replaceAll("'", "''")}'`;
}

test('M2-06 license page loading/error/retry and real activation, immediate check, empty state and secret clearing', async ({
  page,
}) => {
  await licensePage(page);
  await expect(page.getByTestId('license-mode')).toHaveText('正常');
  let release = () => {};
  const hold = new Promise<void>((resolve) => {
    release = resolve;
  });
  await page.route('**/api/admin/v1/license-runtime', async (route) => {
    await hold;
    await route.continue();
  });
  await page.reload();
  try {
    await expect(page.getByTestId('license-loading')).toBeVisible();
  } finally {
    release();
  }
  await expect(page.getByTestId('license-mode')).toHaveText('正常');
  await page.unroute('**/api/admin/v1/license-runtime');
  await page.route('**/api/admin/v1/license-runtime', (route) =>
    route.fulfill({
      body: '{"code":503,"reason":"TEST_ONLY_UNAVAILABLE","message":"test-only unavailable"}',
      contentType: 'application/json',
      status: 503,
    }),
  );
  await page.reload();
  await expect(page.getByTestId('license-load-error')).toBeVisible();
  await page.unroute('**/api/admin/v1/license-runtime');
  await page.getByTestId('license-retry').click();
  await expect(page.getByTestId('license-load-error')).toHaveCount(0);
  const original = JSON.parse(
    await sql(
      "SELECT json_build_object('signed',encode(signed_grant,'hex'),'license',license_id::text,'generation',binding_generation::text,'trusted',last_trusted_at::text)::text FROM cdn_license_runtime WHERE id=1;",
    ),
  ) as Record<string, string>;
  try {
    await sql(
      "UPDATE cdn_license_runtime SET signed_grant=NULL,license_id=0,binding_generation=0,blocked_reason='',last_error='' WHERE id=1;",
    );
    await page.getByTestId('license-refresh').click();
    await expect(page.getByTestId('license-empty')).toBeVisible();
    await expect(page.getByTestId('license-banner')).toBeVisible();
    await page
      .getByTestId('license-activation-code')
      .fill('TEST-ONLY-INVALID-CODE');
    await page.getByTestId('license-activate').click();
    await expect(page.getByTestId('license-activation-error')).toBeVisible();
    await expect(page.getByTestId('license-activation-code')).toHaveValue('');
    const runtime = await readRuntime();
    await page
      .getByTestId('license-activation-code')
      .fill(runtime.masterActivationCode);
    await page.getByTestId('license-activate').click();
    await expect(page.getByTestId('license-mode')).toHaveText('正常');
    await expect(page.getByTestId('license-activation-code')).toHaveValue('');
    await expect(page.getByTestId('license-empty')).toHaveCount(0);
    const checked = page.waitForResponse(
      (r) =>
        new URL(r.url()).pathname === '/api/admin/v1/license-runtime/check',
    );
    await page.getByTestId('license-check').click();
    const checkedResponse = await checked;
    expect(checkedResponse.status()).toBe(200);
    const audit = await sql(
      "SELECT COALESCE(string_agg(request_body::text,''),'') FROM sys_api_audit_logs WHERE path LIKE '%license-runtime%';",
    );
    expect(audit).not.toContain(runtime.masterActivationCode);
  } finally {
    await sql(
      `UPDATE cdn_license_runtime SET signed_grant=decode(${quote(original.signed || '')},'hex'),license_id=${original.license},binding_generation=${original.generation},last_trusted_at=${quote(original.trusted || '')}::timestamptz,blocked_reason='',last_error='' WHERE id=1;`,
    );
  }
});

test('M2-06 real suspension blocks existing modules and uploads; queries, security and user mode privacy remain available', async ({
  browser,
  page,
}) => {
  const headers = await licensePage(page);
  const current = await page.request.get('/api/admin/v1/license-runtime', {
    headers,
  });
  expect(current.status()).toBe(200);
  const grant = await current.json();
  expect(/^\d+$/.test(grant.licenseId)).toBe(true);
  try {
    await sql(
      `UPDATE lic_licenses SET status='SUSPENDED' WHERE id=${grant.licenseId};`,
      'cdn_go_e2e_license',
    );
    await page.getByTestId('license-check').click();
    await expect(page.getByTestId('license-mode')).toHaveText('只读');
    await expect(page.getByTestId('license-banner')).toBeVisible();
    for (const path of [
      '/api/admin/v1/user-groups',
      '/api/admin/v1/customers',
      '/api/admin/v1/roles',
      '/api/admin/v1/permissions',
      '/api/admin/v1/menus',
      '/api/admin/v1/configs',
      '/api/admin/v1/files',
      '/api/admin/v1/announcements',
      '/api/admin/v1/internal-message/send',
    ]) {
      const response = await page.request.post(path, { data: {}, headers });
      expect(response.status(), path).toBe(403);
      const rejectedBody = await response.json();
      expect(rejectedBody.reason).toBe('LICENSE_READ_ONLY');
    }
    const upload = await page.request.post('/api/admin/v1/file/upload', {
      data: 'TEST ONLY malformed upload body',
      headers: {
        ...headers,
        'Content-Type': 'multipart/form-data; boundary=TEST-ONLY',
      },
    });
    expect(upload.status()).toBe(403);
    const uploadBody = await upload.json();
    expect(uploadBody.reason).toBe('LICENSE_READ_ONLY');
    const security = await page.request.get('/api/admin/v1/mfa/status', {
      headers,
    });
    expect(security.status()).toBe(200);
    const userContext = await browser.newContext({
      baseURL: 'https://127.0.0.1:7794/',
      ignoreHTTPSErrors: true,
    });
    try {
      const userPage = await userContext.newPage();
      const customer = await login(userPage, 'user', 'm206-customer');
      const mode = await userPage.request.get('/api/user/v1/license-mode', {
        headers: { Authorization: `Bearer ${customer.access_token}` },
      });
      expect(mode.status()).toBe(200);
      const data = await mode.json();
      expect(Object.keys(data).sort()).toEqual(['mode', 'reason', 'writable']);
      expect(data.reason).toBe('LICENSE_READ_ONLY');
      const rejected = await userPage.request.get(
        '/api/admin/v1/license-runtime',
        { headers: { Authorization: `Bearer ${customer.access_token}` } },
      );
      // R-AUTH-08: this valid customer token is rejected by the admin audience gate before permission evaluation.
      expect(rejected.status()).toBe(401);
    } finally {
      await userContext.close();
    }
  } finally {
    await sql(
      `UPDATE lic_licenses SET status='ACTIVE' WHERE id=${grant.licenseId};`,
      'cdn_go_e2e_license',
    );
    const restored = await page.request.post(
      '/api/admin/v1/license-runtime/check',
      { data: {}, headers },
    );
    expect(restored.status()).toBe(200);
  }
});
