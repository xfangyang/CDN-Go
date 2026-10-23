import type { Page } from '@playwright/test';

import process from 'node:process';

import { expect, test } from '@playwright/test';

import { login } from './m2-helpers';

test.use({
  baseURL: process.env.E2E_BASE_URL || 'https://localhost:7795/',
  screenshot: 'off',
  trace: 'off',
  video: 'off',
});
const endpoint = '/api/admin/v1/scoped-settings/';
async function save(page: Page, category: string) {
  const response = page.waitForResponse(
    (r) =>
      r.url().includes(`${endpoint}${category}/GLOBAL/0`) &&
      r.request().method() === 'PUT',
  );
  await page
    .locator('[role="dialog"]:visible')
    .getByRole('button', { name: /确\s*认|Confirm/ })
    .click();
  const result = await response;
  expect(result.status()).toBe(200);
  expect(result.request().postDataJSON().updateMask).toBe('valuesJson');
  await expect(page.locator('[role="dialog"]:visible')).toHaveCount(0);
  return result.request().postDataJSON();
}
test('M3-09 R-CFG-01 loading, empty overrides, failure retry and typed false/zero/clear', async ({
  page,
}) => {
  const session = await login(page, 'admin', 'admin');
  const checked = await page.request.post(
    '/api/admin/v1/license-runtime/check',
    { data: {}, headers: { Authorization: `Bearer ${session.access_token}` } },
  );
  expect(checked.status()).toBe(200);
  const synced = await page.request.post(
    '/api/admin/v1/permissions/sync:perms',
    { data: {}, headers: { Authorization: `Bearer ${session.access_token}` } },
  );
  expect(synced.status()).toBe(200);
  let release = () => {};
  const hold = new Promise<void>((resolve) => {
    release = resolve;
  });
  await page.route(
    `**${endpoint}NGINX/GLOBAL/0`,
    async (route) => {
      await hold;
      await route.continue();
    },
    { times: 1 },
  );
  await page.goto('/admin/#/cdn/config/nginx');
  await expect(page.getByTestId('settings-loading')).toBeVisible();
  release();
  await expect(page.getByTestId('edit-gzip_vary')).toBeVisible();
  await page.getByTestId('edit-gzip_vary').click();
  const toggle = page.getByTestId('setting-value');
  if ((await toggle.getAttribute('aria-checked')) === 'true')
    await toggle.click();
  const nginxSaved = await save(page, 'NGINX');
  expect(JSON.parse(nginxSaved.valuesJson)).toEqual({
    gzip_vary: false,
  });
  await page.getByTestId('inherit-gzip_vary').click();
  const cleared = page.waitForResponse(
    (r) => r.url().includes(endpoint) && r.request().method() === 'PUT',
  );
  await page
    .locator('.ant-popover:visible')
    .getByRole('button', { name: /确\s*定|OK/ })
    .click();
  const clearResponse = await cleared;
  expect(clearResponse.request().postDataJSON().removePaths).toEqual([
    'gzip_vary',
  ]);
  await expect(page.getByTestId('inherit-gzip_vary')).toHaveCount(0);
  await expect(page.getByTestId('settings-empty')).toBeVisible();
  await page.route(`**${endpoint}RESOURCE/GLOBAL/0`, (route) =>
    route.abort('failed'),
  );
  await page.goto('/admin/#/cdn/config/resource-limits');
  await expect(page.getByTestId('settings-error')).toBeVisible();
  await page.unroute(`**${endpoint}RESOURCE/GLOBAL/0`);
  await page.getByTestId('settings-error').getByRole('button').click();
  await expect(page.getByTestId('edit-site.daily_log_downloads')).toBeVisible();
  await page.getByTestId('edit-site.daily_log_downloads').click();
  await page.getByTestId('setting-value').fill('0');
  const resourceSaved = await save(page, 'RESOURCE');
  expect(JSON.parse(resourceSaved.valuesJson)).toEqual({
    site: { daily_log_downloads: 0 },
  });
});
test('M3-09 error HTML preview isolates scripts and empty explicitly restores embedded page', async ({
  page,
}) => {
  await login(page, 'admin', 'admin');
  await page.goto('/admin/#/cdn/config/error-pages');
  await page.getByTestId('edit-domain_not_configured').click();
  await page
    .getByTestId('setting-value')
    .fill(
      '<h1>TEST ONLY M309 preview</h1><script>parent.document.title="UNSAFE"</script>',
    );
  await save(page, 'ERROR_PAGE');
  const row = page
    .locator('.vxe-table--main-wrapper .vxe-body--row')
    .filter({ hasText: 'domain_not_configured' })
    .first();
  await row.getByRole('button', { exact: true, name: '隔离预览' }).click();
  const frame = page.getByTestId('error-page-preview');
  await expect(frame).toHaveAttribute('sandbox', '');
  await expect(
    page
      .frameLocator('[data-testid="error-page-preview"]')
      .getByRole('heading'),
  ).toHaveText('TEST ONLY M309 preview');
  expect(await page.title()).not.toBe('UNSAFE');
  await page.locator('.ant-modal-close').click();
  await page.getByTestId('edit-domain_not_configured').click();
  await page.getByTestId('setting-value').fill('');
  const pageSaved = await save(page, 'ERROR_PAGE');
  expect(JSON.parse(pageSaved.valuesJson)).toEqual({
    domain_not_configured: '',
  });
  await row.getByRole('button', { exact: true, name: '隔离预览' }).click();
  await expect(
    page.frameLocator('[data-testid="error-page-preview"]').locator('body'),
  ).toContainText('域名未配置');
});
test('M3-09 viewer reads configuration but cannot write', async ({ page }) => {
  const session = await login(page, 'admin', 'm203-viewer');
  await page.goto('/admin/#/cdn/config/nginx');
  await expect(page.getByTestId('scoped-settings')).toBeVisible();
  await expect(page.getByTestId('edit-gzip_vary')).toHaveCount(0);
  const response = await page.request.put(`${endpoint}NGINX/GLOBAL/0`, {
    data: {
      removePaths: [],
      revision: '0',
      updateMask: 'valuesJson',
      valuesJson: '{}',
    },
    headers: { Authorization: `Bearer ${session.access_token}` },
  });
  expect(response.status()).toBe(403);
});

test('M3-09 area and node selectors load their actual inherited values', async ({
  page,
}) => {
  await login(page, 'admin', 'admin');
  await page.goto('/admin/#/cdn/config/nginx');
  for (const [scope, label] of [
    ['AREA', '区域'],
    ['NODE', '节点'],
  ]) {
    await page.getByTestId('setting-scope').click();
    await page
      .locator('.ant-select-dropdown:visible')
      .getByTitle(label, { exact: true })
      .click();
    await page.locator('[data-testid="setting-target"].ant-select').click();
    await page
      .locator('.ant-select-dropdown:visible .ant-select-item-option')
      .filter({ hasText: /\(#\d+\)/ })
      .first()
      .click();
    const result = page.waitForResponse(
      (r) =>
        r.url().includes(`${endpoint}NGINX/${scope}/`) &&
        r.request().method() === 'GET',
    );
    await page.getByRole('button', { name: /加\s*载/ }).click();
    const loaded = await result;
    expect(loaded.status()).toBe(200);
    await expect(page.getByTestId('scoped-settings')).toBeVisible();
  }
});
