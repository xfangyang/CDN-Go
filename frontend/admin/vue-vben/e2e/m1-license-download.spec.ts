import { Buffer } from 'node:buffer';
import {
  createHash,
  createHmac,
  createPrivateKey,
  randomUUID,
  sign,
} from 'node:crypto';
import { readFile } from 'node:fs/promises';

import { expect, test } from '@playwright/test';

import { freshTestOnlyTOTP, loginSeller } from './license-helpers';
import { confirmAction, mailCode, storeHeaders } from './license-store-helpers';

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
function signedManifest(
  channel = 'trial',
  version = '0.0.0-browser-test-only',
) {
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
    version,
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

// M1-08 / §14.1 / R-FIN-02/03 / R-LIC-01/03/07/08/09:
// One newly registered customer traverses the complete real workflow. Only
// response timing is controlled; mail, signing, transactions and downloads are real.
test('M1-08 full real customer journey, secret lifetime and signed controller recovery', async ({
  browser,
  context,
  page,
}) => {
  test.setTimeout(180_000);
  const email = `test-only-journey-${randomUUID()}@example.invalid`;
  await page.goto('/account/login');
  await page.getByTestId('store-mode-register').click();
  await page.getByTestId('store-email').fill(email);
  await page.getByTestId('store-password').fill('TestOnly-Store1!');
  await page.getByTestId('store-send-code').click();
  await page.getByTestId('store-code').fill(await mailCode(email));
  const registered = page.waitForResponse((r) =>
    new URL(r.url()).pathname.endsWith('/auth/register'),
  );
  await page.getByTestId('store-submit').click();
  const registration = await registered;
  expect(registration.status()).toBe(200);
  await expect(page.getByTestId('store-code')).toHaveCount(0);
  await page.getByTestId('store-email').fill(email);
  await page.getByTestId('store-password').fill('TestOnly-Store1!');
  await page.getByTestId('store-submit').click();
  await expect(page).toHaveURL(/\/account\/orders$/);
  await expect(page.getByTestId('store-list-empty')).toBeVisible();

  await page.getByTestId('store-nav-security').click();
  const enrollment = page.waitForResponse((r) =>
    new URL(r.url()).pathname.endsWith('/totp/enroll'),
  );
  await page.getByTestId('store-totp-enroll').click();
  const enrollmentResponse = await enrollment;
  expect(enrollmentResponse.status()).toBe(200);
  const material = await enrollmentResponse.json();
  const secret =
    new URL(material.enrollmentUri).searchParams.get('secret') || '';
  const used = new Set<number>();
  await page.getByTestId('store-security-password').fill('TestOnly-Store1!');
  await page
    .getByTestId('store-security-code')
    .fill(await freshTestOnlyTOTP(secret, used));
  await page.getByTestId('store-totp-save').click();
  await confirmAction(page, /确认修改双重验证/);
  await expect(page).toHaveURL(/\/account\/login$/);
  await page.getByTestId('store-email').fill(email);
  await page.getByTestId('store-password').fill('TestOnly-Store1!');
  await page.getByTestId('store-submit').click();
  await page
    .getByTestId('store-code')
    .fill(await freshTestOnlyTOTP(secret, used));
  await page.getByTestId('store-submit').click();
  await expect(page).toHaveURL(/\/account\/orders$/);

  await page.getByTestId('store-nav-purchase').click();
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
  const writes: string[] = [];
  page.on('request', (r) => {
    if (
      r.method() === 'POST' &&
      new URL(r.url()).pathname === '/license/store/v1/orders'
    )
      writes.push(r.url());
  });
  await page.getByTestId('store-create-order').click();
  const confirmation = page.getByRole('tooltip', { name: /确认按所选套餐/ });
  await confirmation
    .getByRole('button', { exact: true, name: /取\s*消/ })
    .click();
  await expect(confirmation).toBeHidden();
  expect(writes).toHaveLength(0);
  const created = page.waitForResponse(
    (r) =>
      r.request().method() === 'POST' &&
      new URL(r.url()).pathname === '/license/store/v1/orders',
  );
  await page.getByTestId('store-create-order').click();
  await confirmAction(page, /确认按所选套餐/);
  const createdResponse = await created;
  expect(createdResponse.status()).toBe(200);
  const order = await createdResponse.json();
  expect(order.amountDue).toBe('10.123456');
  const headers = await storeHeaders(page);
  for (const injected of [
    { amountDue: '0.000001' },
    { walletAddress: 'TEST ONLY forged wallet' },
    { customerId: '999999999' },
  ]) {
    const denied = await page.request.post('/license/store/v1/orders', {
      data: {
        paymentWalletId: order.paymentWalletId,
        storePackageId: order.storePackageId,
        ...injected,
      },
      headers: { ...headers, 'Idempotency-Key': randomUUID() },
    });
    expect(denied.status()).toBe(400);
  }
  const premature = await page.request.post(
    `/license/store/v1/orders/${order.id}/claim`,
    { data: { reclaim: false }, headers },
  );
  expect(premature.status()).toBe(409);
  await page.getByTestId(`store-order-${order.id}`).click();
  await expect(page.getByRole('dialog')).toContainText('10.123456');
  await expect(page.getByRole('dialog')).toContainText(order.walletAddress);
  const transactionHash = createHash('sha256')
    .update(`TEST ONLY payment ${email}`)
    .digest('hex');
  await page.getByTestId('store-proof-hash').fill(transactionHash);
  const proof = page.waitForResponse((r) =>
    new URL(r.url()).pathname.endsWith(`/${order.id}/proof`),
  );
  await page.getByTestId('store-proof-submit').click();
  await confirmAction(page, /确认已付款/);
  const proofResponse = await proof;
  expect(proofResponse.status()).toBe(200);

  const sellerContext = await browser.newContext({
    baseURL: 'https://127.0.0.1:7790/',
    ignoreHTTPSErrors: true,
  });
  let releaseID = '';
  try {
    const seller = await sellerContext.newPage();
    await loginSeller(seller, 'test-only-journey');
    await seller.getByTestId('seller-nav-orders').click();
    await seller.getByTestId(`review-order-${order.id}`).click();
    await confirmAction(seller, /请人工核对/);
    await expect(seller.getByRole('dialog')).toContainText(order.walletAddress);
    await seller.getByTestId('review-amount').fill('10.123455');
    let review = seller.waitForResponse((r) =>
      new URL(r.url()).pathname.endsWith(`/${order.id}/review`),
    );
    await seller
      .getByRole('dialog')
      .getByRole('button', { exact: true, name: /确\s*认/ })
      .click();
    const insufficient = await review;
    expect(insufficient.status()).toBe(400);
    await expect(seller.getByRole('dialog')).toBeVisible();
    await seller.getByTestId('review-amount').fill('10.123456');
    review = seller.waitForResponse((r) =>
      new URL(r.url()).pathname.endsWith(`/${order.id}/review`),
    );
    await seller
      .getByRole('dialog')
      .getByRole('button', { exact: true, name: /确\s*认/ })
      .click();
    const approved = await review;
    expect(approved.status()).toBe(200);
    await seller.getByTestId('seller-nav-releases').click();
    await seller
      .getByTestId('release-manifest')
      .fill(signedManifest('trial', '0.0.0-m108-journey-test-only'));
    await seller.locator('input[type=file]').setInputFiles(files);
    const upload = seller.waitForResponse((r) =>
      new URL(r.url()).pathname.endsWith('/releases/upload'),
    );
    await seller.getByTestId('release-upload').click();
    const uploaded = await upload;
    expect(uploaded.status()).toBe(200);
    const release = await uploaded.json();
    releaseID = release.id;
  } finally {
    await sellerContext.close();
  }

  await page.reload();
  await page.getByTestId(`store-order-${order.id}`).click();
  // A real first claim commits, then the drawer is closed before its response.
  let releaseClaim: () => void = () => {};
  let claimCommitted: () => void = () => {};
  const claimGate = new Promise<void>((done) => {
    releaseClaim = done;
  });
  const committed = new Promise<void>((done) => {
    claimCommitted = done;
  });
  const claimPath = `/license/store/v1/orders/${order.id}/claim`;
  await page.route(
    `**${claimPath}`,
    async (route) => {
      const response = await route.fetch();
      expect(response.status()).toBe(200);
      claimCommitted();
      await claimGate;
      await route.fulfill({ response });
    },
    { times: 1 },
  );
  const late = page.waitForResponse(
    (r) => new URL(r.url()).pathname === claimPath,
  );
  await page.getByTestId('store-claim').click();
  try {
    await committed;
    await page.keyboard.press('Escape');
    await expect(page.getByRole('dialog')).toBeHidden();
  } finally {
    releaseClaim();
  }
  await late;
  await page.getByTestId(`store-order-${order.id}`).click();
  await expect(page.getByTestId('store-activation-code')).toHaveCount(0);
  await page.getByTestId('store-reclaim').click();
  await confirmAction(page, /重新领取会立即作废旧码/);
  await expect(page.getByTestId('store-activation-code')).toBeVisible();
  const code = (
    (await page.getByTestId('store-activation-code').textContent()) || ''
  )
    .replaceAll('-', '')
    .trim();
  expect(/^[A-Z2-7]{24}$/.test(code)).toBe(true);
  const approvedOrderResponse = await page.request.get(
    `/license/store/v1/orders/${order.id}`,
    { headers },
  );
  const approvedOrder = await approvedOrderResponse.json();
  const licenseID = approvedOrder.licenseId as string;
  await page.keyboard.press('Escape');
  await page.getByTestId('store-nav-downloads').click();
  await page.getByTestId(`release-details-${releaseID}`).click();
  await page.getByTestId('download-code').fill(code);
  const tokenResponse = page.waitForResponse((r) =>
    new URL(r.url()).pathname.endsWith('/download-token'),
  );
  await page.getByTestId('download-token').click();
  const exchanged = await tokenResponse;
  expect(exchanged.status()).toBe(200);
  const downloadMaterial = await exchanged.json();
  await expect(page.getByTestId('download-token-ready')).toBeVisible();
  const download = page.waitForEvent('download');
  await page.getByTestId('download-test-only-master.tar.gz').click();
  const completed = await download;
  const downloadPath = await completed.path();
  if (!downloadPath) throw new Error('Missing test-only download');
  expect(await readFile(downloadPath)).toEqual(packageFile.buffer);
  await context.grantPermissions(['clipboard-read', 'clipboard-write']);
  await page.getByTestId('copy-install-command').click();
  const command = await page.evaluate(() => navigator.clipboard.readText());
  expect(command).toContain('sha256sum -c -');
  expect(
    !command.includes(code) && !command.includes(downloadMaterial.token),
  ).toBe(true);
  expect(
    await page.evaluate(
      (sensitive) => {
        const persisted = JSON.stringify({
          local: { ...localStorage },
          session: { ...sessionStorage },
        });
        return sensitive.every((value) => !persisted.includes(value));
      },
      [code, downloadMaterial.token, secret],
    ),
  ).toBe(true);
  await page.keyboard.press('Escape');
  await page.getByTestId(`release-details-${releaseID}`).click();
  await expect(page.getByTestId('download-token-ready')).toHaveCount(0);
  await page.keyboard.press('Escape');

  const credential = createHash('sha256')
    .update('TEST ONLY M1-08 disposable controller')
    .digest();
  const deployment = randomUUID();
  const machine = createHash('sha256')
    .update('TEST ONLY M1-08 first machine')
    .digest('hex');
  const activation = await page.request.post('/license/client/v1/activate', {
    data: {
      activationCode: code,
      deploymentId: deployment,
      instanceCredential: credential.toString('base64url'),
      machineCode: machine,
      masterVersion: 'TEST ONLY M1-08',
    },
    headers: { 'X-Forwarded-For': '192.0.2.80' },
  });
  expect(activation.status()).toBe(200);
  const activated = await activation.json();
  expect(activated.grant.binding_generation).toBe('1');
  const check = (ip: string, machineCode: string) => {
    const path = '/license/client/v1/check';
    const body = JSON.stringify({
      bindingGeneration: '1',
      machineCode,
      masterVersion: 'TEST ONLY M1-08',
      nodeCount: '1',
      siteCount: '1',
    });
    const timestamp = Math.floor(Date.now() / 1000).toString();
    const nonce = randomUUID().replaceAll('-', '');
    const input = [
      'POST',
      path,
      timestamp,
      nonce,
      createHash('sha256').update(body).digest('hex'),
    ].join('\n');
    return page.request.post(path, {
      data: body,
      headers: {
        'Content-Type': 'application/json',
        'X-Forwarded-For': ip,
        'X-License-Deployment': deployment,
        'X-Nonce': nonce,
        'X-Signature': createHmac('sha256', credential)
          .update(input)
          .digest('hex'),
        'X-Timestamp': timestamp,
      },
    });
  };
  const initialCheck = await check('192.0.2.80', machine);
  expect(initialCheck.status()).toBe(200);
  const consumedToken = await page.request.get(
    `/license/download/v1/releases/${releaseID}/files/test-only-master.tar.gz`,
    { headers: { Authorization: `Bearer ${downloadMaterial.token}` } },
  );
  expect(consumedToken.status()).toBe(403);
  const consumedError = await consumedToken.json();
  expect(consumedError.reason).toBe('FORBIDDEN');
  await page.getByTestId('store-nav-licenses').click();
  await page.getByTestId(`store-binding-${licenseID}`).click();
  await page.getByTestId('binding-target-ip').fill('192.0.2.81');
  await page.getByTestId('binding-change-ip').click();
  await confirmAction(page, /确认更换目标 IP/);
  await expect(page.getByTestId('binding-ip-remaining')).toHaveText('2');
  await page.getByTestId('binding-clear-machine').click();
  await confirmAction(page, /确认清空机器码/);
  await expect(page.getByTestId('binding-machine-remaining')).toHaveText('2');
  const oldIP = await check('192.0.2.80', machine);
  expect(oldIP.status()).toBe(403);
  const newMachine = createHash('sha256')
    .update('TEST ONLY M1-08 moved machine')
    .digest('hex');
  const recovered = await check('192.0.2.81', newMachine);
  expect(recovered.status()).toBe(200);
  const grant = await recovered.json();
  expect(grant.grant.binding_generation).toBe('3');
  expect(grant.grant.bound_ip).toBe('192.0.2.81');
  expect(grant.grant.expires_at).toBe(activated.grant.expires_at);
  const direct = await page.request.get(
    `/license/download/v1/releases/${releaseID}/files/test-only-master.tar.gz`,
    { headers: { 'X-Forwarded-For': '192.0.2.81' } },
  );
  expect(direct.status()).toBe(200);
  expect(await direct.body()).toEqual(packageFile.buffer);
});
