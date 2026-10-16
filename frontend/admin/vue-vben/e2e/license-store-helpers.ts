import type { Page } from '@playwright/test';

import { readFile } from 'node:fs/promises';

import { expect } from '@playwright/test';

import { readRuntime } from './helpers';

export async function confirmAction(page: Page, title: RegExp) {
  const popup = page.getByRole('tooltip', { name: title });
  await popup.getByRole('button', { exact: true, name: /确\s*认/ }).click();
  await expect(popup).toBeHidden();
}
export async function storeHeaders(page: Page) {
  return page.evaluate(() => ({
    Authorization: `Bearer ${sessionStorage.getItem('cdn-license:store:session:v1')}`,
  }));
}
export async function loginStore(page: Page, email: string) {
  await page.goto('/account/login');
  await page.getByTestId('store-email').fill(email);
  await page.getByTestId('store-password').fill('TestOnly-Store1!');
  await page.getByTestId('store-submit').click();
  await expect(page).toHaveURL(/\/account\/orders$/);
}
export async function mailCode(email: string) {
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
  return code;
}

export async function waitLicenseLocale(page: Page, locale: 'en-US' | 'zh-CN') {
  // Vben persists preferences with a debounce. Observe that write before reload,
  // without a fixed sleep or reading any authentication state.
  await expect
    .poll(() =>
      page.evaluate(
        (expected) =>
          Object.keys(localStorage).some((key) => {
            if (
              !key.startsWith('cdngo-license-') ||
              !key.endsWith('-preferences')
            )
              return false;
            const record = JSON.parse(localStorage.getItem(key) || '{}');
            return record.value?.app?.locale === expected;
          }),
        locale,
      ),
    )
    .toBe(true);
}
