import type { RouteRecordRaw } from 'vue-router';

import { BasicLayout } from '#/layouts';
import { $t } from '#/locales';

const routes: RouteRecordRaw[] = [
  {
    name: 'Dashboard',
    path: '/dashboard',
    component: BasicLayout,
    redirect: '/analytics',
    meta: {
      // 只有一个页面，菜单上直接显示为一级项。
      hideChildrenInMenu: true,
      icon: 'lucide:layout-dashboard',
      order: -1,
      title: $t('overview.title'),
      authority: ['cdn:overview:view'],
    },

    children: [
      {
        name: 'Analytics',
        path: '/analytics',
        component: () => import('#/views/dashboard/cdn/index.vue'),
        meta: {
          affixTab: true,
          hideInBreadcrumb: true,
          icon: 'lucide:area-chart',
          title: $t('overview.title'),
          authority: ['cdn:overview:view'],
        },
      },
    ],
  },
];

export default routes;
