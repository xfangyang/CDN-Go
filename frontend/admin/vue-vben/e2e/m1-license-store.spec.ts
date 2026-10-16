import type { Page } from '@playwright/test';

import { createHash, createHmac, randomUUID } from 'node:crypto';
import { readFile } from 'node:fs/promises';

import { expect, test } from '@playwright/test';

import { readRuntime } from './helpers';
import { loginSeller, testOnlyTOTP } from './license-helpers';

async function loginStore(
  page: Page,
  email = 'test-only-store-a@example.invalid',
) {
  await page.goto('/account/login');
  await page.getByTestId('store-email').fill(email);
  await page.getByTestId('store-password').fill('TestOnly-Store1!');
  await page.getByTestId('store-submit').click();
  await expect(page).toHaveURL(/\/account\/orders/);
  await expect(page.getByTestId('store-orders')).toBeVisible();
}
async function confirm(page: Page, title?: RegExp) {
  const container = title ? page.getByRole('tooltip', { name: title }) : page;
  await container
    .getByRole('button', { exact: true, name: /确\s*认/ })
    .last()
    .click();
  if (title) await expect(container).toBeHidden();
}
async function order(page: Page) {
  await page.goto('/account/purchase');
  await page.getByTestId('store-package').click();
  await page
    .getByTitle('TEST ONLY store package', { exact: false })
    .last()
    .click();
  await page.getByTestId('store-wallet').click();
  await page
    .getByTitle('TEST ONLY payment wallet', { exact: false })
    .last()
    .click();
  const response = page.waitForResponse(
    (r) =>
      r.request().method() === 'POST' &&
      new URL(r.url()).pathname === '/license/store/v1/orders',
  );
  await page.getByTestId('store-create-order').click();
  await confirm(page);
  const created = await response;
  expect(created.status()).toBe(200);
  return (await created.json()) as { id: string };
}
async function header(page: Page) {
  return page.evaluate(() => ({
    Authorization: `Bearer ${sessionStorage.getItem('cdn-license:store:session:v1')}`,
  }));
}

// M1-06: independent HMAC construction for the disposable simulated controller.
async function checkBrowserBinding(
  page: Page,
  ip: string,
  machine: string,
  authenticated = true,
) {
  const path = '/license/client/v1/check';
  const body = JSON.stringify({
    bindingGeneration: '1',
    machineCode: createHash('sha256').update(machine).digest('hex'),
    masterVersion: 'TEST ONLY M1-06',
    nodeCount: '1',
    siteCount: '1',
  });
  const timestamp = Math.floor(Date.now() / 1000).toString();
  const nonce = randomUUID().replaceAll('-', '');
  const deployment = '12345678-1234-4234-8234-000000000106';
  const key = createHash('sha256')
    .update('TEST ONLY M1-06 browser credential')
    .digest();
  const headers: Record<string, string> = {
    'Content-Type': 'application/json',
    'X-Forwarded-For': ip,
  };
  if (authenticated) {
    const input = [
      'POST',
      path,
      timestamp,
      nonce,
      createHash('sha256').update(body).digest('hex'),
    ].join('\n');
    Object.assign(headers, {
      'X-License-Deployment': deployment,
      'X-Nonce': nonce,
      'X-Signature': createHmac('sha256', key).update(input).digest('hex'),
      'X-Timestamp': timestamp,
    });
  }
  return page.request.post(path, { data: body, headers });
}

