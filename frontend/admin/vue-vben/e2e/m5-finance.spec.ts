import type { BrowserContext, Page } from '@playwright/test';

import { randomUUID } from 'node:crypto';
import { writeFile } from 'node:fs/promises';

import { expect, test } from '@playwright/test';

import { pickById } from './helpers';
import { login } from './m2-helpers';

const admin = '/api/admin/v1';
const user = '/api/user/v1';
const wallets = `${admin}/payment-wallets`;
const orders = `${admin}/orders`;
const ledger = `${admin}/balance-transactions`;
const receivables = `${admin}/receivables`;
const statistics = `${admin}/recharge-statistics`;
const statisticsZone = `${statistics}/time-zone`;
const siteSettings = `${admin}/settings/sections/site`;
const financePage = '/admin/#/cdn/finance';
// Synthetic public Base58Check test vector from the M5-05 PostgreSQL fixture.
const fakeAddress = 'TDYAmdyxXfCJ125Vta6U7ZurFcA7SfWXYg';
const hashes = ['a2'.repeat(32), 'b4'.repeat(32)];
const due = '10.000001';
const received = '11.250006';
const finalBalance = '12.000008';

type Wallet = {
  address: string;
  enabled?: boolean;
  id: string;
  name: string;
  revision: string;
};
type Order = {
  id: string;
  orderNo: string;
  payableAmount: string;
  receivedAmount?: string;
  status: string;
  wallet: { address: string; name: string };
};

function waitFor(page: Page, method: string, path: string) {
  return page.waitForResponse(
    (response) =>
      response.request().method() === method &&
      new URL(response.url()).pathname === path,
  );
}

async function checkEmptyRecovery(
  page: Page,
  path: string,
  gridId: string,
  open: () => Promise<unknown>,
) {
  const match = (url: URL) => url.pathname === path;
  await page.route(match, (route) => route.abort('failed'));
  await open();
  const grid = page.getByTestId(gridId);
  const retry = grid.getByRole('button', { exact: true, name: '重试' });
  await expect(retry).toBeVisible();
  await expect(grid).toContainText('无法加载财务数据');
  await page.unroute(match);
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
  const pending = waitFor(page, 'GET', path);
  try {
    await retry.click();
    await expect(grid.locator('.vben-grid-skeleton')).toBeVisible();
  } finally {
    release();
  }
  const response = await pending;
  expect(response.status()).toBe(200);
  const body = await response.json();
  expect(body.items ?? []).toEqual([]);
  await expect(retry).toHaveCount(0);
  await expect(grid).toContainText('暂无数据');
}

async function rowAction(page: Page, id: string, action: string) {
  await page
    .locator(`tr[rowid="${id}"] [data-testid="finance-${action}"]:visible`)
    .click();
}

function dialog(page: Page) {
  return page.getByRole('dialog');
}

async function submit(
  page: Page,
  method: 'POST' | 'PUT',
  path: string,
  name: RegExp,
) {
  const pending = waitFor(page, method, path);
  await dialog(page).getByRole('button', { name }).click();
  return pending;
}

async function toggleWallet(page: Page, wallet: Wallet, enabled: boolean) {
  await rowAction(
    page,
    wallet.id,
    enabled ? 'wallet-enable' : 'wallet-disable',
  );
  const confirm = page.locator('.ant-popconfirm:visible');
  await expect(confirm).toContainText('充值订单');
  const pending = waitFor(page, 'PUT', `${wallets}/${wallet.id}`);
  await confirm.locator('.ant-btn-primary').click();
  const response = await pending;
  expect(response.status()).toBe(200);
  expect(response.request().postDataJSON()).toEqual({
    data: { enabled },
    revision: wallet.revision,
    updateMask: 'enabled',
  });
  return (await response.json()) as Wallet;
}

