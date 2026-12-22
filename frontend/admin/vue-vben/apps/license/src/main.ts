import { initPreferences } from '@vben/preferences';
import { reloadOnStaleAssets, unmountGlobalLoading } from '@vben/utils';

import { overridesPreferences } from './preferences';

reloadOnStaleAssets();

async function initApplication() {
  const environment = import.meta.env.PROD ? 'prod' : 'dev';
  const namespace = `${import.meta.env.VITE_APP_NAMESPACE}-${import.meta.env.VITE_APP_VERSION}-${environment}`;
  await initPreferences({ namespace, overrides: overridesPreferences });
  const { bootstrap } = await import('./bootstrap');
  await bootstrap(namespace);
  unmountGlobalLoading();
}

initApplication().catch((error: unknown) => {
  console.error('[PortalBootstrap]', error);
});
