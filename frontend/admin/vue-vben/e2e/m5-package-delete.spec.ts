import type { Locator, Page, Response } from '@playwright/test';

import { execFile } from 'node:child_process';
import { mkdir, readFile } from 'node:fs/promises';
import { dirname } from 'node:path';
import process from 'node:process';
import { promisify } from 'node:util';

import { expect } from '@playwright/test';

import {
  loginDNS,
  readBrowserDependency,
  dnsTest as test,
} from './browser-dependencies';

const execute = promisify(execFile);
const packagesPath = '/api/admin/v1/user-packages';
const soldPage = '/admin/#/cdn/user-packages';
const packageOnly = 'USER_PACKAGE_DELETE_MODE_PACKAGE_ONLY';
const withResources = 'USER_PACKAGE_DELETE_MODE_WITH_RESOURCES';
const dnsReady = 'USER_PACKAGE_DNS_STATUS_READY';
const dnsRemoved = 'USER_PACKAGE_DNS_STATUS_REMOVED';
type FixturePackage = { cname: string; id: string; name: string };
type DeleteFixture = {
  cascade: FixturePackage;
  empty: FixturePackage;
  kept: FixturePackage;
  line: { ip: string; name: string };
};
type Preview = {
  confirmation: string;
  mode: typeof packageOnly | typeof withResources;
  resources?: unknown[];
  revision: string;
};
type Sold = {
  package: { dnsStatus: string; status: string };
  revision: string;
};
type DNSRecord = { content: string; name: string; type: string };

async function seedFixture(
  path: string,
  dnsDependencies: string,
  repository: string,
) {
  await mkdir(dirname(path), { mode: 0o700, recursive: true });
  try {
    await execute(
      'go',
      [
        '-C',
        'backend',
        'test',
        '-tags=integration,m402_review',
        '-count=1',
        '-run',
        '^TestM510SeedBrowserPackageDelete$',
        './app/admin/service/internal/data',
      ],
      {
        cwd: repository,
        env: {
          ...process.env,
          CDN_M402_UI_DEPENDENCIES: dnsDependencies,
          CDN_M510_DELETE_FIXTURE_JSON: path,
        },
        maxBuffer: 1024 * 1024,
      },
    );
  } catch (error_) {
    const error = error_ as { code?: number | string };
    throw new Error(
      `Isolated package deletion fixture failed (${error.code ?? 'unknown status'})`,
    );
  }
  return JSON.parse(await readFile(path, 'utf8')) as DeleteFixture;
}

async function showPackages(page: Page) {
  await page.route(
    (url) => url.pathname === packagesPath,
    (route) => {
      const url = new URL(route.request().url());
      url.searchParams.set(
        'query',
        JSON.stringify({ name__contains: 'FAKE M510 ' }),
      );
      return route.continue({ url: url.toString() });
    },
  );
  await page.goto(soldPage);
}

function soldRow(page: Page, id: string) {
  return page.locator(`.vxe-table--main-wrapper tr[rowid="${id}"]:visible`);
}

async function openDeletion(page: Page, id: string) {
  await expect(soldRow(page, id)).toBeVisible();
  await page
    .locator(
      `tr[rowid="${id}"] [data-testid="sold-package-delete-open"]:visible`,
    )
    .click();
  const dialog = page.getByRole('dialog', { name: '删除已售套餐' });
  await expect(dialog).toBeVisible();
  return dialog;
}

function waitForPost(page: Page, path: string) {
  return page.waitForResponse(
    (response) =>
      new URL(response.url()).pathname === path &&
      response.request().method() === 'POST',
  );
}

async function readSold(
  page: Page,
  headers: Record<string, string>,
  id: string,
): Promise<Sold> {
  const response = await page.request.get(`${packagesPath}/${id}`, { headers });
  expect(response.status()).toBe(200);
  return response.json();
}

async function waitForPackageDNS(
  page: Page,
  headers: Record<string, string>,
  packages: FixturePackage[],
  statuses: string[],
) {
  await expect
    .poll(
      async () => {
        const records = await Promise.all(
          packages.map(({ id }) => readSold(page, headers, id)),
        );
        return records.map((record) => record.package.dnsStatus);
      },
      { timeout: 50_000 },
    )
    .toEqual(statuses);
}

