import { createRouter, createWebHistory } from 'vue-router';

import BasicLayout from '#/layouts/basic.vue';

export const router = createRouter({
  history: createWebHistory(import.meta.env.BASE_URL),
  routes: [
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
          path: ':pathMatch(.*)*',
          name: 'NotFound',
          component: () => import('#/views/not-found.vue'),
        },
      ],
    },
  ],
});
