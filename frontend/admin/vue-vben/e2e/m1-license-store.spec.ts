import type { Page } from '@playwright/test';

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
async function confirm(page: Page) {
  await page
    .getByRole('button', { exact: true, name: /确\s*认/ })
    .last()
    .click();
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