test('M1-06 real binding changes, signed recovery, response-loss replay and A/B isolation', async ({
  browser,
  page,
}) => {
  await loginStore(page, 'test-only-store-move@example.invalid');
  const activated = await page.request.post('/license/client/v1/activate', {
    data: {
      activationCode: 'TESTONLYM106INITIAL00001', // TEST ONLY isolated fixture.
      deploymentId: '12345678-1234-4234-8234-000000000106',
      instanceCredential: createHash('sha256')
        .update('TEST ONLY M1-06 browser credential')
        .digest('base64url'),
      machineCode: createHash('sha256')
        .update('TEST ONLY M1-06 initial machine')
        .digest('hex'),
      masterVersion: 'TEST ONLY M1-06',
    },
    headers: { 'X-Forwarded-For': '192.0.2.10' },
  });
  expect(activated.status()).toBe(200);
  const licenses = await page.request.get(
    '/license/store/v1/licenses?page=1&pageSize=10',
    { headers: await header(page) },
  );
  expect(licenses.status()).toBe(200);
  const licenseList = await licenses.json();
  const id = licenseList.items[0].id as string;
  const path = `/license/store/v1/licenses/${id}/binding`;
  await page.goto('/account/licenses');
  await page.getByTestId(`store-binding-${id}`).click();
  await expect(page.getByTestId('binding-ip-remaining')).toHaveText('3');
  await expect(page.getByTestId('binding-machine-remaining')).toHaveText('3');
  const keys: string[] = [];
  page.on('request', (request) => {
    if (
      new URL(request.url()).pathname === `${path}/ip` &&
      request.method() === 'POST'
    ) {
      keys.push(request.headers()['idempotency-key'] || '');
    }
  });
  await page.getByTestId('binding-target-ip').fill('192.0.2.11');
  const moved = page.waitForResponse(
    (r) => new URL(r.url()).pathname === `${path}/ip`,
  );
  await page.getByTestId('binding-change-ip').click();
  await confirm(page, /确认更换目标 IP/);
  const movedResponse = await moved;
  expect(movedResponse.status()).toBe(200);
  await expect(page.getByTestId('binding-ip-remaining')).toHaveText('2');
  await expect(page.getByTestId('binding-details')).toContainText('192.0.2.11');
  const oldIP = await checkBrowserBinding(
    page,
    '192.0.2.10',
    'TEST ONLY M1-06 initial machine',
  );
  expect(oldIP.status()).toBe(403);
  const checked = await checkBrowserBinding(
    page,
    '192.0.2.11',
    'TEST ONLY M1-06 initial machine',
  );
  expect(checked.status()).toBe(200);
  const checkedBody = await checked.json();
  expect(checkedBody.grant.binding_generation).toBe('2');
  const cleared = page.waitForResponse(
    (r) => new URL(r.url()).pathname === `${path}/clear-machine`,
  );
  await page.getByTestId('binding-clear-machine').click();
  await confirm(page, /确认清空机器码/);
  const clearedResponse = await cleared;
  expect(clearedResponse.status()).toBe(200);
  await expect(page.getByTestId('binding-machine-remaining')).toHaveText('2');
  await expect(page.getByTestId('binding-await-machine')).toBeVisible();
  const unsigned = await checkBrowserBinding(
    page,
    '192.0.2.11',
    'TEST ONLY M1-06 new machine',
    false,
  );
  expect(unsigned.status()).toBe(401);
  const replaced = await checkBrowserBinding(
    page,
    '192.0.2.11',
    'TEST ONLY M1-06 new machine',
  );
  expect(replaced.status()).toBe(200);
  const replacedBody = await replaced.json();
  expect(replacedBody.grant.binding_generation).toBe('3');
  const oldMachine = await checkBrowserBinding(
    page,
    '192.0.2.11',
    'TEST ONLY M1-06 initial machine',
  );
  expect(oldMachine.status()).toBe(403);

  // Let the real server commit, then lose the response. The retry must use the same key and consume once.
  await page.route(
    `**${path}/ip`,
    async (route) => {
      const response = await route.fetch();
      expect(response.status()).toBe(200);
      await route.abort('failed');
    },
    { times: 1 },
  );
  await page.getByTestId('binding-target-ip').fill('192.0.2.12');
  const lost = page.waitForEvent(
    'requestfailed',
    (r) => new URL(r.url()).pathname === `${path}/ip`,
  );
  await page.getByTestId('binding-change-ip').click();
  await confirm(page, /确认更换目标 IP/);
  await lost;
  await expect(page.getByTestId('binding-change-ip')).toBeEnabled();
  const replayed = page.waitForResponse(
    (r) => new URL(r.url()).pathname === `${path}/ip`,
  );
  await page.getByTestId('binding-change-ip').click();
  await confirm(page, /确认更换目标 IP/);
  const replayedResponse = await replayed;
  expect(replayedResponse.status()).toBe(200);
  await expect(page.getByTestId('binding-ip-remaining')).toHaveText('1');
  expect(keys).toHaveLength(3);
  expect(!!keys[1] && keys[1] === keys[2]).toBe(true);

  await page.getByTestId('binding-target-ip').fill('192.0.2.13');
  const third = page.waitForResponse(
    (r) => new URL(r.url()).pathname === `${path}/ip`,
  );
  await page.getByTestId('binding-change-ip').click();
  await confirm(page, /确认更换目标 IP/);
  const thirdResponse = await third;
  expect(thirdResponse.status()).toBe(200);
  await expect(page.getByTestId('binding-ip-remaining')).toHaveText('0');
  await expect(page.getByTestId('binding-change-ip')).toBeDisabled();
  await expect(page.getByTestId('binding-clear-machine')).toBeEnabled();

  const other = await browser.newContext({
    baseURL: 'https://127.0.0.1:7790/',
    ignoreHTTPSErrors: true,
  });
  try {
    const b = await other.newPage();
    await loginStore(b, 'test-only-store-b@example.invalid');
    const denied = await b.request.get(path, { headers: await header(b) });
    expect(denied.status()).toBe(404);
    const refused = await b.request.post(`${path}/ip`, {
      data: { targetIp: '192.0.2.13' },
      headers: await header(b),
    });
    expect(refused.status()).toBe(404);
  } finally {
    await other.close();
  }
});

