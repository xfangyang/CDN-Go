import type { RouteRecordRaw } from 'vue-router';

import { userPageMeta } from '../../catalog';

export default [
  {
    path: 'statistics/realtime',
    name: 'UserStatisticsRealtime',
    meta: userPageMeta('statistics-realtime'),
    component: () => import('#/views/statistics/realtime.vue'),
  },
  {
    path: 'statistics/ranking',
    name: 'UserStatisticsRanking',
    meta: userPageMeta('statistics-ranking'),
    component: () => import('#/views/statistics/ranking.vue'),
  },
  {
    path: 'statistics/ports',
    name: 'UserStatisticsPorts',
    meta: userPageMeta('statistics-ports'),
    component: () => import('#/views/statistics/ports.vue'),
  },
  {
    path: 'statistics/port-ranking',
    name: 'UserStatisticsPortRanking',
    meta: userPageMeta('statistics-port-ranking'),
    component: () => import('#/views/statistics/port-ranking.vue'),
  },
] satisfies RouteRecordRaw[];
