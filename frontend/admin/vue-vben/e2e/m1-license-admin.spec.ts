import { expect, test } from '@playwright/test';

import { pickById } from './helpers';
import { loginSeller, shown } from './license-helpers';

test('M1-04 customer and template CRUD, license U-015 terminal actions and audit', async ({
  page,
}) => {
  await loginSeller(page, 'test-only-operator');
  await page.goto('/seller/customers');
  await page.getByTestId('seller-create').click();
  await page
    .getByTestId('seller-field-name')
    .fill('TEST ONLY browser customer');
  const customerCreated = page.waitForResponse(
    (r) =>
      r.request().method() === 'POST' &&
      new URL(r.url()).pathname === '/license/admin/v1/customers',
  );
  await page.getByRole('button', { exact: true, name: /确\s*认/ }).click();
  const customerResponse = await customerCreated;
  expect(customerResponse.status()).toBe(200);
  const customer = await customerResponse.json();
  await expect(
    page
      .getByText('TEST ONLY browser customer', { exact: true })
      .filter({ visible: true }),
  ).toBeVisible();
  await page.goto('/seller/templates');
  await page.getByTestId('seller-create').click();
  await page
    .getByTestId('seller-field-name')
    .fill('TEST ONLY browser template');
  const templateCreated = page.waitForResponse(
    (r) =>
      r.request().method() === 'POST' &&
      new URL(r.url()).pathname === '/license/admin/v1/templates',
  );
  await page.getByRole('button', { exact: true, name: /确\s*认/ }).click();
  const templateResponse = await templateCreated;
  expect(templateResponse.status()).toBe(200);
  const template = await templateResponse.json();
  await expect(
    page
      .getByText('TEST ONLY browser template', { exact: true })
      .filter({ visible: true }),
  ).toBeVisible();
  await page.goto('/seller/licenses');
  await page.getByTestId('seller-create').click();
  await pickById(page.getByTestId('seller-field-customerId'), customer.id);
  await pickById(page.getByTestId('seller-field-templateId'), template.id);
  const licenseCreated = page.waitForResponse(
    (r) =>
      r.request().method() === 'POST' &&
      new URL(r.url()).pathname === '/license/admin/v1/licenses',
  );
  await page.getByRole('button', { exact: true, name: /确\s*认/ }).click();
  const licenseResponse = await licenseCreated;
  expect(licenseResponse.status()).toBe(200);
  const license = await licenseResponse.json();
  const action = (name: string) =>
    page.locator(
      `[data-license-id="${license.id}"][data-testid="license-${name}"]`,
    );
  const shownAction = (name: string) => action(name).filter({ visible: true });
  // The create drawer animates out; wait so its 确认 button does not match too.
  await expect(page.getByRole('dialog')).toBeHidden();
  await expect(shownAction('suspend')).toBeVisible();
  await shownAction('suspend').click();
  await page.getByRole('button', { exact: true, name: /确\s*认/ }).click();
  await page
    .getByRole('textbox', { exact: true, name: /原因$/ })
    .fill('TEST ONLY suspend');
  await page
    .getByRole('dialog')
    .getByRole('button', { exact: true, name: /确\s*认/ })
    .click();
  // The reason dialog animates out; its 确认 button must be gone before the
  // next popconfirm opens, or both buttons match.
  await expect(page.getByRole('dialog')).toBeHidden();
  await expect(shownAction('resume')).toBeVisible();
  await shownAction('revoke').click();
  await page.getByRole('button', { exact: true, name: /确\s*认/ }).click();
  await page
    .getByRole('textbox', { exact: true, name: /原因$/ })
    .fill('TEST ONLY revoke');
  await page
    .getByRole('dialog')
    .getByRole('button', { exact: true, name: /确\s*认/ })
    .click();
  await expect(
    page.getByRole('cell', { name: /^(已吊销|Revoked)$/ }),
  ).toBeVisible();
  await expect(action('resume')).toHaveCount(0);
  await expect(action('extend')).toHaveCount(0);
  await page.goto('/seller/change-logs');
  await expect(
    page.getByText('TEST ONLY revoke', { exact: true }),
  ).toBeVisible();
});
test('M1-04 all seller lists show loading, empty, error, retry and success', async ({
  page,
}) => {
  await loginSeller(page, 'test-only-states');
  for (const resource of [
    'customers',
    'templates',
    'licenses',
    'check-events',
    'change-logs',
    'permissions',
    'roles',
    'accounts',
  ]) {
    let release: (() => void) | undefined;
    const paused = new Promise<void>((resolve) => {
      release = resolve;
    });
    await page.route(`**/license/admin/v1/${resource}?*`, async (route) => {
      await paused;
      await route.fulfill({ json: { total: '0', items: [] }, status: 200 });
    });
    if (resource === 'roles' || resource === 'accounts') {
      await page.goto('/seller/permissions');
      await page.getByTestId(`seller-tab-${resource}`).click();
    } else {
      await page.goto(`/seller/${resource}`);
    }
    await expect(page.locator('.vxe-loading')).toBeVisible();
    release?.();
    await expect(shown(page, 'seller-empty')).toBeVisible();
    await page.unroute(`**/license/admin/v1/${resource}?*`);
    await page.route(`**/license/admin/v1/${resource}?*`, (route) =>
      route.fulfill({
        json: {
          code: 503,
          message: 'TEST ONLY failure',
          reason: 'TEST_ONLY_UNAVAILABLE',
        },
        status: 503,
      }),
    );
    await page.getByTestId('seller-refresh').click();
    await expect(page.getByTestId('seller-error')).toBeVisible();
    await page.unroute(`**/license/admin/v1/${resource}?*`);
    await page.getByTestId('seller-error').getByRole('button').click();
    await expect(page.getByTestId('seller-error')).toHaveCount(0);
  }
});