test('M1-06 binding drawer loading, empty, error, retry and deep link states', async ({
  page,
}) => {
  await loginStore(page, 'test-only-store-unbound@example.invalid');
  const licenses = await page.request.get(
    '/license/store/v1/licenses?page=1&pageSize=10',
    { headers: await header(page) },
  );
  expect(licenses.status()).toBe(200);
  const licenseList = await licenses.json();
  const id = licenseList.items[0].id as string;
  const path = `/license/store/v1/licenses/${id}/binding`;
  await page.goto('/account/licenses');
  await page.reload();
  let release: () => void = () => {};
  const gate = new Promise<void>((resolve) => {
    release = resolve;
  });
  await page.route(
    `**${path}`,
    async (route) => {
      await gate;
      await route.continue();
    },
    { times: 1 },
  );
  try {
    await page.getByTestId(`store-binding-${id}`).click();
    await expect(page.getByTestId('binding-loading')).toBeVisible();
  } finally {
    release();
  }
  await expect(page.getByTestId('binding-empty')).toBeVisible();
  await expect(page.getByTestId('binding-change-ip')).toBeDisabled();
  await expect(page.getByTestId('binding-clear-machine')).toBeDisabled();
  await page.route(
    `**${path}`,
    (route) =>
      route.fulfill({
        body: JSON.stringify({
          code: 503,
          message: 'TEST ONLY injected failure',
          reason: 'UNAVAILABLE',
        }),
        contentType: 'application/json',
        status: 503,
      }),
    { times: 1 },
  );
  await page
    .getByTestId('store-binding')
    .getByRole('button', { name: /刷\s*新/ })
    .click();
  await expect(page.getByTestId('binding-error')).toBeVisible();
  await page
    .getByTestId('store-binding')
    .getByRole('button', { name: /刷\s*新/ })
    .click();
  await expect(page.getByTestId('binding-error')).toHaveCount(0);
  await expect(page.getByTestId('binding-empty')).toBeVisible();
});

test('M1-05 real mail registration, login and customer center', async ({
  page,
}) => {
  await page.goto('/');
  await expect(page.getByTestId('store-catalog')).toContainText(
    'TEST ONLY store package',
  );
  await expect(page.getByTestId('portal-success')).toContainText(
    'TEST ONLY License Store',
  );
  await page.getByTestId('nav-account').click();
  await page.getByTestId('store-mode-register').click();
  const email = 'test-only-browser-register@example.invalid';
  await page.getByTestId('store-email').fill(email);
  await page.getByTestId('store-password').fill('TestOnly-Store1!');
  await page.getByTestId('store-send-code').click();
  const runtime = await readRuntime();
  let code = '';
  await expect
    .poll(
      async () => {
        try {
          const messages = JSON.parse(
            await readFile(runtime.smtpFile, 'utf8'),
          ) as { Body: string; To: string }[];
          const mail = messages.findLast((m) => m.To === email);
          code = mail?.Body.match(/verification code is (\d{6})/)?.[1] || '';
          return code.length === 6;
        } catch (error) {
          if ((error as NodeJS.ErrnoException).code === 'ENOENT') return false;
          throw error;
        }
      },
      { timeout: 30_000 },
    )
    .toBe(true);
  await page.getByTestId('store-code').fill(code);
  await page.getByTestId('store-submit').click();
  await expect(page.getByTestId('store-mode-login')).toBeVisible();
  await expect(page.getByTestId('store-code')).toHaveCount(0);
  await loginStore(page, email);
  await expect(page.getByTestId('store-list-empty')).toBeVisible();
  await page.getByTestId('store-logout').click();
  await expect(page).toHaveURL(/\/account\/login/);
});

