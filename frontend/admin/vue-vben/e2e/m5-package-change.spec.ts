import type { Locator, Page } from '@playwright/test';

import { execFile } from 'node:child_process';
import { createHash } from 'node:crypto';
import { mkdir, readFile, writeFile } from 'node:fs/promises';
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
const adminPackages = '/api/admin/v1/user-packages';
const userPackages = '/api/user/v1/user-packages';
const zero = /^0(?:\.0+)?$/;
type Subject = {
  cname: string;
  id: string;
  name: string;
  owner: string;
  sourcePlanId: string;
  targetName: string;
  targetPlanId: string;
};
type Fixture = { admin: Subject; user: Subject };
type Headers = Record<string, string>;
type Result = {
  change: { fromPlanId: string; status: string; toPlanId: string };
  orderId: string;
  term: { amount: string; id: string; source: string };
};

async function seed(repository: string, dependencies: string, output: string) {
  await mkdir(dirname(output), { mode: 0o700, recursive: true });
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
        '^TestM511SeedBrowserPackageChange$',
        './app/admin/service/internal/data',
      ],
      {
        cwd: repository,
        env: {
          ...process.env,
          CDN_M402_UI_DEPENDENCIES: dependencies,
          CDN_M511_UI_MANIFEST: output,
        },
        maxBuffer: 1024 * 1024,
      },
    );
  } catch (error_) {
    const error = error_ as { code?: number | string };
    throw new Error(
      `Isolated M5-11 seed failed (${error.code ?? 'unknown status'})`,
    );
  }
  return JSON.parse(await readFile(output, 'utf8')) as Fixture;
}

function posted(page: Page, path: string) {
  return page.waitForResponse(
    (response) =>
      response.request().method() === 'POST' &&
      new URL(response.url()).pathname === path,
  );
}

async function read(page: Page, path: string, headers: Headers) {
  const response = await page.request.get(path, { headers });
  expect(response.status()).toBe(200);
  return response.json();
}

function trackAuthorization(
  page: Page,
  origin: string,
  portal: 'admin' | 'user',
  initial?: string,
) {
  const headers = { Authorization: `Bearer ${initial}` };
  page.on('request', (request) => {
    const url = new URL(request.url());
    const authorization = request.headers().authorization;
    if (
      url.origin === origin &&
      url.pathname.startsWith(`/api/${portal}/v1/`) &&
      authorization
    ) {
      headers.Authorization = authorization;
    }
  });
  return headers;
}

function bodyDigest(body: null | string) {
  return createHash('sha256')
    .update(body ?? '')
    .digest('hex');
}

async function openChange(
  drawer: Locator,
  portal: 'admin' | 'user',
  subject: Subject,
) {
  await drawer.getByTestId(`${portal}-package-change-open`).click();
  const targets = drawer.getByTestId(`${portal}-package-change-targets`);
  const target = targets.getByTestId(
    `${portal}-package-change-quote-${subject.targetPlanId}`,
  );
  const next = targets.locator(
    '.ant-pagination-next:not(.ant-pagination-disabled) button',
  );
  await expect(targets).toBeVisible();
  let current = 1;
  while (!(await target.isVisible()) && (await next.isVisible())) {
    await next.click();
    current++;
    await expect(targets.locator('.ant-pagination-item-active')).toHaveText(
      String(current),
    );
  }
  await expect(targets).toContainText(subject.targetName);
}

async function verifyHistory(
  page: Page,
  path: string,
  headers: Headers,
  subject: Subject,
  result: Result,
) {
  expect(result.orderId).toMatch(/^[1-9]\d*$/);
  expect(result.term).toMatchObject({
    source: 'USER_PACKAGE_TERM_SOURCE_CHANGE',
  });
  expect(result.term.amount).toMatch(zero);
  expect(result.change).toMatchObject({
    fromPlanId: subject.sourcePlanId,
    status: 'COMPLETED',
    toPlanId: subject.targetPlanId,
  });
  const { items: terms } = await read(page, `${path}/terms`, headers);
  expect(terms).toHaveLength(2);
  expect(terms).toEqual(
    expect.arrayContaining([
      expect.objectContaining({
        closedAt: expect.any(String),
        source: 'USER_PACKAGE_TERM_SOURCE_ADMIN',
      }),
      expect.objectContaining({
        id: result.term.id,
        orderId: result.orderId,
        source: 'USER_PACKAGE_TERM_SOURCE_CHANGE',
      }),
    ]),
  );
  const { items: changes } = await read(page, `${path}/changes`, headers);
  expect(changes).toHaveLength(1);
  expect(changes[0]).toMatchObject({
    fromPlanId: subject.sourcePlanId,
    orderId: result.orderId,
    toPlanId: subject.targetPlanId,
  });
}

