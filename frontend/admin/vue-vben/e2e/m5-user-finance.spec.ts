import type { Page } from '@playwright/test';

import { Buffer } from 'node:buffer';
import { createHash, randomBytes, randomUUID } from 'node:crypto';

import { expect } from '@playwright/test';

import {
  loginScopedMonitor,
  scopedMonitorTest as test,
} from './browser-dependencies';

const user = '/api/user/v1';
const admin = '/api/admin/v1';
const orders = `${user}/orders`;
const recharges = `${user}/recharges`;
const balance = `${user}/balance`;
const wallets = `${user}/payment-wallets`;
const due = '10.000001';
const received = '11.250006';

type Order = {
  id: string;
  orderNo: string;
  payableAmount: string;
  receivedAmount?: string;
  status: string;
  wallet: { address: string; name: string; network: string };
};

// A synthetic public Base58Check address. The fixture makes no chain transfers.
function fakeReceivingAddress() {
  const payload = Buffer.concat([Buffer.from([0x41]), randomBytes(20)]);
  const hash = (bytes: Buffer) => createHash('sha256').update(bytes).digest();
  const checked = Buffer.concat([payload, hash(hash(payload)).subarray(0, 4)]);
  const alphabet = '123456789ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz';
  let value = BigInt(`0x${checked.toString('hex')}`);
  let encoded = '';
  while (value > 0n) {
    encoded = `${alphabet[Number(value % 58n)]}${encoded}`;
    value /= 58n;
  }
  return encoded;
}

function waitFor(page: Page, method: string, path: string) {
  return page.waitForResponse(
    (response) =>
      response.request().method() === method &&
      new URL(response.url()).pathname === path,
  );
}

async function checkEmptyOrders(page: Page) {
  const match = (url: URL) => url.pathname === orders;
  await page.route(match, (route) => route.abort('failed'), { times: 1 });
  await page.goto('/finance/orders');
  const grid = page.getByTestId('user-orders-grid');
  await expect(
    grid
      .getByText(/无法加载订单记录|Could not load order history/)
      .filter({ visible: true })
      .first(),
  ).toBeVisible();

  let release = () => {};
  const hold = new Promise<void>((resolve) => {
    release = resolve;
  });
  await page.route(
    match,
    async (route) => {
      await hold;
      await route.continue();
    },
    { times: 1 },
  );
  const empty = waitFor(page, 'GET', orders);
  try {
    await grid
      .getByRole('button', { name: /^(?:重试|Retry)$/ })
      .filter({ visible: true })
      .first()
      .click();
    await expect(
      grid.locator('.vben-grid-skeleton:visible').first(),
    ).toBeVisible();
  } finally {
    release();
  }
  const response = await empty;
  expect(response.status()).toBe(200);
  const query = new URL(response.url()).searchParams;
  expect(query.get('page')).toBe('1');
  expect(Number(query.get('pageSize'))).toBeGreaterThan(0);
  expect(query.get('query') ?? '').not.toMatch(/user_?id/i);
  const body = await response.json();
  expect(body.items ?? []).toEqual([]);
  await expect(
    grid
      .getByText(/暂无数据|No data/i)
      .filter({ visible: true })
      .first(),
  ).toBeVisible();
}

