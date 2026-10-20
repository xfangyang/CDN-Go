import { createMemoryHistory, createRouter } from 'vue-router';

import { createPinia, setActivePinia } from 'pinia';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';

import { useUserAuth } from '#/stores/auth';

import { setupUserGuard } from './guard';

const { navigation } = vi.hoisted(() => ({ navigation: vi.fn() }));
vi.mock('#/api', () => ({ fetchUserNavigation: navigation }));
beforeEach(() => {
  setActivePinia(createPinia());
  navigation.mockReset();
});
afterEach(() => {
  vi.restoreAllMocks();
});
function router() {
  const r = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/', component: {} },
      {
        path: '/private',
        component: {},
        meta: {
          title: 'test-only',
          requiresAuth: true,
          permission: 'cdn:account:view',
        },
      },
      { path: '/forbidden', component: {} },
    ],
  });
  setupUserGuard(r);
  return r;
}
it('m2-07 a cancelled old navigation cannot clear a new account menu', async () => {
  vi.spyOn(console, 'warn').mockImplementation(() => {});
  let fail: (reason: Error) => void = () => {};
  navigation.mockImplementation(
    () =>
      new Promise((_, reject) => {
        fail = reject;
      }),
  );
  const auth = useUserAuth();
  auth.token = 'test-only-old';
  const r = router();
  const pending = r.push('/private');
  await vi.waitFor(() => expect(navigation).toHaveBeenCalledTimes(1));
  auth.clear();
  auth.token = 'test-only-new';
  auth.menuKeys = ['overview'];
  auth.navigationReady = true;
  fail(new Error('test-only-old-navigation-failed'));
  await pending;
  expect(auth.menuKeys).toEqual(['overview']);
  expect(auth.navigationReady).toBe(true);
  expect(auth.navigationError).toBe(false);
});
it('m2-07 an authenticated route without its exact current permission is forbidden', async () => {
  const auth = useUserAuth();
  auth.token = 'test-only-user';
  auth.menuKeys = ['overview'];
  navigation.mockResolvedValue({});
  const r = router();
  await r.push('/private');
  expect(r.currentRoute.value.path).toBe('/forbidden');
});