// R-PKG-15 through R-PKG-19 and U-084. Both mutations use the real BFF and
// assigned terms. Interception only simulates losing an already committed reply.
test('M5-11 reviews stale quotes, replays an uncertain change, and records an admin waiver', async ({
  browser,
  page,
}, testInfo) => {
  test.setTimeout(240_000);
  const runtime = await readBrowserDependency('dns');
  if (
    runtime.suite !== 'dns' ||
    !runtime.repository ||
    !runtime.dnsDependencies
  ) {
    throw new Error('Missing current isolated M5-11 runtime');
  }
  const adminSession = await loginDNS(page, 'admin', 'admin');
  const origin = new URL(runtime.masterTLSURL).origin;
  const adminHeaders = trackAuthorization(
    page,
    origin,
    'admin',
    adminSession.access_token,
  );
  for (const path of ['license-runtime/check', 'permissions/sync:perms']) {
    const response = await page.request.post(`/api/admin/v1/${path}`, {
      data: {},
      headers: adminHeaders,
    });
    expect(response.status()).toBe(200);
  }
  const fixture = await seed(
    runtime.repository,
    runtime.dnsDependencies,
    testInfo.outputPath('package-change-fixture.json'),
  );
  for (const subject of [fixture.user, fixture.admin]) {
    expect(subject.id).toMatch(/^[1-9]\d*$/);
    expect(subject.name).toMatch(/^FAKE M511 /);
    expect(subject.targetPlanId).toMatch(/^[1-9]\d*$/);
  }

  const customer = await browser.newContext({ baseURL: runtime.masterTLSURL });
  try {
    const client = await customer.newPage();
    const userSession = await loginDNS(client, 'user', 'm207-overview-a');
    const headers = trackAuthorization(
      client,
      origin,
      'user',
      userSession.access_token,
    );
    const subject = fixture.user;
    const path = `${userPackages}/${subject.id}`;
    await client.goto('/packages/mine');
    const detail = client.getByTestId(`user-package-open-${subject.id}`);
    await detail.click();
    const drawer = client.getByRole('dialog');
    await expect(drawer.getByTestId('user-package-change-terms')).toContainText(
      '管理员分配或续期',
    );
    await openChange(drawer, 'user', subject);
    await expect(
      drawer.getByRole('checkbox', { name: '免收差价' }),
    ).toHaveCount(0);
    const quoteResponse = posted(client, `${path}/change-quote`);
    await drawer
      .getByTestId(`user-package-change-quote-${subject.targetPlanId}`)
      .click();
    const quote = await quoteResponse;
    expect(quote.status()).toBe(200);
    const quoted = await quote.json();
    expect(quoted.chargedAmount).toMatch(zero);
    expect(quoted.refundedAmount).toMatch(zero);
    await expect(drawer.getByTestId('user-package-change-quote')).toContainText(
      subject.targetName,
    );

    const rename = await client.request.post(`${path}/rename`, {
      data: { name: 'FAKE M511 revision changed' },
      headers,
    });
    expect(rename.status()).toBe(200);
    const staleRequest = posted(client, `${path}/change`);
    await drawer.getByTestId('user-package-change-confirm').click();
    const stale = await staleRequest;
    expect(stale.status()).toBe(409);
    const { metadata, reason } = await stale.json();
    expect(reason).toBe('PACKAGE_CHANGE_QUOTE_CHANGED');
    const replacement = JSON.parse(metadata.quote);
    expect(replacement.revision).not.toBe(quoted.revision);
    await expect(
      drawer.getByTestId('user-package-change-updated'),
    ).toBeVisible();
    expect(await read(client, path, headers)).toMatchObject({
      cnameFqdn: subject.cname,
      planId: subject.sourcePlanId,
    });

    let firstKey = '';
    let firstDigest = '';
    let committedOrder = '';
    let committedStatus = 0;
    await client.route(
      (url) => url.pathname === `${path}/change`,
      async (route) => {
        firstKey = route.request().headers()['idempotency-key'] ?? '';
        firstDigest = bodyDigest(route.request().postData());
        const committed = await route.fetch();
        committedStatus = committed.status();
        if (committed.ok()) {
          const result: Result = await committed.json();
          committedOrder = result.orderId;
        }
        await route.abort('failed');
      },
      { times: 1 },
    );
    await drawer.getByTestId('user-package-change-confirm').click();
    await expect(
      drawer.getByTestId('user-package-change-pending'),
    ).toBeVisible();
    expect(committedStatus).toBe(200);
    expect(Boolean(firstKey)).toBe(true);
    expect(committedOrder).toMatch(/^[1-9]\d*$/);

    await client.keyboard.press('Escape');
    await expect(drawer).toBeHidden();
    await detail.click();
    await drawer.getByTestId('user-package-change-open').click();
    await expect(
      drawer.getByTestId('user-package-change-pending'),
    ).toBeVisible();
    const retry = posted(client, `${path}/change`);
    await drawer.getByTestId('user-package-change-confirm').click();
    const replay = await retry;
    expect(replay.status()).toBe(200);
    expect(
      (await replay.request().headerValue('idempotency-key')) === firstKey,
    ).toBe(true);
    expect(bodyDigest(replay.request().postData()) === firstDigest).toBe(true);
    const result: Result = await replay.json();
    expect(result.orderId).toBe(committedOrder);
    await expect(
      drawer.getByTestId('user-package-change-success'),
    ).toBeVisible();
    await expect(
      drawer.getByTestId('user-package-change-changes'),
    ).toContainText('已完成');
    await verifyHistory(client, path, headers, subject, result);
    expect(await read(client, path, headers)).toMatchObject({
      cnameFqdn: subject.cname,
      planId: subject.targetPlanId,
    });
    await writeFile(
      testInfo.outputPath('user-change-result.json'),
      JSON.stringify(result),
      { mode: 0o600 },
    );
  } finally {
    await customer.close();
  }

  const subject = fixture.admin;
  const path = `${adminPackages}/${subject.id}`;
  await page.route(
    (url) => url.pathname === adminPackages,
    (route) => {
      const url = new URL(route.request().url());
      url.searchParams.set(
        'query',
        JSON.stringify({ name__contains: 'FAKE M511 ' }),
      );
      return route.continue({ url: url.toString() });
    },
  );
  await page.goto('/admin/#/cdn/user-packages');
  await page
    .locator(
      `tr[rowid="${subject.id}"] [data-testid="sold-package-detail"]:visible`,
    )
    .click();
  const drawer = page.getByRole('dialog');
  await expect(drawer.getByTestId('admin-package-change-terms')).toContainText(
    '管理员分配或续期',
  );
  await openChange(drawer, 'admin', subject);
  const waive = drawer.getByRole('checkbox', { name: '免收差价' });
  await expect(waive).toBeVisible();
  await waive.check();
  const quoteResponse = posted(page, `${path}/change-quote`);
  await drawer
    .getByTestId(`admin-package-change-quote-${subject.targetPlanId}`)
    .click();
  const quote = await quoteResponse;
  expect(quote.status()).toBe(200);
  const quoted = await quote.json();
  expect(quoted.waive).toBe(true);
  expect(quoted.difference).toMatch(/^[1-9]\d*(?:\.\d+)?$/);
  expect(quoted.chargedAmount).toMatch(zero);
  const review = drawer.getByTestId('admin-package-change-quote');
  await expect(review).toContainText('免收差价');
  await expect(review).toContainText(subject.targetName);
  const before = await read(page, path, adminHeaders);
  expect(before.package.planId).toBe(subject.sourcePlanId);
  const commit = posted(page, `${path}/change`);
  await drawer.getByTestId('admin-package-change-confirm').click();
  const response = await commit;
  expect(response.status()).toBe(200);
  expect(response.request().postDataJSON().waive).toBe(true);
  const result: Result = await response.json();
  await expect(
    drawer.getByTestId('admin-package-change-changes'),
  ).toContainText('已免收差价');
  await verifyHistory(page, path, adminHeaders, subject, result);
  expect(await read(page, path, adminHeaders)).toMatchObject({
    package: { cnameFqdn: subject.cname, planId: subject.targetPlanId },
  });
  await writeFile(
    testInfo.outputPath('admin-change-result.json'),
    JSON.stringify(result),
    { mode: 0o600 },
  );
});
