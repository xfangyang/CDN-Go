import { createPinia, setActivePinia } from 'pinia';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { useSellerAuth } from '#/stores/seller-auth';
import { useStoreAuth } from '#/stores/store-auth';

import { fetchPublicSite } from './catalog';

describe('m1-08 §14.1 real public catalog transport', () => {
  beforeEach(() => {
    setActivePinia(createPinia());
    useSellerAuth().setToken('TEST ONLY seller');
    useStoreAuth().setToken('TEST ONLY store');
    vi.stubGlobal('fetch', vi.fn());
  });
  afterEach(() => {
    sessionStorage.clear();
    vi.unstubAllGlobals();
  });
  it('uses the generated public endpoint with neither session and keeps only public fields', async () => {
    vi.mocked(fetch).mockResolvedValue(
      new Response(
        JSON.stringify({
          title: 'TEST ONLY title',
          description: '<script>TEST ONLY</script>',
          installationGuide: 'TEST ONLY guide',
          smtpHost: 'TEST ONLY private field',
        }),
      ),
    );
    expect(await fetchPublicSite()).toEqual({
      title: 'TEST ONLY title',
      description: '<script>TEST ONLY</script>',
      installationGuide: 'TEST ONLY guide',
    });
    expect(fetch).toHaveBeenCalledWith('/license/store/v1/catalog/site', {
      method: 'GET',
      body: null,
      cache: 'no-store',
      credentials: 'omit',
      headers: { 'Content-Type': 'application/json' },
    });
  });
  it.each([null, {}])('accepts honest empty content: %s', async (value) => {
    vi.mocked(fetch).mockResolvedValue(new Response(JSON.stringify(value)));
    expect(await fetchPublicSite()).toBeNull();
  });
  it('propagates API failure without clearing either session', async () => {
    vi.mocked(fetch).mockResolvedValue(
      new Response('{"reason":"TEST_ONLY_UNAVAILABLE"}', { status: 503 }),
    );
    await expect(fetchPublicSite()).rejects.toThrow('TEST_ONLY_UNAVAILABLE');
    expect(!!useSellerAuth().token && !!useStoreAuth().token).toBe(true);
  });
});
