import type { RouteRecordRaw } from 'vue-router';

import { userPageMeta } from '../../catalog';

export default [
  {
    path: 'finance/recharge',
    name: 'UserFinanceRecharge',
    meta: userPageMeta('recharge'),
    component: () => import('#/views/finance/recharge.vue'),
  },
  {
    path: 'finance/orders',
    name: 'UserFinanceOrders',
    meta: userPageMeta('orders'),
    component: () => import('#/views/finance/orders.vue'),
  },
] satisfies RouteRecordRaw[];
