import { createRouter, createWebHistory } from 'vue-router';

import BasicLayout from '#/layouts/basic.vue';
import { $t } from '#/locales';

import { setupUserGuard } from './guard';

export const router = createRouter({
  history: createWebHistory(import.meta.env.BASE_URL),
  routes: [
    {
      path: '/',
      component: BasicLayout,
      children: [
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
          path: 'account/profile',
          name: 'UserProfile',
          meta: { title: $t('registration.profile'), requiresAuth: true },
          component: () => import('#/views/account/profile.vue'),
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
          path: 'account/security',
          name: 'UserSecurity',
          meta: { title: 'Account security', requiresAuth: true },
          component: () => import('#/views/account/security.vue'),
        },
        { path: '', name: 'Home', component: () => import('#/views/home.vue') },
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
