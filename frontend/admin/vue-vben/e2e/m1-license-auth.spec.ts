import { expect, test } from '@playwright/test';

import { loginSeller } from './license-helpers';

test('M1-04 R-AUTH-02/05 initial seller must change password and enroll TOTP before management', async ({
  page,
}) => {
  await loginSeller(page, 'admin', true);
  await page.getByTestId('seller-logout').click();
  await expect(page).toHaveURL(/\/seller\/login/);
  await page.goto('/seller/customers');
  await expect(page).toHaveURL(/\/seller\/login/);
});
test('M1-04 viewer can read but cannot create or change licenses', async ({
  page,
}) => {
  await loginSeller(page, 'test-only-viewer');
  await page.goto('/seller/customers');
  await expect(page.getByTestId('seller-customers')).toBeVisible();
  await expect(page.getByTestId('seller-create')).toHaveCount(0);
  const token = await page.evaluate(() =>
    sessionStorage.getItem('cdn-license:seller:session:v1'),
  );
  const response = await page.request.post('/license/admin/v1/licenses', {
    data: { data: { customerId: '1', templateId: '1' } },
    headers: { Authorization: `Bearer ${token}` },
  });
  expect(response.status()).toBe(403);
});
