import { createPinia, setActivePinia } from 'pinia';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { formatStoreAmount } from '#/api';
import { useSellerAuth } from '#/stores/seller-auth';
import { useStoreAuth } from '#/stores/store-auth';

import { storeTransport } from './store-client';

describe('m1-05 independent store transport and exact decimal presentation', () => {
  beforeEach(() => {
    sessionStorage.clear();
    setActivePinia(createPinia());
  });
  afterEach(() => vi.unstubAllGlobals());
  it.each(['', 'TEST ONLY previous store session'])(
    'm1-08 a late 401 from %s cannot discard a newer session',
    async (previous) => {
      const store = useStoreAuth();
      store.token = previous;
      let finish: (response: Response) => void = () => {};
      vi.stubGlobal(
        'fetch',
        vi.fn(
          () =>
            new Promise<Response>((resolve) => {
              finish = resolve;
            }),
        ),
      );
      const request = storeTransport().unary(
        '/license/store/v1/orders',
        'GET',
        null,
        { service: 'StoreOrderService', method: 'List' },
      );
      store.setToken('TEST ONLY new store session');
      finish(new Response('{"reason":"UNAUTHENTICATED"}', { status: 401 }));
      await expect(request).rejects.toThrow('UNAUTHENTICATED');
      expect(store.token).toBe('TEST ONLY new store session');
    },
  );
  it('uses only store Authorization, with optional idempotency header and no cookies', async () => {
    useStoreAuth().setToken('TEST ONLY store token');
    useSellerAuth().setToken('TEST ONLY seller token');
    const fetcher = vi.fn().mockResolvedValue(new Response('{}'));
    vi.stubGlobal('fetch', fetcher);
    await storeTransport('TEST-ONLY-KEY').unary(
      '/license/store/v1/orders',
      'POST',
      '{}',
      { service: 'StoreOrderService', method: 'Create' },
    );
    expect(fetcher).toHaveBeenCalledWith(
      '/license/store/v1/orders',
      expect.objectContaining({
        credentials: 'omit',
        cache: 'no-store',
        headers: expect.objectContaining({
          Authorization: 'Bearer TEST ONLY store token',
          'Idempotency-Key': 'TEST-ONLY-KEY',
        }),
      }),
    );
  });
  it('expires only the store session on 401 and keeps it on transient errors', async () => {
    const store = useStoreAuth();
    store.setToken('TEST ONLY store token');
    const seller = useSellerAuth();
    seller.setToken('TEST ONLY seller token');
    vi.stubGlobal(
      'fetch',
      vi
        .fn()
        .mockResolvedValue(
          new Response('{"reason":"UNAVAILABLE"}', { status: 503 }),
        ),
    );
    await expect(
      storeTransport().unary('/license/store/v1/auth/me', 'GET', null, {
        service: 'StoreAuthService',
        method: 'Me',
      }),
    ).rejects.toThrow('UNAVAILABLE');
    expect(store.token).not.toBe('');
    vi.stubGlobal(
      'fetch',
      vi
        .fn()
        .mockResolvedValue(
          new Response('{"reason":"UNAUTHENTICATED"}', { status: 401 }),
        ),
    );
    await expect(
      storeTransport().unary('/license/store/v1/auth/me', 'GET', null, {
        service: 'StoreAuthService',
        method: 'Me',
      }),
    ).rejects.toThrow('UNAUTHENTICATED');
    expect(store.token).toBe('');
    expect(seller.token).not.toBe('');
  });
  it('formats beyond-JS-safe-integer amounts without Number conversion', () => {
    expect(formatStoreAmount('99999999999999.999999')).toBe(
      '100000000000000.00',
    );
    expect(formatStoreAmount('10.123456')).toBe('10.12');
    expect(formatStoreAmount('0.000001')).toBe('0.00');
  });
});