test('M1-05 purchase, proof, real seller approval, one-time claim and A/B isolation', async ({
  browser,
  page,
}) => {
  await loginStore(page);
  const created = await order(page);
  await page.getByTestId(`store-order-${created.id}`).click();
  await page.getByTestId('store-proof-hash').fill('a'.repeat(64));
  await page.getByTestId('store-proof-submit').click();
  const proof = page.waitForResponse((r) =>
    new URL(r.url()).pathname.endsWith(`/${created.id}/proof`),
  );
  await confirm(page);
  const proofResult = await proof;
  expect(proofResult.status()).toBe(200);
  const context = await browser.newContext({
    baseURL: 'https://127.0.0.1:7790/',
    ignoreHTTPSErrors: true,
  });
  const seller = await context.newPage();
  try {
    await loginSeller(seller, 'test-only-finance');
    await seller.goto('/seller/orders');
    await seller.getByTestId(`review-order-${created.id}`).click();
    await confirm(seller);
    await seller.getByTestId('review-amount').fill('10.123456');
    const approved = seller.waitForResponse((r) =>
      new URL(r.url()).pathname.endsWith(`/${created.id}/review`),
    );
    await seller
      .getByRole('dialog')
      .getByRole('button', { exact: true, name: /确\s*认/ })
      .click();
    const approvedResult = await approved;
    expect(approvedResult.status()).toBe(200);
  } finally {
    await context.close();
  }
  await page.reload();
  await page.getByTestId(`store-order-${created.id}`).click();
  await page.getByTestId('store-claim').click();
  await expect(page.getByTestId('store-activation-code')).toHaveText(
    /^[A-Z2-7]{6}(?:-[A-Z2-7]{6}){3}$/,
  );
  const original = await page
    .getByTestId('store-activation-code')
    .textContent();
  await page.getByTestId('store-reclaim').click();
  await confirm(page);
  await expect
    .poll(
      async () =>
        (await page.getByTestId('store-activation-code').textContent()) !==
        original,
    )
    .toBe(true);
  await page.goto('/account/licenses');
  await expect(page.getByTestId('store-licenses')).toContainText('5');
  const other = await browser.newContext({
    baseURL: 'https://127.0.0.1:7790/',
    ignoreHTTPSErrors: true,
  });
  try {
    const b = await other.newPage();
    await loginStore(b, 'test-only-store-b@example.invalid');
    const denied = await b.request.get(
      `/license/store/v1/orders/${created.id}`,
      { headers: await header(b) },
    );
    expect(denied.status()).toBe(404);
    const admin = await b.request.get('/license/admin/v1/orders', {
      headers: await header(b),
    });
    expect(admin.status()).toBe(401);
    await expect(b.getByTestId('store-list-empty')).toBeVisible();
  } finally {
    await other.close();
  }
});

test('M1-05 cancellation is terminal and keeps orders queryable', async ({
  page,
}) => {
  await loginStore(page);
  const created = await order(page);
  await page.getByTestId(`store-order-${created.id}`).click();
  await page.getByTestId('store-cancel-order').click();
  const cancelled = page.waitForResponse((r) =>
    new URL(r.url()).pathname.endsWith(`/${created.id}/cancel`),
  );
  await confirm(page);
  const cancelledResult = await cancelled;
  expect(cancelledResult.status()).toBe(200);
  await expect(page.getByRole('dialog')).toContainText('CANCELLED');
  await expect(page.getByTestId('store-proof-submit')).toHaveCount(0);
});

