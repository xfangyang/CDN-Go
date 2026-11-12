import type { RouteRecordRaw } from 'vue-router';

import { userPageMeta } from '../../catalog';

export default [
  {
    path: 'packages/mine',
    name: 'UserPackages',
    meta: userPageMeta('my-packages'),
    component: () => import('#/views/packages/mine.vue'),
  },
  {
    path: 'packages/buy',
    name: 'UserPackageCatalog',
    meta: userPageMeta('buy-packages'),
    component: () => import('#/views/packages/buy.vue'),
  },
  {
    path: 'packages/traffic',
    name: 'UserPackageTraffic',
    meta: userPageMeta('traffic-packs'),
    component: () => import('#/views/packages/traffic.vue'),
  },
  {
    path: 'packages/usage',
    name: 'UserPackageUsage',
    meta: userPageMeta('package-usage'),
    component: () => import('#/views/packages/usage.vue'),
  },
] satisfies RouteRecordRaw[];
