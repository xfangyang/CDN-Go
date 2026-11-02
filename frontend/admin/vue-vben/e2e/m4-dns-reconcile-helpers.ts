import type { APIRequestContext, Page } from '@playwright/test';

import { execFile } from 'node:child_process';
import { readFile } from 'node:fs/promises';
import { promisify } from 'node:util';

import { expect } from '@playwright/test';

const execute = promisify(execFile);
const final = new URL('../.cache/review/M4-04-final/', import.meta.url);
export async function m404Data() {
  return JSON.parse(await readFile(new URL('ui-data.json', final), 'utf8')) as {
    driftFqdn: string;
    emptyRootDomainId: string;
    failureTaskId: string;
    foreignFqdn: string;
    matchingFqdn: string;
    missingFqdn: string;
    orphanFqdn: string;
    otherOrphanFqdn: string;
    rootDomainId: string;
  };
}
export async function m404Login(
  page: Page,
  username = 'admin',
  portal: 'admin' | 'user' = 'admin',
) {
  const runtime = JSON.parse(
    await readFile(new URL('ui/runtime.json', final), 'utf8'),
  ) as {
    captchaPrefix: string;
    password: string;
    redisContainer: string;
    userCaptchaPrefix: string;
  };
  const pending = page.waitForResponse(
    (r) => new URL(r.url()).pathname === `/api/${portal}/v1/captcha`,
  );
  await page.goto(portal === 'admin' ? '/admin/#/auth/login' : '/auth/login');
  const captchaResponse = await pending;
  const captcha = (await captchaResponse.json()) as { captchaId: string };
  const { stdout } = await execute('docker', [
    'exec',
    runtime.redisContainer,
    'redis-cli',
    '--raw',
    'GET',
    `${portal === 'admin' ? runtime.captchaPrefix : runtime.userCaptchaPrefix}${captcha.captchaId}`,
  ]);
  if (!stdout.trim()) throw new Error('M4-04 isolated CAPTCHA missing');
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
  const login = page.waitForResponse(
    (r) =>
      new URL(r.url()).pathname === `/api/${portal}/v1/login` &&
      r.request().method() === 'POST',
  );
  await (portal === 'admin'
    ? page.getByRole('button', { exact: true, name: 'login' }).click()
    : page.getByTestId('user-login-submit').click());
  const response = await login;
  expect(response.status()).toBe(200);
  const session = (await response.json()) as { access_token: string };
  if (!session.access_token) throw new Error('M4-04 isolated login incomplete');
  await expect(page).not.toHaveURL(/\/auth\/login/);
  return { Authorization: `Bearer ${session.access_token}` };
}
export async function m404Control(
  request: APIRequestContext,
  operation: Record<string, unknown>,
) {
  const { runId } = JSON.parse(
    await readFile(new URL('ownership.json', final), 'utf8'),
  ) as { runId: string };
  const response = await request.post('http://127.0.0.1:7826/__m404_control', {
    data: { ...operation, runId },
  });
  expect(response.status()).toBe(200);
  return response.json();
}
export async function m404ChooseRoot(page: Page, rootId: string) {
  await page.locator('.ant-select[data-testid="dns-reconcile-root"]').click();
  await page
    .locator('.ant-select-dropdown:visible')
    .getByText(new RegExp(`\\(${rootId}\\)$`))
    .click();
  const pending = page.waitForResponse(
    (r) => new URL(r.url()).pathname === '/api/admin/v1/dns-reconcile',
  );
  await page.getByRole('button', { name: /查\s*询/ }).click();
  const response = await pending;
  expect(response.status()).toBe(200);
  return response.json();
}
export function m404Row(page: Page, fqdn: string) {
  return page
    .locator('.vxe-table--main-wrapper .vxe-body--row')
    .filter({ has: page.getByText(fqdn, { exact: true }) });
}
export async function m404Inspect(page: Page, fqdn: string) {
  const row = m404Row(page, fqdn);
  await expect(row).toHaveCount(1);
  const key = await row.getAttribute('rowid');
  if (!key) throw new Error('M4-04 exact Vxe row identity missing');
  await page
    .locator(`.vxe-body--row[rowid="${key}"]`)
    .getByTestId('dns-reconcile-inspect')
    .filter({ visible: true })
    .click();
  await expect(page.getByTestId('dns-reconcile-object')).toBeVisible();
}
