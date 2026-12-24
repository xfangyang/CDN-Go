import type { Locator, Page } from '@playwright/test';

import { execFile } from 'node:child_process';
import { readFile } from 'node:fs/promises';
import { promisify } from 'node:util';

import { expect } from '@playwright/test';

export interface Runtime {
  apiURL: string;
  binaryDirectory: string;
  captchaPrefix: string;
  dnsRuntime?: string;
  licenseURL: string;
  masterActivationCode: string;
  masterCAFile: string;
  masterCommunicationURL: string;
  masterDomainAdminURL: string;
  masterDomainUserURL: string;
  masterHTTPURL: string;
  masterSMTPAddress: string;
  password: string;
  postgresContainer: string;
  redisContainer: string;
  runId?: string;
  scopedMonitorRuntime?: string;
  smtpFile: string;
  sseURL: string;
  userCaptchaPrefix: string;
  username: string;
}

const execute = promisify(execFile);

export async function readRuntime(
  path: string | URL = new URL('../.cache/m0-02/runtime.json', import.meta.url),
): Promise<Runtime> {
  const runtime = JSON.parse(await readFile(path, 'utf8')) as Runtime;
  for (const endpoint of [runtime.apiURL, runtime.sseURL, runtime.licenseURL]) {
    if (
      !['[::1]', '127.0.0.1', 'localhost'].includes(new URL(endpoint).hostname)
    ) {
      throw new Error('Browser tests require isolated local services');
    }
  }
  if (!runtime.redisContainer || !runtime.captchaPrefix) {
    throw new Error('The isolated captcha store is not configured');
  }
  return runtime;
}

export async function login(page: Page): Promise<void> {
  const runtime = await readRuntime();
  const captchaResponse = page.waitForResponse(
    (response) => new URL(response.url()).pathname === '/api/admin/v1/captcha',
  );
  await page.goto('./#/auth/login');
  const response = await captchaResponse;
  expect(response.status()).toBe(200);
  const captcha = (await response.json()) as { captchaId?: string };
  if (!captcha.captchaId) {
    throw new Error('The real captcha endpoint did not return an ID');
  }
  const { stdout } = await execute('docker', [
    'exec',
    runtime.redisContainer,
    'redis-cli',
    '--raw',
    'GET',
    `${runtime.captchaPrefix}${captcha.captchaId}`,
  ]);
  const answer = stdout.trim();
  if (!answer) {
    throw new Error(
      'The isolated captcha store has no answer for this request',
    );
  }
  await page.locator('input[autocomplete="username"]').fill(runtime.username);
  await page
    .locator('input[autocomplete="current-password"]')
    .fill(runtime.password);
  await page.getByPlaceholder('请输入验证码', { exact: true }).fill(answer);
  await expect(page.getByPlaceholder(/租户编号/)).toHaveCount(0);

  const loginResponse = page.waitForResponse(
    (candidate) =>
      new URL(candidate.url()).pathname === '/api/admin/v1/login' &&
      candidate.request().method() === 'POST',
  );
  await page.getByRole('button', { exact: true, name: 'login' }).click();
  const completedLoginResponse = await loginResponse;
  expect(completedLoginResponse.status()).toBe(200);
  await expect(page).not.toHaveURL(/#\/auth\//);
}

export async function openFiles(page: Page): Promise<void> {
  await page.goto('./#/system/files');
  await expect(page.locator('.vxe-grid')).toBeVisible();
}

// Credentials stay in process memory. The shared configuration disables traces,
// videos and screenshots; assertions only print status codes or public metadata.
export async function loginSession(page: Page) {
  const response = page.waitForResponse(
    (candidate) =>
      new URL(candidate.url()).pathname === '/api/admin/v1/login' &&
      candidate.request().method() === 'POST',
  );
  const profile = page.waitForResponse(
    (candidate) => new URL(candidate.url()).pathname === '/api/admin/v1/me',
  );
  await login(page);
  const loginResponse = await response;
  const profileResponse = await profile;
  const body = (await loginResponse.json()) as { access_token?: string };
  const user = (await profileResponse.json()) as { id?: number };
  if (!body.access_token || !user.id) {
    throw new Error('The isolated administrator session is incomplete');
  }
  return { token: body.access_token, userId: user.id };
}

// 可搜索下拉（entity-select）：按编号搜索，再点选对应的那一项。
export async function pickById(select: Locator, id: string) {
  await select.click();
  await select.locator('input').fill(id);
  await select
    .page()
    .locator('.ant-select-item-option')
    .filter({ hasText: `#${id}`, visible: true })
    .filter({ hasText: new RegExp(`#${id}(?!\\d)`) })
    .click();
}
