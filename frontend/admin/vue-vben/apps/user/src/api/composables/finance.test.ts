import type { UserRechargeAction } from './finance';

import { createPinia, setActivePinia } from 'pinia';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';

import { userQueryClient } from '#/plugins/vue-query';
import { useUserAuth } from '#/stores/auth';

import {
  createUserRechargeSubmitter,
  formatUserFinanceMoney,
  normalizeRechargeAmount,
  normalizeRechargeHash,
} from './finance';

const { unary } = vi.hoisted(() => ({ unary: vi.fn() }));
vi.mock('#/api/client', () => ({ userApi: {} }));
vi.mock('#/locales', () => ({ $t: (key: string) => key }));
vi.mock('#/transport/rest/client', () => ({
  createUserTransport: (headers: Record<string, string>) => ({
    unary: (path: string, method: string, body: string) =>
      unary({ body, headers, method, path }),
  }),
  UserApiError: class extends Error {},
}));

beforeEach(() => {
  setActivePinia(createPinia());
  userQueryClient.clear();
  useUserAuth().token = 'test-only-customer';
  unary.mockReset();
  let count = 0;
  vi.stubGlobal('crypto', { randomUUID: () => `test-only-action-${++count}` });
});

afterEach(() => {
  vi.unstubAllGlobals();
});

it('m5-09 U-070 validates and displays exact decimal strings', () => {
  expect(normalizeRechargeAmount(' 0002.10001 ')).toBe('2.100010');
  expect(normalizeRechargeAmount('0.000001')).toBe('0.000001');
  expect(normalizeRechargeAmount('99999999999999.999999')).toBe(
    '99999999999999.999999',
  );
  for (const invalid of [
    '0',
    '-1',
    '1.0000000',
    '1e1',
    '10,5',
    '100000000000000',
    1,
  ]) {
    expect(normalizeRechargeAmount(invalid)).toBeUndefined();
  }
  expect(formatUserFinanceMoney('9007199254740993.005001', 'USDT')).toBe(
    '9007199254740993.01 USDT',
  );
  expect(formatUserFinanceMoney('11.250006', 'USDT', 6)).toBe('11.250006 USDT');
  expect(formatUserFinanceMoney('0.000001')).toBe('0.00');
  expect(formatUserFinanceMoney(undefined, 'USDT')).toBe('—');
  expect(normalizeRechargeHash(` ${'aB'.repeat(32)} `)).toBe('ab'.repeat(32));
  expect(normalizeRechargeHash('f'.repeat(65))).toBeUndefined();
  expect(normalizeRechargeHash('g'.repeat(64))).toBeUndefined();
});

const create: UserRechargeAction = {
  kind: 'create',
  request: { amount: '10.000001', walletId: '9007199254740993' },
};

it('m5-09 R-FIN-08 reuses a key after a lost result and retires it on success', async () => {
  const submit = createUserRechargeSubmitter();
  const row = { id: '9007199254740994' };
  unary.mockRejectedValueOnce(new Error('test-only lost response'));
  await expect(submit(create)).rejects.toThrow('test-only lost response');
  unary.mockResolvedValue(row);
  await expect(submit(create)).resolves.toEqual(row);
  expect(unary).toHaveBeenNthCalledWith(1, {
    body: JSON.stringify(create.request),
    headers: { 'Idempotency-Key': 'test-only-action-1' },
    method: 'POST',
    path: '/api/user/v1/recharges',
  });
  expect(unary.mock.calls[1]).toEqual(unary.mock.calls[0]);
  await expect(submit(create)).resolves.toEqual(row);
  expect(unary).toHaveBeenNthCalledWith(
    3,
    expect.objectContaining({
      headers: { 'Idempotency-Key': 'test-only-action-2' },
    }),
  );
});

it('m5-09 §6.4 never caches a late write response for another session', async () => {
  const auth = useUserAuth();
  const submit = createUserRechargeSubmitter();
  const row = { id: '5' };
  let finish: (value: unknown) => void = () => {};
  unary.mockImplementationOnce(
    () =>
      new Promise((resolve) => {
        finish = resolve;
      }),
  );
  const pending = expect(submit(create)).rejects.toThrow('SESSION_CHANGED');
  auth.clear();
  auth.token = 'test-only-next-customer';
  finish(row);
  await pending;
  expect(userQueryClient.getQueryCache().getAll()).toHaveLength(0);

  unary.mockResolvedValue(row);
  await expect(submit(create)).resolves.toEqual(row);
  expect(unary).toHaveBeenNthCalledWith(
    2,
    expect.objectContaining({
      headers: { 'Idempotency-Key': 'test-only-action-2' },
    }),
  );
});
