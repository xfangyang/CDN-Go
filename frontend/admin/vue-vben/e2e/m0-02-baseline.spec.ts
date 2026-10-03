import { Buffer } from 'node:buffer';

import { expect, test } from '@playwright/test';

import { login, openFiles, readRuntime } from './helpers';

// An inert 1x1 PNG fixture; no external files, accounts or object storage.
const image = Buffer.from(
  'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR4nGNgYGD4DwABBAEAX+XDSwAAAABJRU5ErkJggg==',
  'base64',
);

test.beforeEach(async ({ page }) => {
  await login(page);
});

test('M0-02 real login, file upload, signed download and avatar upload', async ({
  page,
}) => {
  const runtime = await readRuntime();
  const filename = `m0-02-file-${Date.now()}.png`;
  await openFiles(page);
  const uploadResponse = page.waitForResponse(
    (response) =>
      new URL(response.url()).pathname === '/api/admin/v1/file/upload' &&
      response.request().method() === 'POST',
  );
  await page.locator('input[type="file"]').setInputFiles({
    buffer: image,
    mimeType: 'image/png',
    name: filename,
  });
  const completedUploadResponse = await uploadResponse;
  expect(completedUploadResponse.status()).toBe(200);
  const row = page
    .locator('.vxe-body--row')
    .filter({ hasText: filename })
    .first();
  await expect(row).toBeVisible();
  await expect(row).toContainText('本地');

  const downloadResponse = page.waitForResponse(
    (response) =>
      new URL(response.url()).pathname === '/api/admin/v1/file/download',
  );
  await row.getByRole('button').first().click();
  const signedResponse = await downloadResponse;
  expect(signedResponse.status()).toBe(200);
  const { downloadUrl } = (await signedResponse.json()) as {
    downloadUrl?: string;
  };
  if (!downloadUrl) throw new Error('The signed download URL is missing');
  const signedURL = new URL(downloadUrl, runtime.apiURL);
  if (signedURL.origin !== new URL(runtime.apiURL).origin) {
    throw new Error('The signed file must be served by the local API');
  }
  expect(signedURL.pathname).toBe('/api/admin/v1/file/image');
  const downloaded = await page.request.get(signedURL.href);
  expect(downloaded.status()).toBe(200);
  expect(await downloaded.body()).toEqual(image);

  await page.goto('./#/profile');
  const avatarResponse = page.waitForResponse(
    (response) =>
      new URL(response.url()).pathname === '/api/admin/v1/me/avatar' &&
      response.request().method() === 'POST',
  );
  await page.locator('input[type="file"][accept="image/*"]').setInputFiles({
    buffer: image,
    mimeType: 'image/png',
    name: 'm0-02-avatar.png',
  });
  const completedAvatarResponse = await avatarResponse;
  expect(completedAvatarResponse.status()).toBe(200);
  const avatar = page.locator('.avatar-preview img');
  await expect(avatar).toBeVisible();
  await expect
    .poll(() =>
      avatar.evaluate((element: HTMLImageElement) => element.naturalWidth),
    )
    .toBeGreaterThan(0);
});

test('M0-02 file list shows loading and empty states', async ({ page }) => {
  let releaseResponse: () => void = () => {};
  const waiting = new Promise<void>((resolve) => {
    releaseResponse = resolve;
  });
  await page.route('**/api/admin/v1/files?*', async (route) => {
    await waiting;
    await route.fulfill({ json: { total: '0', items: [] } });
  });
  try {
    await openFiles(page);
    await expect(page.locator('.vben-grid-skeleton')).toBeVisible();
  } finally {
    releaseResponse();
  }
  await expect(page.locator('.vxe-table--empty-placeholder')).toBeVisible();
  await expect(page.locator('.vben-grid-skeleton')).toHaveCount(0);
});

test('M0-02 upload failure shows an error and does not add a file', async ({
  page,
}) => {
  const filename = 'm0-02-rejected.png';
  await openFiles(page);
  await page.route('**/api/admin/v1/file/upload', (route) =>
    route.fulfill({
      json: { code: 500, message: 'M0-02 simulated upload failure' },
      status: 500,
    }),
  );
  await page.locator('input[type="file"]').setInputFiles({
    buffer: image,
    mimeType: 'image/png',
    name: filename,
  });
  await expect(page.getByText('上传失败', { exact: true })).toBeVisible();
  await expect(
    page.locator('.vxe-body--row').filter({ hasText: filename }),
  ).toHaveCount(0);
});
