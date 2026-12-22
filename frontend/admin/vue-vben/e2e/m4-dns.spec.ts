import type {
  APIResponse,
  Response as BrowserResponse,
  Page,
} from '@playwright/test';

import { execFile } from 'node:child_process';
import { readFile } from 'node:fs/promises';
import process from 'node:process';
import { promisify } from 'node:util';

import { expect } from '@playwright/test';

import {
  loginDNS as login,
  readBrowserDependency,
  dnsTest as test,
} from './browser-dependencies';

const execute = promisify(execFile);
const accountsPath = '/api/admin/v1/dns-accounts';
const rootsPath = '/api/admin/v1/root-domains';
const recordsPath = '/api/admin/v1/dns-records';
const accountName = 'FAKE M402 UI';
const rootName = 'example.test';
const zoneId = 'FAKE_M402_ZONE';
const uncertainName = 'unknown.example.test';
const expectedNativeRecords = [
  { content: '192.0.2.40', name: 'current.example.test', ttl: 600, type: 'A' },
  {
    content: 'line.other.test',
    name: 'package.example.test',
    ttl: 600,
    type: 'CNAME',
  },
  { content: '192.0.2.40', name: uncertainName, ttl: 600, type: 'A' },
];
const recordNames = expectedNativeRecords.map(({ name }) => name);

interface DNSAccount {
  id: string;
  name: string;
  provider: string;
}

interface DNSRoot {
  dnsAccountId: string;
  domain: string;
  id: string;
  zoneId: string;
}

interface DNSRecord {
  desiredGeneration: string;
  dnsAccountId: string;
  fqdn: string;
  id: string;
  intentGeneration: string;
  intentOperation: string;
  lastError: string;
  providerRecordId: string;
  readbackGeneration: string;
  rootDomainId: string;
  taskStatus: string;
  writtenGeneration: string;
  zoneId: string;
}

interface NativeDNSEffects {
  creates: number;
  deletes: number;
  updates: number;
}

interface NativeDNSState extends NativeDNSEffects {
  records: Record<string, { id: string; name: string }>;
  zoneEffects?: Record<string, NativeDNSEffects>;
}

async function status(pending: Promise<APIResponse | BrowserResponse>) {
  const response = await pending;
  return response.status();
}
async function body(pending: Promise<APIResponse | BrowserResponse>) {
  const response = await pending;
  return response.json();
}
async function nativeState(): Promise<NativeDNSState> {
  const runtime = await readBrowserDependency('dns');
  if (!runtime.nativeDNSFile)
    throw new Error('Missing current native DNS state');
  return JSON.parse(await readFile(runtime.nativeDNSFile, 'utf8'));
}

function fixtureNativeRecords(state: NativeDNSState) {
  return Object.values(state.records)
    .filter((record) => recordNames.includes(record.name))
    .sort((a, b) => a.name.localeCompare(b.name));
}

function fixtureNativeEffects(state: NativeDNSState): NativeDNSEffects {
  // Older retained M4-02 data used its own stub and only one native zone.
  if (!state.zoneEffects) {
    const { creates, deletes, updates } = state;
    return { creates, deletes, updates };
  }
  return state.zoneEffects[zoneId] ?? { creates: 0, deletes: 0, updates: 0 };
}

async function listDNS<T>(
  page: Page,
  path: string,
  headers: Record<string, string>,
  query: Record<string, string | string[]>,
): Promise<T[]> {
  const response = await page.request.get(path, {
    headers,
    params: { query: JSON.stringify(query) },
  });
  expect(response.status()).toBe(200);
  const { items } = (await response.json()) as { items?: T[] };
  return items ?? [];
}

async function fixtureAccount(page: Page, headers: Record<string, string>) {
  const accounts = await listDNS<DNSAccount>(page, accountsPath, headers, {
    name: accountName,
  });
  expect(accounts).toHaveLength(1);
  const [account] = accounts;
  if (!account) throw new Error('Missing M4-02 DNS account');
  expect(account.name).toBe(accountName);
  expect(account.provider).toBe('cloudflare');
  return account;
}

