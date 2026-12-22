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
  {
    path: 'statistics/access-logs',
    name: 'UserStatisticsAccessLogs',
    meta: userPageMeta('statistics-access-logs'),
    component: () => import('#/views/statistics/access-logs.vue'),
  },
  {
    path: 'statistics/waf-logs',
    name: 'UserStatisticsWafLogs',
    meta: userPageMeta('statistics-waf-logs'),
    component: () => import('#/views/statistics/waf-logs.vue'),
  },
  {
    path: 'statistics/port-logs',
    name: 'UserStatisticsPortLogs',
    meta: userPageMeta('statistics-port-logs'),
    component: () => import('#/views/statistics/port-logs.vue'),
  },
] satisfies RouteRecordRaw[];