async function changeDirection(page: Page, label: string) {
  await dialog(page).getByTestId('finance-adjust-direction').click();
  await page
    .locator('.ant-select-dropdown:visible')
    .getByText(label, { exact: true })
    .click();
}

async function verifyStatistics(
  page: Page,
  userId: string,
  paidAt: string,
  headers: Record<string, string>,
) {
  async function readSite() {
    const response = await page.request.get(siteSettings, { headers });
    expect(response.status()).toBe(200);
    return (await response.json()) as {
      revision: string;
      values: { timeZone?: string };
    };
  }
  async function setSiteZone(timeZone: string) {
    const current = await readSite();
    if (current.values.timeZone === timeZone) return;
    const updated = await page.request.put(siteSettings, {
      data: {
        data: { values: { timeZone } },
        revision: current.revision,
        updateMask: 'timeZone',
      },
      headers,
    });
    expect(updated.status()).toBe(200);
  }
  const grid = page.getByTestId('finance-statistics-grid');
  const zone = page.getByTestId('finance-statistics-zone');
  const submitReport = () =>
    grid.getByRole('button', { name: /查\s*询/ }).click();
  const milliseconds = Date.parse(paidAt);
  async function checkDay(timeZone: string, offset: number) {
    const day = new Date(milliseconds + offset * 3_600_000)
      .toISOString()
      .slice(0, 10);
    const dayAsUTC = Date.parse(`${day}T00:00:00Z`);
    const next = new Date(dayAsUTC + 86_400_000).toISOString().slice(0, 10);
    const startAt = new Date(dayAsUTC - offset * 3_600_000).toISOString();
    const endAt = new Date(
      dayAsUTC - offset * 3_600_000 + 86_400_000,
    ).toISOString();
    for (const [name, value] of [
      ['开始日期', day],
      ['截止日期', next],
    ] as const) {
      const input = grid.getByRole('textbox', { name });
      await input.click();
      await input.fill(value);
      await input.press('Enter');
      await expect(input).toHaveValue(value);
    }
    await pickById(grid.getByTestId('finance-statistics-user'), userId);
    const pending = page.waitForResponse((response) => {
      const url = new URL(response.url());
      return (
        url.pathname === statistics && url.searchParams.get('userId') === userId
      );
    });
    await submitReport();
    const response = await pending;
    expect(response.status()).toBe(200);
    const query = new URL(response.url()).searchParams;
    expect(query.get('timeZone')).toBe(timeZone);
    expect(query.get('startAt')).toBe(startAt);
    expect(query.get('endAt')).toBe(endAt);
    const body = await response.json();
    expect(body).toMatchObject({
      amount: received,
      approvedCount: '1',
      timeZone,
    });
    expect(body.items).toHaveLength(1);
    expect(new Date(body.items[0].startAt).toISOString()).toBe(startAt);
    await expect(page.getByTestId('finance-statistics-summary')).toContainText(
      '11.25 USDT',
    );
    await expect(grid).toContainText(day);
    return { amount: body.amount, approvedCount: body.approvedCount, timeZone };
  }
  const originalSite = await readSite();
  const originalZone = originalSite.values.timeZone || 'Asia/Shanghai';
  try {
    await setSiteZone('UTC');
    const initialZone = waitFor(page, 'GET', statisticsZone);
    await page.getByRole('tab', { name: '充值统计' }).click();
    const initialZoneResponse = await initialZone;
    expect(initialZoneResponse.status()).toBe(200);
    await expect(zone).toContainText('UTC');
    const utc = await checkDay('UTC', 0);
    await setSiteZone('Asia/Tokyo');
    const stale = waitFor(page, 'GET', statistics);
    await submitReport();
    const staleResponse = await stale;
    expect(staleResponse.status()).toBe(409);
    const error = page.getByTestId('finance-statistics-zone-error');
    await expect(error).toContainText('站点时区已变更');
    await expect(grid).toHaveCount(0);
    const reloaded = waitFor(page, 'GET', statisticsZone);
    await error.getByRole('button', { name: '重新加载时区' }).click();
    const reloadedResponse = await reloaded;
    expect(reloadedResponse.status()).toBe(200);
    await expect(zone).toContainText('Asia/Tokyo');
    const tokyo = await checkDay('Asia/Tokyo', 9);
    return { staleStatus: 409, tokyo, utc };
  } finally {
    await setSiteZone(originalZone);
  }
}

