import type { RouteRecordRaw } from 'vue-router';

import BasicLayout from '#/layouts/basic.vue';

export default [
  {
    path: '/',
    component: BasicLayout,
    children: [
      { path: '', name: 'Home', component: () => import('#/views/home.vue') },
      {
        path: 'about',
        name: 'About',
        component: () => import('#/views/about.vue'),
      },
      {
        path: 'install-guide',
        name: 'InstallGuide',
        component: () => import('#/views/install-guide.vue'),
      },
      {
        path: 'session-error',
        component: () => import('#/views/session-error.vue'),
      },
      {
        path: ':pathMatch(.*)*',
        name: 'NotFound',
        component: () => import('#/views/not-found.vue'),
      },
    ],
  },
] satisfies RouteRecordRaw[];
