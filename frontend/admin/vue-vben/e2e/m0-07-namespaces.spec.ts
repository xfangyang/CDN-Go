import type { Page } from '@playwright/test';

import { expect, test } from '@playwright/test';

import { controlledUserPortal } from './portal-fixture';

interface PreferenceRecord {
  key: string;
  value: string;
}

test('M0-07 three portals preserve independent preference namespaces', async ({
  page,
}) => {
  await controlledUserPortal(page);
  await page.route('**/api/user/v1/overview', (route) =>
    route.fulfill({ json: null }),
  );
  await page.route('**/license/store/v1/catalog/site', (route) =>
    route.fulfill({ json: null }),
  );
  await page.goto('./#/auth/login');
  await expect(page.locator('input[autocomplete="username"]')).toBeVisible();
  const admin = await readPreference(page, 'cdngo-admin-');
  const foreign: PreferenceRecord[] = [admin];

  for (const app of [
    { name: 'user', url: 'http://127.0.0.1:15667/' },
    { name: 'license', url: 'http://127.0.0.1:15668/' },
  ]) {
    // Copy only harmless preferences to simulate apps sharing an origin.
    // Authentication state is never read, copied or printed.
    await page.addInitScript((records: PreferenceRecord[]) => {
      for (const { key, value } of records) localStorage.setItem(key, value);
    }, foreign);
    await page.goto(app.url);
    await expect(page.getByTestId('portal-empty')).toBeVisible();
    const initial = await readPreference(page, `cdngo-${app.name}-`);
    expect(preferenceLocale(initial)).toBe('zh-CN');
    for (const other of foreign) {
      expect(initial.key).not.toBe(other.key);
      await expectStoredPreference(page, other);
    }
    await page.getByTestId('toggle-locale').click();
    await expect
      .poll(async () =>
        preferenceLocale(await readPreference(page, `cdngo-${app.name}-`)),
      )
      .toBe('en-US');
    const updated = await readPreference(page, `cdngo-${app.name}-`);
    await page.reload();
    await expect(page.getByTestId('portal-empty')).toBeVisible();
    expect(
      preferenceLocale(await readPreference(page, `cdngo-${app.name}-`)),
    ).toBe('en-US');
    for (const other of foreign) await expectStoredPreference(page, other);
    foreign.push(updated);
  }
  expect(new Set(foreign.map(({ key }) => key)).size).toBe(3);
});

async function readPreference(
  page: Page,
  prefix: string,
): Promise<PreferenceRecord> {
  await expect
    .poll(() =>
      page.evaluate(
        (keyPrefix) =>
          Object.keys(localStorage).filter(
            (key) => key.startsWith(keyPrefix) && key.endsWith('-preferences'),
          ).length,
        prefix,
      ),
    )
    .toBe(1);
  return page.evaluate((keyPrefix) => {
    const key = Object.keys(localStorage).find(
      (candidate) =>
        candidate.startsWith(keyPrefix) && candidate.endsWith('-preferences'),
    );
    const value = key && localStorage.getItem(key);
    if (!key || !value) throw new Error('Portal preferences are missing');
    return { key, value };
  }, prefix);
}

function preferenceLocale(record: PreferenceRecord): string | undefined {
  const stored = JSON.parse(record.value) as {
    value?: { app?: { locale?: string } };
  };
  return stored.value?.app?.locale;
}

async function expectStoredPreference(page: Page, record: PreferenceRecord) {
  const unchanged = await page.evaluate(
    ({ key, value }) => localStorage.getItem(key) === value,
    record,
  );
  expect(unchanged).toBe(true);
}
