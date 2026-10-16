import { createPinia, setActivePinia } from 'pinia';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { useSellerAuth } from '#/stores/seller-auth';

import { sellerTransport } from './client';

describe('m1-04 independent seller transport', () => {
  beforeEach(() => {
    sessionStorage.clear();
    setActivePinia(createPinia());
  });
  afterEach(() => vi.unstubAllGlobals());
  it.each(['', 'TEST ONLY previous seller session'])(
    'm1-08 a late 401 from %s cannot discard a newer session',
    async (previous) => {
      const store = useSellerAuth();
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
      const request = sellerTransport.unary(
        '/license/admin/v1/customers',
        'GET',
        null,
        { service: 'CustomerService', method: 'List' },
      );
      store.setToken('TEST ONLY new seller session');
      finish(new Response('{"reason":"UNAUTHENTICATED"}', { status: 401 }));
      await expect(request).rejects.toThrow('UNAUTHENTICATED');
      expect(store.token).toBe('TEST ONLY new seller session');
    },
  );
  it('uses Authorization and never browser cookies for generated API calls', async () => {
    const store = useSellerAuth();
    store.setToken('TEST ONLY seller token');
    const fetcher = vi.fn().mockResolvedValue(
      new Response(JSON.stringify({ items: [], total: '0' }), {
        status: 200,
      }),
    );
    vi.stubGlobal('fetch', fetcher);
    await sellerTransport.unary('/license/admin/v1/customers', 'GET', null, {
      service: 'CustomerService',
      method: 'List',
    });
    expect(fetcher).toHaveBeenCalledWith(
      '/license/admin/v1/customers',
      expect.objectContaining({
        credentials: 'omit',
        cache: 'no-store',
        headers: expect.objectContaining({
          Authorization: 'Bearer TEST ONLY seller token',
        }),
      }),
    );
  });
  it('401 clears only seller identity; transient failure keeps the seller session', async () => {
    const store = useSellerAuth();
    store.setToken('TEST ONLY seller token');
    sessionStorage.setItem('TEST ONLY store identity', 'independent');
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue(
        new Response(JSON.stringify({ reason: 'AUTHZ_UNAVAILABLE' }), {
          status: 503,
        }),
      ),
    );
    await expect(
      sellerTransport.unary('/license/admin/v1/customers', 'GET', null, {
        service: 'CustomerService',
        method: 'List',
      }),
    ).rejects.toThrow('AUTHZ_UNAVAILABLE');
    expect(store.token).not.toBe('');
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue(
        new Response(JSON.stringify({ reason: 'UNAUTHENTICATED' }), {
          status: 401,
        }),
      ),
    );
    await expect(
      sellerTransport.unary('/license/admin/v1/customers', 'GET', null, {
        service: 'CustomerService',
        method: 'List',
      }),
    ).rejects.toThrow('UNAUTHENTICATED');
    expect(store.token).toBe('');
    expect(sessionStorage.getItem('TEST ONLY store identity')).toBe(
      'independent',
    );
  });
});
