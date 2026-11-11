import type { Page } from '@playwright/test';

import { writeFile } from 'node:fs/promises';

import { expect, test } from '@playwright/test';

import { login } from './m2-helpers';

const admin = '/api/admin/v1';
const exactBytes = '9007199254740993';
const exactPrice = '99999999999999.000001';
const savedMessage = '保存成功';
const cases = [
  {
    fields: { quantity: exactBytes, type: 'UPGRADE_PACK_TYPE_TRAFFIC' },
    kind: 'upgradePack',
    path: 'upgrade-packs',
    sold: '已售升级包',
  },
  {
    fields: { trafficBytes: exactBytes, validDays: 31 },
    kind: 'trafficPack',
    path: 'traffic-packs',
    sold: '已售流量包',
  },
] as const;

type CatalogRow = {
  enabled?: boolean;
  id: string;
  name: string;
  price: string;
  quantity?: string;
  revision: string;
  trafficBytes?: string;
};

function waitFor(page: Page, method: string, path: string) {
  return page.waitForResponse(
    (response) =>
      response.request().method() === method &&
      new URL(response.url()).pathname === path,
  );
}

async function retryList(
  page: Page,
  path: string,
  testId: string,
  open: () => Promise<unknown>,
) {
  const matchesPath = (url: URL) => url.pathname === path;
  await page.route(matchesPath, (route) => route.abort('failed'));
  await open();
  const grid = page.getByTestId(`${testId}-grid`);
  const retry = grid.getByRole('button', { exact: true, name: '重试' });
  await expect(retry).toBeVisible();
  await expect(grid).toContainText('无法加载');
  await expect(grid).not.toContainText('暂无数据');
  await page.unroute(matchesPath);

  let release = () => {};
  const hold = new Promise<void>((resolve) => {
    release = resolve;
  });
  await page.route(
    matchesPath,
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
  const result = await response.json();
  expect(result.items ?? []).toEqual([]);
  expect(new URL(response.url()).searchParams.get('pageSize')).toBe('20');
  await expect(retry).toHaveCount(0);
  await expect(grid).toContainText('暂无数据');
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
  return pending;
}

// R-PKG-09, R-PKG-14, U-069. Both catalogs are exercised through the real admin
// API and disposable PG/Redis. Sold lists are read-only in the browser.
for (const { fields, kind, path, sold } of cases) {
  test(`M5-03 ${kind} catalog and sold list`, async ({
    baseURL,
    browser,
    page,
  }, testInfo) => {
    test.setTimeout(120_000);
    const pageErrors: string[] = [];
    page.on('pageerror', (error) => pageErrors.push(error.name));
    const session = await login(page, 'admin', 'admin');
    const headers = { Authorization: `Bearer ${session.access_token}` };
    const license = await page.request.get(`${admin}/license-runtime`, {
      headers,
    });
    expect(license.status()).toBe(200);
    expect(await license.json()).toMatchObject({ runtime: { writable: true } });

    const api = `${admin}/${path}`;
    const soldApi = `${admin}/user-${path}`;
    const pageURL = `/admin/#/cdn/${path}`;
    await retryList(page, api, `${kind}-catalog`, () => page.goto(pageURL));

    const plans = waitFor(page, 'GET', `${admin}/package-plans`);
    await page.getByTestId(`${kind}-create`).click();
    const planResponse = await plans;
    expect(planResponse.status()).toBe(200);
    const editor = page.getByRole('dialog');
    await expect(editor.getByText('留空时适用于全部套餐方案。')).toBeVisible();
    const name = `FAKE M503 ${kind}`;
    const nameInput = editor.getByTestId(`${kind}-name`);
    const priceInput = editor.getByTestId(`${kind}-price`);
    await nameInput.fill(name);
    await priceInput.fill(exactPrice);
    if (kind === 'upgradePack') {
      await editor.getByTestId(`${kind}-type`).click();
      await page
        .locator('.ant-select-dropdown:visible')
        .getByText('月流量额度', { exact: true })
        .click();
      await editor.getByTestId(`${kind}-quantity`).fill(exactBytes);
    } else {
      await editor.getByTestId(`${kind}-trafficBytes`).fill(exactBytes);
      await editor.getByTestId(`${kind}-validDays`).fill('31');
    }
    const created = await submit(page, 'POST', api);
    expect(created.status()).toBe(200);
    const draft = (await created.json()) as CatalogRow;
    expect(draft).toMatchObject({ ...fields, name, price: exactPrice });
    expect(draft.enabled ?? false).toBe(false);
    expect(created.request().postDataJSON()).toEqual({
      data: { ...fields, name, planIds: [], price: exactPrice },
    });
    await expect(editor).toHaveCount(0);
    await expect(
      page.getByText(savedMessage, { exact: true }).first(),
    ).toBeVisible();
    const catalog = page.getByTestId(`${kind}-catalog-grid`);
    await expect(catalog).toContainText(name);
    await expect(catalog).toContainText(exactBytes);
    await expect(catalog).toContainText('99999999999999.00');
    await expect(catalog).toContainText('全部套餐方案');

    const itemApi = `${api}/${draft.id}`;
    const detail = waitFor(page, 'GET', itemApi);
    await rowAction(page, draft.id, `${kind}-edit`);
    const detailResponse = await detail;
    expect(detailResponse.status()).toBe(200);
    await expect(nameInput).toHaveValue(name);
    await expect(priceInput).toHaveValue(exactPrice);
    if (kind === 'upgradePack') {
      await priceInput.fill('1e2');
      const rejected = await submit(page, 'PUT', itemApi);
      expect(rejected.status()).toBe(400);
      await expect(
        editor.getByTestId(`${kind}-editor-write-error`),
      ).toContainText('价格必须为非负十进制金额');
    }
    const editedName = `${name} edited`;
    await nameInput.fill(editedName);
    await priceInput.fill('12.345678');
    const updated = await submit(page, 'PUT', itemApi);
    expect(updated.status()).toBe(200);
    expect(updated.request().postDataJSON()).toEqual({
      data: { name: editedName, price: '12.345678' },
      revision: draft.revision,
      updateMask: 'name,price',
    });
    let current = (await updated.json()) as CatalogRow;
    expect(current).toMatchObject({
      ...fields,
      name: editedName,
      price: '12.345678',
    });
    expect(current.revision).not.toBe(draft.revision);
    await expect(editor).toHaveCount(0);
    await expect(catalog).toContainText(editedName);
    await expect(catalog).toContainText('12.35');

    for (const action of ['enable', 'disable']) {
      await rowAction(page, draft.id, `${kind}-${action}`);
      const confirmation = page.locator('.ant-popconfirm:visible');
      await expect(confirmation).toContainText(
        action === 'enable' ? '适用套餐可以购买' : '保留',
      );
      const pending = waitFor(page, 'POST', `${itemApi}/${action}`);
      await confirmation.locator('.ant-btn-primary').click();
      const result = await pending;
      expect(result.status()).toBe(200);
      expect(result.request().postDataJSON()).toEqual({
        revision: current.revision,
      });
      current = (await result.json()) as CatalogRow;
      expect(current.enabled ?? false).toBe(action === 'enable');
    }
    await expect(catalog).toContainText('停用');
    await expect(catalog.getByRole('button', { name: '删除' })).toHaveCount(0);
    await retryList(page, soldApi, `${kind}-sold`, () =>
      page.getByRole('tab', { name: sold }).click(),
    );
    const soldGrid = page.getByTestId(`${kind}-sold-grid`);
    await expect(soldGrid).toContainText('绑定套餐编号');
    await expect(soldGrid).toContainText(
      kind === 'upgradePack' ? '所属套餐到期时间' : '流量包到期时间',
    );
    await expect(soldGrid.getByTestId(`${kind}-create`)).toHaveCount(0);

    const viewerContext = await browser.newContext({ baseURL });
    let viewerWriteStatus: number;
    try {
      const viewer = await viewerContext.newPage();
      const auth = await login(viewer, 'admin', 'm203-viewer');
      await viewer.goto(pageURL);
      const viewCatalog = viewer.getByTestId(`${kind}-catalog-grid`);
      await expect(viewCatalog).toContainText(editedName);
      await expect(viewCatalog.getByTestId(`${kind}-create`)).toHaveCount(0);
      await expect(viewCatalog.getByTestId(`${kind}-edit`)).toHaveCount(0);
      await expect(viewCatalog.getByTestId(`${kind}-enable`)).toHaveCount(0);
      const denied = await viewer.request.post(`${itemApi}/enable`, {
        data: { revision: current.revision },
        headers: { Authorization: `Bearer ${auth.access_token}` },
      });
      viewerWriteStatus = denied.status();
      expect(viewerWriteStatus).toBe(403);
    } finally {
      await viewerContext.close();
    }
    expect(pageErrors).toEqual([]);
    expect(current).toMatchObject({ ...fields, name: editedName });
    await writeFile(
      testInfo.outputPath('m503-catalog-facts.json'),
      `${JSON.stringify(
        {
          bytes: current.quantity ?? current.trafficBytes,
          enabled: current.enabled ?? false,
          finalPrice: current.price,
          initialPrice: draft.price,
          kind,
          name: current.name,
          viewerWriteStatus,
        },
        null,
        2,
      )}\n`,
      { mode: 0o600 },
    );
  });
}
