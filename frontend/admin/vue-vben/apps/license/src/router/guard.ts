import type { NavigationGuard } from 'vue-router';

import { sellerApi, storeApi, useSellerAuth, useStoreAuth } from '#/api';

import { afterLoginPath } from './navigation';

export const portalGuard: NavigationGuard = async (to) => {
  const identity = (['store', 'seller'] as const).find((kind) =>
    to.matched.some((r) => r.meta[kind]),
  );
  if (!identity) return true;
  const auth = identity === 'store' ? useStoreAuth() : useSellerAuth();
  const redirect = afterLoginPath(identity, to.fullPath);
  const login = {
    path: identity === 'store' ? '/account/login' : '/seller/login',
    query: { redirect },
  };
  if (!auth.token) return login;
  try {
    // Refresh permissions and identity after a reload or a navigation. A server
    // error must not sign the user out; only the transport's 401 does that.
    if (identity === 'store')
      useStoreAuth().profile = await storeApi.storeAuthService.Me({});
    else useSellerAuth().profile = await sellerApi.sellerAuthService.Me({});
  } catch (error) {
    console.error('[PortalGuard]', error);
    if (!auth.token) return login;
    return { path: '/session-error', query: { identity, redirect } };
  }
  if (
    typeof to.meta.permission === 'string' &&
    !useSellerAuth().can(to.meta.permission)
  )
    return '/seller/denied';
  return true;
};
