import type { RouteRecordRaw } from 'vue-router';

import { userPageMeta } from '../../catalog';

export default [
  {
    path: '',
    name: 'Home',
    meta: userPageMeta('overview'),
    component: () => import('#/views/overview/index.vue'),
  },
] satisfies RouteRecordRaw[];
