import type { Page } from '@playwright/test';

import { writeFile } from 'node:fs/promises';

import { expect, test } from '@playwright/test';

import { login } from './m2-helpers';

test.use({ actionTimeout: 15_000, timezoneId: 'Asia/Shanghai' });

const admin = '/api/admin/v1';
const rules = `${admin}/marketing-rules`;
const coupons = `${admin}/coupons`;
const usages = `${admin}/coupon-usages`;
const pageURL = '/admin/#/cdn/marketing';
const localWindow = ['2030-01-02 08:00:00', '2030-02-02 08:00:00'] as const;
const utcWindow = {
  endsAt: '2030-02-02T00:00:00.000Z',
  startsAt: '2030-01-02T00:00:00.000Z',
};

type Entry = {
  enabled?: boolean;
  id: string;
  revision: string;
};

function waitFor(page: Page, method: string, path: string) {
  return page.waitForResponse(
    (response) =>
      response.request().method() === method &&
      new URL(response.url()).pathname === path,
    { timeout: 20_000 },
  );
}

async function checkRecovery(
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
  await expect(grid).toContainText('无法加载');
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
  const retried = waitFor(page, 'GET', path);
  try {
    await retry.click();
    await expect(grid.locator('.vben-grid-skeleton')).toBeVisible();
  } finally {
    release();
  }
  const response = await retried;
  expect(response.status()).toBe(200);
  expect(new URL(response.url()).searchParams.get('pageSize')).toBe('20');
  const body = await response.json();
  expect(body.items ?? []).toEqual([]);
  await expect(retry).toHaveCount(0);
  await expect(grid).toContainText('暂无数据');
}

async function select(page: Page, field: string, option: string) {
  await page.getByRole('dialog').getByTestId(field).click();
  await page
    .locator('.ant-select-dropdown:visible')
    .getByText(option, { exact: true })
    .click();
}

async function fillWindow(page: Page) {
  for (const [name, value] of [
    [/生效时间/, localWindow[0]],
    [/截止时间/, localWindow[1]],
  ] as const) {
    const input = page.getByRole('dialog').getByRole('textbox', { name });
    await input.click();
    await input.fill(value);
    await input.press('Enter');
    await expect(input).toHaveValue(value);
  }
}

async function rowAction(page: Page, id: string, testId: string) {
  await expect(
    page.locator(`.vxe-table--main-wrapper tr[rowid="${id}"]:visible`),
  ).toBeVisible();
  await page
    .locator(`tr[rowid="${id}"] [data-testid="${testId}"]:visible`)
    .click();
}

async function submit(page: Page, method: 'POST' | 'PUT', path: string) {
  const pending = waitFor(page, method, path);
  await page
    .getByRole('dialog')
    .getByRole('button', { name: /保\s*存/ })
    .click();
  const response = await pending;
  expect(response.status()).toBe(200);
  await expect(page.getByRole('dialog')).toHaveCount(0);
  return response;
}

async function toggle(
  page: Page,
  collection: string,
  kind: 'coupons' | 'rules',
  row: Entry,
  action: 'disable' | 'enable',
) {
  await rowAction(page, row.id, `marketing-${kind}-${action}`);
  const confirmation = page.locator('.ant-popconfirm:visible');
  await expect(confirmation).toContainText('后续');
  const pending = waitFor(page, 'POST', `${collection}/${row.id}/${action}`);
  await confirmation.locator('.ant-btn-primary').click();
  const response = await pending;
  expect(response.status()).toBe(200);
  expect(response.request().postDataJSON()).toEqual({ revision: row.revision });
  const next = (await response.json()) as Entry;
  expect(next.enabled ?? false).toBe(action === 'enable');
  return next;
}

