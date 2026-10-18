import type { APIResponse, Page } from '@playwright/test';

import { execFile } from 'node:child_process';
import { promisify } from 'node:util';

import { expect, test } from '@playwright/test';

import { readRuntime } from './helpers';
import { testOnlyTOTP } from './license-helpers';

const execute = promisify(execFile);
async function responseStatus(pending: Promise<APIResponse>) {
  const response = await pending;
  return response.status();
}
async function captchaAnswer(id: string, portal: 'admin' | 'user') {
  const runtime = await readRuntime();
  const { stdout } = await execute('docker', [
    'exec',
    runtime.redisContainer,
    'redis-cli',
    '--raw',
    'GET',
    `${portal === 'user' ? runtime.userCaptchaPrefix : runtime.captchaPrefix}${id}`,
  ]);
  if (!stdout.trim()) throw new Error('The isolated CAPTCHA has no answer');
  return stdout.trim();
}
async function login(page: Page, portal: 'admin' | 'user', username: string) {
  const runtime = await readRuntime();
  const captchaResponse = page.waitForResponse(
    (r) => new URL(r.url()).pathname === `/api/${portal}/v1/captcha`,
  );
  await page.goto(portal === 'user' ? '/auth/login' : '/admin/#/auth/login');
  const loadedCaptcha = await captchaResponse;
  const captcha = await loadedCaptcha.json();
  const answer = await captchaAnswer(captcha.captchaId, portal);
  if (portal === 'user') {
    await page.getByTestId('user-username').fill(username);
    await page.getByTestId('user-password').fill(runtime.password);
    await page.getByTestId('user-captcha-value').fill(answer);
  } else {
    await page.locator('input[autocomplete="username"]').fill(username);
    await page
      .locator('input[autocomplete="current-password"]')
      .fill(runtime.password);
    await page.getByPlaceholder('请输入验证码', { exact: true }).fill(answer);
  }
  const response = page.waitForResponse(
    (r) =>
      new URL(r.url()).pathname === `/api/${portal}/v1/login` &&
      r.request().method() === 'POST',
  );
  await (portal === 'user'
    ? page.getByTestId('user-login-submit').click()
    : page.getByRole('button', { exact: true, name: 'login' }).click());
  const result = await response;
  expect(result.status()).toBe(200);
  expect(result.headers()['cache-control']).toBe('no-store');
  return result.json() as Promise<{
    access_token?: string;
    initialPasswordTicket?: string;
    mfa_operation_id?: string;
  }>;
}