async function verifiedPreview(
  response: Response,
  fixture: FixturePackage,
  mode: Preview['mode'],
): Promise<Preview> {
  expect(response.status()).toBe(200);
  expect(response.request().postDataJSON()).toMatchObject({ mode });
  const preview = await response.json();
  expect(preview).toMatchObject({
    allowed: true,
    cname: fixture.cname,
    id: fixture.id,
    mode,
    name: fixture.name,
  });
  expect(Boolean(preview.confirmation)).toBe(true);
  expect(preview.resources ?? []).toEqual([]);
  return preview;
}

async function reviewDeletion(
  page: Page,
  dialog: Locator,
  name: string,
  mode: Preview['mode'],
) {
  await dialog.getByTestId('sold-package-delete-continue').click();
  const confirmation = page.locator('.ant-popover:visible').filter({
    hasText: name,
  });
  await expect(confirmation).toContainText(
    mode === packageOnly ? '确认仅删除套餐' : '预览列出的网站和转发',
  );
  return confirmation;
}

async function submitDeletion(
  page: Page,
  confirmation: Locator,
  id: string,
  preview: Preview,
) {
  const response = waitForPost(page, `${packagesPath}/${id}/delete`);
  await confirmation
    .getByRole('button', { exact: true, name: '确认删除' })
    .click();
  const submitted = await response;
  const body = submitted.request().postDataJSON();
  expect(body.mode).toBe(preview.mode);
  expect(body.revision).toBe(preview.revision);
  expect(body.confirmation === preview.confirmation).toBe(true);
  return submitted;
}

async function expectDeleted(
  page: Page,
  dialog: Locator,
  response: Response,
  { id, name }: FixturePackage,
) {
  expect(response.status()).toBe(200);
  const result = await response.json();
  expect(result.package).toMatchObject({
    id,
    status: 'USER_PACKAGE_STATUS_DELETED',
  });
  expect(['USER_PACKAGE_DNS_STATUS_CLEANUP_PENDING', dnsRemoved]).toContain(
    result.package.dnsStatus,
  );
  await expect(
    page.getByText(`已删除套餐“${name}”。`, { exact: true }),
  ).toBeVisible();
  await expect(dialog).toBeHidden();
  await expect(soldRow(page, id)).toContainText('已删除');
  await expect(
    page.locator(`tr[rowid="${id}"] [data-testid="sold-package-delete-open"]`),
  ).toHaveCount(0);
}

function fixtureRecords(fixture: DeleteFixture, packages: FixturePackage[]) {
  return [
    { content: fixture.line.ip, name: fixture.line.name, type: 'A' },
    ...packages.map(({ cname }) => ({
      content: fixture.line.name,
      name: cname,
      type: 'CNAME',
    })),
  ].sort((left, right) => left.name.localeCompare(right.name));
}

async function nativeRecords(path: string, names: Set<string>) {
  const raw = await readFile(path, 'utf8');
  try {
    const { records } = JSON.parse(raw) as {
      records: Record<string, DNSRecord>;
    };
    return Object.values(records)
      .filter(({ name }) => names.has(name))
      .map(({ content, name, type }) => ({ content, name, type }))
      .sort((left, right) => left.name.localeCompare(right.name));
  } catch (error) {
    // The isolated provider updates its state file in place during DNS writes.
    if (error instanceof SyntaxError) return undefined;
    throw error;
  }
}