test('M1-04 roles bind permission points, seller accounts enroll separately, API sync remains controlled', async ({
  page,
}) => {
  await loginSeller(page, 'test-only-permissions');
  await page.goto('/seller/permissions');
  await page.getByTestId('seller-tab-roles').click();
  await page.getByTestId('seller-create').click();
  await page
    .getByRole('textbox', { name: /编码$/ })
    .fill('test_only_browser_role');
  await page.getByTestId('seller-field-name').fill('TEST ONLY browser role');
  const permissionInput = page
    .getByTestId('seller-field-permissionIds')
    .locator('input');
  await permissionInput.click();
  await permissionInput.fill('cdn:license_customer:read');
  await page.getByTitle('cdn:license_customer:read', { exact: true }).click();
  await page
    .getByRole('dialog')
    .getByRole('button', { name: /确\s*认/ })
    .click();
  await expect(
    page
      .getByText('TEST ONLY browser role', { exact: true })
      .filter({ visible: true }),
  ).toBeVisible();
  await page.getByTestId('seller-tab-accounts').click();
  await page.getByTestId('seller-create').click();
  await page
    .getByTestId('seller-field-username')
    .fill('test-only-browser-created');
  await page
    .getByTestId('seller-field-initialPassword')
    .fill('TestOnly-Created1!');
  const roleInput = page.getByTestId('seller-field-roleIds').locator('input');
  await roleInput.click();
  await roleInput.fill('cdn_viewer');
  await page.getByTitle('cdn_viewer', { exact: true }).click();
  await page
    .getByRole('dialog')
    .getByRole('button', { name: /确\s*认/ })
    .click();
  await expect(
    page
      .getByText('test-only-browser-created', { exact: true })
      .filter({ visible: true }),
  ).toBeVisible();
  const [apiSync] = await Promise.all([
    page.waitForResponse(
      (r) => new URL(r.url()).pathname === '/license/admin/v1/apis/sync',
    ),
    page.getByRole('button', { name: /同步接口/ }).click(),
  ]);
  expect(apiSync.status()).toBe(200);
  await expect(
    page.getByText('操作成功', { exact: true }).last(),
  ).toBeVisible();
  const [menuSync] = await Promise.all([
    page.waitForResponse(
      (r) => new URL(r.url()).pathname === '/license/admin/v1/menus/sync',
    ),
    page.getByRole('button', { name: /同步菜单/ }).click(),
  ]);
  expect(menuSync.status()).toBe(200);
  await expect(
    page.getByText('操作成功', { exact: true }).last(),
  ).toBeVisible();
});
