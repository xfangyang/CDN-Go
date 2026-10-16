import { Buffer } from 'node:buffer';
import { createHash, createPrivateKey, sign } from 'node:crypto';
import { readFile } from 'node:fs/promises';

import { expect, test } from '@playwright/test';

import { loginSeller } from './license-helpers';

const files = [
  {
    buffer: Buffer.from('# TEST ONLY; no installation\n'),
    mimeType: 'text/plain',
    name: 'install-master.sh',
  },
  {
    buffer: Buffer.from('TEST ONLY; not a distributable archive\n'),
    mimeType: 'application/gzip',
    name: 'test-only-master.tar.gz',
  },
];
const packageFile = files.find(
  (file) => file.name === 'test-only-master.tar.gz',
);
if (!packageFile) throw new Error('Missing test-only package fixture');
function signedManifest(channel = 'trial') {
  const manifest = {
    channel,
    files: files.map((f) => ({
      name: f.name,
      sha256: createHash('sha256').update(f.buffer).digest('hex'),
      size: f.buffer.length,
    })),
    minimum_upgrade_version: '0.0.0',
    published_at: '2026-10-16T00:00:00Z',
    schema: 'v1',
    version: '0.0.0-browser-test-only',
  };
  const canonical = JSON.stringify(manifest); // Each object is deliberately written in sorted-key order.
  const seed = createHash('sha256')
    .update('TEST ONLY M1-07 browser release signing')
    .digest();
  const key = createPrivateKey({
    format: 'der',
    key: Buffer.concat([
      Buffer.from('302e020100300506032b657004220420', 'hex'),
      seed,
    ]),
    type: 'pkcs8',
  });
  const signature = sign(
    null,
    Buffer.from(`cdn-go-release-manifest-v1\n${canonical}`),
    key,
  ).toString('base64url');
  return JSON.stringify({ manifest, signature });
}

// M1-07: actual seller upload and customer download; temporary inert files only, no real installation.
test('M1-07 release upload states, signed files, customer download and install command', async ({
  context,
  page,
}) => {
  await loginSeller(page, 'test-only-release');
  let releaseList = 0;
  let releaseLoading!: () => void;
  const loading = new Promise<void>((resolve) => {
    releaseLoading = resolve;
  });
  await page.route('**/license/admin/v1/releases?*', async (route) => {
    if (releaseList++ === 0) await loading;
    return route.continue();
  });
  await page.goto('/seller/releases');
  await expect(page.getByTestId('release-loading')).toBeVisible();
  releaseLoading();
  await expect(page.getByTestId('release-empty')).toBeVisible();
  await page.unroute('**/license/admin/v1/releases?*');
  await page.route('**/license/admin/v1/releases?*', (route) =>
    route.fulfill({
      body: '{"reason":"TEST_ONLY_LIST_FAILURE"}',
      contentType: 'application/json',
      status: 503,
    }),
  );
  await page.getByTestId('release-refresh').click();
  await expect(page.getByTestId('release-error')).toBeVisible();
  await page.unroute('**/license/admin/v1/releases?*');
  await page.getByTestId('release-refresh').click();
  await expect(page.getByTestId('release-empty')).toBeVisible();
  await page.getByTestId('release-manifest').fill(signedManifest('stable'));
  await page.locator('input[type=file]').setInputFiles(files);
  let uploadResponse = page.waitForResponse((r) =>
    new URL(r.url()).pathname.endsWith('/releases/upload'),
  );
  await page.getByTestId('release-upload').click();
  let response = await uploadResponse;
  expect(response.status()).toBe(409);
  await page.getByTestId('release-manifest').fill(signedManifest());
  uploadResponse = page.waitForResponse((r) =>
    new URL(r.url()).pathname.endsWith('/releases/upload'),
  );
  await page.getByTestId('release-upload').click();
  response = await uploadResponse;
  expect(response.status()).toBe(200);
  const release = await response.json();
  await expect(page.getByTestId(`release-details-${release.id}`)).toBeVisible();
  await page.goto('/account/login');
  await page
    .getByTestId('store-email')
    .fill('test-only-store-download@example.invalid');
  await page.getByTestId('store-password').fill('TestOnly-Store1!');
  await page.getByTestId('store-submit').click();
  await expect(page).toHaveURL(/\/account\/orders/);
  await page.goto('/account/downloads');
  await page.getByTestId(`release-details-${release.id}`).click();
  await expect(
    page.getByText(packageFile.buffer.length.toString(), { exact: true }),
  ).toBeVisible();
  await page.getByTestId('download-test-only-master.tar.gz').click();
  await expect(page.getByText(/下载失败，请核对/)).toBeVisible();
  await page.getByTestId('download-code').fill('TESTONLYM107DOWNLOAD0000');
  const badExchange = page.waitForResponse((r) =>
    new URL(r.url()).pathname.endsWith('/download-token'),
  );
  await page.getByTestId('download-token').click();
  const rejected = await badExchange;
  expect(rejected.status()).toBe(401);
  await page.getByTestId('download-code').fill('TESTON-LYM107-DOWNLO-AD0001');
  await page.getByTestId('download-token').click();
  await expect(page.getByTestId('download-token-ready')).toBeVisible();
  const completed = page.waitForEvent('download');
  await page.getByTestId('download-test-only-master.tar.gz').click();
  const downloaded = await completed;
  expect(downloaded.suggestedFilename()).toBe('test-only-master.tar.gz');
  const downloadedPath = await downloaded.path();
  expect(downloadedPath).toBeTruthy();
  if (!downloadedPath) throw new Error('Missing downloaded file');
  expect(await readFile(downloadedPath)).toEqual(packageFile.buffer);
  await context.grantPermissions(['clipboard-read', 'clipboard-write']);
  await page.getByTestId('copy-install-command').click();
  const command = await page.evaluate(() => navigator.clipboard.readText());
  expect(command).toContain(`/releases/${release.id}/files/install-master.sh`);
  expect(command).toContain('sha256sum -c -');
  expect(command).not.toMatch(/activation-code|Bearer|TESTONLYM107DOWNLOAD/);
  await page.keyboard.press('Escape');
  await page.getByTestId(`release-details-${release.id}`).click();
  await expect(page.getByTestId('download-token-ready')).toHaveCount(0);
});
