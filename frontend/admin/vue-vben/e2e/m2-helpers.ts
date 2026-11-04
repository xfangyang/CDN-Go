import type { APIResponse, Page } from '@playwright/test';

import { execFile } from 'node:child_process';
import { readFile } from 'node:fs/promises';
import { promisify } from 'node:util';

import { expect } from '@playwright/test';

import { readRuntime, type Runtime } from './helpers';

const execute = promisify(execFile);
export async function responseStatus(pending: Promise<APIResponse>) {
  const response = await pending;
  return response.status();
}
async function captchaAnswer(
  id: string,
  portal: 'admin' | 'user',
  runtime: Runtime,
) {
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
export async function login(
  page: Page,
  portal: 'admin' | 'user',
  username: string,
  password?: string,
  status = 200,
  suppliedRuntime?: Runtime,
) {
  const runtime = suppliedRuntime ?? (await readRuntime());
  // Finish unloading a previous login attempt before observing the new CAPTCHA.
  // Otherwise its in-flight refresh response can belong to the old document.
  await page.goto('about:blank');
  const captchaResponse = page.waitForResponse(
    (r) => new URL(r.url()).pathname === `/api/${portal}/v1/captcha`,
  );
  await page.goto(portal === 'user' ? '/auth/login' : '/admin/#/auth/login');
  const loadedCaptcha = await captchaResponse;
  const captcha = await loadedCaptcha.json();
  const answer = await captchaAnswer(captcha.captchaId, portal, runtime);
  if (portal === 'user') {
    await page.getByTestId('user-username').fill(username);
    await page.getByTestId('user-password').fill(password ?? runtime.password);
    await page.getByTestId('user-captcha-value').fill(answer);
  } else {
    await page.locator('input[autocomplete="username"]').fill(username);
    await page
      .locator('input[autocomplete="current-password"]')
      .fill(password ?? runtime.password);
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
  expect(result.status()).toBe(status);
  expect(result.headers()['cache-control']).toBe('no-store');
  const body = (await result.json()) as {
    access_token?: string;
    initialPasswordTicket?: string;
    mfa_operation_id?: string;
  };
  if (status === 200 && body.access_token) {
    await expect(page).not.toHaveURL(/\/auth\/login/);
  }
  return body;
}

export async function readTestMail(email: string) {
  const runtime = await readRuntime();
  try {
    const messages = JSON.parse(await readFile(runtime.smtpFile, 'utf8')) as {
      Body: string;
      To: string;
    }[];
    return messages.filter((message) => message.To === email);
  } catch (error) {
    if ((error as NodeJS.ErrnoException).code === 'ENOENT') return [];
    throw error;
  }
}
export async function emailCode(email: string, previousCount: number) {
  let code = '';
  await expect
    .poll(
      async () => {
        const messages = await readTestMail(email);
        if (messages.length <= previousCount) return false;
        code =
          messages.at(-1)?.Body.match(/verification code is (\d{6})/)?.[1] ||
          '';
        return code.length === 6;
      },
      { timeout: 30_000 },
    )
    .toBe(true);
  return code;
}
