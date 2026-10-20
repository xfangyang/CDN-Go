import type { Router } from 'vue-router';

import { fetchUserNavigation } from '#/api';
import { useUserAuth } from '#/stores/auth';
import { refreshUserToken } from '#/transport/rest/client';

import { userPageCatalog } from './catalog';

export function setupUserGuard(router: Router) {
  router.beforeEach(async (to) => {
    const store = useUserAuth();
    if (store.initialTicket && to.path !== '/auth/initial-password')
      return '/auth/initial-password';
    if (store.mfaOperation && to.path !== '/auth/mfa') return '/auth/mfa';
    if (to.path === '/auth/initial-password' && !store.initialTicket)
      return '/auth/login';
    if (to.path === '/auth/mfa' && !store.mfaOperation) return '/auth/login';
    if (!to.meta.requiresAuth) return true;
    try {
      if (!store.token) await refreshUserToken();
    } catch (error) {
      console.warn('[UserSession]', error);
      return { path: '/auth/login', query: { redirect: to.fullPath } };
    }
    const version = store.sessionVersion;
    try {
      await fetchUserNavigation();
    } catch (error) {
      console.warn('[UserNavigation]', error);
      if (!store.token) return '/auth/login';
      if (version !== store.sessionVersion) return false;
      store.menuKeys = [];
      store.navigationReady = false;
      store.navigationError = true;
      return true;
    }
    if (version !== store.sessionVersion) return false;
    const permission = to.meta.permission;
    if (
      typeof permission === 'string' &&
      !store.menuKeys.some((key) =>
        userPageCatalog.some(
          (item) => item.key === key && item.permission === permission,
        ),
      )
    )
      return '/forbidden';
    return true;
  });
}
