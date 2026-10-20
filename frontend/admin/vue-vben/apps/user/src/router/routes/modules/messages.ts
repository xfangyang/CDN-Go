import type { RouteRecordRaw } from 'vue-router';

import { userPageMeta } from '../../catalog';

export default [
  {
    path: 'announcements',
    name: 'UserAnnouncements',
    meta: userPageMeta('announcements'),
    component: () => import('#/views/announcements/index.vue'),
  },
  {
    path: 'messages',
    name: 'UserMessages',
    meta: userPageMeta('messages'),
    component: () => import('#/views/messages/index.vue'),
  },
  {
    path: 'messages/:id',
    name: 'UserMessageDetail',
    meta: userPageMeta('messages'),
    component: () => import('#/views/messages/detail.vue'),
  },
] satisfies RouteRecordRaw[];