// R-FIN-01/02/03/06/08, U-070/U-073. The standard master-auth fixture uses disposable
// PG/Redis. Recharge proof is submitted through the local user API.
test('M5-05 wallet, recharge review, and audited balance adjustments', async ({
  baseURL,
  browser,
  page,
}, testInfo) => {
  test.setTimeout(180_000);
  const errors: string[] = [];
  page.on('pageerror', (error) => errors.push(error.name));
  const session = await login(page, 'admin', 'admin');
  const adminHeaders = { Authorization: `Bearer ${session.access_token}` };
  await checkEmptyRecovery(page, wallets, 'finance-wallet-grid', () =>
    page.goto(financePage),
  );

  await page.getByTestId('finance-wallet-create').click();
  const nameInput = dialog(page).getByTestId('finance-wallet-name');
  const addressInput = dialog(page).getByTestId('finance-wallet-address');
  const name = 'FAKE M505 receiving wallet';
  await nameInput.fill(name);
  await addressInput.fill('INVALID TEST ADDRESS');
  const invalidWallet = await submit(page, 'POST', wallets, /保\s*存/);
  expect(invalidWallet.status()).toBe(400);
  await expect(
    dialog(page).getByTestId('finance-wallet-save-error'),
  ).toContainText('有效的 TRON 收款地址');
  await addressInput.fill(fakeAddress);
  const created = await submit(page, 'POST', wallets, /保\s*存/);
  expect(created.status()).toBe(200);
  const draft = (await created.json()) as Wallet;
  expect(draft.enabled ?? false).toBe(false);
  await expect(dialog(page)).toHaveCount(0);
  await expect(page.getByTestId('finance-wallet-grid')).toContainText(name);

  const itemPath = `${wallets}/${draft.id}`;
  let release = () => {};
  const hold = new Promise<void>((resolve) => {
    release = resolve;
  });
  await page.route(
    (url) => url.pathname === itemPath,
    async (route) => {
      await hold;
      await route.continue();
    },
    { times: 1 },
  );
  const detail = waitFor(page, 'GET', itemPath);
  try {
    await rowAction(page, draft.id, 'wallet-edit');
    await expect(dialog(page)).toBeVisible();
    await expect(nameInput).toBeHidden();
  } finally {
    release();
  }
  const detailResponse = await detail;
  expect(detailResponse.status()).toBe(200);
  await expect(nameInput).toHaveValue(name);
  const updatedName = `${name} edited`;
  await nameInput.fill(updatedName);
  const updated = await submit(page, 'PUT', itemPath, /保\s*存/);
  expect(updated.status()).toBe(200);
  expect(updated.request().postDataJSON()).toEqual({
    data: { name: updatedName },
    revision: draft.revision,
    updateMask: 'name',
  });
  await expect(dialog(page)).toHaveCount(0);
  const wallet = await toggleWallet(page, await updated.json(), true);

  const contexts: BrowserContext[] = [];
  async function newPage() {
    const context = await browser.newContext({ baseURL });
    contexts.push(context);
    const next = await context.newPage();
    next.on('pageerror', (error) => errors.push(error.name));
    return next;
  }
  try {
    const customer = await newPage();
    const customerAuth = await login(customer, 'user', 'm207-overview-a');
    const customerHeaders = {
      Authorization: `Bearer ${customerAuth.access_token}`,
    };
    const recharge = async (txHash: string): Promise<Order> => {
      const response = await customer.request.post(`${user}/recharges`, {
        data: { amount: due, walletId: wallet.id },
        headers: { ...customerHeaders, 'Idempotency-Key': randomUUID() },
      });
      expect(response.status()).toBe(200);
      const order = (await response.json()) as Order;
      expect(order).toMatchObject({
        payableAmount: due,
        status: 'ORDER_STATUS_AWAITING_TRANSFER',
        wallet: { address: fakeAddress, name: updatedName },
      });
      const proof = await customer.request.post(
        `${user}/orders/${order.id}/proof`,
        {
          data: { txHash },
          headers: { ...customerHeaders, 'Idempotency-Key': randomUUID() },
        },
      );
      expect(proof.status()).toBe(200);
      const pending = (await proof.json()) as Order;
      expect(pending.status).toBe('ORDER_STATUS_PENDING_REVIEW');
      return pending;
    };
    const [approvalHash = '', rejectionHash = ''] = hashes;
    const pending = await recharge(approvalHash);
    const toReject = await recharge(rejectionHash);
    const disabled = await toggleWallet(page, wallet, false);
    expect(disabled.enabled ?? false).toBe(false);
    const blocked = await customer.request.post(`${user}/recharges`, {
      data: { amount: due, walletId: wallet.id },
      headers: { ...customerHeaders, 'Idempotency-Key': randomUUID() },
    });
    expect(blocked.status()).toBe(409);

    const audit = await page.request.get(`${orders}/${pending.id}`, {
      headers: adminHeaders,
    });
    expect(audit.status()).toBe(200);
    const { order: snapshot, userId } = (await audit.json()) as {
      order: Order;
      userId: string;
    };
    expect(userId).toMatch(/^[1-9]\d*$/);
    expect(snapshot.wallet).toMatchObject({
      address: fakeAddress,
      name: updatedName,
    });

    const operator = await newPage();
    const operatorAuth = await login(operator, 'admin', 'm203-operator');
    await operator.goto(financePage);
    await operator.getByRole('tab', { name: '充值审核' }).click();
    await expect(operator.getByTestId('finance-review-grid')).toContainText(
      pending.orderNo,
    );
    await expect(operator.getByTestId('finance-approve')).toHaveCount(0);
    await expect(operator.getByTestId('finance-reject')).toHaveCount(0);
    const approvePath = `${orders}/${pending.id}/approve`;
    const operatorDenied = await operator.request.post(approvePath, {
      data: { receivedAmount: received, txHash: approvalHash },
      headers: {
        Authorization: `Bearer ${operatorAuth.access_token}`,
        'Idempotency-Key': randomUUID(),
      },
    });
    expect(operatorDenied.status()).toBe(403);

    await checkEmptyRecovery(operator, ledger, 'finance-ledger-grid', () =>
      operator.getByRole('tab', { name: '余额流水' }).click(),
    );
    const balancePath = `${admin}/balances/${userId}`;
    const adjustPath = `${balancePath}/adjust`;
    const openAdjust = async () => {
      await operator.getByTestId('finance-adjust-create').click();
      await pickById(
        dialog(operator).getByTestId('finance-balance-user'),
        userId,
      );
    };
    const amountInput = dialog(operator).getByTestId('finance-adjust-amount');
    const reasonInput = dialog(operator).getByTestId('finance-adjust-reason');
    const adjustError = dialog(operator).getByTestId('finance-balance-error');
    await openAdjust();
    await amountInput.fill('1.000003');
    await reasonInput.fill('   ');
    await dialog(operator)
      .getByRole('button', { name: /确认调账/ })
      .click();
    await expect(adjustError).toContainText('请填写原因');
    await reasonInput.fill('FAKE M505 adjustment credit');

    let lostKey = '';
    let committedStatus = 0;
    await operator.route(
      (url) => url.pathname === adjustPath,
      async (route) => {
        lostKey = route.request().headers()['idempotency-key'] ?? '';
        const committed = await route.fetch();
        committedStatus = committed.status();
        await route.abort('failed');
      },
      { times: 1 },
    );
    await dialog(operator)
      .getByRole('button', { name: /确认调账/ })
      .click();
    await expect(adjustError).toContainText('操作失败');
    expect(committedStatus).toBe(200);
    expect(lostKey).not.toBe('');
    const credited = await submit(operator, 'POST', adjustPath, /确认调账/);
    expect(credited.status()).toBe(200);
    expect(await credited.request().headerValue('idempotency-key')).toBe(
      lostKey,
    );
    expect(credited.request().postDataJSON()).toEqual({
      amount: '1.000003',
      reason: 'FAKE M505 adjustment credit',
    });
    await expect(dialog(operator)).toHaveCount(0);

    await openAdjust();
    await changeDirection(operator, '扣款');
    await amountInput.fill('2');
    await reasonInput.fill('FAKE M505 adjustment debit');
    const overdrawn = await submit(operator, 'POST', adjustPath, /确认调账/);
    expect(overdrawn.status()).toBe(409);
    await expect(adjustError).toContainText('余额不足');
    await amountInput.fill('0.250001');
    const debited = await submit(operator, 'POST', adjustPath, /确认调账/);
    expect(debited.status()).toBe(200);
    expect(debited.request().postDataJSON()).toMatchObject({
      amount: '-0.250001',
    });
    await expect(dialog(operator)).toHaveCount(0);

    const accountant = await newPage();
    await login(accountant, 'admin', 'm203-finance');
    await accountant.goto(financePage);
    await accountant.getByRole('tab', { name: '充值审核' }).click();
    await rowAction(accountant, pending.id, 'approve');
    const confirmedHash = dialog(accountant).getByLabel('已核对的交易哈希');
    const receivedInput = dialog(accountant).getByLabel('实收金额');
    await expect(receivedInput).toHaveValue('');
    await confirmedHash.fill(approvalHash);
    await receivedInput.fill('9.000001');
    const underpaid = await submit(accountant, 'POST', approvePath, /确认入账/);
    expect(underpaid.status()).toBe(409);
    await expect(
      dialog(accountant).getByTestId('finance-review-save-error'),
    ).toContainText('实收金额不得小于应付金额');
    await receivedInput.fill(received);
    const approved = await submit(accountant, 'POST', approvePath, /确认入账/);
    expect(approved.status()).toBe(200);
    expect(approved.request().postDataJSON()).toMatchObject({
      receivedAmount: received,
    });
    const creditedOrder = await approved.json();
    expect(creditedOrder).toMatchObject({
      order: {
        payableAmount: due,
        receivedAmount: received,
        status: 'ORDER_STATUS_APPROVED',
      },
    });
    await expect(dialog(accountant)).toHaveCount(0);
    await rowAction(accountant, toReject.id, 'reject');
    const rejectButton = dialog(accountant).getByRole('button', {
      name: /确认驳回/,
    });
    await rejectButton.click();
    await expect(
      dialog(accountant).getByTestId('finance-review-save-error'),
    ).toContainText('请填写原因');
    await dialog(accountant)
      .getByLabel('原因')
      .fill('FAKE M505 proof mismatch');
    const rejected = await submit(
      accountant,
      'POST',
      `${orders}/${toReject.id}/reject`,
      /确认驳回/,
    );
    expect(rejected.status()).toBe(200);
    expect(await rejected.json()).toMatchObject({
      order: {
        rejectionReason: 'FAKE M505 proof mismatch',
        status: 'ORDER_STATUS_REJECTED',
      },
    });
    await expect(dialog(accountant)).toHaveCount(0);
    await expect(accountant.getByTestId('finance-review-grid')).toContainText(
      '暂无数据',
    );

    const balance = await customer.request.get(`${user}/balance`, {
      headers: customerHeaders,
    });
    expect(balance.status()).toBe(200);
    expect(await balance.json()).toMatchObject({
      amount: finalBalance,
      currency: 'USDT',
    });
    const entries = await page.request.get(ledger, {
      headers: adminHeaders,
      params: { query: JSON.stringify({ userId }) },
    });
    expect(entries.status()).toBe(200);
    const { items: rows } = (await entries.json()) as {
      items: { transaction: { amount: string; type: string } }[];
    };
    expect(rows.map(({ transaction }) => transaction.amount).sort()).toEqual([
      '-0.250001',
      '1.000003',
      received,
    ]);
    expect(rows.map(({ transaction }) => transaction.type).sort()).toEqual([
      'BALANCE_TXN_TYPE_ADMIN_CREDIT',
      'BALANCE_TXN_TYPE_ADMIN_DEBIT',
      'BALANCE_TXN_TYPE_RECHARGE',
    ]);

    const viewer = await newPage();
    const viewerAuth = await login(viewer, 'admin', 'm203-viewer');
    await viewer.goto(financePage);
    await expect(viewer.getByTestId('finance-wallet-grid')).toContainText(
      updatedName,
    );
    await expect(viewer.getByTestId('finance-wallet-create')).toHaveCount(0);
    await viewer.getByRole('tab', { name: '余额流水' }).click();
    await expect(viewer.getByTestId('finance-ledger-grid')).toContainText(
      'FAKE M505 adjustment debit',
    );
    await expect(viewer.getByTestId('finance-adjust-create')).toHaveCount(0);
    await viewer.getByTestId('finance-balance-lookup').click();
    await pickById(dialog(viewer).getByTestId('finance-balance-user'), userId);
    const lookedUp = waitFor(viewer, 'GET', balancePath);
    await dialog(viewer)
      .getByRole('button', { name: /查询余额/ })
      .click();
    const balanceResponse = await lookedUp;
    expect(balanceResponse.status()).toBe(200);
    await expect(
      dialog(viewer).getByTestId('finance-balance-result'),
    ).toContainText('12.00 USDT');
    const viewerHeaders = {
      Authorization: `Bearer ${viewerAuth.access_token}`,
      'Idempotency-Key': randomUUID(),
    };
    const viewerDenied = await viewer.request.post(adjustPath, {
      data: { amount: '1', reason: 'FAKE denied adjustment' },
      headers: viewerHeaders,
    });
    expect(viewerDenied.status()).toBe(403);
    const report = await verifyStatistics(
      page,
      userId,
      creditedOrder.order.paidAt,
      adminHeaders,
    );
    expect(errors).toEqual([]);
    await writeFile(
      testInfo.outputPath('m505-finance-facts.json'),
      `${JSON.stringify(
        {
          adjustments: ['1.000003', '-0.250001'],
          due,
          finalBalance,
          ledgerEntries: rows.length,
          operatorApprovalStatus: operatorDenied.status(),
          received,
          statistics: report,
          viewerAdjustmentStatus: viewerDenied.status(),
          wallet: updatedName,
        },
        null,
        2,
      )}\n`,
      { mode: 0o600 },
    );
  } finally {
    for (const context of contexts) await context.close();
  }
});

