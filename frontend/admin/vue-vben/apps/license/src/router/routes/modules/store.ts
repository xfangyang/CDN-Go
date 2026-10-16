import type { RouteRecordRaw } from 'vue-router';

import StoreLayout from '#/layouts/store.vue';

export default [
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
] satisfies RouteRecordRaw[];
