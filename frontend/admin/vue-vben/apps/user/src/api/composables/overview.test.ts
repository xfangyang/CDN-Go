import { createPinia, setActivePinia } from 'pinia';
import { beforeEach, expect, it, vi } from 'vitest';

import { userQueryClient } from '#/plugins/vue-query';
import { useUserAuth } from '#/stores/auth';

import { fetchUserNavigation } from './overview';

const { getNavigation } = vi.hoisted(() => ({ getNavigation: vi.fn() }));
vi.mock('#/api/client', () => ({
  userApi: { userPortalService: { GetNavigation: getNavigation } },
}));
beforeEach(() => {
  setActivePinia(createPinia());
  userQueryClient.clear();
  getNavigation.mockReset();
});
it('m2-07 R-AUTH-01 rejects a navigation response belonging to another portal or account type', async () => {
  const auth = useUserAuth();
  auth.token = 'test-only-user';
  for (const [portal, userType] of [
    ['admin', 'ADMIN'],
    ['user', 'ADMIN'],
  ]) {
    getNavigation.mockResolvedValue({
      portal,
      account: { id: 1, userType },
      items: [],
    });
    await expect(fetchUserNavigation()).rejects.toThrow(
      'INVALID_USER_NAVIGATION',
    );
    expect(auth.profile).toBeNull();
    expect(auth.navigationReady).toBe(false);
  }
});
it('m2-07 never installs a late menu or profile into a new session', async () => {
  let finish: (value: unknown) => void = () => {};
  getNavigation.mockImplementation(
    () =>
      new Promise((resolve) => {
        finish = resolve;
      }),
  );
  const auth = useUserAuth();
  auth.token = 'test-only-old';
  const pending = Promise.allSettled([fetchUserNavigation()]);
  await Promise.resolve();
  auth.clear();
  auth.token = 'test-only-new';
  finish({
    portal: 'user',
    account: { id: 1, userType: 'CUSTOMER', username: 'test-only-old' },
    items: [],
  });
  const settled = await pending;
  expect(settled[0]?.status).toBe('rejected');
  expect(auth.token).toBe('test-only-new');
  expect(auth.profile).toBeNull();
  expect(auth.menuKeys).toEqual([]);
});
