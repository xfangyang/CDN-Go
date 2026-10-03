import { expect, test } from '@playwright/test';

import { loginSession, readRuntime } from './helpers';

test('M0-04 / 6.2 list filters fail closed and uint64 totals remain strings', async ({
  page,
}) => {
  const runtime = await readRuntime();
  const { token } = await loginSession(page);
  const endpoint = new URL('/api/admin/v1/users', runtime.apiURL);
  endpoint.searchParams.set('page', '1');
  endpoint.searchParams.set('pageSize', '20');
  endpoint.searchParams.set(
    'query',
    JSON.stringify({ username__contains: runtime.username }),
  );
  endpoint.searchParams.set('orderBy', JSON.stringify(['-createdAt']));
  endpoint.searchParams.set('fieldMask', 'id,username');

  // Native fetch avoids recording authorization headers in Playwright API logs.
  const valid = await fetch(endpoint, {
    headers: { Authorization: `Bearer ${token}` },
  });
  expect(valid.status).toBe(200);
  const body = (await valid.json()) as {
    items?: { id?: number; username?: string }[];
    total?: string;
  };
  expect(typeof body.total).toBe('string');
  expect(body.total).toMatch(/^\d+$/);
  expect(body.items?.length).toBeGreaterThan(0);
  expect(typeof body.items?.[0]?.id).toBe('number');

  const menus = new URL('/api/admin/v1/menus', runtime.apiURL);
  menus.searchParams.set(
    'query',
    JSON.stringify({ 'meta.title__contains': 'fake-e2e-query' }),
  );
  const menuResponse = await fetch(menus, {
    headers: { Authorization: `Bearer ${token}` },
  });
  expect(menuResponse.status).toBe(200);
  await menuResponse.body?.cancel();

  const invalidQueries: [string, string][] = [
    ['pageSize', '101'],
    ['query', JSON.stringify({ 'username) OR 1=1 --': 'fake-e2e-query' })],
    ['query', JSON.stringify({ username__unsupported: 'fake-e2e-query' })],
    ['query', JSON.stringify({ id: '[]' })],
    ['query', JSON.stringify({ id__lt: '[]' })],
    ['query', JSON.stringify({ id__exact: '1' })],
    ['orderBy', JSON.stringify(['-unknown_field'])],
    ['fieldMask', 'unknown_field'],
  ];
  for (const [key, value] of invalidQueries) {
    const url = new URL(endpoint);
    url.searchParams.set(key, value);
    const response = await fetch(url, {
      headers: { Authorization: `Bearer ${token}` },
    });
    expect(response.status).toBe(400);
    const rejected = (await response.json()) as {
      code?: number;
      message?: string;
      reason?: string;
    };
    expect(rejected.code).toBe(400);
    expect(rejected.reason).toBe('BAD_REQUEST');
    expect(typeof rejected.message).toBe('string');
  }
});
