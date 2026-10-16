import { createRouter, createWebHistory } from 'vue-router';

import { portalGuard } from './guard';
import publicRoutes from './routes/modules/public';
import sellerRoutes from './routes/modules/seller';
import storeRoutes from './routes/modules/store';

export const router = createRouter({
  history: createWebHistory(import.meta.env.BASE_URL),
  routes: [...sellerRoutes, ...storeRoutes, ...publicRoutes],
});
router.beforeEach(portalGuard);
