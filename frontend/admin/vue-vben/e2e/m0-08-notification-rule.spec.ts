import { expect, test } from '@playwright/test';

import { loginSession, readRuntime } from './helpers';

test('M0-08 notification rules show background delivery and preserve stored flags on edit', async ({
  page,
}) => {
  const runtime = await readRuntime();
  const { token } = await loginSession(page);
  const headers = {
    Authorization: `Bearer ${token}`,
    'Content-Type': 'application/json',
  };
  const list = await fetch(
    new URL('/api/admin/v1/notification-rules', runtime.apiURL),
    { headers, signal: AbortSignal.timeout(8000) },
  );
  expect(list.status).toBe(200);
  const { items } = (await list.json()) as {
    items?: { eventType?: string; id?: number }[];
  };
  const rule = items?.find(({ eventType }) => eventType === 'INTERNAL_MESSAGE');
  if (!rule?.id)
    throw new Error('The isolated internal-message rule is missing');
  const endpoint = new URL(
    `/api/admin/v1/notification-rules/${rule.id}`,
    runtime.apiURL,
  );
  const originalRemark = 'M0-08 test-only rule before edit';
  const seeded = await fetch(endpoint, {
    body: JSON.stringify({
      data: { isAsync: false, remark: originalRemark },
      id: rule.id,
      updateMask: 'isAsync,remark',
    }),
    headers,
    method: 'PUT',
    signal: AbortSignal.timeout(8000),
  });
  expect(seeded.status).toBe(200);
  await seeded.body?.cancel();

  await page.goto('./#/notification/rules');
  const row = page
    .locator('.vxe-body--row')
    .filter({ hasText: originalRemark });
  await expect(row.first()).toBeVisible();
  await expect(row.first()).toContainText('后台投递');
  await page
    .locator(`.vxe-body--row[rowid="${rule.id}"]`)
    .getByRole('button', { exact: true, name: '编辑规则' })
    .click();
  const modal = page.getByRole('dialog');
  await expect(modal.getByText('后台投递', { exact: true })).toBeVisible();
  await expect(
    modal.getByText('投递结果请在通知投递记录中查看。'),
  ).toBeVisible();
  await expect(modal.getByRole('switch')).toHaveCount(1);
  const updatedRemark = 'M0-08 test-only rule after edit';
  await modal.locator('textarea').fill(updatedRemark);
  const saved = page.waitForResponse(
    (response) =>
      new URL(response.url()).pathname === endpoint.pathname &&
      response.request().method() === 'PUT',
  );
  await modal.getByRole('button', { name: /^确\s*定$/ }).click();
  const savedResponse = await saved;
  expect(savedResponse.status()).toBe(200);
  await expect(modal).toHaveCount(0);
  const result = await fetch(endpoint, {
    headers,
    signal: AbortSignal.timeout(8000),
  });
  expect(result.status).toBe(200);
  const persisted = (await result.json()) as {
    isAsync?: boolean;
    remark?: string;
  };
  expect(persisted.isAsync).toBe(false);
  expect(persisted.remark).toBe(updatedRemark);
});
