import { createRouter, createWebHistory } from 'vue-router';

import BasicLayout from '#/layouts/basic.vue';
import { $t } from '#/locales';

import { setupUserGuard } from './guard';
import accountRoutes from './routes/modules/account';
import financeRoutes from './routes/modules/finance';
import messageRoutes from './routes/modules/messages';
import overviewRoutes from './routes/modules/overview';
import packageRoutes from './routes/modules/packages';
import siteRoutes from './routes/modules/sites';
import statisticsRoutes from './routes/modules/statistics';

export const router = createRouter({
  history: createWebHistory(import.meta.env.BASE_URL),
  routes: [
    {
      path: '/',
      component: BasicLayout,
      children: [
        ...overviewRoutes,
        ...accountRoutes,
        ...messageRoutes,
        ...packageRoutes,
        ...siteRoutes,
        ...statisticsRoutes,
        ...financeRoutes,
        {
          path: 'forbidden',
          name: 'UserForbidden',
          meta: { requiresAuth: true, title: $t('overview.forbidden') },
          component: () => import('#/views/forbidden.vue'),
        },
        {
          path: 'auth/register',
          name: 'UserRegister',
          component: () => import('#/views/auth/register.vue'),
        },
        {
          path: 'auth/forgot-password',
          name: 'UserForgotPassword',
          component: () => import('#/views/auth/forgot-password.vue'),
        },
        {
          path: 'auth/reset-password',
          name: 'UserResetPassword',
          component: () => import('#/views/auth/reset-password.vue'),
        },
        {
          path: 'auth/login',
          name: 'UserLogin',
          component: () => import('#/views/auth/login.vue'),
        },
        {
          path: 'auth/mfa',
          name: 'UserMfa',
          component: () => import('#/views/auth/mfa.vue'),
        },
        {
          path: 'auth/initial-password',
          name: 'UserInitialPassword',
          component: () => import('#/views/auth/change-initial-password.vue'),
        },
        {
          path: 'about',
          name: 'About',
          component: () => import('#/views/about.vue'),
        },
        {
          path: ':pathMatch(.*)*',
          name: 'NotFound',
          component: () => import('#/views/not-found.vue'),
        },
      ],
    },
  ],
});
setupUserGuard(router);