async function fixtureRecords(
  page: Page,
  headers: Record<string, string>,
  root: DNSRoot,
) {
  const rows = await listDNS<DNSRecord>(page, recordsPath, headers, {
    dns_account_id: root.dnsAccountId,
    fqdn__in: recordNames,
    root_domain_id: root.id,
  });
  for (const row of rows) {
    expect(row.dnsAccountId).toBe(root.dnsAccountId);
    expect(row.rootDomainId).toBe(root.id);
    expect(row.zoneId).toBe(root.zoneId);
  }
  return rows.sort((a, b) => a.fqdn.localeCompare(b.fqdn));
}

function isReadBack(row: DNSRecord) {
  return (
    row.desiredGeneration !== '0' &&
    row.desiredGeneration === row.readbackGeneration &&
    row.desiredGeneration === row.writtenGeneration &&
    row.intentGeneration === '0' &&
    row.providerRecordId !== '' &&
    row.taskStatus === 'SUCCEEDED'
  );
}

function expectExactReadback(rows: DNSRecord[], state: NativeDNSState) {
  expect(rows.map(({ fqdn }) => fqdn)).toEqual(recordNames);
  for (const row of rows) expect(isReadBack(row), row.fqdn).toBe(true);
  const records = fixtureNativeRecords(state);
  expect(records).toMatchObject(expectedNativeRecords);
  expect(rows.map(({ providerRecordId }) => providerRecordId)).toEqual(
    records.map(({ id }) => id),
  );
}

function rowAction(page: Page, id: string, testId: string) {
  return page
    .locator(`.vxe-body--row[rowid="${id}"]`)
    .getByTestId(testId)
    .filter({ visible: true });
}

function gridRows(page: Page) {
  return page.locator('.vxe-table--main-wrapper .vxe-body--row');
}

async function search(page: Page, label: string, value: string) {
  await page.getByRole('textbox', { exact: true, name: label }).fill(value);
  await page.getByRole('button', { name: /查\s*询/ }).click();
}

test.use({
  screenshot: 'off',
  trace: 'off',
  video: 'off',
});

async function save(page: Page, path: string, method = 'POST', status = 200) {
  const pending = page.waitForResponse(
    (r) =>
      new URL(r.url()).pathname === path && r.request().method() === method,
    { timeout: 20_000 },
  );
  await page
    .locator('[role="dialog"]:visible')
    .getByRole('button', { name: /保\s*存|Save/ })
    .click();
  const result = await pending;
  expect(result.status()).toBe(status);
  return result;
}