// R-PKG-15, U-071 and U-072 through real master-auth APIs, PG and Redis.
test('M5-04 discount and coupon catalogs with read-only coupon usage', async ({
  baseURL,
  browser,
  page,
}, testInfo) => {
  test.setTimeout(150_000);
  const pageErrors: string[] = [];
  page.on('pageerror', (error) => pageErrors.push(error.name));
  const session = await login(page, 'admin', 'admin');
  const headers = { Authorization: `Bearer ${session.access_token}` };
  const license = await page.request.get(`${admin}/license-runtime`, {
    headers,
  });
  expect(license.status()).toBe(200);
  expect(await license.json()).toMatchObject({ runtime: { writable: true } });

  await checkRecovery(page, rules, 'marketing-rules-grid', () =>
    page.goto(pageURL),
  );
  const groups = waitFor(page, 'GET', `${admin}/user-groups`);
  await page.getByTestId('marketing-rules-create').click();
  const options = await groups;
  expect(options.status()).toBe(200);
  const groupsBody = (await options.json()) as {
    items?: { id: string; isDefault?: boolean; name: string }[];
  };
  const group = groupsBody.items?.find((item) => item.isDefault);
  if (!group) throw new Error('The isolated default user group is missing');

  const editor = page.getByRole('dialog');
  const ruleName = 'FAKE M504 discount';
  const ruleNameInput = editor.getByTestId('marketing-rule-name');
  const discountValue = editor.getByTestId('marketing-discount-value');
  await ruleNameInput.fill(ruleName);
  await expect(editor.getByTestId('marketing-rule-duration')).toHaveCount(0);
  await select(page, 'marketing-rule-category', '套餐新购');
  await select(page, 'marketing-rule-duration', '月付');
  await select(page, 'marketing-discount-type', '应付比例');
  await expect(editor.getByText(/80 表示支付当前价格的 80%/)).toBeVisible();
  await discountValue.fill('80');
  await fillWindow(page);
  const createdRule = await submit(page, 'POST', rules);
  expect(createdRule.request().postDataJSON()).toMatchObject({
    data: {
      ...utcWindow,
      category: 'MARKETING_CATEGORY_NEW',
      discountValue: '80',
      duration: 'PACKAGE_BILLING_PERIOD_MONTH',
      enabled: true,
      userGroupIds: [],
    },
  });
  const rule = (await createdRule.json()) as Entry;
  expect(rule.enabled).toBe(true);
  const ruleGrid = page.getByTestId('marketing-rules-grid');
  await expect(ruleGrid).toContainText('全部用户组');
  await expect(ruleGrid).toContainText('应付 80%');
  await expect(ruleGrid).toContainText(localWindow[0]);

  const editRule = waitFor(page, 'GET', `${rules}/${rule.id}`);
  await rowAction(page, rule.id, 'marketing-rules-edit');
  const ruleDetail = await editRule;
  expect(ruleDetail.status()).toBe(200);
  await expect(ruleNameInput).toHaveValue(ruleName);
  await expect(editor.getByTestId('marketing-enabled')).toHaveCount(0);
  await select(page, 'marketing-userGroupIds', `${group.name} (#${group.id})`);
  const editedRuleName = `${ruleName} edited`;
  await ruleNameInput.fill(editedRuleName);
  await select(page, 'marketing-rule-category', '升级包');
  await expect(editor.getByTestId('marketing-rule-duration')).toHaveCount(0);
  const updatedRule = await submit(page, 'PUT', `${rules}/${rule.id}`);
  const ruleBody = updatedRule.request().postDataJSON();
  expect(ruleBody.data).toEqual({
    category: 'MARKETING_CATEGORY_UPGRADE_PACK',
    duration: 'PACKAGE_BILLING_PERIOD_UNSPECIFIED',
    name: editedRuleName,
    userGroupIds: [group.id],
  });
  expect(ruleBody.revision).toBe(rule.revision);
  expect(ruleBody.updateMask.split(',').sort()).toEqual([
    'category',
    'duration',
    'name',
    'userGroupIds',
  ]);
  const ruleUpdated = (await updatedRule.json()) as Entry;
  expect(ruleUpdated).toMatchObject({ userGroupIds: [group.id] });
  await expect(ruleGrid).toContainText(editedRuleName);
  await expect(ruleGrid).not.toContainText('全部用户组');
  const ruleDisabled = await toggle(
    page,
    rules,
    'rules',
    ruleUpdated,
    'disable',
  );
  const ruleEnabled = await toggle(
    page,
    rules,
    'rules',
    ruleDisabled,
    'enable',
  );

  await page.getByRole('tab', { exact: true, name: '优惠码' }).click();
  const couponGrid = page.getByTestId('marketing-coupons-grid');
  await expect(couponGrid).toContainText('暂无数据');
  const couponCode = editor.getByTestId('marketing-coupon-code');
  let releasePlans = () => {};
  const holdPlans = new Promise<void>((resolve) => {
    releasePlans = resolve;
  });
  await page.route(
    (url) => url.pathname === `${admin}/package-plans`,
    async (route) => {
      await holdPlans;
      await route.continue();
    },
    { times: 1 },
  );
  try {
    await page.getByTestId('marketing-coupons-create').click();
    await expect(
      editor.getByRole('heading', { name: '新增优惠码' }),
    ).toBeVisible();
    await expect(couponCode).toBeHidden();
  } finally {
    releasePlans();
  }
  await couponCode.fill('  fake-m504  ');
  await select(page, 'marketing-discount-type', '固定减免');
  await discountValue.fill('12.345678');
  await editor
    .getByTestId('marketing-coupon-minAmount')
    .fill('99999999999999.000001');
  await editor
    .getByTestId('marketing-coupon-totalLimit')
    .fill('9007199254740993');
  await fillWindow(page);
  const enabled = editor.getByTestId('marketing-enabled');
  await expect(enabled).toHaveAttribute('aria-checked', 'true');
  await enabled.click();
  await expect(enabled).toHaveAttribute('aria-checked', 'false');
  const createdCoupon = await submit(page, 'POST', coupons);
  const coupon = (await createdCoupon.json()) as { code: string } & Entry;
  expect(coupon).toMatchObject({
    code: 'FAKE-M504',
    discountValue: '12.345678',
    enabled: false,
    minAmount: '99999999999999.000001',
    totalLimit: '9007199254740993',
  });
  const createBody = createdCoupon.request().postDataJSON();
  expect(createBody.data).toMatchObject({
    categories: [],
    code: '  fake-m504  ',
    perUserLimit: '0',
    planIds: [],
  });
  await expect(couponGrid).toContainText('全部购买类别');
  await expect(couponGrid).toContainText('全部套餐方案');
  await expect(couponGrid).toContainText('9007199254740993');
  await expect(couponGrid).toContainText('99999999999999.00');
  const duplicate = await page.request.post(coupons, {
    data: { data: { ...createBody.data, code: ' fAkE-m504 ' } },
    headers,
  });
  expect(duplicate.status()).toBe(409);
  expect(await duplicate.json()).toMatchObject({
    reason: 'PACKAGE_MARKETING_ERROR_REASON_COUPON_CODE_CONFLICT',
  });
  const search = await page.request.get(coupons, {
    headers,
    params: { query: JSON.stringify({ code__icontains: 'fAkE-m504' }) },
  });
  expect(search.status()).toBe(200);
  expect(await search.json()).toMatchObject({
    items: [{ code: coupon.code, id: coupon.id }],
  });

  const editCoupon = waitFor(page, 'GET', `${coupons}/${coupon.id}`);
  await rowAction(page, coupon.id, 'marketing-coupons-edit');
  const couponDetail = await editCoupon;
  expect(couponDetail.status()).toBe(200);
  await expect(couponCode).toHaveValue('FAKE-M504');
  await select(page, 'marketing-coupon-categories', '套餐续费');
  await discountValue.fill('23.456789');
  const updatedCoupon = await submit(page, 'PUT', `${coupons}/${coupon.id}`);
  expect(updatedCoupon.request().postDataJSON()).toMatchObject({
    data: {
      categories: ['MARKETING_CATEGORY_RENEW'],
      discountValue: '23.456789',
    },
    revision: coupon.revision,
  });
  const couponUpdated = (await updatedCoupon.json()) as {
    discountValue: string;
    minAmount: string;
    totalLimit: string;
  } & Entry;
  await expect(couponGrid).toContainText('套餐续费');
  await expect(couponGrid).not.toContainText('全部购买类别');
  const couponEnabled = await toggle(
    page,
    coupons,
    'coupons',
    couponUpdated,
    'enable',
  );
  const couponDisabled = await toggle(
    page,
    coupons,
    'coupons',
    couponEnabled,
    'disable',
  );
  await checkRecovery(page, usages, 'marketing-usages-grid', () =>
    page.getByRole('tab', { name: '用券记录' }).click(),
  );
  await expect(page.getByTestId('marketing-usages-grid')).toContainText(
    '订单编号',
  );

  const viewerContext = await browser.newContext({ baseURL });
  let deniedStatus: number;
  try {
    const viewer = await viewerContext.newPage();
    const viewerAuth = await login(viewer, 'admin', 'm203-viewer');
    await viewer.goto(pageURL);
    await expect(viewer.getByTestId('marketing-rules-grid')).toContainText(
      editedRuleName,
    );
    await expect(viewer.getByTestId('marketing-rules-create')).toHaveCount(0);
    await expect(viewer.getByTestId('marketing-rules-edit')).toHaveCount(0);
    await viewer.getByRole('tab', { exact: true, name: '优惠码' }).click();
    await expect(viewer.getByTestId('marketing-coupons-grid')).toContainText(
      coupon.code,
    );
    await expect(viewer.getByTestId('marketing-coupons-create')).toHaveCount(0);
    await expect(viewer.getByTestId('marketing-coupons-enable')).toHaveCount(0);
    const denied = await viewer.request.post(`${coupons}/${coupon.id}/enable`, {
      data: { revision: couponDisabled.revision },
      headers: { Authorization: `Bearer ${viewerAuth.access_token}` },
    });
    deniedStatus = denied.status();
    expect(deniedStatus).toBe(403);
    await viewer.getByRole('tab', { name: '用券记录' }).click();
    await expect(viewer.getByTestId('marketing-usages-grid')).toContainText(
      '暂无数据',
    );
  } finally {
    await viewerContext.close();
  }
  expect(pageErrors).toEqual([]);
  await writeFile(
    testInfo.outputPath('m504-marketing-facts.json'),
    `${JSON.stringify(
      {
        coupon: {
          code: coupon.code,
          discountValue: couponUpdated.discountValue,
          enabled: couponDisabled.enabled ?? false,
          minAmount: couponUpdated.minAmount,
          totalLimit: couponUpdated.totalLimit,
        },
        normalizedConflictStatus: duplicate.status(),
        rule: { enabled: ruleEnabled.enabled, name: editedRuleName },
        viewerWriteStatus: deniedStatus,
      },
      null,
      2,
    )}\n`,
    { mode: 0o600 },
  );
});