test('M2-01 R-AUTH-01/08 real dual portals reject crossed access and refresh credentials; logout stays isolated', async ({
  context,
  page,
}) => {
  const admin = await login(page, 'admin', 'admin');
  const userPage = await context.newPage();
  const user = await login(userPage, 'user', 'm201-customer');
  await expect(userPage.getByTestId('user-security')).toBeVisible();
  const userToken = user.access_token || '';
  const adminToken = admin.access_token || '';
  expect(Boolean(userToken && adminToken)).toBe(true);
  for (const path of [
    '/api/admin/v1/users',
    '/api/admin/v1/users/42',
    '/api/admin/v1/me',
    '/api/admin/v1/roles',
    '/events?stream=42',
  ]) {
    const denied = await page.request.get(path, {
      headers: { Authorization: `Bearer ${userToken}` },
    });
    expect([401, 403].includes(denied.status())).toBe(true);
  }
  const deniedUpload = await page.request.post('/api/admin/v1/file/upload', {
    data: 'deliberately malformed multipart',
    headers: {
      Authorization: `Bearer ${userToken}`,
      'Content-Type': 'multipart/form-data; boundary=TEST-ONLY',
    },
  });
  expect([401, 403].includes(deniedUpload.status())).toBe(true);
  expect(
    await responseStatus(
      page.request.get('/api/user/v1/me', {
        headers: { Authorization: `Bearer ${adminToken}` },
      }),
    ),
  ).toBe(401);
  const cookies = await context.cookies();
  const adminRefresh = cookies.find((c) => c.name === 'refresh_token');
  const userRefresh = cookies.find((c) => c.name === 'cdn_user_refresh');
  expect(
    Boolean(
      adminRefresh?.httpOnly &&
      adminRefresh.secure &&
      userRefresh?.httpOnly &&
      userRefresh.secure,
    ),
  ).toBe(true);
  expect(adminRefresh?.path).toBe('/api/admin/v1/refresh-token');
  expect(userRefresh?.path).toBe('/api/user/v1/refresh-token');
  const crossed = await page.request.post('/api/user/v1/refresh-token', {
    data: { grant_type: 'refresh_token' },
    headers: { Cookie: `cdn_user_refresh=${adminRefresh?.value}` },
  });
  expect([400, 401, 403].includes(crossed.status())).toBe(true);
  // A crossed attempt must not consume the rightful portal's token pair.
  expect(
    await responseStatus(
      page.request.post('/api/admin/v1/refresh-token', {
        data: { grant_type: 'refresh_token' },
      }),
    ),
  ).toBe(200);
  expect(
    await responseStatus(
      page.request.post('/api/user/v1/refresh-token', {
        data: { grant_type: 'refresh_token' },
      }),
    ),
  ).toBe(200);
  await userPage.reload();
  await expect(userPage.getByTestId('user-security')).toBeVisible();
  await userPage.getByTestId('user-logout').click();
  await expect(userPage).toHaveURL(/\/auth\/login$/);
  expect(
    await responseStatus(
      page.request.post('/api/admin/v1/refresh-token', {
        data: { grant_type: 'refresh_token' },
      }),
    ),
  ).toBe(200);
  expect(
    await responseStatus(
      page.request.post('/api/user/v1/refresh-token', {
        data: { grant_type: 'refresh_token' },
      }),
    ),
  ).toBe(401);
});