// M5-09 / R-FIN-02/03/08 / U-070 / §6.4 and §6.6. Real local customer and
// administrator API calls, isolated PostgreSQL and only synthetic funds.
// Receiving wallets are site-wide. The scoped runtime starts without wallets
// from the master finance scenarios, and these two customers belong to this flow.
test('M5-09 customer recharge, review readback, and owned order history', async ({
  baseURL,
  browser,
  page,
}) => {
  test.setTimeout(180_000);
  const staff = await loginScopedMonitor(page, 'admin', 'admin');
  expect(staff.access_token).toBeTruthy();
  const adminHeaders = { Authorization: `Bearer ${staff.access_token}` };
  const context = await browser.newContext({ baseURL });
  const otherContext = await browser.newContext({ baseURL });
  context.setDefaultTimeout(15_000);
  otherContext.setDefaultTimeout(15_000);
  try {
    const customer = await context.newPage();
    const errors: string[] = [];
    customer.on('pageerror', (error) => errors.push(error.name));
    const session = await loginScopedMonitor(
      customer,
      'user',
      'm509-finance-owner',
    );
    expect(session.access_token).toBeTruthy();
    const customerHeaders = { Authorization: `Bearer ${session.access_token}` };
    await checkEmptyOrders(customer);

    const initialWallets = waitFor(customer, 'GET', wallets);
    const initialBalance = waitFor(customer, 'GET', balance);
    await customer.goto('/finance/recharge');
    const [walletsBefore, balanceBefore] = await Promise.all([
      initialWallets,
      initialBalance,
    ]);
    expect(walletsBefore.status()).toBe(200);
    const initialWalletBody = await walletsBefore.json();
    expect(initialWalletBody.items ?? []).toEqual([]);
    expect(balanceBefore.status()).toBe(200);
    expect(await balanceBefore.json()).toMatchObject({
      amount: '0',
      currency: 'USDT',
    });
    await expect(customer.getByTestId('user-wallets-empty')).toBeVisible();
    await expect(customer.getByTestId('user-recharge-create')).toHaveCount(0);
    await expect(customer.getByTestId('user-finance-balance')).toContainText(
      '0.00 USDT',
    );

    const enabledName = `TEST ONLY M509 enabled ${randomUUID()}`;
    const disabledName = `TEST ONLY M509 disabled ${randomUUID()}`;
    const address = fakeReceivingAddress();
    const enabled = await page.request.post(`${admin}/payment-wallets`, {
      data: { data: { address, enabled: true, name: enabledName } },
      headers: adminHeaders,
    });
    expect(enabled.status()).toBe(200);
    const wallet = (await enabled.json()) as { enabled: boolean; id: string };
    expect(wallet.enabled).toBe(true);
    const disabled = await page.request.post(`${admin}/payment-wallets`, {
      data: {
        data: {
          address: fakeReceivingAddress(),
          enabled: false,
          name: disabledName,
        },
      },
      headers: adminHeaders,
    });
    expect(disabled.status()).toBe(200);

    await customer.route(
      (url) => url.pathname === wallets,
      (route) => route.abort('failed'),
      { times: 1 },
    );
    await customer.getByTestId('user-finance-refresh-wallets').click();
    const walletError = customer.getByTestId('user-wallets-error');
    await expect(walletError).toBeVisible();
    const walletList = waitFor(customer, 'GET', wallets);
    await walletError.getByRole('button').click();
    const loadedWallets = await walletList;
    expect(loadedWallets.status()).toBe(200);
    await customer.getByTestId('user-recharge-wallet').click();
    const walletOptions = customer.locator('.ant-select-dropdown:visible');
    await expect(walletOptions.getByText(disabledName)).toHaveCount(0);
    await walletOptions.getByText(enabledName).click();

    const amount = customer.getByTestId('user-recharge-amount');
    const create = customer.getByTestId('user-recharge-create');
    await amount.fill('10.0000001');
    await create.click();
    const createError = customer.getByTestId('user-recharge-error');
    await expect(createError).toContainText(
      /最多六位小数|up to six decimal places/,
    );
    await amount.fill(due);

    let originalKey = '';
    let committedId = '';
    await customer.route(
      (url) => url.pathname === recharges,
      async (route) => {
        originalKey = route.request().headers()['idempotency-key'] ?? '';
        const committed = await route.fetch();
        if (committed.ok())
          committedId = ((await committed.json()) as Order).id;
        await route.abort('failed');
      },
      { times: 1 },
    );
    await create.click();
    await expect(createError).toContainText(/提交失败|Submission failed/);
    expect(originalKey).toMatch(/^[0-9a-f-]{36}$/);
    expect(committedId).toMatch(/^[1-9]\d*$/);

    const replayed = waitFor(customer, 'POST', recharges);
    await create.click();
    const replay = await replayed;
    expect(replay.status()).toBe(200);
    expect(replay.request().headers()['idempotency-key']).toBe(originalKey);
    expect(replay.request().postDataJSON()).toEqual({
      amount: due,
      walletId: wallet.id,
    });
    const order = (await replay.json()) as Order;
    expect(order).toMatchObject({
      id: committedId,
      payableAmount: due,
      status: 'ORDER_STATUS_AWAITING_TRANSFER',
      wallet: { address, name: enabledName, network: 'TRC20' },
    });

    const detail = customer.getByTestId('user-finance-detail');
    await expect(
      detail.getByTestId('user-recharge-exact-amount'),
    ).toContainText(`${due} USDT`);
    await expect(
      detail.getByTestId('user-finance-wallet-address'),
    ).toContainText(address);
    const hash = randomBytes(32).toString('hex');
    const hashInput = detail.getByTestId('user-recharge-hash');
    const proofButton = detail.getByTestId('user-recharge-submit-proof');
    await hashInput.fill('TEST ONLY malformed hash');
    await proofButton.click();
    await expect(
      detail.getByTestId('user-recharge-action-error'),
    ).toContainText(/64 位十六进制|64-character hexadecimal/);
    await hashInput.fill(hash.toUpperCase());
    const proof = waitFor(customer, 'POST', `${orders}/${order.id}/proof`);
    await proofButton.click();
    const proofResponse = await proof;
    expect(proofResponse.status()).toBe(200);
    expect(proofResponse.request().postDataJSON()).toEqual({ txHash: hash });
    const proofKey = proofResponse.request().headers()['idempotency-key'];
    expect(proofKey).toMatch(/^[0-9a-f-]{36}$/);
    expect(proofKey).not.toBe(originalKey);
    await expect(detail).toContainText(/待审核|Pending review/);
    await expect(detail.getByTestId('user-recharge-cancel')).toHaveCount(0);

    const privateReviewNote = 'TEST ONLY M509 internal reviewer note';
    const approved = await page.request.post(
      `${admin}/orders/${order.id}/approve`,
      {
        data: {
          note: privateReviewNote,
          receivedAmount: received,
          txHash: hash,
        },
        headers: { ...adminHeaders, 'Idempotency-Key': randomUUID() },
      },
    );
    expect(approved.status()).toBe(200);
    const readback = waitFor(customer, 'GET', `${orders}/${order.id}`);
    await detail.getByTestId('user-finance-refresh-order').click();
    const response = await readback;
    expect(response.status()).toBe(200);
    const reviewed = await response.json();
    expect(reviewed).toMatchObject({
      payableAmount: due,
      receivedAmount: received,
      status: 'ORDER_STATUS_APPROVED',
    });
    for (const adminField of [
      'userId',
      'reviewedBy',
      'reviewNote',
      'snapshotJson',
    ]) {
      expect(reviewed).not.toHaveProperty(adminField);
    }
    await expect(detail).toContainText(/审核通过|Approved/);
    const actual = detail.getByTestId('user-finance-received');
    await expect(actual).toHaveText('11.25 USDT');
    await expect(actual).toHaveAttribute('title', `${received} USDT`);
    await expect(detail).not.toContainText(privateReviewNote);
    await customer.keyboard.press('Escape');
    await expect(detail).toHaveCount(0);

    const refreshedBalance = waitFor(customer, 'GET', balance);
    await customer.getByTestId('user-finance-refresh-balance').click();
    const updatedBalance = await refreshedBalance;
    expect(await updatedBalance.json()).toMatchObject({
      amount: received,
      currency: 'USDT',
    });
    await expect(customer.getByTestId('user-finance-balance')).toContainText(
      '11.25 USDT',
    );

    const history = waitFor(customer, 'GET', orders);
    await customer.goto('/finance/orders');
    const historyResponse = await history;
    expect(historyResponse.status()).toBe(200);
    const historyBody = await historyResponse.json();
    expect(historyBody.items).toHaveLength(1);
    const grid = customer.getByTestId('user-orders-grid');
    const record = grid
      .locator(`.vxe-table--main-wrapper tr[rowid="${order.id}"]`)
      .filter({ hasText: order.orderNo });
    await expect(record).toContainText('11.25 USDT');
    await grid
      .locator(
        `tr[rowid="${order.id}"] [data-testid="user-finance-open-order"]:visible`,
      )
      .click();
    await expect(detail.getByTestId('user-finance-received')).toHaveAttribute(
      'title',
      `${received} USDT`,
    );

    await customer.goto('/finance/recharge');
    await customer.getByTestId('user-recharge-wallet').click();
    await walletOptions.getByText(enabledName).click();
    await amount.fill(due);
    const nextRecharge = waitFor(customer, 'POST', recharges);
    await create.click();
    const nextResponse = await nextRecharge;
    expect(nextResponse.status()).toBe(200);
    const next = (await nextResponse.json()) as Order;
    expect(next.id).not.toBe(order.id);
    await detail.getByTestId('user-recharge-cancel').click();
    const confirm = customer.locator('.ant-popconfirm:visible');
    await expect(confirm).toContainText(/尚未转账|have not transferred funds/);
    const cancellation = waitFor(
      customer,
      'POST',
      `${orders}/${next.id}/cancel`,
    );
    await confirm
      .getByRole('button', { name: /确认取消|Confirm cancellation/ })
      .click();
    const cancelled = await cancellation;
    expect(cancelled.status()).toBe(200);
    expect(await cancelled.json()).toMatchObject({
      id: next.id,
      status: 'ORDER_STATUS_CANCELLED',
    });
    await expect(detail).toContainText(/已取消|Cancelled/);

    const foreign = await otherContext.newPage();
    const other = await loginScopedMonitor(
      foreign,
      'user',
      'm509-finance-other',
    );
    expect(other.access_token).toBeTruthy();
    const forbidden = await foreign.request.get(`${orders}/${order.id}`, {
      headers: { Authorization: `Bearer ${other.access_token}` },
    });
    expect(forbidden.status()).toBe(404);
    const foreignOrders = waitFor(foreign, 'GET', orders);
    await foreign.goto('/finance/orders');
    const foreignOrdersResponse = await foreignOrders;
    expect(foreignOrdersResponse.status()).toBe(200);
    const foreignOrdersBody = await foreignOrdersResponse.json();
    expect(foreignOrdersBody.items ?? []).toEqual([]);
    const foreignGrid = foreign.getByTestId('user-orders-grid');
    await expect(
      foreignGrid
        .getByText(/暂无数据|No data/i)
        .filter({ visible: true })
        .first(),
    ).toBeVisible();
    await expect(foreignGrid).not.toContainText(order.orderNo);
    const adminDenied = await customer.request.get(
      `${admin}/orders/${order.id}`,
      {
        headers: customerHeaders,
      },
    );
    expect([401, 403]).toContain(adminDenied.status());
    expect(errors).toEqual([]);
  } finally {
    await Promise.all([context.close(), otherContext.close()]);
  }
});
