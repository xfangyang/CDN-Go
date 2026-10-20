import type { RouteRecordRaw } from 'vue-router';

import { $t } from '@vben/locales';

import { BasicLayout } from '#/layouts';

const userProfileRoutes: RouteRecordRaw[] = [
  {
    name: 'Profile',
    path: '/profile',
    component: BasicLayout,
    meta: {
      title: $t('menu.profile.settings'),
      hideInMenu: true,
      authority: ['me:view'],
    },

    children: [
      {
        path: '/profile',
        name: 'ProfilePage',
        component: () => import('#/views/app/opm/user/profile/index.vue'),
        meta: {
          title: $t('menu.profile.settings'),
          icon: 'lucide:user-pen',
          hideInMenu: true,
          authority: ['me:view'],
        },
      },
    ],
  },
];

export default userProfileRoutes;
