import { expect, test } from '@playwright/test';

import { login, loginSession, readRuntime } from './helpers';

test('M0-03 R-AUTH-06 administrator logs in and synchronizes real APIs', async ({
  page,
}) => {
  await login(page);
  await page.goto('./#/permission/apis');
  await expect(page.locator('.vxe-grid')).toBeVisible();
  await expect(page.locator('.vxe-body--row').first()).toBeVisible();

  const synchronized = page.waitForResponse(
    (response) =>
      new URL(response.url()).pathname === '/api/admin/v1/apis/sync' &&
      response.request().method() === 'POST',
  );
  const reloaded = page.waitForResponse(
    (response) =>
      new URL(response.url()).pathname === '/api/admin/v1/apis' &&
      response.request().method() === 'GET',
  );
  await page.getByRole('button', { exact: true, name: '同步API' }).click();
  await page
    .locator('.ant-popover')
    .getByRole('button', { name: /^确\s*定$/ })
    .click();
  const syncResponse = await synchronized;
  const listResponse = await reloaded;
  expect(syncResponse.status()).toBe(200);
  expect(listResponse.status()).toBe(200);
  await expect(page.getByText('同步成功', { exact: true })).toBeVisible();
  await expect(page.locator('.vxe-body--row').first()).toBeVisible();
});

test('M0-03 R-AUTH-06 anonymous APIs deny access and portal diagnostics are absent', async ({
  request,
}) => {
  const runtime = await readRuntime();
  for (const path of ['/api/admin/v1/users', '/api/admin/v1/apis']) {
    const response = await request.get(new URL(path, runtime.apiURL).href);
    expect([401, 403]).toContain(response.status());
  }
  const sync = await request.post(
    new URL('/api/admin/v1/apis/sync', runtime.apiURL).href,
    { data: {} },
  );
  expect([401, 403]).toContain(sync.status());

  for (const endpoint of [runtime.apiURL, runtime.licenseURL]) {
    for (const path of [
      '/docs',
      '/openapi.yaml',
      '/q/swagger-ui/',
      '/debug/pprof/',
      '/debug/pprof/goroutine',
    ]) {
      const url = new URL(path, endpoint);
      // M1-04: only the isolated license listener uses a temporary test certificate.
      const response = await request.get(url.href, {
        ignoreHTTPSErrors: endpoint === runtime.licenseURL,
      });
      expect(response.status()).toBe(404);
    }
  }
});

test('M0-03 U-005 SSE requires a header token and the administrators own stream', async ({
  page,
}) => {
  const runtime = await readRuntime();
  const session = await loginSession(page);
  const endpoint = new URL(runtime.sseURL);
  endpoint.searchParams.set('stream', String(session.userId));

  // Node fetch avoids CORS hiding a rejected response and Playwright request
  // logging of a credential-bearing URL. Only the response status is retained.
  for (const queryKey of ['token', 'access_token']) {
    const url = new URL(endpoint);
    url.searchParams.set(queryKey, session.token);
    const response = await fetch(url, { signal: AbortSignal.timeout(8000) });
    expect([401, 403]).toContain(response.status);
    await response.body?.cancel();
  }
  const anotherStream = new URL(endpoint);
  anotherStream.searchParams.set('stream', String(session.userId + 1));
  const rejected = await fetch(anotherStream, {
    headers: { Authorization: `Bearer ${session.token}` },
    signal: AbortSignal.timeout(8000),
  });
  expect(rejected.status).toBe(403);
  await rejected.body?.cancel();

  // A real browser exercises the header preflight and receives the stream.
  // Abort immediately after the headers, rather than waiting for an endless body.
  const stream = await page.evaluate(
    async ({ token, url }) => {
      const controller = new AbortController();
      const timeout = setTimeout(() => controller.abort(), 8000);
      try {
        const response = await fetch(url, {
          headers: { Authorization: `Bearer ${token}` },
          signal: controller.signal,
        });
        return {
          contentType: response.headers.get('content-type'),
          status: response.status,
        };
      } finally {
        clearTimeout(timeout);
        controller.abort();
      }
    },
    { token: session.token, url: endpoint.href },
  );
  expect(stream.status).toBe(200);
  expect(stream.contentType).toContain('text/event-stream');
});