test('M2-01 R-AUTH-05 initial administrator can only change password, then must sign in again', async ({
  page,
}) => {
  const restricted = await login(page, 'admin', 'm201-initial-admin');
  expect(
    Boolean(restricted.initialPasswordTicket && !restricted.access_token),
  ).toBe(true);
  await expect(page.getByTestId('admin-initial')).toBeVisible();
  await page.evaluate(() => {
    window.location.hash = '#/system/user';
  });
  await expect(page.getByTestId('admin-initial')).toBeVisible();
  const restrictedRead = await page.request.get('/api/admin/v1/users', {
    headers: { Authorization: `Bearer ${restricted.initialPasswordTicket}` },
  });
  expect(restrictedRead.status()).toBe(401);
  const crossed = await page.request.post('/api/user/v1/initial-password', {
    data: {
      newPassword: 'TEST-ONLY-NOT-ENCRYPTED',
      ticket: restricted.initialPasswordTicket,
    },
  });
  expect(crossed.status()).toBe(403);
  await page
    .getByTestId('admin-initial-password')
    .fill('Test-only-M201-new-admin-password7!');
  await page
    .getByTestId('admin-initial-confirm')
    .fill('Test-only-M201-new-admin-password7!');
  const completion = page.waitForResponse(
    (r) => new URL(r.url()).pathname === '/api/admin/v1/initial-password',
  );
  await page.getByTestId('admin-initial-submit').click();
  expect(await responseStatus(completion)).toBe(200);
  await expect(page).toHaveURL(/#\/auth\/login/);
  const replay = await page.request.post('/api/admin/v1/initial-password', {
    data: {
      newPassword: 'TEST-ONLY-NOT-ENCRYPTED',
      ticket: restricted.initialPasswordTicket,
    },
  });
  expect([400, 401, 403].includes(replay.status())).toBe(true);
});

test('M2-01 R-AUTH-02 real TOTP requires password plus code to remove; a portal-bound ticket allows the fifth attempt once', async ({
  page,
}) => {
  const runtime = await readRuntime();
  await login(page, 'user', 'm201-customer');
  await expect(page.getByTestId('user-security')).toBeVisible();
  await page.getByTestId('user-enroll-start').click();
  const secretElement = page.getByTestId('user-enroll-secret');
  await expect(secretElement).toBeVisible();
  const secretText = await secretElement.textContent();
  const secret = secretText?.trim() || '';
  expect(Boolean(secret)).toBe(true);
  await page.getByTestId('user-security-code').fill(testOnlyTOTP(secret));
  await page.getByTestId('user-enroll-confirm').click();
  await expect(page.getByTestId('user-mfa-disable')).toBeVisible();
  await page.getByTestId('user-logout').click();
  const challenge = await login(page, 'user', 'm201-customer');
  await expect(page.getByTestId('user-mfa')).toBeVisible();
  expect(Boolean(challenge.mfa_operation_id && !challenge.access_token)).toBe(
    true,
  );
  const crossed = await page.request.post('/api/admin/v1/mfa/verify', {
    data: {
      operationId: challenge.mfa_operation_id,
      totpCode: testOnlyTOTP(secret),
    },
  });
  expect(crossed.status()).toBe(403);
  const valid = new Set(
    [-30_000, 0, 30_000].map((offset) =>
      testOnlyTOTP(secret, Date.now() + offset),
    ),
  );
  let wrong = '000000';
  while (valid.has(wrong))
    wrong = (Number(wrong) + 1).toString().padStart(6, '0');
  for (let attempt = 0; attempt < 4; attempt++) {
    const response = await page.request.post('/api/user/v1/mfa/verify', {
      data: { operationId: challenge.mfa_operation_id, totpCode: wrong },
    });
    expect(response.status()).toBe(403);
  }
  await page.getByTestId('user-mfa-code').fill(testOnlyTOTP(secret));
  const verification = page.waitForResponse(
    (r) => new URL(r.url()).pathname === '/api/user/v1/mfa/verify',
  );
  await page.getByTestId('user-mfa-submit').click();
  const verificationResponse = await verification;
  expect(verificationResponse.status()).toBe(200);
  const { access_token: token } = await verificationResponse.json();
  await expect(page.getByTestId('user-security')).toBeVisible();
  const replay = await page.request.post('/api/user/v1/mfa/verify', {
    data: {
      operationId: challenge.mfa_operation_id,
      totpCode: testOnlyTOTP(secret),
    },
  });
  expect([400, 403].includes(replay.status())).toBe(true);
  const bypass = await page.request.post('/api/user/v1/mfa/disable', {
    data: { method: 'TOTP', totpCode: testOnlyTOTP(secret) },
    headers: { Authorization: `Bearer ${token}` },
  });
  expect(bypass.status()).toBe(400);
  await page.getByTestId('user-mfa-current-password').fill(runtime.password);
  await page.getByTestId('user-mfa-removal-code').fill(testOnlyTOTP(secret));
  await page.getByTestId('user-mfa-disable').click();
  const disable = page.waitForResponse(
    (r) => new URL(r.url()).pathname === '/api/user/v1/mfa/disable',
  );
  await page.locator('.ant-modal-confirm .ant-btn-primary').click();
  expect(await responseStatus(disable)).toBe(200);
  await expect(page.getByTestId('user-enroll-start')).toBeVisible();
});

test('M2-01 password changes revoke old access and refresh sessions through the real user page', async ({
  page,
}) => {
  const runtime = await readRuntime();
  const old = await login(page, 'user', 'm201-password-user');
  await expect(page.getByTestId('user-security')).toBeVisible();
  await page.getByTestId('user-current-password').fill(runtime.password);
  await page
    .getByTestId('user-new-password')
    .fill('Test-only-M201-new-user-password7!');
  await page.getByTestId('user-change-password').click();
  const changed = page.waitForResponse(
    (r) => new URL(r.url()).pathname === '/api/user/v1/me/password',
  );
  await page.locator('.ant-modal-confirm .ant-btn-primary').click();
  expect(await responseStatus(changed)).toBe(200);
  await expect(page).toHaveURL(/\/auth\/login$/);
  expect(
    await responseStatus(
      page.request.get('/api/user/v1/me', {
        headers: { Authorization: `Bearer ${old.access_token}` },
      }),
    ),
  ).toBe(401);
  expect(
    await responseStatus(
      page.request.post('/api/user/v1/refresh-token', {
        data: { grant_type: 'refresh_token' },
      }),
    ),
  ).toBe(401);
});
