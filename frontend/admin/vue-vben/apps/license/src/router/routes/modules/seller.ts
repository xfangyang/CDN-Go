import type { RouteRecordRaw } from 'vue-router';

import SellerLayout from '#/layouts/seller.vue';

import { sellerPages } from '../../navigation';

const components: Record<string, NonNullable<RouteRecordRaw['component']>> = {
  overview: () => import('#/views/seller/overview/index.vue'),
  'store-settings': () => import('#/views/seller/store-settings.vue'),
  orders: () => import('#/views/seller/orders.vue'),
  'store-accounts': () => import('#/views/seller/store-accounts.vue'),
  releases: () => import('#/views/releases.vue'),
};
function pageProps(path: string) {
  if (path === 'releases') return { seller: true };
  if (!components[path]) return { resource: path };
  return false;
}
export default [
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
      { path: 'denied', component: () => import('#/views/access-denied.vue') },
      ...sellerPages.map<RouteRecordRaw>(({ path, module }) => ({
        path,
        meta: {
          title: `seller.${path}`,
          permission: `cdn:license_${module}:read`,
        },
        component:
          components[path] || (() => import('#/views/seller/resources.vue')),
        props: pageProps(path),
      })),
    ],
  },
] satisfies RouteRecordRaw[];
