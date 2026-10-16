import { createRouter, createWebHistory } from 'vue-router';

import { sellerApi, storeApi, useSellerAuth, useStoreAuth } from '#/api';
import BasicLayout from '#/layouts/basic.vue';
import SellerLayout from '#/layouts/seller.vue';
import StoreLayout from '#/layouts/store.vue';

export const router = createRouter({
  history: createWebHistory(import.meta.env.BASE_URL),
  routes: [
    {
      path: '/account/login',
      component: () => import('#/views/account/login.vue'),
    },
    {
      path: '/account',
      component: StoreLayout,
      meta: { store: true, title: 'store.brand' },
      children: [
        { path: '', redirect: '/account/orders' },
        { path: 'downloads', component: () => import('#/views/releases.vue') },
        {
          path: 'purchase',
          component: () => import('#/views/account/purchase.vue'),
        },
        {
          path: 'security',
          component: () => import('#/views/account/security.vue'),
        },
        ...['orders', 'licenses'].map((resource) => ({
          path: resource,
          component: () => import('#/views/account/resources.vue'),
          props: { resource },
        })),
      ],
    },

    {
      path: '/seller/login',
      component: () => import('#/views/seller/login/index.vue'),
    },
    {
      path: '/seller',
      component: SellerLayout,
      meta: { seller: true, title: 'seller.brand' },
      children: [
        { path: '', redirect: '/seller/overview' },
        {
          path: 'releases',
          component: () => import('#/views/releases.vue'),
          props: { seller: true },
        },
        {
          path: 'overview',
          component: () => import('#/views/seller/overview/index.vue'),
        },
        {
          path: 'store-settings',
          component: () => import('#/views/seller/store-settings.vue'),
        },
        {
          path: 'orders',
          component: () => import('#/views/seller/orders.vue'),
        },
        {
          path: 'store-accounts',
          component: () => import('#/views/seller/store-accounts.vue'),
        },
        ...[
          'customers',
          'templates',
          'licenses',
          'check-events',
          'change-logs',
          'permissions',
          'payment-wallets',
          'store-packages',
        ].map((resource) => ({
          path: resource,
          component: () => import('#/views/seller/resources.vue'),
          props: { resource },
        })),
      ],
    },
    {
      path: '/',
      component: BasicLayout,
      children: [
        { path: '', name: 'Home', component: () => import('#/views/home.vue') },
        {
          path: 'about',
          name: 'About',
          component: () => import('#/views/about.vue'),
        },
        {
          path: ':pathMatch(.*)*',
          name: 'NotFound',
          component: () => import('#/views/not-found.vue'),
        },
      ],
    },
  ],
});

router.beforeEach(async (to) => {
  if (to.matched.some((r) => r.meta.store)) {
    const store = useStoreAuth();
    if (!store.token) return '/account/login';
    try {
      store.profile = await storeApi.storeAuthService.Me({});
    } catch (error) {
      console.error('[StoreGuard]', error);
      store.clear();
      return '/account/login';
    }
    return true;
  }

  if (!to.matched.some((r) => r.meta.seller)) return true;
  const store = useSellerAuth();
  if (!store.token) return '/seller/login';
  if (!store.profile) {
    try {
      store.profile = await sellerApi.sellerAuthService.Me({});
    } catch (error) {
      console.error('[SellerGuard]', error);
      store.clear();
      return '/seller/login';
    }
  }
  return true;
});
