import { expect, test } from '@playwright/test';

import { readRuntime } from './helpers';
import { login } from './m2-helpers';

test('M2-08 R-SEC-01 distinct .test hosts serve real portals and reject cross-host namespaces', async ({
  page,
}) => {
  const runtime = await readRuntime();
  const admin = await page.goto(`${runtime.masterDomainAdminURL}/admin/`);
  expect(admin?.status()).toBe(200);
  await expect(page.locator('input[autocomplete="username"]')).toBeVisible();
  const user = await page.goto(`${runtime.masterDomainUserURL}/auth/login`);
  expect(user?.status()).toBe(200);
  await expect(page.getByTestId('user-username')).toBeVisible();
  expect(await page.evaluate(() => window.isSecureContext)).toBe(true);
  for (const address of [
    `${runtime.masterDomainUserURL}/admin/`,
    `${runtime.masterDomainUserURL}/api/admin/v1/captcha`,
    `${runtime.masterDomainAdminURL}/api/user/v1/captcha`,
  ]) {
    const response = await page.goto(address);
    expect(response?.status()).toBe(404);
  }
});

test('M2-08 R-SEC-01 portal verifies TLS Host and rejects IP, foreign and forwarded authorities', async ({
  page,
}) => {
  await page.goto('/admin/');
  await expect(page.locator('input[autocomplete="username"]')).toBeVisible();
  expect(await page.evaluate(() => window.isSecureContext)).toBe(true);
  for (const host of ['127.0.0.1:7794', 'foreign.cdn.test:7794']) {
    const response = await page.request.get('/api/admin/v1/captcha', {
      headers: {
        Forwarded: 'host=localhost:7794;proto=https',
        Host: host,
        'X-Forwarded-Host': 'localhost:7794',
        'X-Forwarded-Proto': 'https',
      },
    });
    expect(response.status()).toBe(404);
  }
  for (const path of [
    '/agent/v1/register',
    '/monitor/v1/report',
    '/debug/pprof/',
  ]) {
    const response = await page.request.get(path);
    expect(response.status(), path).toBe(404);
  }
});

test('M2-08 U-029 site displays effective readonly domains and rejects API edits', async ({
  page,
}) => {
  await login(page, 'admin', 'admin');
  const pending = page.waitForResponse(
    (r) =>
      new URL(r.url()).pathname === '/api/admin/v1/settings/sections/site' &&
      r.request().method() === 'GET',
  );
  await page.goto('/admin/#/cdn/settings');
  const response = await pending;
  expect(response.status()).toBe(200);
  const body = await response.json();
  const { authorization } = await response.request().allHeaders();
  for (const field of ['adminDomain', 'userDomain']) {
    const input = page.getByTestId(`setting-${field}`);
    await expect(input).toHaveValue('localhost');
    await expect(input).not.toBeEditable();
    const rejected = await page.request.put(
      '/api/admin/v1/settings/sections/site',
      {
        data: {
          data: { values: { [field]: 'tampered.cdn.test' } },
          revision: body.revision,
          updateMask: field,
        },
        headers: { Authorization: authorization || '' },
      },
    );
    expect(rejected.status()).toBe(400);
  }
  await expect(page.getByTestId('setting-name')).toBeEditable();
  const current = await page.request.get(
    '/api/admin/v1/settings/sections/site',
    { headers: { Authorization: authorization || '' } },
  );
  expect(current.status()).toBe(200);
  const after = await current.json();
  expect(after.values.adminDomain).toBe('localhost');
  expect(after.values.userDomain).toBe('localhost');
  expect(after.revision).toBe(body.revision);
});