test('M4-02 real identity, encrypted account CRUD, exact zone, worker readback and U-057 ownership', async ({
  page,
}, testInfo) => {
  const runtime = await readBrowserDependency('dns');
  test.setTimeout(180_000);
  const errors: string[] = [];
  page.on('pageerror', (e) => errors.push(e.name));
  page.on('console', (message) => {
    if (message.text().includes('Failed to resolve component'))
      errors.push('component-resolution');
  });
  const session = await login(page, 'admin', 'admin');
  const headers = { Authorization: `Bearer ${session.access_token}` };
  for (const path of [
    '/api/admin/v1/license-runtime/check',
    '/api/admin/v1/permissions/sync:perms',
  ])
    expect(await status(page.request.post(path, { data: {}, headers }))).toBe(
      200,
    );
  await page.goto('/admin/#/cdn/dns/accounts');
  await expect(page.getByTestId('dns-account-grid')).toBeVisible();
  await page.getByTestId('dns-account-create').click();
  await page.getByTestId('dns-name').fill(accountName);
  await page.getByTestId('dns-ttl').fill('600');
  await page
    .getByTestId('dns-key-api_token')
    .fill('FAKE_M402_BROWSER_TOKEN_1234');
  const created = await save(page, accountsPath);
  const account = await created.json();
  expect(typeof account.id).toBe('string');
  expect(account.credentialsJson).toBeUndefined();
  expect(account.credentialsSet).toBe(true);
  expect(account.credentialsLastFour.api_token).toBe('1234');
  await expect(page.locator('[role="dialog"]:visible')).toHaveCount(0);
  const connection = page.waitForResponse(
    (r) =>
      new URL(r.url()).pathname ===
      `${accountsPath}/${account.id}/test-connection`,
  );
  await rowAction(page, account.id, 'dns-test-connection').click();
  expect(await status(connection)).toBe(200);
  await rowAction(page, account.id, 'dns-account-edit').click();
  await expect(
    page
      .locator('[role="dialog"]:visible')
      .getByRole('button', { name: /保\s*存|Save/ }),
  ).toBeVisible();
  await page.getByTestId('dns-remark').fill('FAKE metadata only');
  const updated = await save(page, `${accountsPath}/${account.id}`, 'PUT');
  expect(updated.request().postDataJSON().data.credentialsJson).toBeUndefined();
  await page.goto('/admin/#/cdn/dns/root-domains');
  await page.getByTestId('dns-root-create').click();
  await page.getByTestId('dns-domain').fill('missing.example.invalid');
  await page
    .locator('[role="dialog"]:visible')
    .getByTestId('dns-account')
    .and(page.locator('.ant-select'))
    .click();
  await page
    .locator('.ant-select-dropdown:visible')
    .getByText(`${accountName} (cloudflare)`, { exact: true })
    .click();
  // C-05：账号下找不到域名属于服务商拒绝（422），不再归为不可用。
  await save(page, rootsPath, 'POST', 422);
  await expect(page.getByTestId('dns-drawer-error')).toBeVisible();
  await page.getByTestId('dns-domain').fill('EXAMPLE.TEST.');
  const root: DNSRoot = await body(save(page, rootsPath));
  expect(root.domain).toBe(rootName);
  expect(root.zoneId).toBe(zoneId);
  expect(root.dnsAccountId).toBe(account.id);
  expect(
    await status(
      page.request.delete(`${accountsPath}/${account.id}`, {
        headers,
      }),
    ),
  ).toBe(409);
  // The trusted fixture producer enqueues desired state. The actual task process performs effects.
  const beforeSeed = await nativeState();
  expect(fixtureNativeRecords(beforeSeed)).toEqual([]);
  const initialEffects = fixtureNativeEffects(beforeSeed);
  await execute(
    'go',
    [
      '-C',
      'backend',
      'test',
      '-tags=integration,m402_review',
      '-count=1',
      '-run',
      '^TestM402SeedBrowserDesired$',
      './app/admin/service/internal/data',
    ],
    {
      cwd: runtime.repository,
      env: {
        ...process.env,
        CDN_M402_UI_DEPENDENCIES: runtime.dnsDependencies,
      },
      maxBuffer: 1024 * 1024,
    },
  );
  await expect
    .poll(
      async () => {
        const rows = await fixtureRecords(page, headers, root);
        return rows
          .filter((row) =>
            row.fqdn === uncertainName
              ? row.intentGeneration !== '0' &&
                row.intentGeneration === row.desiredGeneration &&
                row.intentOperation === 'UPSERT' &&
                row.providerRecordId === '' &&
                row.readbackGeneration === '0' &&
                ['DNS_CREATE_ID_UNCONFIRMED', 'DNS_UNCERTAIN_EFFECT'].includes(
                  row.lastError,
                )
              : isReadBack(row),
          )
          .map(({ fqdn }) => fqdn);
      },
      { timeout: 45_000 },
    )
    .toEqual(recordNames);
  const pendingRows = await fixtureRecords(page, headers, root);
  const pending = pendingRows.find((row) => row.fqdn === uncertainName);
  if (!pending) throw new Error('Missing M4-02 uncertain DNS intent');
  expect(pending.providerRecordId).toBe('');
  expect(pending.readbackGeneration).toBe('0');
  const beforeConfirm = fixtureNativeRecords(await nativeState());
  expect(beforeConfirm).toMatchObject(expectedNativeRecords);
  const native = beforeConfirm.find((record) => record.name === uncertainName);
  if (!native) throw new Error('Missing M4-02 uncertain native object');

  await page.goto('/admin/#/cdn/dns/records');
  await expect(page.getByTestId('dns-records-grid')).toBeVisible();
  await search(page, '完整记录名', uncertainName);
  await expect(gridRows(page)).toHaveCount(1);
  await rowAction(page, pending.id, 'dns-ownership-open').click();
  await page.getByTestId('dns-ownership-id').fill(native.id);
  await page.getByTestId('dns-ownership-preview').click();
  await expect(page.getByTestId('dns-ownership-object')).toContainText(
    '当前完整原生对象',
  );
  await page.getByTestId('dns-ownership-confirm').check();
  await expect(page.getByTestId('dns-ownership-confirm')).toBeChecked();
  const confirmPath = `${recordsPath}/${pending.id}/ownership/confirm`;
  const confirmed = page.waitForResponse(
    (r) =>
      new URL(r.url()).pathname === confirmPath &&
      r.request().method() === 'POST',
    { timeout: 20_000 },
  );
  await page
    .locator('[role="dialog"]:visible')
    .getByRole('button', { exact: true, name: '确认创建归属并恢复' })
    .click();
  const confirmation = await confirmed;
  expect(confirmation.status()).toBe(200);
  await expect(page.locator('[role="dialog"]:visible')).toHaveCount(0);
  await expect
    .poll(
      async () => {
        const rows = await fixtureRecords(page, headers, root);
        return rows.filter((row) => isReadBack(row)).map(({ fqdn }) => fqdn);
      },
      { timeout: 90_000 },
    )
    .toEqual(recordNames);
  const final = await fixtureRecords(page, headers, root);
  const beforeReplay = await nativeState();
  expectExactReadback(final, beforeReplay);
  expect(fixtureNativeRecords(beforeReplay)).toEqual(beforeConfirm);
  expect(fixtureNativeEffects(beforeReplay)).toEqual({
    creates: initialEffects.creates + expectedNativeRecords.length,
    deletes: initialEffects.deletes,
    updates: initialEffects.updates,
  });
  expect(
    await status(
      page.request.post(confirmPath, {
        data: confirmation.request().postDataJSON(),
        headers,
      }),
    ),
  ).toBe(409);
  const afterReplay = await nativeState();
  expect(fixtureNativeRecords(afterReplay)).toEqual(beforeConfirm);
  expect(fixtureNativeEffects(afterReplay)).toEqual(
    fixtureNativeEffects(beforeReplay),
  );
  expect(await fixtureRecords(page, headers, root)).toEqual(final);
  expect(
    await status(page.request.delete(`${rootsPath}/${root.id}`, { headers })),
  ).toBe(409);
  await expect(gridRows(page)).toHaveCount(1);
  expect(errors).toEqual([]);
  await page.screenshot({
    fullPage: true,
    path: testInfo.outputPath('dns-readback.png'),
  });
});

