import type { APIResponse, Page } from '@playwright/test';

import { execFile } from 'node:child_process';
import { mkdir, readFile, writeFile } from 'node:fs/promises';
import { join } from 'node:path';
import { promisify } from 'node:util';

import { expect } from '@playwright/test';

import { m406Final } from './m4-l2-paths';

const execute = promisify(execFile);
export type M406Headers = { Authorization: string };
export type M406Record = Record<string, any>;
export async function m406Seed() {
  return JSON.parse(
    await readFile(join(m406Final, 'ui/seed.json'), 'utf8'),
  ) as {
    areas: { local: string; overseas: string };
    nodes: {
      l1: string;
      l2Disabled: string;
      l2Local: string;
      l2Overseas: string;
    };
  };
}
export async function m406Checkpoint() {
  try {
    return JSON.parse(
      await readFile(join(m406Final, 'ui-checkpoint.json'), 'utf8'),
    ) as M406Record;
  } catch (error) {
    if ((error as NodeJS.ErrnoException).code !== 'ENOENT') throw error;
    return {};
  }
}
export async function m406Remember(key: string, value: unknown) {
  const checkpoint = await m406Checkpoint();
  checkpoint[key] = value;
  await writeFile(
    join(m406Final, 'ui-checkpoint.json'),
    `${JSON.stringify(checkpoint, null, 2)}\n`,
    { mode: 0o600 },
  );
}
export async function m406Login(
  page: Page,
  username = 'admin',
  portal: 'admin' | 'user' = 'admin',
): Promise<M406Headers> {
  const runtime = JSON.parse(
    await readFile(join(m406Final, 'ui/runtime.json'), 'utf8'),
  ) as {
    captchaPrefix: string;
    password: string;
    redisContainer: string;
    userCaptchaPrefix: string;
  };
  if (!/^cdn-go-e2e-[a-f0-9]{24}-redis$/.test(runtime.redisContainer))
    throw new Error('M406 owned Redis required');
  const pending = page.waitForResponse(
    (response) =>
      new URL(response.url()).pathname === `/api/${portal}/v1/captcha`,
  );
  await page.goto(portal === 'admin' ? '/admin/#/auth/login' : '/auth/login');
  const captchaResponse = await pending;
  const captcha = (await captchaResponse.json()) as { captchaId: string };
  // Read-only CAPTCHA retrieval in the root-owned isolated Redis. No lifecycle or writes.
  const { stdout } = await execute('docker', [
    'exec',
    runtime.redisContainer,
    'redis-cli',
    '--raw',
    'GET',
    `${portal === 'admin' ? runtime.captchaPrefix : runtime.userCaptchaPrefix}${captcha.captchaId}`,
  ]);
  if (!stdout.trim()) throw new Error('M406 isolated CAPTCHA missing');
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
    (response) =>
      new URL(response.url()).pathname === `/api/${portal}/v1/login` &&
      response.request().method() === 'POST',
  );
  await (portal === 'admin'
    ? page.getByRole('button', { exact: true, name: 'login' }).click()
    : page.getByTestId('user-login-submit').click());
  const response = await login;
  expect(response.status()).toBe(200);
  const session = (await response.json()) as { access_token: string };
  if (!session.access_token) throw new Error('M406 login incomplete');
  const headers = { Authorization: `Bearer ${session.access_token}` };
  // Menu/permission sync or an ordinary refresh may rotate the browser token.
  // Follow only this portal's actual outbound authorization, in memory only.
  page.on('request', (request) => {
    if (!new URL(request.url()).pathname.startsWith(`/api/${portal}/v1/`))
      return;
    const authorization = request.headers().authorization;
    if (authorization) headers.Authorization = authorization;
  });
  await expect(page).not.toHaveURL(/\/auth\/login/);
  return headers;
}
export async function m406Body(
  response: Pick<APIResponse, 'json' | 'status'>,
  status = 200,
): Promise<M406Record> {
  expect(response.status()).toBe(status);
  return response.json();
}
export function m406Response(page: Page, path: string, method: string) {
  return page.waitForResponse(
    (response) =>
      new URL(response.url()).pathname === path &&
      response.request().method() === method,
  );
}
export function m406Input(page: Page, testId: string) {
  return page
    .locator(`input[data-testid="${testId}"], [data-testid="${testId}"] input`)
    .filter({ visible: true });
}
export async function m406Select(
  page: Page,
  testId: string,
  label: RegExp | string,
  index = 0,
) {
  const select = page
    .locator(`.ant-select[data-testid="${testId}"]`)
    .filter({ visible: true })
    .nth(index);
  await select.click();
  const input = select.locator('input[role="combobox"]');
  const active = page.locator(
    '.ant-select-dropdown:visible .ant-select-item-option-active .ant-select-item-option-content',
  );
  await expect(active).toHaveCount(1);
  let selected = false;
  for (let index = 0; index < 100; index++) {
    const activeText = await active.innerText();
    const text = activeText.trim();
    if (typeof label === 'string' ? text === label : label.test(text)) {
      await input.press('Enter');
      selected = true;
      break;
    }
    await input.press('ArrowDown');
  }
  if (!selected) throw new Error('M406 requested select option missing');
  await input.press('Tab');
  await expect(page.locator('.ant-select-dropdown:visible')).toHaveCount(0);
}
export async function m406Confirm(page: Page) {
  await page
    .locator('.ant-popover:visible')
    .getByRole('button', { name: /确\s*定/ })
    .click();
}
export async function m406Save(
  page: Page,
  path: string,
  method: string,
  status = 200,
) {
  const pending = m406Response(page, path, method);
  await page
    .locator('[role="dialog"]:visible')
    .getByRole('button', { exact: true, name: /保\s*存/ })
    .click();
  const response = await pending;
  expect(response.status()).toBe(status);
  return response;
}
export async function m406Close(page: Page) {
  await page
    .locator('[role="dialog"]:visible')
    .getByRole('button', { exact: true, name: /取\s*消|关\s*闭/ })
    .click();
  await expect(page.locator('[role="dialog"]:visible')).toHaveCount(0);
}
export async function m406Visit(
  page: Page,
  kind: 'conditions' | 'configs' = 'configs',
) {
  await page.goto('/admin/#/cdn/l2');
  await expect(page.getByTestId('l2-tabs')).toBeVisible();
  await page
    .getByRole('tab', {
      exact: true,
      name: kind === 'conditions' ? '匹配条件' : 'L2 配置',
    })
    .click();
  await expect(page.getByTestId(`l2-${kind}-grid`)).toBeVisible();
}
export function m406Row(
  page: Page,
  kind: 'conditions' | 'configs',
  id: string,
) {
  if (!/^[1-9]\d*$/.test(id)) throw new Error('M406 exact row ID required');
  return page
    .getByTestId(`l2-${kind}-grid`)
    .locator(`.vxe-table--main-wrapper .vxe-body--row[rowid="${id}"]`);
}
export async function m406Action(
  page: Page,
  kind: 'conditions' | 'configs',
  id: string,
  action: string,
) {
  await expect(m406Row(page, kind, id)).toBeVisible();
  await page
    .getByTestId(`l2-${kind}-grid`)
    .locator(`.vxe-body--row[rowid="${id}"]`)
    .getByTestId(action)
    .filter({ visible: true })
    .click();
}
export async function m406Picture(page: Page, name: string) {
  const directory = join(m406Final, 'ui-screenshots');
  await mkdir(directory, { recursive: true });
  await expect(
    page.locator('.bg-overlay-content:not(.invisible):visible'),
  ).toHaveCount(0);
  await expect(page.locator('.vxe-table--loading:visible')).toHaveCount(0);
  await expect(page.locator('.ant-notification-notice:visible')).toHaveCount(0);
  await page.screenshot({
    animations: 'disabled',
    fullPage: true,
    path: join(directory, `${name}.png`),
  });
}
