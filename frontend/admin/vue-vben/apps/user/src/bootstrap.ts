import { createApp } from 'vue';

import { initStores } from '@vben/stores';
import '@vben/styles';
import '@vben/styles/antd';

import { VueQueryPlugin } from '@tanstack/vue-query';

import { initComponentAdapter } from '#/adapter/component';
import { setupI18n } from '#/locales';
import { userQueryClient } from '#/plugins/vue-query';

import App from './app.vue';
import { loadBranding, watchBranding } from './branding';
import { registerGlobComp } from './registerGlobComp';
import { router } from './router';

import '#/styles/portal.css';

export async function bootstrap(namespace: string) {
  const app = createApp(App);
  registerGlobComp(app);
  initComponentAdapter();
  await setupI18n(app);
  await initStores(app, { namespace });
  app.use(VueQueryPlugin, { queryClient: userQueryClient });
  app.config.errorHandler = (error, _instance, info) => {
    console.error('[PortalError]', info, error);
  };
  app.use(router);
  await router.isReady();
  watchBranding();
  void loadBranding();
  app.mount('#app');
}
