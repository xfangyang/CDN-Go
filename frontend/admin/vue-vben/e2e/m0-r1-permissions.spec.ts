import { expect, test } from '@playwright/test';

import { loginSession, readRuntime } from './helpers';

test('M0-R1 permission editing cannot change registry API bindings', async ({
  page,
}) => {
  const runtime = await readRuntime();
  const { token } = await loginSession(page);
  const headers = {
    Authorization: `Bearer ${token}`,
    'Content-Type': 'application/json',
  };
  const response = await fetch(
    new URL('/api/admin/v1/permissions', runtime.apiURL),
    { headers },
  );
  expect(response.status).toBe(200);
  const { items } = (await response.json()) as {
    items: { code: string; id: number }[];
  };
  const permission = items.find((item) => item.code === 'sys:access_backend');
  if (!permission) throw new Error('Test permission is missing');
  const rejected = await fetch(
    new URL(`/api/admin/v1/permissions/${permission.id}`, runtime.apiURL),
    {
      body: JSON.stringify({
        data: { apiIds: [] },
        id: permission.id,
        updateMask: 'apiIds',
      }),
      headers,
      method: 'PUT',
    },
  );
  expect(rejected.status).toBe(400);
  await rejected.body?.cancel();
  await page.goto('./#/permission/codes');
  await page.getByRole('button', { exact: true, name: '创建权限' }).click();
  const drawer = page.getByRole('dialog');
  await expect(drawer).toBeVisible();
  await expect(drawer.getByText('分配API', { exact: true })).toHaveCount(0);
  await expect(drawer.getByText('分配菜单', { exact: true })).toBeVisible();
  await drawer.getByRole('button', { name: /^取\s*消$/ }).click();
  await expect(drawer).toHaveCount(0);
});
