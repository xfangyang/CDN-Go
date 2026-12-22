import type { Page } from '@playwright/test';

import { Buffer } from 'node:buffer';
import { execFile } from 'node:child_process';
import { createHmac } from 'node:crypto';
import { readFile } from 'node:fs/promises';
import { promisify } from 'node:util';

import { expect } from '@playwright/test';

import { readRuntime } from './helpers';

const execute = promisify(execFile);

// 表格组件会为固定的操作列和空状态提示各保留一份隐藏副本。这里只取用户看得见的
// 那一个；看得见的多于一个时，Playwright 的严格模式仍会报错。
// The table keeps a hidden copy of pinned cells and of the empty state.
export function shown(page: Page, testId: string) {
  return page.getByTestId(testId).filter({ visible: true });
}
export function testOnlyTOTP(secret: string, timestamp = Date.now()) {
  const alphabet = 'ABCDEFGHIJKLMNOPQRSTUVWXYZ234567';
  let bits = '';
  for (const character of secret.replaceAll('=', '').toUpperCase())
    bits += alphabet.indexOf(character).toString(2).padStart(5, '0');
  const key = Buffer.from(
    (bits.match(/.{8}/g) || []).map((value) => Number.parseInt(value, 2)),
  );
  const counter = Buffer.alloc(8);
  counter.writeBigUInt64BE(BigInt(Math.floor(timestamp / 30_000)));
  const mac = createHmac('sha1', key).update(counter).digest();
  const offset = (mac.at(-1) ?? 0) & 15;
  return ((mac.readUInt32BE(offset) & 2_147_483_647) % 1_000_000)
    .toString()
    .padStart(6, '0');
}

// R-AUTH-02: current/next windows only, never an almost-expired previous one.
// Respect replay protection; wait for the real clock if both available counters
// have already been used. No server clock, acceptance window or assertion changes.
export async function freshTestOnlyTOTP(secret: string, used: Set<number>) {
  let counter = 0;
  await expect
    .poll(
      () => {
        const now = Date.now();
        const current = Math.floor(now / 30_000);
        const safe = now % 30_000 >= 25_000 ? current + 1 : current;
        const minimum = used.size > 0 ? Math.max(...used) + 1 : 0;
        const candidate = Math.max(safe, minimum);
        if (candidate > current + 1) return false;
        counter = candidate;
        return true;
      },
      { intervals: [100, 250, 500], timeout: 32_000 },
    )
    .toBe(true);
  used.add(counter);
  return testOnlyTOTP(secret, counter * 30_000 + 1000);
}
export async function loginSeller(
  page: Page,
  username: string,
  initial = false,
) {
  const runtime = await readRuntime();
  const [response] = await Promise.all([
    page.waitForResponse(
      (r) => new URL(r.url()).pathname === '/license/admin/v1/auth/captcha',
    ),
    page.goto('/seller/login'),
  ]);
  expect(response.status()).toBe(200);
  const captcha = await response.json();
  const { stdout } = await execute('docker', [
    'exec',
    runtime.redisContainer,
    'redis-cli',
    '--raw',
    'GET',
    `cdn-license:seller:captcha:${captcha.id}`,
  ]);
  let password = 'TestOnly-Seller1!';
  if (initial) {
    const content = await readFile(
      (runtime as { sellerInitialFile: string } & typeof runtime)
        .sellerInitialFile,
      'utf8',
    );
    password = content.trim();
  }
  await page.getByTestId('seller-username').fill(username);
  await page.getByTestId('seller-password').fill(password);
  await page.getByTestId('seller-captcha-value').fill(stdout.trim());
  const login = page.waitForResponse(
    (r) => new URL(r.url()).pathname === '/license/admin/v1/auth/login',
  );
  await page.getByTestId('seller-submit').click();
  const loginResponse = await login;
  expect(loginResponse.status()).toBe(200);
  const pending = await loginResponse.json();
  expect(!!pending.ticket).toBe(true);
  expect(!!pending.accessToken).toBe(false);
  const denied = await page.request.get('/license/admin/v1/overview', {
    headers: { Authorization: `Bearer ${pending.ticket}` },
  });
  expect(denied.status()).toBe(401);
  let secret = 'JBSWY3DPEHPK3PXP'; // TEST ONLY isolated fixture account.
  if (initial) {
    expect(pending.mustChangePassword).toBe(true);
    secret = new URL(pending.enrollmentUri).searchParams.get('secret') || '';
    await page
      .getByTestId('seller-new-password')
      .fill('TestOnly-Seller-Changed2!');
  }
  await page.getByTestId('seller-code').fill(testOnlyTOTP(secret));
  const verify = page.waitForResponse(
    (r) => new URL(r.url()).pathname === '/license/admin/v1/auth/verify',
  );
  await page.getByTestId('seller-submit').click();
  const verified = await verify;
  expect(verified.status()).toBe(200);
  await expect(page).toHaveURL(/\/seller\/overview/);
  await expect(page.getByTestId('seller-overview')).toBeVisible();
}
