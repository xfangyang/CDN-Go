import type { RouteRecordRaw } from 'vue-router';

import { userPageMeta } from '../../catalog';

export default [
  {
    path: 'account/profile',
    name: 'UserProfile',
    meta: userPageMeta('profile'),
    component: () => import('#/views/account/profile.vue'),
  },
  {
    path: 'account/security',
    name: 'UserSecurity',
    meta: userPageMeta('security'),
    component: () => import('#/views/account/security.vue'),
  },
  {
    path: 'account/logs',
    name: 'UserLogs',
    meta: userPageMeta('logs'),
    component: () => import('#/views/account/logs.vue'),
  },
  {
    path: 'account/subscriptions',
    name: 'UserSubscriptions',
    meta: userPageMeta('subscriptions'),
    component: () => import('#/views/account/subscriptions.vue'),
  },
] satisfies RouteRecordRaw[];