test('M1-05 seller store settings, delivery records and zero-price product rejection', async ({
  page,
}) => {
  await loginSeller(page, 'test-only-commerce');
  await page.goto('/seller/store-settings');
  await expect(page.getByTestId('seller-store-settings')).toBeVisible();
  await page
    .getByTestId('setting-description')
    .fill('TEST ONLY updated store introduction');
  const saved = page.waitForResponse(
    (r) =>
      r.request().method() === 'PUT' &&
      new URL(r.url()).pathname === '/license/admin/v1/store-settings',
  );
  await page.getByTestId('save-store-settings').click();
  const savedResult = await saved;
  expect(savedResult.status()).toBe(200);
  await page
    .getByTestId('smtp-test-email')
    .fill('test-only-browser-mail@example.invalid');
  await page.getByTestId('smtp-test-send').click();
  await expect(page.getByTestId('seller-store-settings')).toContainText(
    '邮件投递记录',
  );
  await page.goto('/seller/store-packages');
  await page.getByTestId('seller-create').click();
  await page
    .getByTestId('seller-field-name')
    .fill('TEST ONLY rejected zero package');
  await page.getByTestId('seller-field-templateId').fill('1');
  await page.getByTestId('seller-field-price').fill('0');
  const rejected = page.waitForResponse(
    (r) =>
      r.request().method() === 'POST' &&
      new URL(r.url()).pathname === '/license/admin/v1/store-packages',
  );
  await page
    .getByRole('dialog')
    .getByRole('button', { exact: true, name: /确\s*认/ })
    .click();
  const rejectedResult = await rejected;
  expect(rejectedResult.status()).toBe(400);
  await expect(page.getByRole('dialog')).toBeVisible();
});

test('M1-05 optional TOTP enrollment, login ticket, disable and email password reset', async ({
  page,
}) => {
  const used = new Set<number>();
  const freshCode = (secret: string) => {
    const current = Math.floor(Date.now() / 30_000);
    for (const step of [current - 1, current, current + 1])
      if (!used.has(step)) {
        used.add(step);
        return testOnlyTOTP(secret, step * 30_000 + 1000);
      }
    throw new Error('TEST ONLY code windows exhausted');
  };
  const email = 'test-only-store-b@example.invalid';
  await loginStore(page, email);
  await page.goto('/account/security');
  const enrollment = page.waitForResponse((r) =>
    new URL(r.url()).pathname.endsWith('/totp/enroll'),
  );
  await page.getByTestId('store-totp-enroll').click();
  const material = await enrollment;
  expect(material.status()).toBe(200);
  const enrollmentData = await material.json();
  const secret =
    new URL(enrollmentData.enrollmentUri).searchParams.get('secret') || '';
  await page.getByTestId('store-security-password').fill('TestOnly-Store1!');
  await page.getByTestId('store-security-code').fill(freshCode(secret));
  await page.getByTestId('store-totp-save').click();
  await confirm(page);
  await expect(page).toHaveURL(/\/account\/login/);
  await page.getByTestId('store-email').fill(email);
  await page.getByTestId('store-password').fill('TestOnly-Store1!');
  await page.getByTestId('store-submit').click();
  await page.getByTestId('store-code').fill(freshCode(secret));
  await page.getByTestId('store-submit').click();
  await expect(page).toHaveURL(/\/account\/orders/);
  await page.goto('/account/security');
  await page.getByTestId('store-security-password').fill('TestOnly-Store1!');
  await page.getByTestId('store-security-code').fill(freshCode(secret));
  await page.getByTestId('store-totp-save').click();
  await confirm(page);
  await expect(page).toHaveURL(/\/account\/login/);
  await page.getByTestId('store-mode-reset').click();
  await page.getByTestId('store-email').fill(email);
  await page.getByTestId('store-password').fill('TestOnly-Reset2!');
  const sent = page.waitForResponse((r) =>
    new URL(r.url()).pathname.endsWith('/auth/email-code'),
  );
  await page.getByTestId('store-send-code').click();
  const sentResult = await sent;
  expect(sentResult.status()).toBe(200);
  const runtime = await readRuntime();
  let code = '';
  await expect
    .poll(
      async () => {
        try {
          const messages = JSON.parse(
            await readFile(runtime.smtpFile, 'utf8'),
          ) as { Body: string; To: string }[];
          code =
            messages
              .findLast((m) => m.To === email)
              ?.Body.match(/verification code is (\d{6})/)?.[1] || '';
          return code.length === 6;
        } catch (error) {
          if ((error as NodeJS.ErrnoException).code === 'ENOENT') return false;
          throw error;
        }
      },
      { timeout: 30_000 },
    )
    .toBe(true);
  await page.getByTestId('store-code').fill(code);
  await page.getByTestId('store-submit').click();
  await expect(page.getByTestId('store-code')).toHaveCount(0);
  await page.getByTestId('store-email').fill(email);
  await page.getByTestId('store-password').fill('TestOnly-Reset2!');
  await page.getByTestId('store-submit').click();
  await expect(page).toHaveURL(/\/account\/orders/);
});
