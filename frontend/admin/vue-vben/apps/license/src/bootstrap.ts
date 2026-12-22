import { createApp } from 'vue';

import { initStores } from '@vben/stores';
import '@vben/styles';
import '@vben/styles/antd';

import { VueQueryPlugin } from '@tanstack/vue-query';

import { setupI18n } from '#/locales';

import { initComponentAdapter } from './adapter/component';
import App from './app.vue';
import { sellerQueryClient } from './plugins/vue-query';
import { registerGlobComp } from './registerGlobComp';
import { router } from './router';

import './styles/license.css';

export async function bootstrap(namespace: string) {
  const app = createApp(App);
  registerGlobComp(app);
  initComponentAdapter();
  await setupI18n(app);
  await initStores(app, { namespace });
  app.use(VueQueryPlugin, { queryClient: sellerQueryClient });
  app.config.errorHandler = (error, _instance, info) => {
    console.error('[PortalError]', info, error);
  };
  app.use(router);
  await router.isReady();
  app.mount('#app');
}