// In the default gate the workflow above produces this run's original state.
// The legacy review also runs this read-only pass against its retained fixture.
test('M4-02 retained UI reuse keeps all original readback generations and native effects', async ({
  page,
}, testInfo) => {
  const session = await login(page, 'admin', 'admin');
  const headers = { Authorization: `Bearer ${session.access_token}` };
  const account = await fixtureAccount(page, headers);
  const roots = await listDNS<DNSRoot>(page, rootsPath, headers, {
    dns_account_id: account.id,
    domain: rootName,
  });
  expect(roots).toHaveLength(1);
  const [root] = roots;
  if (!root) throw new Error('Missing M4-02 DNS root');
  expect(root.dnsAccountId).toBe(account.id);
  expect(root.domain).toBe(rootName);
  expect(root.zoneId).toBe(zoneId);
  const rows = await fixtureRecords(page, headers, root);
  const before = await nativeState();
  expectExactReadback(rows, before);
  const effects = fixtureNativeEffects(before);
  expect(effects).toEqual({
    creates: expectedNativeRecords.length,
    deletes: 0,
    updates: 0,
  });
  const recovered = rows.find((row) => row.fqdn === uncertainName);
  if (!recovered) throw new Error('Missing M4-02 recovered DNS record');

  await page.goto('/admin/#/cdn/dns/records');
  await expect(page.getByTestId('dns-records-grid')).toBeVisible();
  await search(page, '完整记录名', uncertainName);
  await expect(gridRows(page)).toHaveCount(1);
  const row = gridRows(page).and(page.locator(`[rowid="${recovered.id}"]`));
  await expect(row).toContainText('已回读确认');
  await expect(row).toContainText(/成功|Succeeded/);
  await expect(rowAction(page, recovered.id, 'dns-ownership-open')).toHaveCount(
    0,
  );
  await page
    .locator('.vxe-table--main-wrapper .vxe-table--body-wrapper')
    .evaluate((element) => {
      element.scrollLeft = element.scrollWidth;
    });
  expect(await fixtureRecords(page, headers, root)).toEqual(rows);
  const after = await nativeState();
  expect(fixtureNativeRecords(after)).toEqual(fixtureNativeRecords(before));
  expect(fixtureNativeEffects(after)).toEqual(effects);
  await page.screenshot({
    fullPage: true,
    path: testInfo.outputPath('dns-readback.png'),
  });
});

