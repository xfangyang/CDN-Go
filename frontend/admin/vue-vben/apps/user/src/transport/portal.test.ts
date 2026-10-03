import { afterEach, describe, expect, it, vi } from 'vitest';

import { readPortalContent } from './portal';

afterEach(() => {
  vi.unstubAllEnvs();
  vi.unstubAllGlobals();
});

// M0-07：验证展示状态和测试适配器边界。 / Verify presentation states and test adapter boundaries.
describe('m0-07 test-only adapter boundary', () => {
  it.each([
    { dev: false, mode: 'production' },
    { dev: false, mode: 'e2e' },
    { dev: true, mode: 'development' },
  ])('performs no request for DEV=$dev MODE=$mode', async ({ dev, mode }) => {
    vi.stubEnv('DEV', dev);
    vi.stubEnv('MODE', mode);
    const fetch = vi.fn();
    vi.stubGlobal('fetch', fetch);
    expect(await readPortalContent()).toBeNull();
    expect(fetch).not.toHaveBeenCalled();
  });

  it('loads a fixture only in explicit e2e development mode without credentials', async () => {
    vi.stubEnv('DEV', true);
    vi.stubEnv('MODE', 'e2e');
    const fixture = {
      title: 'Test-only title',
      description: 'Test-only content',
    };
    const fetch = vi
      .fn()
      .mockResolvedValue(new Response(JSON.stringify(fixture)));
    vi.stubGlobal('fetch', fetch);
    expect(await readPortalContent()).toEqual(fixture);
    expect(fetch).toHaveBeenCalledWith('/__test__/portal-state', {
      credentials: 'omit',
    });
  });

  it('rejects invalid fixture payloads instead of reporting success', async () => {
    vi.stubEnv('DEV', true);
    vi.stubEnv('MODE', 'e2e');
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue(new Response('{"title":1}')),
    );
    await expect(readPortalContent()).rejects.toThrow(
      'Invalid portal fixture content',
    );
  });
});
