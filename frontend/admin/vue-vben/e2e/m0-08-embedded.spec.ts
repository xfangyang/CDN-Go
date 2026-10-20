import { readdir } from 'node:fs/promises';
import { createConnection } from 'node:net';

import { expect, test } from '@playwright/test';

import { readRuntime } from './helpers';
import { login } from './m2-helpers';

test('M0-08 copied embedded binaries serve without external frontend files and task ports stay closed', async () => {
  const runtime = await readRuntime();
  const files = await readdir(runtime.binaryDirectory);
  expect(files).toHaveLength(2);
  expect(files).toEqual(expect.arrayContaining(['cdn-license', 'cdn-master']));
  // Both workers remain supervised by the fixture for the full browser run.
  // The former standalone SSE address must also remain unused.
  for (const port of [7789, 7791, 7792, 7793]) {
    expect(await portIsListening(port), `unexpected listener on ${port}`).toBe(
      false,
    );
  }
});

test('M0-08 each embedded portal serves its real scripts and styles with correct MIME types', async ({
  page,
  request,
}) => {
  const runtime = await readRuntime();
  for (const endpoint of [
    new URL('/admin/', runtime.apiURL).href,
    new URL('/', runtime.apiURL).href,
    runtime.licenseURL,
  ]) {
    const response = await page.goto(endpoint);
    expect(response?.status()).toBe(200);
    expect(response?.headers()['content-type']).toContain('text/html');
    await expect(page.locator('link[rel="stylesheet"]').first()).toBeAttached();
    const resources = await page
      .locator('script[src],link[rel="stylesheet"]')
      .evaluateAll((elements) =>
        elements.map((element) => ({
          path:
            element.getAttribute('src') || element.getAttribute('href') || '',
          script: element.tagName === 'SCRIPT',
        })),
      );
    expect(resources.some(({ script }) => script)).toBe(true);
    expect(resources.some(({ script }) => !script)).toBe(true);
    for (const resource of resources) {
      const url = new URL(resource.path, endpoint);
      expect(url.origin).toBe(new URL(endpoint).origin);
      if (new URL(endpoint).pathname === '/admin/') {
        expect(url.pathname).toMatch(/^\/admin\//);
      } else {
        expect(url.pathname).not.toMatch(/^\/admin\//);
      }
      const asset = await request.get(url.href);
      expect(asset.status()).toBe(200);
      const contentType = asset.headers()['content-type'];
      expect(contentType).toMatch(
        resource.script ? /(?:java|ecma)script/ : /text\/css/,
      );
      const head = await request.head(url.href);
      expect(head.status()).toBe(200);
      expect(head.headers()['content-type']).toBe(contentType);
    }
  }
});

test('M0-08 production user and license deep links render without invoking test adapters', async ({
  page,
}) => {
  const runtime = await readRuntime();
  for (const endpoint of [runtime.apiURL, runtime.licenseURL]) {
    const unexpected: string[] = [];
    const capture = (request: { url: () => string }) => {
      const path = new URL(request.url()).pathname;
      if (path.startsWith('/__test__/') || path.startsWith('/api/admin/')) {
        unexpected.push(path);
      }
    };
    page.on('request', capture);
    try {
      await page.goto(new URL('/about', endpoint).href);
      await expect(page.getByTestId('portal-about')).toBeVisible();
      await page.reload();
      await expect(page.getByTestId('portal-about')).toBeVisible();
      await (endpoint === runtime.licenseURL
        ? page.getByTestId('nav-home').click()
        : page.goto(new URL('/', endpoint).href));
      if (endpoint === runtime.licenseURL) {
        await expect(page.getByTestId('portal-success')).toContainText(
          'TEST ONLY License Store',
        );
        await expect(page.getByTestId('store-catalog')).toContainText(
          'TEST ONLY store package',
        );
      } else {
        // M2-07 root is a real authenticated overview. Preserve the anonymous boundary,
        // then verify the embedded bundle against the actual isolated user API.
        await expect(page.getByTestId('user-login')).toBeVisible();
        await login(page, 'user', 'm207-overview-a');
        await page.getByTestId('nav-home').click();
        await expect(page.getByTestId('portal-success')).toContainText(
          'm207-overview-a',
        );
        await expect(page.getByTestId('portal-empty')).toHaveCount(0);
      }
      await expect(page.getByTestId('portal-loading')).toHaveCount(0);
      expect(unexpected).toEqual([]);
    } finally {
      page.off('request', capture);
    }
  }
});

test('M0-08 SPA fallback preserves API errors, missing assets and portal boundaries', async ({
  request,
}) => {
  const runtime = await readRuntime();
  for (const endpoint of [runtime.apiURL, runtime.licenseURL]) {
    for (const path of [
      '/api/m0-08-missing',
      '/api/admin/v1/m0-08-missing',
      '/docs',
      '/debug/pprof/',
    ]) {
      const response = await request.get(new URL(path, endpoint).href, {
        headers: { Accept: 'text/html' },
      });
      expect(response.status()).toBe(404);
      expect(response.headers()['content-type']).toContain('application/json');
      expect((await response.json()) as { code?: number }).toMatchObject({
        code: 404,
      });
    }
    for (const path of ['/assets/m0-08-missing.js', '/m0-08-missing.css']) {
      const response = await request.get(new URL(path, endpoint).href, {
        headers: { Accept: 'text/html' },
      });
      expect(response.status()).toBe(404);
      expect(response.headers()['content-type']).not.toContain('text/html');
    }
  }
  const adminDeepLink = await request.get(
    new URL('/admin/auth/login', runtime.apiURL).href,
    {
      headers: { Accept: 'text/html' },
    },
  );
  expect(adminDeepLink.status()).toBe(200);
  expect(adminDeepLink.headers()['content-type']).toContain('text/html');
  expect(await adminDeepLink.text()).toContain('/admin/');
  for (const path of [
    '/admin/assets/m0-08-missing.js',
    '/admin/api/m0-08-missing',
  ]) {
    const response = await request.get(new URL(path, runtime.apiURL).href, {
      headers: { Accept: 'text/html' },
    });
    expect(response.status()).toBe(404);
    expect(response.headers()['content-type']).not.toContain('text/html');
  }
});

function portIsListening(port: number): Promise<boolean> {
  return new Promise((resolve, reject) => {
    const socket = createConnection({ host: '127.0.0.1', port });
    socket.once('connect', () => {
      socket.destroy();
      resolve(true);
    });
    socket.once('error', (error: NodeJS.ErrnoException) => {
      socket.destroy();
      if (error.code === 'ECONNREFUSED') resolve(false);
      else reject(error);
    });
    socket.setTimeout(2000, () => {
      socket.destroy();
      reject(new Error(`Timed out checking local port ${port}`));
    });
  });
}