test('M4-02 list loading, network failure retry and actual empty filtering', async ({
  page,
}) => {
  const session = await login(page, 'admin', 'admin');
  const headers = { Authorization: `Bearer ${session.access_token}` };
  const account = await fixtureAccount(page, headers);
  const accountRow = gridRows(page).and(
    page.locator(`[rowid="${account.id}"]`),
  );
  const path = `**${accountsPath}*`;
  await page.route(path, (route) => route.abort('failed'));
  await page.goto('/admin/#/cdn/dns/accounts');
  await expect(page.getByTestId('dns-account-error')).toBeVisible();
  await page.unroute(path);
  await page.getByTestId('dns-account-error').getByRole('button').click();
  await expect(accountRow).toContainText(accountName);
  await expect(page.getByTestId('dns-account-error')).toHaveCount(0);

  const missing = 'FAKE M402 no match';
  const empty = page.waitForResponse((response) => {
    const url = new URL(response.url());
    return (
      url.pathname === accountsPath &&
      url.searchParams.get('query') ===
        JSON.stringify({ name__contains: missing })
    );
  });
  await search(page, '名称', missing);
  const emptyResponse = await empty;
  expect(emptyResponse.status()).toBe(200);
  const emptyResult = await emptyResponse.json();
  expect(emptyResult.items ?? []).toEqual([]);
  await expect(gridRows(page)).toHaveCount(0);
  let release = () => {};
  const hold = new Promise<void>((resolve) => {
    release = resolve;
  });
  await page.route(
    path,
    async (route) => {
      await hold;
      await route.continue();
    },
    { times: 1 },
  );
  try {
    const requested = page.waitForRequest((request) => {
      const url = new URL(request.url());
      return (
        url.pathname === accountsPath &&
        url.searchParams.get('query') ===
          JSON.stringify({ name__contains: accountName })
      );
    });
    await search(page, '名称', accountName);
    await requested;
    await expect(
      page.locator(
        '.vxe-loading--custom-wrapper.is--visible, .vxe-table--loading.is--visible',
      ),
    ).toHaveCount(1);
  } finally {
    release();
  }
  await expect(gridRows(page)).toHaveCount(1);
  await expect(accountRow).toContainText(accountName);
});

test('M4-02 viewer can inspect but cannot mutate, user token cannot cross admin portal', async ({
  page,
}) => {
  for (const [username, portal, expectedStatus] of [
    ['m203-viewer', 'admin', 403],
    ['m203-finance', 'admin', 403],
    ['m201-customer', 'user', 401],
  ] as const) {
    await page.context().clearCookies();
    await page.goto('about:blank');
    await page.goto('/admin/');
    await page.evaluate(() => {
      localStorage.clear();
      sessionStorage.clear();
    });
    const session = await login(page, portal, username);
    const headers = { Authorization: `Bearer ${session.access_token}` };
    for (const path of [
      '/api/admin/v1/dns-accounts',
      '/api/admin/v1/root-domains',
      '/api/admin/v1/dns-records/1/ownership/confirm',
    ])
      expect(await status(page.request.post(path, { data: {}, headers }))).toBe(
        expectedStatus,
      );
    if (username === 'm203-viewer') {
      expect(
        await status(
          page.request.get('/api/admin/v1/dns-accounts', { headers }),
        ),
      ).toBe(200);
      await page.goto('/admin/#/cdn/dns/accounts');
      await expect(page.getByTestId('dns-account-grid')).toBeVisible();
      await expect(page.getByTestId('dns-account-create')).toHaveCount(0);
      await expect(page.getByTestId('dns-account-edit')).toHaveCount(0);
    }
  }
});