// R-FIN-07 and U-079. Use the standard isolated master for both writes and
// verify that the receivable ledger stays independent of balance and orders.
test('M5-08 record and settle an independent receivable', async ({
  baseURL,
  browser,
  page,
}) => {
  test.setTimeout(180_000);
  const errors: string[] = [];
  page.on('pageerror', (error) => errors.push(error.name));
  const session = await login(page, 'admin', 'admin');
  const headers = { Authorization: `Bearer ${session.access_token}` };
  page.on('request', (request) => {
    const token = request.headers().authorization;
    if (token) headers.Authorization = token;
  });
  const customers = await page.request.get(`${admin}/customers`, {
    headers,
    params: { page: 1, pageSize: 100 },
  });
  expect(customers.status()).toBe(200);
  const customerBody = await customers.json();
  const users: { userId: string; username: string }[] =
    customerBody.items ?? [];
  const customer = users.find((user) => user.username === 'm207-overview-b');
  const userId = customer?.userId;
  if (!userId) throw new Error('Missing M5-08 customer fixture');
  const query = JSON.stringify({ userId__eq: userId });
  async function financeTotals() {
    const result = await Promise.all([
      page.request.get(`${admin}/balances/${userId}`, { headers }),
      page.request.get(orders, { headers, params: { query } }),
      page.request.get(ledger, { headers, params: { query } }),
    ]);
    for (const response of result) expect(response.status()).toBe(200);
    const [balance, orderList, ledgerList] = await Promise.all(
      result.map((response) => response.json()),
    );
    return {
      balance: balance.amount,
      ledger: ledgerList.total ?? '0',
      orders: orderList.total ?? '0',
    };
  }
  const baseline = await financeTotals();

  const openReceivables = async (target: Page) => {
    await target.goto(financePage);
    await target.getByRole('tab', { exact: true, name: '全部订单' }).click();
    await target.getByRole('tab', { exact: true, name: '应收款' }).click();
  };
  await checkEmptyRecovery(page, receivables, 'finance-receivable-grid', () =>
    openReceivables(page),
  );
  const grid = page.getByTestId('finance-receivable-grid');
  await page.getByTestId('finance-receivable-create').click();
  const drawer = dialog(page);
  await pickById(drawer.getByTestId('finance-receivable-user'), userId);
  const deadline = drawer.getByRole('textbox', { name: /到期时间/ });
  await deadline.click();
  await deadline.fill('2025-01-02 12:34:56');
  await deadline.press('Enter');
  await expect(deadline).toHaveValue('2025-01-02 12:34:56');
  const amount = drawer.getByTestId('finance-receivable-amount');
  const remark = 'FAKE M508 receivable';
  await drawer.getByTestId('finance-receivable-remark').fill(`  ${remark}  `);
  await amount.fill('1.0000001');
  const create = drawer.getByRole('button', { name: /确认录入/ });
  const saveError = drawer.getByTestId('finance-receivable-error');
  await create.click();
  await expect(saveError).toContainText('最多六位小数');

  const exact = '90071992547409.000001';
  await amount.fill(exact);
  let lostKey = '';
  let committedStatus = 0;
  await page.route(
    (url) => url.pathname === receivables,
    async (route) => {
      lostKey = route.request().headers()['idempotency-key'] ?? '';
      const committed = await route.fetch();
      committedStatus = committed.status();
      await route.abort('failed');
    },
    { times: 1 },
  );
  await create.click();
  await expect(saveError).toContainText('操作失败');
  expect(committedStatus).toBe(200);
  expect(lostKey).not.toBe('');
  const recordedResponse = await submit(page, 'POST', receivables, /确认录入/);
  expect(recordedResponse.status()).toBe(200);
  expect(await recordedResponse.request().headerValue('idempotency-key')).toBe(
    lostKey,
  );
  const request = {
    amount: exact,
    dueAt: '2025-01-02T04:34:56.000Z',
    remark,
    userId,
  };
  expect(recordedResponse.request().postDataJSON()).toEqual(request);
  const recorded = await recordedResponse.json();
  expect(recorded).toMatchObject({ amount: exact, remark, source: 'MANUAL' });
  expect(recorded.createdBy).toBeTruthy();
  expect(recorded.createdAt).toBeTruthy();
  expect(recorded.settledAt ?? '').toBe('');
  await expect(drawer).toHaveCount(0);
  await expect(grid).toContainText('未结清');
  const filtered = waitFor(page, 'GET', receivables);
  await pickById(grid.getByTestId('finance-receivable-filter-user'), userId);
  await grid.getByRole('button', { name: /查\s*询/ }).click();
  const list = await filtered;
  expect(list.status()).toBe(200);
  expect(new URL(list.url()).searchParams.get('query')).toBe(query);
  expect(await list.json()).toMatchObject({
    total: '1',
    items: [{ id: recorded.id }],
  });
  expect(await financeTotals()).toEqual(baseline);

  const settlePath = `${receivables}/${recorded.id}/settle`;
  const view = await browser.newContext({ baseURL });
  try {
    const viewer = await view.newPage();
    const auth = await login(viewer, 'admin', 'm203-viewer');
    await openReceivables(viewer);
    await expect(viewer.getByTestId('finance-receivable-grid')).toContainText(
      '未结清',
    );
    await expect(viewer.getByTestId('finance-receivable-create')).toHaveCount(
      0,
    );
    await expect(viewer.getByTestId('finance-receivable-settle')).toHaveCount(
      0,
    );
    const denied = await viewer.request.post(settlePath, {
      data: { settlementNote: 'FAKE denied settlement' },
      headers: {
        Authorization: `Bearer ${auth.access_token}`,
        'Idempotency-Key': randomUUID(),
      },
    });
    expect(denied.status()).toBe(403);
  } finally {
    await view.close();
  }

  await rowAction(page, recorded.id, 'receivable-settle');
  await expect(drawer.getByTestId('finance-receivable-due-at')).toHaveText(
    '2025-01-02 12:34:56',
  );
  await expect(drawer).toContainText(remark);
  const note = 'FAKE M508 settlement';
  await drawer.getByTestId('finance-receivable-note').fill(`  ${note}  `);
  const settlement = await submit(page, 'POST', settlePath, /确认结清/);
  expect(settlement.status()).toBe(200);
  expect(
    await settlement.request().headerValue('idempotency-key'),
  ).toBeTruthy();
  expect(settlement.request().postDataJSON()).toMatchObject({
    settlementNote: note,
  });
  const settled = await settlement.json();
  expect(settled.settlementNote).toBe(note);
  expect(settled.settledAt).toBeTruthy();
  expect(settled.settledBy).toBeTruthy();
  await expect(drawer).toHaveCount(0);
  await expect(grid).toContainText('已结清');
  await expect(grid.getByTestId('finance-receivable-settle')).toHaveCount(0);
  const repeated = await page.request.post(settlePath, {
    data: { settlementNote: 'FAKE later note' },
    headers: { ...headers, 'Idempotency-Key': randomUUID() },
  });
  expect(repeated.status()).toBe(200);
  expect(await repeated.json()).toMatchObject({
    settledAt: settled.settledAt,
    settledBy: settled.settledBy,
    settlementNote: note,
  });
  expect(await financeTotals()).toEqual(baseline);
  await rowAction(page, recorded.id, 'receivable-detail');
  await expect(drawer).toContainText('结清时间');
  await expect(drawer).toContainText(note);
  await page.keyboard.press('Escape');
  await expect(drawer).toHaveCount(0);

  await page.goto('/admin/#/cdn/settings');
  await page.getByRole('tab', { exact: true, name: '其它配置' }).click();
  const settings = page.getByTestId('settings-misc');
  const toggle = settings.getByTestId('setting-arrearsStopEnabled');
  await expect(toggle).toHaveAttribute('aria-checked', 'false');
  await expect(settings).toContainText('两小时宽限');
  for (const enabled of [true, false]) {
    const change = waitFor(page, 'PUT', `${admin}/settings/sections/misc`);
    await toggle.click();
    await settings.getByTestId('section-save').click();
    const updated = await change;
    expect(updated.status()).toBe(200);
    expect(await updated.json()).toMatchObject({
      values: { arrearsStopEnabled: enabled },
    });
    await expect(settings.getByTestId('section-success')).toBeVisible();
  }
  expect(errors).toEqual([]);
});