// M5-10 / R-PKG-13 and R-DNS-05/07. Real BFF, PG, task worker and
// isolated provider protocol; only the preview loading/error path uses aborts.
test('M5-10 confirms both deletion methods and reads back isolated CNAME cleanup', async ({
  browser,
  page,
}, testInfo) => {
  test.setTimeout(240_000);
  const runtime = await readBrowserDependency('dns');
  const { dnsDependencies, nativeDNSFile, repository } = runtime;
  if (
    runtime.suite !== 'dns' ||
    !dnsDependencies ||
    !nativeDNSFile ||
    !repository
  ) {
    throw new Error('Missing current isolated DNS browser fixture');
  }
  const operator = await loginDNS(page, 'admin', 'admin');
  const headers = { Authorization: `Bearer ${operator.access_token}` };
  for (const operation of ['license-runtime/check', 'permissions/sync:perms']) {
    const result = await page.request.post(`/api/admin/v1/${operation}`, {
      data: {},
      headers,
    });
    expect(result.status()).toBe(200);
  }
  const fixture = await seedFixture(
    testInfo.outputPath('delete-fixture.json'),
    dnsDependencies,
    repository,
  );
  const { cascade, empty, kept } = fixture;
  const all = [empty, cascade, kept];
  expect(fixture.line).toEqual({
    ip: '192.0.2.101',
    name: 'm510-primary.example.co.uk',
  });
  for (const item of all) {
    expect(item.id).toMatch(/^[1-9]\d*$/);
    expect(item.name).toMatch(/^FAKE M510 /);
    expect(item.cname).toMatch(/\.example\.co\.uk$/);
  }
  const initialRecords = fixtureRecords(fixture, all);
  const names = new Set(initialRecords.map(({ name }) => name));
  await waitForPackageDNS(page, headers, all, [dnsReady, dnsReady, dnsReady]);
  await expect
    .poll(() => nativeRecords(nativeDNSFile, names), { timeout: 50_000 })
    .toEqual(initialRecords);

  const packagePath = `${packagesPath}/${empty.id}`;
  const previewPath = `${packagePath}/delete-preview`;
  const original = await readSold(page, headers, empty.id);
  const deletes: string[] = [];
  page.on('request', (request) => {
    const path = new URL(request.url()).pathname;
    if (
      request.method() === 'POST' &&
      path.startsWith(`${packagesPath}/`) &&
      path.endsWith('/delete')
    ) {
      deletes.push(path);
    }
  });
  await showPackages(page);
  const dialog = await openDeletion(page, empty.id);
  const only = dialog.getByTestId('sold-package-delete-only');
  const previewError = dialog.getByTestId('sold-package-delete-error');
  const matchesPreview = (url: URL) => url.pathname === previewPath;
  await page.route(matchesPreview, (route) => route.abort('failed'), {
    times: 1,
  });
  await only.click();
  await expect(previewError).toContainText('无法加载删除预览');

  let release = () => {};
  const hold = new Promise<void>((resolve) => {
    release = resolve;
  });
  await page.route(
    matchesPreview,
    async (route) => {
      await hold;
      await route.continue();
    },
    { times: 1 },
  );
  const onlyPreview = waitForPost(page, previewPath);
  try {
    await previewError.getByRole('button', { name: '重新预览' }).click();
    await expect(
      dialog.getByTestId('sold-package-delete-loading'),
    ).toBeVisible();
  } finally {
    release();
  }
  const onlyResult = await verifiedPreview(
    await onlyPreview,
    empty,
    packageOnly,
  );
  expect(onlyResult.revision).toBe(original.revision);
  const review = dialog.getByTestId('sold-package-delete-review');
  await expect(review).toContainText(empty.name);
  await expect(review).toContainText(empty.cname);
  await expect(review).toContainText('仅删除套餐');
  await expect(
    dialog.getByTestId('sold-package-delete-no-resources'),
  ).toBeVisible();

  const viewerContext = await browser.newContext({
    baseURL: runtime.masterTLSURL,
  });
  try {
    const viewer = await viewerContext.newPage();
    const session = await loginDNS(viewer, 'admin', 'm203-viewer');
    await showPackages(viewer);
    await expect(soldRow(viewer, empty.id)).toBeVisible();
    await expect(viewer.getByTestId('sold-package-delete-open')).toHaveCount(0);
    const viewerHeaders = { Authorization: `Bearer ${session.access_token}` };
    const deniedPreview = await viewer.request.post(previewPath, {
      data: { mode: packageOnly },
      headers: viewerHeaders,
    });
    expect(deniedPreview.status()).toBe(403);
    const deniedDelete = await viewer.request.post(`${packagePath}/delete`, {
      data: {
        confirmation: onlyResult.confirmation,
        mode: packageOnly,
        revision: onlyResult.revision,
      },
      headers: viewerHeaders,
    });
    expect(deniedDelete.status()).toBe(403);
  } finally {
    await viewerContext.close();
  }

  const cancel = await reviewDeletion(page, dialog, empty.name, packageOnly);
  expect(deletes).toEqual([]);
  await cancel.getByRole('button', { name: /^取\s*消$/ }).click();
  await expect(cancel).toBeHidden();
  expect(deletes).toEqual([]);
  expect(await readSold(page, headers, empty.id)).toMatchObject({
    package: { status: original.package.status },
    revision: original.revision,
  });
  const confirmOnly = await reviewDeletion(
    page,
    dialog,
    empty.name,
    packageOnly,
  );
  const deletedOnly = await submitDeletion(
    page,
    confirmOnly,
    empty.id,
    onlyResult,
  );
  await expectDeleted(page, dialog, deletedOnly, empty);

  const cascadePath = `${packagesPath}/${cascade.id}`;
  const cascadePreviewPath = `${cascadePath}/delete-preview`;
  const cascadeDialog = await openDeletion(page, cascade.id);
  const cascadePreview = waitForPost(page, cascadePreviewPath);
  await cascadeDialog.getByTestId('sold-package-delete-with-resources').click();
  const prior = await verifiedPreview(
    await cascadePreview,
    cascade,
    withResources,
  );
  const confirmStale = await reviewDeletion(
    page,
    cascadeDialog,
    cascade.name,
    withResources,
  );
  const changed = await page.request.post(`${cascadePath}/disable`, {
    data: { note: 'FAKE M510 revision race', revision: prior.revision },
    headers,
  });
  expect(changed.status()).toBe(200);
  const changedPackage: Sold = await changed.json();
  expect(changedPackage.revision).not.toBe(prior.revision);
  const stale = await submitDeletion(page, confirmStale, cascade.id, prior);
  expect(stale.status()).toBe(409);
  const staleBody = await stale.json();
  expect(staleBody.reason).toBe('PACKAGE_DELETE_PREVIEW_CHANGED');
  const staleAlert = cascadeDialog.getByTestId('sold-package-delete-error');
  await expect(staleAlert).toContainText('套餐或关联资源已变更');
  await expect(
    cascadeDialog.getByTestId('sold-package-delete-review'),
  ).toHaveCount(0);
  await expect(
    cascadeDialog.getByTestId('sold-package-delete-continue'),
  ).toHaveCount(0);
  const refreshed = waitForPost(page, cascadePreviewPath);
  await staleAlert.getByRole('button', { name: '重新预览' }).click();
  const current = await verifiedPreview(
    await refreshed,
    cascade,
    withResources,
  );
  expect(current.revision).toBe(changedPackage.revision);
  expect(current.confirmation !== prior.confirmation).toBe(true);
  expect(deletes).toEqual([`${packagePath}/delete`, `${cascadePath}/delete`]);

  const confirmCurrent = await reviewDeletion(
    page,
    cascadeDialog,
    cascade.name,
    withResources,
  );
  const deletedCascade = await submitDeletion(
    page,
    confirmCurrent,
    cascade.id,
    current,
  );
  await expectDeleted(page, cascadeDialog, deletedCascade, cascade);
  expect(deletes).toEqual([
    `${packagePath}/delete`,
    `${cascadePath}/delete`,
    `${cascadePath}/delete`,
  ]);

  await waitForPackageDNS(page, headers, all, [
    dnsRemoved,
    dnsRemoved,
    dnsReady,
  ]);
  await expect
    .poll(() => nativeRecords(nativeDNSFile, names), { timeout: 50_000 })
    .toEqual(fixtureRecords(fixture, [kept]));
  await page.reload();
  for (const item of [empty, cascade]) {
    await expect(soldRow(page, item.id)).toContainText('无已发布记录');
  }
  await expect(soldRow(page, kept.id)).toContainText('已确认');
});
