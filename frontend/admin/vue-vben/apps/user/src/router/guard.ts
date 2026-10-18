import type { Router } from 'vue-router';

import { useUserAuth } from '#/stores/auth';
import { refreshUserToken } from '#/transport/rest/client';

export function setupUserGuard(router: Router) {
  router.beforeEach(async (to) => {
    const store = useUserAuth();
    if (store.initialTicket && to.path !== '/auth/initial-password')
      return '/auth/initial-password';
    if (store.mfaOperation && to.path !== '/auth/mfa') return '/auth/mfa';
    if (to.path === '/auth/initial-password' && !store.initialTicket)
      return '/auth/login';
    if (to.path === '/auth/mfa' && !store.mfaOperation) return '/auth/login';
    if (!to.meta.requiresAuth || store.token) return true;
    try {
      await refreshUserToken();
      return true;
    } catch {
      return '/auth/login';
    }
  });
}
