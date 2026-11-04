import type { Page } from '@playwright/test';

import { expect, test } from '@playwright/test';

import { login, responseStatus } from './m2-helpers';

const nodeId = '9007199254741993';
const version = '0.0.0-test-only-m301';
async function rowAction(page: Page, text: string, testId: string) {
  const row = page
    .locator('.vxe-table--main-wrapper .vxe-body--row')
    .filter({ hasText: text })
    .first();
  await expect(row).toBeVisible();
  const id = await row.getAttribute('rowid');
  expect(Boolean(id)).toBe(true);
  await page
    .locator(`tr[rowid="${id}"] [data-testid="${testId}"]:visible`)
    .click();
}
async function save(page: Page, path: string) {
  const response = page.waitForResponse(
    (r) =>
      new URL(r.url()).pathname === path &&
      ['POST', 'PUT'].includes(r.request().method()),
  );
  await page
    .getByRole('dialog')
    .last()
    .getByRole('button', { name: /保\s*存/ })
    .click();
  return response;
}
test('M3-01 area CRUD preserves defaults and requires real reference checks', async ({
  page,
}) => {
  await login(page, 'admin', 'admin');
  await page.goto('/admin/#/cdn/areas');
  await page.getByTestId('area-create').click();
  await page.getByTestId('area-name').fill('TEST ONLY M301 temporary area');
  await expect(page.getByTestId('area-probe-port')).toHaveValue('80');
  const response = await save(page, '/api/admin/v1/areas');
  expect(response.status()).toBe(200);
  const area = await response.json();
  expect(area.enabled).toBe(true);
  expect(area.l2ProbePort).toBe(80);
  await expect(page.getByRole('dialog')).not.toBeVisible();
  const areaDetail = page.waitForResponse(
    (r) =>
      new URL(r.url()).pathname === `/api/admin/v1/areas/${area.id}` &&
      r.request().method() === 'GET',
  );
  await rowAction(page, 'TEST ONLY M301 temporary area', 'area-edit');
  expect(await responseStatus(areaDetail)).toBe(200);
  await expect(page.getByTestId('area-name')).toHaveValue(
    'TEST ONLY M301 temporary area',
  );
  await page.getByTestId('area-name').fill('TEST ONLY M301 edited area');
  const changed = await save(page, `/api/admin/v1/areas/${area.id}`);
  expect(changed.status()).toBe(200);
  const changedArea = await changed.json();
  expect(changedArea.l2ProbePort).toBe(80);
  await expect(page.getByRole('dialog')).not.toBeVisible();
  await rowAction(page, 'TEST ONLY M301 edited area', 'area-delete');
  const removed = page.waitForResponse(
    (r) =>
      new URL(r.url()).pathname === `/api/admin/v1/areas/${area.id}` &&
      r.request().method() === 'DELETE',
  );
  await page.locator('.ant-popconfirm .ant-btn-primary').click();
  expect(await responseStatus(removed)).toBe(200);
  await rowAction(page, 'TEST ONLY M3-01 area', 'area-delete');
  const denied = page.waitForResponse(
    (r) =>
      new URL(r.url()).pathname === `/api/admin/v1/areas/${nodeId}` &&
      r.request().method() === 'DELETE',
  );
  await page.locator('.ant-popconfirm .ant-btn-primary').click();
  expect(await responseStatus(denied)).toBe(409);
  await expect(page.getByTestId('areas-error')).toBeVisible();
});
test('M3-01 node edit and additional IPv4 use bigint strings and explicit FieldMasks', async ({
  page,
}, testInfo) => {
  // M4-06: all pending-node actions must remain reachable at the standard width.
  await page.setViewportSize({ height: 720, width: 1280 });
  const session = await login(page, 'admin', 'admin');
  await page.goto('/admin/#/cdn/nodes');
  await expect(
    page.locator(
      `.vxe-table--fixed-right-wrapper tr[rowid="${nodeId}"] [data-testid="node-initialize"]`,
    ),
  ).toBeVisible();
  const actions = page.locator(
    `.vxe-table--fixed-right-wrapper tr[rowid="${nodeId}"] button:enabled`,
  );
  await expect(actions).toHaveCount(8);
  const geometry = [];
  for (const action of await actions.all()) {
    await expect(action).toBeVisible();
    await action.click({ trial: true });
    const point = await action.evaluate((element) => {
      const box = element.getBoundingClientRect();
      const cell = element.closest('td')?.getBoundingClientRect();
      const x = box.left + box.width / 2;
      const y = box.top + box.height / 2;
      const hit = document.elementFromPoint(x, y);
      return {
        hitsAction: hit === element || (hit ? element.contains(hit) : false),
        insideCell: Boolean(
          cell &&
          x >= cell.left &&
          x < cell.right &&
          y >= cell.top &&
          y < cell.bottom,
        ),
        insideViewport: x >= 0 && x < innerWidth && y >= 0 && y < innerHeight,
        testId: element.dataset.testid,
        x,
        y,
      };
    });
    geometry.push(point);
    expect(point).toMatchObject({
      hitsAction: true,
      insideCell: true,
      insideViewport: true,
    });
  }
  await testInfo.attach('node-actions-1280', {
    body: JSON.stringify(geometry, null, 2),
    contentType: 'application/json',
  });
  const nodeDetail = page.waitForResponse(
    (r) =>
      new URL(r.url()).pathname === `/api/admin/v1/nodes/${nodeId}` &&
      r.request().method() === 'GET',
  );
  await rowAction(page, 'TEST ONLY M3-01 node', 'node-edit');
  expect(await responseStatus(nodeDetail)).toBe(200);
  await expect(page.getByTestId('node-name')).toHaveValue(
    'TEST ONLY M3-01 node',
  );
  await page.getByTestId('node-name').fill('TEST ONLY M301 edited node');
  await page.getByTestId('node-bandwidthLimitBps').fill('9007199254740993');
  const changed = await save(page, `/api/admin/v1/nodes/${nodeId}`);
  expect(changed.status()).toBe(200);
  const body = await changed.json();
  expect(body.id).toBe(nodeId);
  expect(body.bandwidthLimitBps).toBe('9007199254740993');
  expect(body.status).toBe('NODE_STATUS_PENDING_INIT');
  const sent = changed.request().postDataJSON();
  expect(sent.data.bandwidthLimitBps).toBe('9007199254740993');
  expect(sent.updateMask).not.toContain('status');
  await expect(page.getByRole('dialog')).not.toBeVisible();
  const ipDetail = page.waitForResponse(
    (r) =>
      new URL(r.url()).pathname === `/api/admin/v1/nodes/${nodeId}` &&
      r.request().method() === 'GET',
  );
  await rowAction(page, 'TEST ONLY M301 edited node', 'node-ips');
  expect(await responseStatus(ipDetail)).toBe(200);
  await expect(
    page
      .getByRole('dialog')
      .getByRole('button', { exact: true, name: '添加附加 IP' }),
  ).toBeVisible();
  await page.getByTestId('node-add-ips').fill('192.0.2.30');
  let added = page.waitForResponse(
    (r) =>
      new URL(r.url()).pathname === `/api/admin/v1/nodes/${nodeId}/ips` &&
      r.request().method() === 'POST',
  );
  await page
    .getByRole('dialog')
    .getByRole('button', { exact: true, name: '添加附加 IP' })
    .click();
  expect(await responseStatus(added)).toBe(400);
  await expect(page.getByTestId('node-ips-error')).toBeVisible();
  await page
    .getByTestId('node-add-ips')
    .fill('192.0.2.31\n192.0.2.31\n192.0.2.32');
  added = page.waitForResponse(
    (r) =>
      new URL(r.url()).pathname === `/api/admin/v1/nodes/${nodeId}/ips` &&
      r.request().method() === 'POST',
  );
  await page
    .getByRole('dialog')
    .getByRole('button', { exact: true, name: '添加附加 IP' })
    .click();
  expect(await responseStatus(added)).toBe(200);
  await expect(
    page.getByTestId('node-ip-table').locator('tbody tr.ant-table-row'),
  ).toHaveCount(2);
  const first = page
    .getByTestId('node-ip-table')
    .locator('tbody tr.ant-table-row')
    .filter({ hasText: '192.0.2.31' });
  await first.getByTestId('node-ip-edit').click();
  await page.getByTestId('ip-remark').fill('TEST ONLY additional address');
  await page.getByTestId('ip-enabled').click();
  const saved = page.waitForResponse(
    (r) =>
      new URL(r.url()).pathname.startsWith(
        `/api/admin/v1/nodes/${nodeId}/ips/`,
      ) && r.request().method() === 'PUT',
  );
  await page
    .getByRole('dialog')
    .last()
    .getByRole('button', { name: /保\s*存/ })
    .click();
  expect(await responseStatus(saved)).toBe(200);
  await expect(first).toContainText('TEST ONLY additional address');
  const last = page
    .getByTestId('node-ip-table')
    .locator('tbody tr.ant-table-row')
    .filter({ hasText: '192.0.2.32' });
  await last.getByTestId('node-ip-delete').click();
  const removed = page.waitForResponse(
    (r) =>
      new URL(r.url()).pathname.startsWith(
        `/api/admin/v1/nodes/${nodeId}/ips/`,
      ) && r.request().method() === 'DELETE',
  );
  await page.locator('.ant-popconfirm .ant-btn-primary').click();
  expect(await responseStatus(removed)).toBe(200);
  await expect(last).toHaveCount(0);
  await page
    .getByRole('dialog')
    .last()
    .getByRole('button', { name: /取\s*消/ })
    .click();
  await page.getByLabel('主 IP 或附加 IP', { exact: true }).fill('192.0.2.31');
  const searched = page.waitForResponse(
    (r) =>
      new URL(r.url()).pathname === '/api/admin/v1/nodes' &&
      (new URL(r.url()).searchParams.get('query') || '').includes('192.0.2.31'),
  );
  await page
    .getByRole('button', { exact: true, name: /搜\s*索|查\s*询/ })
    .click();
  const searchedResponse = await searched;
  const searchedBody = await searchedResponse.json();
  expect(searchedBody.items[0].id).toBe(nodeId);
  const invalid = await page.request.put(`/api/admin/v1/nodes/${nodeId}`, {
    data: {
      data: { status: 'NODE_STATUS_ENABLED' },
      revision: body.revision,
      updateMask: 'status',
    },
    headers: { Authorization: `Bearer ${session.access_token}` },
  });
  expect(invalid.status()).toBe(400);
  const unavailable = await page.request.post(
    `/api/admin/v1/nodes/${nodeId}/enable`,
    { data: {}, headers: { Authorization: `Bearer ${session.access_token}` } },
  );
  expect([404, 405]).toContain(unavailable.status());
});
test('M3-01 U-039 installation intent binds verified files, shows token once and does not reserve a node', async ({
  page,
}) => {
  const session = await login(page, 'admin', 'admin');
  const headers = { Authorization: `Bearer ${session.access_token}` };
  const beforeResponse = await page.request.get('/api/admin/v1/nodes', {
    headers,
  });
  const before = await beforeResponse.json();
  await page.goto('/admin/#/cdn/nodes');
  const catalogResponse = page.waitForResponse(
    (r) => new URL(r.url()).pathname === '/api/admin/v1/node-releases',
  );
  await page.getByTestId('node-install').click();
  const catalogLoaded = await catalogResponse;
  expect(catalogLoaded.status()).toBe(200);
  const catalog = await catalogLoaded.json();
  expect(catalog.configured).toBe(true);
  await expect(page.getByTestId('installation-not-ready')).toBeVisible();
  await page.locator('[data-testid="install-area"].ant-select').click();
  await page.getByTitle('TEST ONLY M3-01 area', { exact: true }).click();
  await page.getByTestId('install-release').click();
  await page.getByTitle(`${version} (trial)`, { exact: true }).click();
  const pending = page.waitForResponse(
    (r) =>
      new URL(r.url()).pathname === '/api/admin/v1/install-tokens' &&
      r.request().method() === 'POST',
  );
  await page
    .getByRole('dialog')
    .getByRole('button', { exact: true, name: '签发安装令牌' })
    .click();
  const response = await pending;
  expect(response.status()).toBe(200);
  expect(response.headers()['cache-control']).toBe('no-store');
  const issued = await response.json();
  expect(issued.installationReady).toBe(false);
  expect(issued.data.areaId).toBe(nodeId);
  expect(issued.data.releaseVersion).toBe(version);
  expect(
    issued.data.files.map((item: { component: string }) => item.component),
  ).toEqual(['agent', 'openresty', 'filebeat']);
  expect(issued.data.manifestSha256).toMatch(/^[a-f0-9]{64}$/);
  expect(
    (await page
      .locator(
        '[data-testid="install-token"] input, input[data-testid="install-token"]',
      )
      .inputValue()) === issued.token,
  ).toBe(true);
  const detailResponse = await page.request.get(
    `/api/admin/v1/install-tokens/${issued.data.id}`,
    { headers },
  );
  const detail = await detailResponse.json();
  expect(JSON.stringify(detail).includes(issued.token)).toBe(false);
  expect(detail.tokenHash).toBeUndefined();
  expect(detail.consumedAt).toBeNull();
  const afterResponse = await page.request.get('/api/admin/v1/nodes', {
    headers,
  });
  const after = await afterResponse.json();
  expect(after.total).toBe(before.total);
  await page
    .getByRole('dialog')
    .last()
    .getByRole('button', { name: /取\s*消/ })
    .click();
  await expect(page.getByTestId('install-token')).toHaveCount(0);
  await page.getByTestId('node-install').click();
  await expect(page.getByTestId('install-token')).toHaveCount(0);
  await page
    .getByRole('dialog')
    .last()
    .getByRole('button', { name: /取\s*消/ })
    .click();
  await page.getByTestId('token-history').click();
  await expect(page.getByTestId('install-token-history')).toContainText(
    version,
  );
  const historyText = await page
    .getByTestId('install-token-history')
    .textContent();
  expect(historyText?.includes(issued.token)).toBe(false);
});
test('M3-01 area list loading, empty and read error recover through real retry', async ({
  page,
}) => {
  await login(page, 'admin', 'admin');
  let release!: () => void;
  const held = new Promise<void>((resolve) => {
    release = resolve;
  });
  await page.route(
    '**/api/admin/v1/areas?*',
    async (route) => {
      await held;
      await route.continue();
    },
    { times: 1 },
  );
  await page.goto('/admin/#/cdn/areas');
  await expect(
    page.getByTestId('areas-grid').locator('.vxe-loading'),
  ).toHaveClass(/is--visible/);
  release();
  await expect(page.getByTestId('areas-grid')).toContainText(
    'TEST ONLY M3-01 area',
  );
  await page.route(
    '**/api/admin/v1/areas?*',
    async (route) => {
      await route.fulfill({
        body: JSON.stringify({
          code: 500,
          message: 'TEST ONLY read failure',
          reason: 'TEST_ONLY_READ_FAILURE',
        }),
        contentType: 'application/json',
        status: 500,
      });
    },
    { times: 1 },
  );
  await page.reload();
  await expect(page.getByTestId('areas-error')).toBeVisible();
  await page.getByTestId('areas-error').getByRole('button').click();
  await expect(page.getByTestId('areas-error')).toHaveCount(0);
  await page
    .getByLabel('名称', { exact: true })
    .fill('TEST ONLY nonexistent area');
  const pending = page.waitForResponse(
    (r) =>
      new URL(r.url()).pathname === '/api/admin/v1/areas' &&
      (new URL(r.url()).searchParams.get('query') || '').includes(
        'nonexistent',
      ),
  );
  await page
    .getByRole('button', { exact: true, name: /搜\s*索|查\s*询/ })
    .click();
  const emptyResponse = await pending;
  const emptyBody = await emptyResponse.json();
  expect(emptyBody.items).toHaveLength(0);
  await expect(
    page
      .locator('main')
      .getByText('暂无数据', { exact: true })
      .filter({ visible: true }),
  ).toBeVisible();
});
test('M3-01 catalog read failures retry and roles cannot gain node writes', async ({
  page,
}) => {
  await login(page, 'admin', 'admin');
  await page.goto('/admin/#/cdn/nodes');
  await page.route(
    '**/api/admin/v1/node-releases',
    async (route) => {
      await route.fulfill({
        body: JSON.stringify({
          code: 503,
          message: 'TEST ONLY artifact failure',
          reason: 'NODE_ARTIFACTS_UNAVAILABLE',
        }),
        contentType: 'application/json',
        status: 503,
      });
    },
    { times: 1 },
  );
  await page.getByTestId('node-install').click();
  await expect(page.getByTestId('install-error')).toBeVisible();
  await page.getByTestId('install-error').getByRole('button').click();
  await expect(page.getByTestId('install-error')).toHaveCount(0);
  await page
    .getByRole('dialog')
    .last()
    .getByRole('button', { name: /取\s*消/ })
    .click();
  for (const [username, status] of [
    ['m203-viewer', 403],
    ['m203-finance', 403],
    ['m201-customer', 401],
  ] as const) {
    const portal = username === 'm201-customer' ? 'user' : 'admin';
    await page.context().clearCookies();
    await page.evaluate(() => {
      localStorage.clear();
      sessionStorage.clear();
    });
    const session = await login(page, portal, username);
    const headers = { Authorization: `Bearer ${session.access_token}` };
    expect(
      await responseStatus(
        page.request.post('/api/admin/v1/install-tokens', {
          data: { areaId: nodeId, releaseVersion: version },
          headers,
        }),
      ),
    ).toBe(status);
    expect(
      await responseStatus(
        page.request.put(`/api/admin/v1/nodes/${nodeId}`, {
          data: {
            data: { remark: 'TEST ONLY forbidden' },
            revision: '1',
            updateMask: 'remark',
          },
          headers,
        }),
      ),
    ).toBe(status);
    if (username === 'm203-viewer') {
      await page.goto('/admin/#/cdn/nodes');
      await expect(page.getByTestId('nodes-grid')).toBeVisible();
      await expect(page.getByTestId('node-install')).toHaveCount(0);
      await expect(page.getByTestId('node-edit')).toHaveCount(0);
    }
  }
});
