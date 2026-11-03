import type { APIRequestContext, Page } from '@playwright/test';

import { execFile } from 'node:child_process';
import { readFile } from 'node:fs/promises';
import { promisify } from 'node:util';

import { expect } from '@playwright/test';

const execute = promisify(execFile);
const final = new URL('../.cache/review/M4-05-final/', import.meta.url);
export async function m405Data() {
  return JSON.parse(await readFile(new URL('ui-data.json', final), 'utf8')) as {
    crudNodeId: string;
    groupIds: string[];
    lineGroupId: string;
    nodeId: string;
    nodeIpId: string;
    nodeName: string;
    pointIds: string[];
    policyIds: string[];
    probeAddress: string;
    rootDomainId: string;
    targetExpectations: {
      appliedPaused: boolean;
      desiredPaused: boolean;
      id: string;
      pauseReasons: string[];
      pending: boolean;
      state: string;
    }[];
    targetIds: string[];
    unregisteredPointId: string;
  };
}
export async function m405Login(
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
  if (!stdout.trim()) throw new Error('M4-05 isolated CAPTCHA missing');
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
  if (!session.access_token) throw new Error('M4-05 isolated login incomplete');
  await expect(page).not.toHaveURL(/\/auth\/login/);
  return { Authorization: `Bearer ${session.access_token}` };
}
export async function m405Control(
  request: APIRequestContext,
  operation: Record<string, unknown>,
) {
  const { runId } = JSON.parse(
    await readFile(new URL('ownership.json', final), 'utf8'),
  ) as { runId: string };
  const response = await request.post('http://127.0.0.1:7836/__m405_control', {
    data: { ...operation, runId },
  });
  expect(response.status()).toBe(200);
  return response.json();
}
export async function m405Select(
  page: Page,
  testId: string,
  label: RegExp | string,
) {
  const select = page.locator(`.ant-select[data-testid="${testId}"]`);
  await select.click();
  await page
    .locator('.ant-select-dropdown:visible')
    .getByText(label, { exact: typeof label === 'string' })
    .and(page.locator('.ant-select-item-option-content'))
    .click();
  if (
    await select.evaluate((element) =>
      element.classList.contains('ant-select-multiple'),
    )
  ) {
    await select.locator('input[role="combobox"]').press('Tab');
    await expect(page.locator('.ant-select-dropdown:visible')).toHaveCount(0);
  }
}
export async function m405Confirm(page: Page) {
  await page
    .locator('.ant-popover:visible')
    .getByRole('button', { name: /确\s*定/ })
    .click();
}
export async function m405Close(page: Page) {
  await page
    .locator('[role="dialog"]:visible')
    .getByRole('button', { exact: true, name: /取\s*消|关\s*闭/ })
    .click();
  await expect(page.locator('[role="dialog"]:visible')).toHaveCount(0);
}
export function m405Grid(page: Page) {
  const kind = new URL(page.url()).hash.match(
    /\/cdn\/monitor\/(points|groups|policies|targets|switch-logs)(?:$|\?)/,
  )?.[1];
  if (!kind) throw new Error('M405 exact active grid route required');
  return page.getByTestId(
    `monitor-${kind === 'switch-logs' ? 'switchLogs' : kind}-grid`,
  );
}
export async function m405Visit(page: Page, kind: string) {
  await page.goto(`/admin/#/cdn/monitor/${kind}`);
  if (kind === 'settings')
    await expect(page.getByTestId('monitor-gate-state')).toBeVisible();
  else if (kind === 'bandwidth')
    await expect(
      page.locator('.ant-select[data-testid="monitor-bandwidth-node"]'),
    ).toBeVisible();
  else await expect(m405Grid(page)).toBeVisible();
}
export function m405Row(page: Page, id: string) {
  if (!/^[1-9]\d*$/.test(id))
    throw new Error('M405 positive exact row ID required');
  return m405Grid(page).locator(
    `.vxe-table--main-wrapper .vxe-body--row[rowid="${id}"]`,
  );
}
export async function m405Action(page: Page, id: string, testId: string) {
  const row = m405Row(page, id);
  await expect(row).toHaveCount(1);
  const key = await row.getAttribute('rowid');
  if (!key) throw new Error('M405 exact row identity missing');
  const detail =
    testId === 'monitor-edit'
      ? page.waitForResponse(
          (response) =>
            response.request().method() === 'GET' &&
            new URL(response.url()).pathname.startsWith(
              '/api/admin/v1/monitor-',
            ) &&
            new URL(response.url()).pathname.endsWith(`/${id}`),
        )
      : undefined;
  await m405Grid(page)
    .locator(`.vxe-body--row[rowid="${key}"]`)
    .getByTestId(testId)
    .filter({ visible: true })
    .click();
  if (detail) {
    const response = await detail;
    expect(response.status()).toBe(200);
    await expect(page.getByTestId('monitor-save')).toBeVisible();
  }
}
