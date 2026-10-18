import type { RouteRecordRaw } from 'vue-router';

import { BasicLayout } from '#/layouts';
import { $t } from '#/locales';

const routes: RouteRecordRaw[] = [
  {
    path: '/cdn',
    name: 'CdnSystem',
    component: BasicLayout,
    redirect: '/cdn/customers',
    meta: {
      order: 2015,
      icon: 'lucide:users',
      title: $t('cdn.title'),
      authority: [
        'sys:platform_admin',
        'cdn:customer:view',
        'cdn:user-group:view',
      ],
    },
    children: [
      {
        path: 'customers',
        name: 'CdnCustomers',
        component: () => import('#/views/app/cdn/customer/index.vue'),
        meta: {
          title: $t('cdn.customers'),
          icon: 'lucide:users',
          authority: ['sys:platform_admin', 'cdn:customer:view'],
        },
      },
      {
        path: 'user-groups',
        name: 'CdnUserGroups',
        component: () => import('#/views/app/cdn/user_group/index.vue'),
        meta: {
          title: $t('cdn.groups'),
          icon: 'lucide:group',
          authority: ['sys:platform_admin', 'cdn:user-group:view'],
        },
      },
      {
        path: 'registration-settings',
        name: 'CdnRegistrationSettings',
        component: () =>
          import('#/views/app/cdn/customer/registration-settings.vue'),
        meta: {
          title: $t('cdn.settings'),
          icon: 'lucide:settings',
          authority: ['sys:platform_admin', 'super_admin'],
        },
      },
    ],
  },
];
export default routes;