test('M2-08 R-SEC-01 notification credentials stay write-only across real responses and blank edits', async ({
  page,
}) => {
  const session = await login(page, 'admin', 'admin');
  const secret = 'TEST-ONLY-M208-webhook-secret-2288';
  const address =
    'https://hooks.example.invalid/?key=TEST-ONLY-M208-url-token-2299';
  const name = 'test-only-M208-write-only-channel';
  const created = await page.request.post(
    '/api/admin/v1/notification-channels',
    {
      data: {
        data: { enabled: true, name, type: 'WEBHOOK', webhookUrl: address },
        webhookSecret: secret,
      },
      headers: { Authorization: `Bearer ${session.access_token}` },
    },
  );
  expect(created.status()).toBe(200);
  const channel = await created.json();
  expect(channel.hasWebhookSecret).toBe(true);
  expect(channel.webhookSecretLastFour).toBe('2288');
  expect(channel.hasWebhookUrl).toBe(true);
  expect(channel.webhookUrlLastFour).toBe('2299');
  expect(JSON.stringify(channel)).not.toContain(secret);
  expect(JSON.stringify(channel)).not.toContain(address);
  expect(channel.webhookUrl).toBeUndefined();
  const pending = page.waitForResponse(
    (r) =>
      new URL(r.url()).pathname === '/api/admin/v1/notification-channels' &&
      r.request().method() === 'GET',
  );
  await page.goto('/admin/#/notification/channels');
  const response = await pending;
  expect(response.status()).toBe(200);
  const { authorization } = await response.request().allHeaders();
  const row = page
    .locator('.vxe-table--main-wrapper .vxe-body--row')
    .filter({ hasText: name })
    .first();
  await expect(row).toContainText('2299');
  await expect(row).not.toContainText(address);
  await page
    .locator(
      `.vxe-body--row[rowid="${channel.id}"] [data-testid="channel-edit"]:visible`,
    )
    .first()
    .click();
  await expect(page.getByTestId('channel-webhook-url')).toHaveValue('');
  await expect(page.getByTestId('channel-webhook-secret')).toHaveValue('');
  await page.getByTestId('channel-remark').fill('test-only-M208-preserved');
  const saved = page.waitForResponse(
    (r) =>
      new URL(r.url()).pathname ===
        `/api/admin/v1/notification-channels/${channel.id}` &&
      r.request().method() === 'PUT',
  );
  await page
    .getByRole('dialog')
    .locator('.ant-modal-footer .ant-btn-primary')
    .click();
  const result = await saved;
  expect(result.status()).toBe(200);
  const submitted = result.request().postDataJSON();
  expect(submitted.data.webhookUrl).toBeUndefined();
  expect(submitted.webhookSecret).toBeUndefined();
  const after = await page.request.get(
    `/api/admin/v1/notification-channels/${channel.id}`,
    { headers: { Authorization: authorization || '' } },
  );
  expect(after.status()).toBe(200);
  const updated = await after.json();
  expect(updated.webhookUrlLastFour).toBe('2299');
  expect(updated.webhookSecretLastFour).toBe('2288');
  expect(updated.remark).toBe('test-only-M208-preserved');
});

test('M2-08 redirect is canonical and communication TLS listener contains no portal or SPA', async ({
  page,
}) => {
  const runtime = await readRuntime();
  const redirect = await page.request.get(
    new URL('/admin/?test-only=1', runtime.masterHTTPURL).href,
    { maxRedirects: 0 },
  );
  expect(redirect.status()).toBe(308);
  expect(redirect.headers().location).toBe(
    'https://localhost:7794/admin/?test-only=1',
  );
  const foreign = await page.request.get(runtime.masterHTTPURL, {
    headers: { Host: 'foreign.example.invalid' },
    maxRedirects: 0,
  });
  expect(foreign.status()).toBe(404);
  expect(foreign.headers().location).toBeUndefined();
  for (const path of [
    '/',
    '/admin/',
    '/api/admin/v1/captcha',
    '/api/user/v1/captcha',
    '/events',
    '/agent/v1/register',
    '/monitor/v1/report',
    '/debug/pprof/',
    '/assets/missing.js',
  ]) {
    const response = await page.request.get(
      new URL(path, runtime.masterCommunicationURL).href,
      { headers: { Authorization: 'Bearer TEST-ONLY-invalid-portal-proof' } },
    );
    expect(response.status(), path).toBe(404);
    expect(response.headers()['content-type']).not.toContain('text/html');
  }
});
