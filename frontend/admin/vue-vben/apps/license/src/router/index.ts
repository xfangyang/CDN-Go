import { createRouter, createWebHistory } from 'vue-router';

import { sellerApi, useSellerAuth } from '#/api';
import BasicLayout from '#/layouts/basic.vue';
import SellerLayout from '#/layouts/seller.vue';

export const router = createRouter({
  history: createWebHistory(import.meta.env.BASE_URL),
  routes: [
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
          path: 'overview',
          component: () => import('#/views/seller/overview/index.vue'),
        },
        ...[
          'customers',
          'templates',
          'licenses',
          'check-events',
          'change-logs',
          'permissions',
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
