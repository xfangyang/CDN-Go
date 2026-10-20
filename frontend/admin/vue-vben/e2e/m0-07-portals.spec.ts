import { readdir, readFile } from 'node:fs/promises';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';

import { expect, test } from '@playwright/test';

import { controlledUserPortal } from './portal-fixture';

function fixturePath(project: string) {
  // M1-08 / M2-07: both portals use generated API contracts.
  return project === 'license'
    ? '**/license/store/v1/catalog/site'
    : '**/api/user/v1/overview';
}

test('M0-07 portal loading and empty states use controlled responses', async ({
  page,
}, testInfo) => {
  if (testInfo.project.name === 'user') await controlledUserPortal(page);
  let releaseResponse: () => void = () => {};
  const waiting = new Promise<void>((resolve) => {
    releaseResponse = resolve;
  });
  await page.route(fixturePath(testInfo.project.name), async (route) => {
    await waiting;
    await route.fulfill({ json: null });
  });
  try {
    await page.goto('./');
    await expect(page.getByTestId('portal-loading')).toBeVisible();
  } finally {
    releaseResponse();
  }
  await expect(page.getByTestId('portal-empty')).toBeVisible();
  await expect(page.getByTestId('portal-loading')).toHaveCount(0);
});

test('M0-07 portal error retries successfully and navigation works', async ({
  page,
}, testInfo) => {
  const user =
    testInfo.project.name === 'user' ? await controlledUserPortal(page) : null;
  let attempts = 0;
  await page.route(fixturePath(testInfo.project.name), (route) => {
    attempts += 1;
    return route.fulfill(
      attempts === 1
        ? {
            json: { message: 'M0-07 test-only unavailable state' },
            status: 500,
          }
        : {
            json: user
              ? {
                  ...user,
                  account: {
                    ...user.account,
                    nickname: 'M0-07 test-only portal description',
                    username: 'M0-07 test-only portal result',
                  },
                }
              : {
                  description: 'M0-07 test-only portal description',
                  title: 'M0-07 test-only portal result',
                },
          },
    );
  });
  await page.goto('./');
  await expect(page.getByTestId('portal-error')).toBeVisible();
  await page.getByTestId('portal-retry').click();
  await expect(page.getByTestId('portal-success')).toContainText(
    'M0-07 test-only portal result',
  );
  await expect(page.getByTestId('portal-success')).toContainText(
    'M0-07 test-only portal description',
  );
  await expect(page.getByTestId('portal-error')).toHaveCount(0);
  expect(attempts).toBe(2);
  await page.getByTestId('nav-about').click();
  await expect(page).toHaveURL(/\/about$/);
  await page.getByTestId('nav-home').click();
  await expect(page).not.toHaveURL(/\/about$/);
  await expect(page.getByTestId('portal-success')).toBeVisible();
});

test('M0-07 production bundles exclude test adapters and admin login targets', async ({
  baseURL,
}, testInfo) => {
  expect(baseURL).toMatch(/^http:\/\/127\.0\.0\.1:/);
  const app = testInfo.project.name;
  expect(['license', 'user']).toContain(app);
  const dist = fileURLToPath(new URL(`../apps/${app}/dist/`, import.meta.url));
  await expect(readFile(join(dist, 'index.html'), 'utf8')).resolves.toContain(
    '<html',
  );
  const scripts = await bundledScripts(dist);
  expect(scripts.length).toBeGreaterThan(0);
  for (const file of scripts) {
    const source = await readFile(file, 'utf8');
    for (const forbidden of [
      '/__test__/portal-state',
      '/api/admin/v1/login',
      '/admin/v1/login',
      '://api.demo.admin.gowind.cloud',
    ]) {
      // Only report the harmless marker and filename, never complete bundles.
      expect(source.includes(forbidden), `${file}: ${forbidden}`).toBe(false);
    }
  }
});

async function bundledScripts(directory: string): Promise<string[]> {
  const entries = await readdir(directory, { withFileTypes: true });
  const files = await Promise.all(
    entries.map(async (entry) => {
      const path = join(directory, entry.name);
      if (entry.isDirectory()) return bundledScripts(path);
      return entry.isFile() && /\.(?:html|m?js)$/.test(entry.name)
        ? [path]
        : [];
    }),
  );
  return files.flat();
}
